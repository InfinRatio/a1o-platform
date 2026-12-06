package agent

import (
	"crypto/rand"
	"encoding/hex"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/model"
)

// openChatTestDB opens an isolated in-memory SQLite database with the chat
// session tables and the agent runtime tables.
func openChatTestDB() (*gorm.DB, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	db, err := gorm.Open(sqlite.Open("file:chat-"+hex.EncodeToString(buf)+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.ChatSession{}, &model.ChatMessage{}, &model.ChatFile{},
		&model.ChatSkill{}, &model.ChatMCPServer{}, &model.Token{}, &model.User{}, &model.Ability{},
		&model.AgentRun{}, &model.ModelInvocation{}, &model.RunEvent{},
		&model.ToolExecution{}); err != nil {
		return nil, err
	}
	return db, nil
}

func useChatTestDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	previousDB, previousRedis := model.DB, common.RedisEnabled
	model.DB, common.RedisEnabled = db, false
	t.Cleanup(func() { model.DB, common.RedisEnabled = previousDB, previousRedis })
}
