package controller

import (
	"encoding/csv"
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

func TestUsageExportAndTotalsScopeToAccountID(t *testing.T) {
	old := model.LOG_DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Log{}))
	model.LOG_DB = db
	t.Cleanup(func() { model.LOG_DB = old })
	require.NoError(t, db.Create(&model.Log{UserId: 1, Username: "oldname", ModelName: "=formula", Content: "NON-EXPORTED CONTENT", TokenName: "key1", Quota: 42, Type: model.LogTypeConsume, CreatedAt: 20}).Error)
	require.NoError(t, db.Create(&model.Log{UserId: 2, Username: "oldname", ModelName: "secret-model", Quota: 999, Type: model.LogTypeConsume, CreatedAt: 21}).Error)
	require.NoError(t, db.Create(&model.Log{UserId: 1, Username: "oldname", ModelName: "topup", Quota: 100, Type: model.LogTypeTopup, CreatedAt: 21}).Error)
	sum, err := model.SumUserConsumeQuota(1, 0, 0, "", "", 0)
	require.NoError(t, err)
	require.Equal(t, int64(42), sum)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(ctxkey.Id, 1); c.Next() })
	router.GET("/usage", ExportUserUsageCSV)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/usage?start_timestamp=10&end_timestamp=22", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), "secret-model")
	require.NotContains(t, rec.Body.String(), "NON-EXPORTED CONTENT")
	require.NotContains(t, rec.Body.String(), "topup")
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "'=formula", rows[1][1])
	require.Equal(t, "42", rows[1][8])
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
}

func TestReadinessRequiresDatastores(t *testing.T) {
	oldDB, oldLog, oldRedis := model.DB, model.LOG_DB, common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB, model.LOG_DB, common.RedisEnabled = db, db, false
	t.Cleanup(func() { model.DB, model.LOG_DB, common.RedisEnabled = oldDB, oldLog, oldRedis })
	router := gin.New()
	router.GET("/healthz", Readiness)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	backend, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, backend.Close())
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.JSONEq(t, `{"ready":false}`, rec.Body.String())
}
