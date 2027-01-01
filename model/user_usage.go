package model

import "context"

// Scope self-usage totals to the immutable account ID. A renamed account's
// old logs still belong to it; a different user that later takes the old name
// must never see those totals.
func SumUserConsumeQuota(userID int, start, end int64, model, token string, channel int) (total int64, err error) {
	q := LOG_DB.Table("logs").Select("COALESCE(SUM(quota), 0)").Where("user_id = ? AND type = ?", userID, LogTypeConsume)
	if start != 0 {
		q = q.Where("created_at >= ?", start)
	}
	if end != 0 {
		q = q.Where("created_at <= ?", end)
	}
	if model != "" {
		q = q.Where("model_name = ?", model)
	}
	if token != "" {
		q = q.Where("token_name = ?", token)
	}
	if channel != 0 {
		q = q.Where("channel_id = ?", channel)
	}
	err = q.Scan(&total).Error
	return total, err
}

// A bounded export intentionally does not retrieve the log's free-form
// content, username, channel credentials or other internal fields.
func UserConsumeExportRows(ctx context.Context, userID int, start, end int64, model, token string, limit int) ([]Log, error) {
	q := LOG_DB.WithContext(ctx).Model(&Log{}).Select("created_at", "model_name", "token_name", "prompt_tokens", "completion_tokens", "cache_read_tokens", "cache_write_tokens", "cache_write_1h_tokens", "quota", "usage_state", "charge_basis", "request_id").Where("user_id = ? AND type = ?", userID, LogTypeConsume)
	if start != 0 {
		q = q.Where("created_at >= ?", start)
	}
	if end != 0 {
		q = q.Where("created_at <= ?", end)
	}
	if model != "" {
		q = q.Where("model_name = ?", model)
	}
	if token != "" {
		q = q.Where("token_name = ?", token)
	}
	var rows []Log
	err := q.Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
