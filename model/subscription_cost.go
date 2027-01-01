package model

import (
	"encoding/json"
	"errors"

	"github.com/InfinRatio/a1o-platform/common/config"
)

const SubscriptionCostsOption = "SubscriptionMonthlyCosts"

type SubscriptionMonthlyCost struct {
	AccountID     int    `json:"account_id"`
	MonthlyMicros *int64 `json:"monthly_micros"`
}

func ParseSubscriptionCosts(raw string) ([]SubscriptionMonthlyCost, error) {
	var values []SubscriptionMonthlyCost
	if len(raw) > 1<<20 || json.Unmarshal([]byte(raw), &values) != nil || values == nil || len(values) > 2500 {
		return nil, errors.New("invalid subscription monthly cost configuration")
	}
	seen := map[int]bool{}
	for _, r := range values {
		if r.AccountID <= 0 || seen[r.AccountID] || r.MonthlyMicros == nil || *r.MonthlyMicros < 0 || *r.MonthlyMicros > 1_000_000_000_000 {
			return nil, errors.New("subscription monthly cost requires unique account IDs and nonnegative integer USD micros")
		}
		seen[r.AccountID] = true
	}
	return values, nil
}

type SubscriptionCostSummary struct {
	MonthlyMicros   int64 `json:"monthly_micros"`
	Configured      int   `json:"configured"`
	EnabledAccounts int   `json:"enabled_accounts"`
}

// Subscription fees are fixed operator-configured overhead; never treat
// them as token rates or subtract unallocated monthly amounts from a daily
// covered-request margin.
func GetSubscriptionCostSummary() (SubscriptionCostSummary, error) {
	var summary SubscriptionCostSummary
	config.OptionMapRWMutex.RLock()
	raw := config.OptionMap[SubscriptionCostsOption]
	config.OptionMapRWMutex.RUnlock()
	if raw == "" {
		raw = "[]"
	}
	values, err := ParseSubscriptionCosts(raw)
	if err != nil {
		return summary, err
	}
	var ids []int
	if err = DB.Model(&UpstreamAccount{}).Where("status = ?", UpstreamAccountStatusEnabled).Pluck("id", &ids).Error; err != nil {
		return summary, err
	}
	active := map[int]bool{}
	for _, id := range ids {
		active[id] = true
	}
	summary.EnabledAccounts = len(ids)
	for _, row := range values {
		if active[row.AccountID] {
			summary.MonthlyMicros += *row.MonthlyMicros
			summary.Configured++
		}
	}
	return summary, nil
}
