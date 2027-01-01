package controller

import (
	"net/http"
	"strconv"

	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
)

type upstreamAuditRow struct {
	ID                 int    `json:"id"`
	ChannelID          int    `json:"channel_id"`
	ModelName          string `json:"model_name"`
	RequestID          string `json:"request_id"`
	CreatedAt          int64  `json:"created_at"`
	ElapsedTime        int64  `json:"elapsed_time"`
	AttemptStatus      int    `json:"attempt_status"`
	AttemptOutcome     string `json:"attempt_outcome"`
	AttemptRetry       bool   `json:"attempt_retry"`
	FirstByteMS        *int64 `json:"first_byte_ms"`
	Quota              int64  `json:"quota"`
	RevenueMicros      *int64 `json:"revenue_micros"`
	UpstreamCostMicros *int64 `json:"upstream_cost_micros"`
}

// ListUpstreamAudit is admin-only and selects a safe projection. A request
// ID reveals correlated actual retry attempts without returning provider errors.
func ListUpstreamAudit(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 100000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid page"})
		return
	}
	kind := model.LogTypeUpstreamAttempt
	if c.Query("kind") == "cost" {
		kind = model.LogTypeConsume
	}
	query := model.LOG_DB.WithContext(c.Request.Context()).Model(&model.Log{}).Where("type = ?", kind)
	if id := c.Query("request_id"); id != "" {
		query = query.Where("request_id = ?", id)
	}
	if channel := c.Query("channel_id"); channel != "" {
		id, err := strconv.Atoi(channel)
		if err != nil || id < 1 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid channel"})
			return
		}
		query = query.Where("channel_id = ?", id)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "upstream audit unavailable"})
		return
	}
	rows := []upstreamAuditRow{}
	if err := query.Select("id,channel_id,model_name,request_id,created_at,elapsed_time,attempt_status,attempt_outcome,attempt_retry,first_byte_ms,quota,revenue_micros,upstream_cost_micros").Order("created_at desc,id desc").Limit(50).Offset((page - 1) * 50).Scan(&rows).Error; err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "upstream audit unavailable"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"rows": rows, "total": total, "page_size": 50}})
}
