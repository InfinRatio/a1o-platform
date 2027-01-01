package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStudioWorkBudgetCreateAndReplay(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.AgentRun{}, &model.WorkTask{}, &model.RunEvent{}))
	old := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = old; _ = sqlDB.Close() })
	post := func(body string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set(ctxkey.Id, 21)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/studio/runs", bytes.NewBufferString(body))
		c.Request.Header.Set("Content-Type", "application/json")
		CreateStudioRun(c)
		var payload map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload), w.Body.String())
		return payload
	}
	base := `{"kind":"work","input":"test input","model":"test-model","idempotency_key":"model-budget"`
	require.Equal(t, false, post(base + `,"model_token_budget":-1}`)["success"])
	require.Equal(t, false, post(base + `,"model_quota_budget":1000000000001}`)["success"])
	body := base + `,"model_token_budget":500,"model_quota_budget":200}`
	resp := post(body)
	require.Equal(t, true, resp["success"])
	data := resp["data"].(map[string]any)
	run := data["run"].(map[string]any)
	require.Equal(t, float64(500), run["model_token_budget"])
	require.Equal(t, float64(200), run["model_quota_budget"])
	require.Equal(t, false, post(base + `,"model_token_budget":500,"model_quota_budget":201}`)["success"])
	replay := post(body)
	require.Equal(t, true, replay["success"])
	require.Equal(t, false, replay["data"].(map[string]any)["created"])
}
