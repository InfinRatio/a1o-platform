package model

import (
	"testing"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestModelMetadataValidation(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{"x":null}`, `{"x":{"capabilities":{"tools":null}}}`, `{"x":{"category":"typo"}}`, `{"x":{"capabilities":{"invented":true}}}`,
		`{"x":{"context_tokens":-1}}`, `{"x":{"context_tokens":100,"max_output_tokens":101}}`,
		`{"x":{"aliases":["alias","Alias"]}}`, `{"x":{"secret":"should be rejected"}}`,
		`{"x":{"display_name":"hello"}} {}`, `{" x":{}}`,
	} {
		_, err := ParseModelMetadata(raw)
		require.Error(t, err, raw)
	}
	parsed, err := ParseModelMetadata(`{"custom/model":{"category":"chat","capabilities":{"vision":true,"tools":false},"context_tokens":100,"max_output_tokens":50}}`)
	require.NoError(t, err)
	require.True(t, parsed["custom/model"].Capabilities["vision"])
	require.False(t, parsed["custom/model"].Capabilities["tools"])
	_, known := parsed["custom/model"].Capabilities["reasoning"]
	require.False(t, known)
}

func TestModelMetadataPersistenceRejectsInvalidUpdate(t *testing.T) {
	previousDB := DB
	config.OptionMapRWMutex.Lock()
	previousMap := config.OptionMap
	config.OptionMap = map[string]string{}
	config.OptionMapRWMutex.Unlock()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Option{}))
	DB = db
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		DB = previousDB
		_ = sqlDB.Close()
		config.OptionMapRWMutex.Lock()
		config.OptionMap = previousMap
		config.OptionMapRWMutex.Unlock()
	})
	valid := `{"model":{"display_name":"Model"}}`
	require.NoError(t, UpdateOption(ModelMetadataOption, valid))
	require.Error(t, UpdateOption(ModelMetadataOption, `{"model":{"context_tokens":-1}}`))
	var row Option
	require.NoError(t, db.First(&row, "key = ?", ModelMetadataOption).Error)
	require.Equal(t, valid, row.Value)
	require.Equal(t, "Model", ModelMetadataSnapshot()["model"].DisplayName)
	require.NoError(t, UpdateOption(ModelMetadataOption, `{}`))
	require.Empty(t, ModelMetadataSnapshot())
}
