package lifecycle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/InfinRatio/a1o-platform/relay/channeltype"
	"github.com/InfinRatio/a1o-platform/relay/native"
	"github.com/stretchr/testify/require"
)

func TestForwardRecordsAttemptAndCostRateSnapshot(t *testing.T) {
	db := setupSubscriptionDB(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	// Reuse a model with built-in contractual prices so this test doesn't
	// change global ratio configuration.
	_, priced := ratio.LookupModelRatio("jev-latest")
	require.True(t, priced)
	user := model.User{Username: "cost-user", Status: model.UserStatusEnabled, Quota: 10000000}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "cost-key", Status: model.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 10000000}
	require.NoError(t, db.Create(&token).Error)
	channel := model.Channel{Id: 99, Name: "test", Type: channeltype.OpenAI, Status: model.ChannelStatusEnabled}
	require.NoError(t, db.Create(&channel).Error)
	config.OptionMapRWMutex.Lock()
	previous := config.OptionMap
	config.OptionMap = map[string]string{}
	config.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		_ = model.UpdateOption(model.UpstreamCostPricesOption, "[]")
		config.OptionMapRWMutex.Lock()
		config.OptionMap = previous
		config.OptionMapRWMutex.Unlock()
	})
	require.NoError(t, model.UpdateOption(model.UpstreamCostPricesOption, `[{"channel_id":99,"model":"jev-latest","input":2000000,"output":3000000}]`))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Price changes while the call is underway must not alter prior cost.
		require.NoError(t, model.UpdateOption(model.UpstreamCostPricesOption, `[{"channel_id":99,"model":"jev-latest","input":1,"output":1}]`))
		_, _ = w.Write([]byte(`{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
	}))
	defer server.Close()
	out := httptest.NewRecorder()
	err := Forward(context.Background(), out, Request{
		Protocol: native.OpenAIChat, Model: "public-alias", Body: []byte(`{"model":"public-alias","messages":[{"role":"user","content":"hi"}]}`),
		Channel:   Channel{ID: 99, Type: channeltype.OpenAI, BaseURL: server.URL, APIKey: "fake", ModelMapping: map[string]string{"public-alias": "jev-latest"}},
		Principal: Principal{UserID: user.Id, TokenID: token.Id, Group: "default"}, HTTPClient: server.Client(),
	})
	require.Nil(t, err)
	require.Equal(t, http.StatusOK, out.Code)
	var charge model.Log
	require.NoError(t, db.Where("type = ?", model.LogTypeConsume).First(&charge).Error)
	require.NotNil(t, charge.UpstreamCostMicros)
	require.EqualValues(t, 35, *charge.UpstreamCostMicros)
	require.NotNil(t, charge.UpstreamCostRate)
	require.Contains(t, *charge.UpstreamCostRate, `"input":2000000`)
	require.NotNil(t, charge.RevenueMicros)
	var attempts []model.Log
	require.NoError(t, db.Where("type = ?", model.LogTypeUpstreamAttempt).Find(&attempts).Error)
	require.Len(t, attempts, 1)
	require.Equal(t, "success", attempts[0].AttemptOutcome)
	require.Equal(t, "jev-latest", attempts[0].ModelName)
	require.NotNil(t, attempts[0].FirstByteMS)
}
