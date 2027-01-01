package model

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/helper"
	"github.com/InfinRatio/a1o-platform/common/logger"
)

type Log struct {
	Id                 int    `json:"id"`
	UserId             int    `json:"user_id" gorm:"index"`
	CreatedAt          int64  `json:"created_at" gorm:"bigint;index:idx_created_at_type"`
	Type               int    `json:"type" gorm:"index:idx_created_at_type"`
	Content            string `json:"content"`
	Username           string `json:"username" gorm:"index:index_username_model_name,priority:2;default:''"`
	TokenName          string `json:"token_name" gorm:"index;default:''"`
	ModelName          string `json:"model_name" gorm:"index;index:index_username_model_name,priority:1;default:''"`
	Quota              int    `json:"quota" gorm:"default:0"`
	PromptTokens       int    `json:"prompt_tokens" gorm:"default:0"`
	CompletionTokens   int    `json:"completion_tokens" gorm:"default:0"`
	CacheReadTokens    int64  `json:"cache_read_tokens,omitempty" gorm:"default:0"`
	CacheWriteTokens   int64  `json:"cache_write_tokens,omitempty" gorm:"default:0"`
	CacheWrite1hTokens int64  `json:"cache_write_1h_tokens,omitempty" gorm:"column:cache_write_1h_tokens;default:0"`
	UsageState         string `json:"usage_state,omitempty"`
	ChargeBasis        string `json:"charge_basis,omitempty"`
	Interrupted        bool   `json:"interrupted,omitempty"`
	// Estimated financial values are separate from quota and never sent to user-facing log APIs.
	UpstreamCostMicros *int64  `json:"-" gorm:"type:bigint"`
	RevenueMicros      *int64  `json:"-" gorm:"type:bigint"`
	UpstreamCostRate   *string `json:"-" gorm:"type:text"`
	AttemptOutcome     string  `json:"-"`
	AttemptStatus      int     `json:"-"`
	AttemptRetry       bool    `json:"-"`
	FirstByteMS        *int64  `json:"-" gorm:"type:bigint"`
	ChannelId          int     `json:"channel" gorm:"index"`
	RequestId          string  `json:"request_id" gorm:"default:''"`
	ElapsedTime        int64   `json:"elapsed_time" gorm:"default:0"` // unit is ms
	IsStream           bool    `json:"is_stream" gorm:"default:false"`
	SystemPromptReset  bool    `json:"system_prompt_reset" gorm:"default:false"`
	// Agent run association, back-filled by the agent runtime's executor
	// after settlement: consume logs stay the settlement source of truth,
	// and these make the ModelInvocation→ConsumeLogId link queryable from
	// both sides. 0 for calls outside the agent runtime.
	AgentRunId        int `json:"agent_run_id" gorm:"default:0;index"`
	ModelInvocationId int `json:"model_invocation_id" gorm:"default:0"`
}

const (
	LogTypeUnknown = iota
	LogTypeTopup
	LogTypeConsume
	LogTypeManage
	LogTypeSystem
	LogTypeTest
	LogTypeUpstreamAttempt
)

func recordLogHelper(ctx context.Context, log *Log) {
	requestId := helper.GetRequestID(ctx)
	log.RequestId = requestId
	err := LOG_DB.Create(log).Error
	if err != nil {
		logger.Error(ctx, "failed to record log: "+err.Error())
		return
	}
	logger.Infof(ctx, "record log: %+v", log)
}

func RecordLog(ctx context.Context, userId int, logType int, content string) {
	if logType == LogTypeConsume && !config.LogConsumeEnabled {
		return
	}
	log := &Log{
		UserId:    userId,
		Username:  GetUsernameById(userId),
		CreatedAt: helper.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	recordLogHelper(ctx, log)
}

func RecordTopupLog(ctx context.Context, userId int, content string, quota int) {
	log := &Log{
		UserId:    userId,
		Username:  GetUsernameById(userId),
		CreatedAt: helper.GetTimestamp(),
		Type:      LogTypeTopup,
		Content:   content,
		Quota:     quota,
	}
	recordLogHelper(ctx, log)
}

func RecordConsumeLog(ctx context.Context, log *Log) {
	if !config.LogConsumeEnabled {
		return
	}
	log.Username = GetUsernameById(log.UserId)
	log.CreatedAt = helper.GetTimestamp()
	log.Type = LogTypeConsume
	recordLogHelper(ctx, log)
}

// UpdateLogRunAssociation back-fills the agent run association on a consume
// log after settlement; the executor learns the log id only through its
// settlement callback, so the link lands as a second write.
func UpdateLogRunAssociation(logId, agentRunId, invocationId int) error {
	if logId <= 0 {
		return nil
	}
	return LOG_DB.Model(&Log{}).Where("id = ?", logId).Updates(map[string]any{
		"agent_run_id":        agentRunId,
		"model_invocation_id": invocationId,
	}).Error
}

func RecordTestLog(ctx context.Context, log *Log) {
	log.CreatedAt = helper.GetTimestamp()
	log.Type = LogTypeTest
	recordLogHelper(ctx, log)
}

func GetAllLogs(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, startIdx int, num int, channel int) (logs []*Log, err error) {
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB.Where("type <> ?", LogTypeUpstreamAttempt)
	} else {
		tx = LOG_DB.Where("type = ?", logType)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if channel != 0 {
		tx = tx.Where("channel_id = ?", channel)
	}
	err = tx.Order("id desc").Limit(num).Offset(startIdx).Find(&logs).Error
	return logs, err
}

func GetUserLogs(userId int, logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, startIdx int, num int) (logs []*Log, err error) {
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB.Where("user_id = ?", userId)
	} else {
		tx = LOG_DB.Where("user_id = ? and type = ?", userId, logType)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	err = tx.Order("id desc").Limit(num).Offset(startIdx).Omit("id").Find(&logs).Error
	return logs, err
}

func SearchAllLogs(keyword string) (logs []*Log, err error) {
	pattern := "%" + keyword + "%"
	err = LOG_DB.Where("type <> ? AND (content LIKE ? or model_name LIKE ? or token_name LIKE ? or username LIKE ?)", LogTypeUpstreamAttempt,
		pattern, pattern, pattern, pattern).
		Order("id desc").Limit(config.MaxRecentItems).Find(&logs).Error
	return logs, err
}

func SearchUserLogs(userId int, keyword string) (logs []*Log, err error) {
	pattern := "%" + keyword + "%"
	err = LOG_DB.Where("user_id = ? and (content LIKE ? or model_name LIKE ? or token_name LIKE ?)",
		userId, pattern, pattern, pattern).
		Order("id desc").Limit(config.MaxRecentItems).Omit("id").Find(&logs).Error
	return logs, err
}

func SumUsedQuota(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, channel int) (quota int64) {
	ifnull := "ifnull"
	if common.UsingPostgreSQL {
		ifnull = "COALESCE"
	}
	tx := LOG_DB.Table("logs").Select(fmt.Sprintf("%s(sum(quota),0)", ifnull))
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	if channel != 0 {
		tx = tx.Where("channel_id = ?", channel)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&quota)
	return quota
}

func SumUsedToken(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string) (token int) {
	ifnull := "ifnull"
	if common.UsingPostgreSQL {
		ifnull = "COALESCE"
	}
	tx := LOG_DB.Table("logs").Select(fmt.Sprintf("%s(sum(prompt_tokens),0) + %s(sum(completion_tokens),0)", ifnull, ifnull))
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&token)
	return token
}

func DeleteOldLog(targetTimestamp int64) (int64, error) {
	result := LOG_DB.Where("created_at < ?", targetTimestamp).Delete(&Log{})
	return result.RowsAffected, result.Error
}

type LogStatistic struct {
	Day              string `gorm:"column:day"`
	ModelName        string `gorm:"column:model_name"`
	RequestCount     int    `gorm:"column:request_count"`
	Quota            int    `gorm:"column:quota"`
	PromptTokens     int    `gorm:"column:prompt_tokens"`
	CompletionTokens int    `gorm:"column:completion_tokens"`
}

func SearchLogsByDayAndModel(userId, start, end int) (LogStatistics []*LogStatistic, err error) {
	groupSelect := "DATE_FORMAT(FROM_UNIXTIME(created_at), '%Y-%m-%d') as day"

	if common.UsingPostgreSQL {
		groupSelect = "TO_CHAR(date_trunc('day', to_timestamp(created_at)), 'YYYY-MM-DD') as day"
	}

	if common.UsingSQLite {
		groupSelect = "strftime('%Y-%m-%d', datetime(created_at, 'unixepoch')) as day"
	}

	err = LOG_DB.Raw(`
		SELECT `+groupSelect+`,
		model_name, count(1) as request_count,
		sum(quota) as quota,
		sum(prompt_tokens) as prompt_tokens,
		sum(completion_tokens) as completion_tokens
		FROM logs
		WHERE type=2
		AND user_id= ?
		AND created_at BETWEEN ? AND ?
		GROUP BY day, model_name
		ORDER BY day, model_name
	`, userId, start, end).Scan(&LogStatistics).Error

	return LogStatistics, err
}

// BusinessLogStats aggregates the log facts the admin dashboard reports for one
// time window. ConsumedQuota is the charged credit quantity; TopupQuota is
// credit added (not necessarily money paid). Neither is cash receipts.
type BusinessLogStats struct {
	ConsumedQuota              int64  `json:"consumed_quota"`
	TopupQuota                 int64  `json:"topup_quota"`
	CostCoveredRequests        int64  `json:"cost_covered_requests"`
	CoveredRevenueMicros       int64  `json:"covered_revenue_micros"`
	CoveredCostMicros          int64  `json:"covered_cost_micros"`
	EstimatedGrossMarginMicros *int64 `json:"estimated_gross_margin_micros"`
	Requests                   int64  `json:"requests"`
	ActiveUsers                int64  `json:"active_users"`
}

func GetBusinessLogStats(startTimestamp int64, endTimestamp int64) (stats BusinessLogStats, err error) {
	ifnull := "COALESCE"
	sumQuota := func(logType int, target *int64) error {
		return LOG_DB.Table("logs").
			Select(fmt.Sprintf("%s(sum(quota),0)", ifnull)).
			Where("type = ? AND created_at BETWEEN ? AND ?", logType, startTimestamp, endTimestamp).
			Scan(target).Error
	}
	if err = sumQuota(LogTypeConsume, &stats.ConsumedQuota); err != nil {
		return stats, err
	}
	if err = sumQuota(LogTypeTopup, &stats.TopupQuota); err != nil {
		return stats, err
	}
	if err = LOG_DB.Model(&Log{}).
		Where("type = ? AND created_at BETWEEN ? AND ?", LogTypeConsume, startTimestamp, endTimestamp).
		Count(&stats.Requests).Error; err != nil {
		return stats, err
	}
	// Do not retrospectively apply today's rates to historical logs.
	var covered struct{ CostCoveredRequests, CoveredRevenueMicros, CoveredCostMicros int64 }
	if err = LOG_DB.Model(&Log{}).
		Select("count(1) AS cost_covered_requests, COALESCE(sum(revenue_micros),0) AS covered_revenue_micros, COALESCE(sum(upstream_cost_micros),0) AS covered_cost_micros").
		Where("type = ? AND created_at BETWEEN ? AND ? AND revenue_micros IS NOT NULL AND upstream_cost_micros IS NOT NULL", LogTypeConsume, startTimestamp, endTimestamp).
		Scan(&covered).Error; err != nil {
		return stats, err
	}
	stats.CostCoveredRequests, stats.CoveredRevenueMicros, stats.CoveredCostMicros = covered.CostCoveredRequests, covered.CoveredRevenueMicros, covered.CoveredCostMicros
	if stats.CostCoveredRequests > 0 {
		margin := stats.CoveredRevenueMicros - stats.CoveredCostMicros
		stats.EstimatedGrossMarginMicros = &margin
	}
	// Every logged action counts as activity, so a top-up or an admin edit
	// still marks the account as active.
	if err = LOG_DB.Model(&Log{}).
		Where("created_at BETWEEN ? AND ? AND user_id > 0", startTimestamp, endTimestamp).
		Distinct("user_id").Count(&stats.ActiveUsers).Error; err != nil {
		return stats, err
	}
	return stats, nil
}

// ModelQuotaStat is one row of the admin dashboard's model leaderboard.
type ModelQuotaStat struct {
	ModelName string `json:"model_name"`
	Quota     int64  `json:"quota"`
	Requests  int64  `json:"requests"`
}

func TopModelsByQuota(startTimestamp int64, endTimestamp int64, limit int) (stats []*ModelQuotaStat, err error) {
	err = LOG_DB.Model(&Log{}).
		Select("model_name, sum(quota) as quota, count(1) as requests").
		Where("type = ? AND created_at BETWEEN ? AND ?", LogTypeConsume, startTimestamp, endTimestamp).
		Group("model_name").
		Order("quota desc").
		Limit(limit).
		Scan(&stats).Error
	return stats, err
}
