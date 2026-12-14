package model

import (
	"fmt"
	"testing"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupRootAccountTest(t *testing.T) {
	t.Helper()
	previousDB := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Installation{}, &User{}, &Token{}))
	DB = db
	t.Cleanup(func() { DB = previousDB })
}

// TestCreateRootAccountSkippedWithoutConfiguredPassword pins the first-boot
// behavior: without INITIAL_ROOT_PASSWORD no account is created at all, so
// no guessable or logged secret can exist — the operator chooses the root
// password through the /setup wizard instead.
func TestCreateRootAccountSkippedWithoutConfiguredPassword(t *testing.T) {
	setupRootAccountTest(t)
	previous := config.InitialRootPassword
	config.InitialRootPassword = ""
	t.Cleanup(func() { config.InitialRootPassword = previous })

	require.NoError(t, CreateRootAccountIfNeed())
	var count int64
	require.NoError(t, DB.Model(&User{}).Count(&count).Error)
	require.EqualValues(t, 0, count, "a fresh database must stay empty for the /setup wizard")
}

// TestCreateRootAccountUsesConfiguredPassword pins the INITIAL_ROOT_PASSWORD
// seeding path.
func TestCreateRootAccountUsesConfiguredPassword(t *testing.T) {
	setupRootAccountTest(t)
	previous := config.InitialRootPassword
	config.InitialRootPassword = fixtureUserSecret(t, "seed")
	t.Cleanup(func() { config.InitialRootPassword = previous })

	require.NoError(t, CreateRootAccountIfNeed())
	var user User
	require.NoError(t, DB.First(&user, "username = ?", "root").Error)
	require.True(t, common.ValidatePasswordAndHash(config.InitialRootPassword, user.Password))
}

func TestBootstrapSerializesAndCannotReopen(t *testing.T) {
	setupRootAccountTest(t)
	sqlDB, err := DB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.Error(t, (&User{Username: "early"}).Insert(t.Context(), 0))
	failures := make(chan error, 12)
	for i := range 12 {
		go func() { failures <- Bootstrap(&User{Username: fmt.Sprintf("owner%d", i), Role: RoleRootUser}, nil) }()
	}
	winners := 0
	for range 12 {
		if <-failures == nil {
			winners++
		}
	}
	require.Equal(t, 1, winners)
	require.NoError(t, DB.Where("role = ?", RoleRootUser).Delete(&User{}).Error)
	done, err := Initialized()
	require.NoError(t, err)
	require.True(t, done)
	require.Error(t, Bootstrap(&User{Username: "later"}, nil))
}

func TestBootstrapRollback(t *testing.T) {
	setupRootAccountTest(t)
	require.NoError(t, DB.Create(&Token{Id: 42, Key: "existing"}).Error)
	require.Error(t, Bootstrap(&User{Username: "owner"}, &Token{Id: 42, Key: "second"}))
	done, err := Initialized()
	require.NoError(t, err)
	require.False(t, done)
	require.NoError(t, Bootstrap(&User{Username: "owner"}, nil))
}
