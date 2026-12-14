package model

import (
	"database/sql"
	"errors"
	"fmt"
	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/env"
	"github.com/InfinRatio/a1o-platform/common/helper"
	"github.com/InfinRatio/a1o-platform/common/logger"
	"github.com/InfinRatio/a1o-platform/common/random"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"os"
	"strings"
	"time"
)

var DB *gorm.DB
var LOG_DB *gorm.DB

// Installation is a permanent singleton. Its primary key serializes the
// wizard and headless bootstrap across all nodes, even on an empty database.
type Installation struct {
	ID int `gorm:"primaryKey;autoIncrement:false"`
}

func Initialized() (bool, error) {
	var count int64
	if err := DB.Model(&Installation{}).Where("id = ?", 1).Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	return hasUsers(DB)
}

func hasUsers(db *gorm.DB) (bool, error) {
	var ids []int
	err := db.Model(&User{}).Limit(1).Pluck("id", &ids).Error
	return len(ids) > 0, err
}

var ErrInitialized = errors.New("系统已初始化")

func Bootstrap(root *User, token *Token) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&Installation{ID: 1}).Error; err != nil {
			return err
		}
		exists, err := hasUsers(tx)
		if err != nil {
			return err
		}
		if exists {
			return ErrInitialized
		}
		if err = tx.Create(root).Error; err != nil {
			return err
		}
		if token != nil {
			token.UserId = root.Id
			return tx.Create(token).Error
		}
		return nil
	})
}

func CreateRootAccountIfNeed() error {
	done, err := Initialized()
	if err != nil || done {
		return err
	}
	password := config.InitialRootPassword
	if password == "" {
		return nil
	}
	logger.SysLog("no user exists, creating root user with the password from INITIAL_ROOT_PASSWORD")
	hashedPassword, err := common.Password2Hash(password)
	if err != nil {
		return err
	}
	accessToken := random.GetUUID()
	if config.InitialRootAccessToken != "" {
		accessToken = config.InitialRootAccessToken
	}
	rootUser := User{
		Username:    "root",
		Password:    hashedPassword,
		Role:        RoleRootUser,
		Status:      UserStatusEnabled,
		DisplayName: "Root User",
		AccessToken: accessToken,
		Quota:       500000000000000,
	}
	var token *Token
	if config.InitialRootToken != "" {
		logger.SysLog("creating initial root token as requested")
		token = &Token{
			Key:            config.InitialRootToken,
			Status:         TokenStatusEnabled,
			Name:           "Initial Root Token",
			CreatedTime:    helper.GetTimestamp(),
			AccessedTime:   helper.GetTimestamp(),
			ExpiredTime:    -1,
			RemainQuota:    500000000000000,
			UnlimitedQuota: true,
		}
	}
	err = Bootstrap(&rootUser, token)
	if err != nil {
		if installed, check := Initialized(); check == nil && installed {
			return nil
		}
	}
	return err
}

func chooseDB(envName string) (*gorm.DB, error) {
	dsn := os.Getenv(envName)

	switch {
	case strings.HasPrefix(dsn, "postgres://"):
		// Use PostgreSQL
		return openPostgreSQL(dsn)
	case dsn != "":
		// Use MySQL
		return openMySQL(dsn)
	default:
		// Use SQLite
		return openSQLite()
	}
}

func openPostgreSQL(dsn string) (*gorm.DB, error) {
	logger.SysLog("using PostgreSQL as database")
	common.UsingPostgreSQL = true
	return gorm.Open(postgres.New(postgres.Config{
		DSN:                  dsn,
		PreferSimpleProtocol: true, // disables implicit prepared statement usage
	}), &gorm.Config{
		PrepareStmt: true, // precompile SQL
	})
}

func openMySQL(dsn string) (*gorm.DB, error) {
	logger.SysLog("using MySQL as database")
	common.UsingMySQL = true
	return gorm.Open(mysql.Open(dsn), &gorm.Config{
		PrepareStmt: true, // precompile SQL
	})
}

func openSQLite() (*gorm.DB, error) {
	logger.SysLog("SQL_DSN not set, using SQLite as database")
	common.UsingSQLite = true
	dsn := fmt.Sprintf("%s?_busy_timeout=%d", common.SQLitePath, common.SQLiteBusyTimeout)
	return gorm.Open(sqlite.Open(dsn), &gorm.Config{
		PrepareStmt: true, // precompile SQL
	})
}

func InitDB() {
	var err error
	DB, err = chooseDB("SQL_DSN")
	if err != nil {
		logger.FatalLog("failed to initialize database: " + err.Error())
		return
	}

	sqlDB := setDBConns(DB)

	if !config.IsMasterNode {
		return
	}

	if common.UsingMySQL {
		_, _ = sqlDB.Exec("DROP INDEX idx_channels_key ON channels;") // TODO: delete this line when most users have upgraded
	}

	logger.SysLog("database migration started")
	if err = migrateDB(); err != nil {
		logger.FatalLog("failed to migrate database: " + err.Error())
		return
	}
	logger.SysLog("database migrated")
}

func migrateDB() error {
	var err error
	if err = DB.AutoMigrate(&Channel{}); err != nil {
		return err
	}
	// The model no longer maps `other`; retire the column outright.
	if DB.Migrator().HasColumn(&Channel{}, "other") {
		if err = DB.Migrator().DropColumn(&Channel{}, "other"); err != nil {
			return err
		}
	}
	if err = DB.AutoMigrate(&Token{}); err != nil {
		return err
	}
	// The retained-chat review feature was removed; retire its audit table outright.
	if DB.Migrator().HasTable("privacy_review_accesses") {
		if err = DB.Migrator().DropTable("privacy_review_accesses"); err != nil {
			return err
		}
	}
	if err = DB.AutoMigrate(&User{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&Installation{}); err != nil {
		return err
	}
	if exists, e := hasUsers(DB); e != nil {
		return e
	} else if exists {
		if err = DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&Installation{ID: 1}).Error; err != nil {
			return err
		}
	}
	if err = DB.AutoMigrate(&Option{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&Redemption{}, &PaymentOrder{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&Ability{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&Log{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&UpstreamAccount{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&UpstreamAccountCooldown{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ChatSession{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ChatMessage{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ChatFile{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&KnowledgeLibrary{}, &KnowledgeDocument{}, &KnowledgeChunk{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ChatSkill{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ChatMCPServer{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&AgentRun{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ModelInvocation{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&RunEvent{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&WorkTask{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&RunInput{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ToolExecution{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&AgentDefinition{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&AgentVersion{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ImageGeneration{}); err != nil {
		return err
	}
	if err = DB.AutoMigrate(&ImageAsset{}); err != nil {
		return err
	}
	return nil
}

func InitLogDB() {
	if os.Getenv("LOG_SQL_DSN") == "" {
		LOG_DB = DB
		return
	}

	logger.SysLog("using secondary database for table logs")
	var err error
	LOG_DB, err = chooseDB("LOG_SQL_DSN")
	if err != nil {
		logger.FatalLog("failed to initialize secondary database: " + err.Error())
		return
	}

	setDBConns(LOG_DB)

	if !config.IsMasterNode {
		return
	}

	logger.SysLog("secondary database migration started")
	err = migrateLOGDB()
	if err != nil {
		logger.FatalLog("failed to migrate secondary database: " + err.Error())
		return
	}
	logger.SysLog("secondary database migrated")
}

func migrateLOGDB() error {
	var err error
	if err = LOG_DB.AutoMigrate(&Log{}); err != nil {
		return err
	}
	return nil
}

func setDBConns(db *gorm.DB) *sql.DB {
	if config.DebugSQLEnabled {
		db = db.Debug()
	}

	sqlDB, err := db.DB()
	if err != nil {
		logger.FatalLog("failed to connect database: " + err.Error())
		return nil
	}

	sqlDB.SetMaxIdleConns(env.Int("SQL_MAX_IDLE_CONNS", 100))
	sqlDB.SetMaxOpenConns(env.Int("SQL_MAX_OPEN_CONNS", 1000))
	sqlDB.SetConnMaxLifetime(time.Second * time.Duration(env.Int("SQL_MAX_LIFETIME", 60)))
	return sqlDB
}

func closeDB(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	err = sqlDB.Close()
	return err
}

func CloseDB() error {
	if LOG_DB != DB {
		err := closeDB(LOG_DB)
		if err != nil {
			return err
		}
	}
	return closeDB(DB)
}
