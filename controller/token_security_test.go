package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestTokenIssueRotateAndRedactedMetadata(t *testing.T) {
	previous, previousRedis := model.DB, common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Token{}))
	model.DB, common.RedisEnabled = db, false
	t.Cleanup(func() { model.DB, common.RedisEnabled = previous, previousRedis })

	router := gin.New()
	user := 1
	router.Use(func(c *gin.Context) { c.Set(ctxkey.Id, user); c.Next() })
	router.POST("/token/", AddToken)
	router.GET("/token/", GetAllTokens)
	router.GET("/token/:id", GetToken)
	router.PUT("/token/", UpdateToken)
	router.POST("/token/:id/rotate", RotateToken)
	router.DELETE("/token/:id", DeleteToken)

	send := func(method, path, body string) (map[string]any, *httptest.ResponseRecorder) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		var data map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		return data, rec
	}

	created, rec := send("POST", "/token/", `{"name":"app","remain_quota":1000,"expired_time":-1,"rate_limit_rpm":7}`)
	require.Equal(t, true, created["success"])
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	data := created["data"].(map[string]any)
	key := data["key"].(string)
	id := int(data["id"].(float64))
	path := fmt.Sprintf("/token/%d", id)
	stored, err := model.GetTokenById(id)
	require.NoError(t, err)
	require.Equal(t, model.HashTokenKey(key), stored.Key)
	require.Equal(t, 7, stored.RateLimitRPM)
	_, err = model.ValidateUserToken(key)
	require.NoError(t, err)
	_, err = model.ValidateUserToken(stored.Key)
	require.Error(t, err)

	list, rec := send("GET", "/token/", "")
	require.Equal(t, true, list["success"])
	require.NotContains(t, rec.Body.String(), key)
	require.NotContains(t, rec.Body.String(), stored.Key)
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	get, rec := send("GET", path, "")
	require.Equal(t, true, get["success"])
	require.NotContains(t, rec.Body.String(), key)
	// Saving metadata only must not restore quota consumed in the meantime.
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", id).Update("remain_quota", 400).Error)
	updated, rec := send("PUT", "/token/", fmt.Sprintf(`{"id":%d,"name":"rename","expired_time":-1,"rate_limit_rpm":7}`, id))
	require.Equal(t, true, updated["success"])
	require.NotContains(t, rec.Body.String(), key)
	stored, err = model.GetTokenById(id)
	require.NoError(t, err)
	require.Equal(t, int64(400), stored.RemainQuota)

	user = 2
	foreign, _ := send("POST", path+"/rotate", "")
	require.Equal(t, false, foreign["success"])
	user = 1
	rotated, rec := send("POST", path+"/rotate", "")
	require.Equal(t, true, rotated["success"])
	nextKey := rotated["data"].(map[string]any)["key"].(string)
	require.NotEqual(t, key, nextKey)
	// Even Redis deployments consult the DB for new auth attempts.
	common.RedisEnabled = true
	_, err = model.ValidateUserToken(key)
	require.Error(t, err)
	next, err := model.ValidateUserToken(nextKey)
	common.RedisEnabled = false
	require.NoError(t, err)
	require.Equal(t, int64(400), next.RemainQuota)

	// A previously issued plaintext key remains valid until owner rotation.
	legacy := model.Token{UserId: 1, Name: "legacy", Key: "old-verifiable-key", ExpiredTime: -1, RemainQuota: 99}
	require.NoError(t, db.Create(&legacy).Error)
	_, err = model.ValidateUserToken(legacy.Key)
	require.NoError(t, err)
	hidden, err := model.EnsureChatToken(1)
	require.NoError(t, err)
	_, err = model.ValidateUserToken(hidden.Key)
	require.Error(t, err)
	_, err = model.ValidateStudioToken(hidden.Id, 1)
	require.NoError(t, err)
	_, err = model.ValidateStudioToken(hidden.Id, 2)
	require.Error(t, err)
	hiddenGet, _ := send("GET", fmt.Sprintf("/token/%d", hidden.Id), "")
	require.Equal(t, false, hiddenGet["success"])
	reserved, _ := send("POST", "/token/", `{"name":"内置聊天","unlimited_quota":true}`)
	require.Equal(t, false, reserved["success"])
}
