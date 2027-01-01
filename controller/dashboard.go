package controller

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/InfinRatio/a1o-platform/model"
)

const (
	// businessLowBalanceUSD is the upstream balance below which a channel is
	// reported as running out on the admin dashboard.
	businessLowBalanceUSD = 5.0
	// businessTopModelsLimit bounds the model leaderboard on that screen.
	businessTopModelsLimit = 8
)

// GetBusinessDashboard reports separate consumed quota, credited units,
// recorded upstream rate estimates and paid-order gross receipts by currency.
func GetBusinessDashboard(c *gin.Context) {
	now := time.Now()
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	todayDate := time.Unix(startOfToday, 0).In(now.Location())
	endOfToday := todayDate.AddDate(0, 0, 1).Unix() - 1
	startOfWeek := todayDate.AddDate(0, 0, -6).Unix()

	today, err := model.GetBusinessLogStats(startOfToday, endOfToday)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	week, err := model.GetBusinessLogStats(startOfWeek, endOfToday)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	topModels, err := model.TopModelsByQuota(startOfToday, endOfToday, businessTopModelsLimit)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	if topModels == nil {
		// A nil slice marshals to null; the console expects a list.
		topModels = []*model.ModelQuotaStat{}
	}
	channels, err := model.GetChannelHealthSummary(businessLowBalanceUSD)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	totalUsers, err := model.CountUsers()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}

	health, healthErr := model.GetUpstreamHealth(now.Add(-24 * time.Hour).Unix())
	cashToday, cashTodayErr := model.PaidOrderTotals(startOfToday, endOfToday)
	cashWeek, cashWeekErr := model.PaidOrderTotals(startOfWeek, endOfToday)
	subscriptionCosts, subscriptionCostErr := model.GetSubscriptionCostSummary()
	var testedChannels, enabledKeys, allRequests int64
	setupErr := model.DB.Model(&model.Channel{}).Where("status = ? AND test_time > 0 AND response_time > 0", model.ChannelStatusEnabled).Count(&testedChannels).Error
	keyErr := model.DB.Model(&model.Token{}).Where("status = ? AND (expired_time < 0 OR expired_time > ?) AND (unlimited_quota = ? OR remain_quota > 0)", model.TokenStatusEnabled, now.Unix(), true).Count(&enabledKeys).Error
	requestErr := model.LOG_DB.Model(&model.Log{}).Where("type = ?", model.LogTypeConsume).Count(&allRequests).Error
	var expiringAccounts int64
	expiryErr := model.DB.Model(&model.UpstreamAccount{}).Where("status = ? AND credential_expires_at > 0 AND credential_expires_at <= ?", model.UpstreamAccountStatusEnabled, now.Add(24*time.Hour).Unix()).Count(&expiringAccounts).Error
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"today":                 today,
			"week":                  week,
			"top_models":            topModels,
			"channels":              channels,
			"total_users":           totalUsers,
			"low_balance_threshold": businessLowBalanceUSD,
			"upstream_health":       health, "upstream_health_available": healthErr == nil,
			"cash_today": cashToday, "cash_week": cashWeek, "cash_available": cashTodayErr == nil && cashWeekErr == nil,
			"subscription_cost": subscriptionCosts, "subscription_cost_available": subscriptionCostErr == nil,
			"setup_progress":    gin.H{"available": setupErr == nil && keyErr == nil && requestErr == nil, "tested_channels": testedChannels, "enabled_keys": enabledKeys, "requests": allRequests},
			"expiring_accounts": expiringAccounts, "account_health_available": expiryErr == nil,
		},
	})
}
