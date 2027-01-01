package model

import (
	"context"
	"sort"
	"time"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/helper"
	"github.com/InfinRatio/a1o-platform/common/logger"
)

const AttemptSampleLimit = 10000

// RecordUpstreamAttempt stores one redacted actual transport attempt, including
// failed and retried upstream requests which produce no consume log. Reuse
// log retention and the site's consume logging choice. No URL, headers,
// credentials, prompt or provider error body are retained.
func RecordUpstreamAttempt(ctx context.Context, log *Log) {
	if !config.LogConsumeEnabled || LOG_DB == nil {
		return
	}
	log.Type = LogTypeUpstreamAttempt
	log.CreatedAt = helper.GetTimestamp()
	log.RequestId = helper.GetRequestID(ctx)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := LOG_DB.WithContext(ctx).Create(log).Error; err != nil {
		logger.Error(ctx, "unable to write upstream attempt telemetry")
	}
}

type UpstreamAttemptStats struct {
	ChannelID        int    `json:"channel_id"`
	Model            string `json:"model"`
	Attempts         int    `json:"attempts"`
	Success          int    `json:"success"`
	Failed           int    `json:"failed"`
	Cancelled        int    `json:"cancelled"`
	RateLimited      int    `json:"rate_limited"`
	Timeout          int    `json:"timeout"`
	Retries          int    `json:"retries"`
	LastFailure      string `json:"last_failure,omitempty"`
	P95LatencyMS     *int64 `json:"p95_latency_ms"`
	P95FirstByteMS   *int64 `json:"p95_first_byte_ms"`
	FirstByteSamples int    `json:"first_byte_samples"`
}

type UpstreamHealthReport struct {
	Rows      []*UpstreamAttemptStats `json:"rows"`
	Samples   int                     `json:"samples"`
	Truncated bool                    `json:"truncated"`
}

func p95(samples []int64) *int64 {
	if len(samples) == 0 {
		return nil
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	// Nearest-rank percentile, never interpolate measurements.
	rank := (95*len(samples) + 99) / 100
	value := samples[rank-1]
	return &value
}

// GetUpstreamHealth reads a bounded newest-first 24h sample. This avoids
// holding every historical latency in memory on a low-end installation.
func GetUpstreamHealth(start int64) (UpstreamHealthReport, error) {
	report := UpstreamHealthReport{Rows: []*UpstreamAttemptStats{}}
	var rows []Log
	err := LOG_DB.Model(&Log{}).
		Select("channel_id, model_name, elapsed_time, attempt_outcome, attempt_status, attempt_retry, first_byte_ms").
		Where("type = ? AND created_at >= ?", LogTypeUpstreamAttempt, start).
		Order("created_at desc, id desc").Limit(AttemptSampleLimit + 1).Find(&rows).Error
	if err != nil {
		return report, err
	}
	report.Truncated = len(rows) > AttemptSampleLimit
	if report.Truncated {
		rows = rows[:AttemptSampleLimit]
	}
	report.Samples = len(rows)
	type aggregate struct {
		row     *UpstreamAttemptStats
		latency []int64
		first   []int64
	}
	groups := map[costKey]*aggregate{}
	for _, log := range rows {
		key := costKey{log.ChannelId, log.ModelName}
		bucket := groups[key]
		if bucket == nil {
			bucket = &aggregate{row: &UpstreamAttemptStats{ChannelID: log.ChannelId, Model: log.ModelName}}
			groups[key] = bucket
		}
		row := bucket.row
		row.Attempts++
		switch log.AttemptOutcome {
		case "success":
			row.Success++
			bucket.latency = append(bucket.latency, log.ElapsedTime)
			if log.FirstByteMS != nil {
				bucket.first = append(bucket.first, *log.FirstByteMS)
			}
		case "cancelled":
			row.Cancelled++
		default:
			row.Failed++
			if row.LastFailure == "" {
				row.LastFailure = log.AttemptOutcome
			}
		}
		if log.AttemptStatus == 429 {
			row.RateLimited++
		}
		if log.AttemptOutcome == "timeout" {
			row.Timeout++
		}
		if log.AttemptRetry {
			row.Retries++
		}
	}
	for _, bucket := range groups {
		bucket.row.P95LatencyMS = p95(bucket.latency)
		bucket.row.FirstByteSamples = len(bucket.first)
		bucket.row.P95FirstByteMS = p95(bucket.first)
		report.Rows = append(report.Rows, bucket.row)
	}
	sort.Slice(report.Rows, func(i, j int) bool {
		a, b := report.Rows[i], report.Rows[j]
		if a.Failed != b.Failed {
			return a.Failed > b.Failed
		}
		if a.Attempts != b.Attempts {
			return a.Attempts > b.Attempts
		}
		if a.ChannelID != b.ChannelID {
			return a.ChannelID < b.ChannelID
		}
		return a.Model < b.Model
	})
	return report, nil
}
