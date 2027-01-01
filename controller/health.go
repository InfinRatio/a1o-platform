package controller

import (
	"context"
	"net/http"
	"time"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Public readiness intentionally returns no configuration or provider details.
// Do not use any metered upstream calls. Uninitialized installations are
// ready for setup once the backing stores are reachable.
func Readiness(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	c.Header("Cache-Control", "no-store")
	ping := func(db *gorm.DB) bool {
		if db == nil {
			return false
		}
		sql, err := db.DB()
		return err == nil && sql.PingContext(ctx) == nil
	}
	if !ping(model.DB) || model.LOG_DB != model.DB && !ping(model.LOG_DB) ||
		common.RedisEnabled && (common.RDB == nil || common.RDB.Ping(ctx).Err() != nil) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"ready": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ready": true})
}
