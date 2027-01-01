package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStudioModelCatalog(t *testing.T) {
	seedFixturePrices(t)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Ability{}, &model.Channel{}, &model.UpstreamAccount{}, &model.Option{}))
	previousDB, previousRedis := model.DB, common.RedisEnabled
	model.DB, common.RedisEnabled = db, false
	t.Cleanup(func() { model.DB, common.RedisEnabled = previousDB, previousRedis })

	user := model.User{Username: "catalog", AccessToken: "catalog-token", AffCode: "catalog", Status: model.UserStatusEnabled, Role: model.RoleCommonUser, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	for _, channel := range []model.Channel{{Id: 1, Status: model.ChannelStatusEnabled}, {Id: 2, Status: model.ChannelStatusEnabled}, {Id: 3, Status: model.ChannelStatusEnabled}, {Id: 4, Status: model.ChannelStatusEnabled}, {Id: 5, Status: model.ChannelStatusManuallyDisabled}} {
		require.NoError(t, db.Create(&channel).Error)
	}
	account := model.UpstreamAccount{Name: "test-invalid", Status: model.UpstreamAccountStatusReauthRequired}
	require.NoError(t, db.Create(&account).Error)
	require.NoError(t, db.Create(&model.Channel{Id: 6, Status: model.ChannelStatusEnabled, UpstreamAccountID: &account.Id}).Error)
	mapping := `{"mapped-public":"claude-upstream","variable-public":"claude-upstream"}`
	require.NoError(t, db.Create(&model.Channel{Id: 7, Status: model.ChannelStatusEnabled, ModelMapping: &mapping}).Error)
	mapping3 := `{"variable-public":"jev-latest"}`
	require.NoError(t, db.Create(&model.Channel{Id: 9, Status: model.ChannelStatusEnabled, ModelMapping: &mapping3}).Error)
	config.OptionMapRWMutex.Lock()
	previousOptions := config.OptionMap
	config.OptionMap = make(map[string]string)
	config.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		config.OptionMapRWMutex.Lock()
		config.OptionMap = previousOptions
		config.OptionMapRWMutex.Unlock()
	})
	require.NoError(t, model.UpdateOption(model.ModelMetadataOption, `{"claude-upstream":{"category":"chat","display_name":"Claude Alias","aliases":["Writer"],"context_tokens":1234,"capabilities":{"vision":true,"tools":false}},"provider/qwen-mt-image-2.0":{"category":"image"},"metadata-only-model":{"category":"chat"}}`))
	t.Setenv("MODEL_CONTEXT_LIMITS", `{"phase5-gpt":4567,"claude-upstream":8999}`)
	abilities := []model.Ability{
		{Group: "default", Model: "phase5-gpt", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "claude-upstream", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "claude-upstream", ChannelId: 2, Enabled: true},
		{Group: "pro", Model: "claude-upstream", ChannelId: 3, Enabled: true},
		{Group: "pro", Model: "provider/qwen-mt-image-2.0", ChannelId: 3, Enabled: true},
		{Group: "pro", Model: "gemini-sync", ChannelId: 4, Enabled: true},
		{Group: "disabled", Model: "hidden-model", ChannelId: 5, Enabled: false},
		{Group: "default", Model: "stale-model", ChannelId: 5, Enabled: true},
		{Group: "default", Model: "missing-channel", ChannelId: 999, Enabled: true},
		{Group: "default", Model: "reauth-model", ChannelId: 6, Enabled: true},
		{Group: "default", Model: "mapped-public", ChannelId: 7, Enabled: true},
		{Group: "default", Model: "variable-public", ChannelId: 7, Enabled: true},
		{Group: "default", Model: "variable-public", ChannelId: 9, Enabled: true},
		{Group: "default", Model: "unpriced", ChannelId: 1, Enabled: true},
	}
	require.NoError(t, db.Create(&abilities).Error)

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(sessions.Sessions("session", cookie.NewStore([]byte("catalog-fixture-secret"))))
	SetApiRouter(engine)
	request := httptest.NewRequest(http.MethodGet, "/api/studio/models", nil)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	require.Equal(t, http.StatusUnauthorized, response.Code)

	request = httptest.NewRequest(http.MethodGet, "/api/studio/models", nil)
	request.Header.Set("Authorization", "Bearer "+user.AccessToken)
	response = httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	var envelope struct {
		Success bool
		Data    json.RawMessage
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
	require.True(t, envelope.Success)
	require.JSONEq(t, `{"group":"default","models":[
		{"name":"claude-upstream","category":"chat","groups":["default","pro"],"usable":true,"metadata_configured":true,"display_name":"Claude Alias","aliases":["Writer"],"context_tokens":1234,"capabilities":{"vision":true,"tools":false},"pricing_status":"token","price":{"input":2000000,"output":6000000}},
		{"name":"gemini-sync","category":"unknown","groups":["pro"],"usable":false,"metadata_configured":false,"pricing_status":"restricted"},
		{"name":"mapped-public","category":"unknown","groups":["default"],"usable":true,"metadata_configured":false,"pricing_status":"token","price":{"input":2000000,"output":6000000}},
        {"name":"phase5-gpt","category":"unknown","groups":["default"],"usable":true,"metadata_configured":false,"context_tokens":4567,"pricing_status":"token","price":{"input":2000000,"output":6000000}},
		{"name":"provider/qwen-mt-image-2.0","category":"image","groups":["pro"],"usable":false,"metadata_configured":true,"pricing_status":"restricted"},
        {"name":"unpriced","category":"unknown","groups":["default"],"usable":true,"metadata_configured":false,"pricing_status":"unknown"},
        {"name":"variable-public","category":"unknown","groups":["default"],"usable":true,"metadata_configured":false,"pricing_status":"variable"}
	]}`, string(envelope.Data))
}
