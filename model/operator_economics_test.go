package model

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func economicsDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&Log{}, &Option{}, &PaymentOrder{}, &UpstreamAccount{}))
	oldDB, oldLog := DB, LOG_DB
	config.OptionMapRWMutex.Lock()
	oldOptions, oldPrices := config.OptionMap, upstreamCostPrices
	config.OptionMap = map[string]string{}
	upstreamCostPrices = nil
	config.OptionMapRWMutex.Unlock()
	DB, LOG_DB = db, db
	t.Cleanup(func() {
		DB, LOG_DB = oldDB, oldLog
		config.OptionMapRWMutex.Lock()
		config.OptionMap, upstreamCostPrices = oldOptions, oldPrices
		config.OptionMapRWMutex.Unlock()
		_ = sqlDB.Close()
	})
	return db
}

func int64ptr(n int64) *int64 { return &n }

func TestUpstreamCostSnapshotsAndUnknowns(t *testing.T) {
	db := economicsDB(t)
	first := `[{"channel_id":1,"model":"mapped","input":1000000,"output":2000000,"cache_read":250000,"cache_write":1500000,"cache_write_1h":2000000}]`
	require.NoError(t, UpdateOption(UpstreamCostPricesOption, first))
	r, unit := CostPriceSnapshot(1, "mapped")
	require.NotNil(t, r)
	require.EqualValues(t, 500, *r.EstimateMicros(100, 200, 0, 0, 0))
	// 50 standard + 20 x .25 read + 20 x 1.5 write + 10 x 2 write + 200 x 2 output.
	require.EqualValues(t, 505, *r.EstimateMicros(100, 200, 20, 30, 10))
	require.Nil(t, r.EstimateMicros(1, 2, 2, 0, 0))
	require.EqualValues(t, 1_000_000, *RevenueMicros(int64(unit), unit))
	require.Nil(t, RevenueMicros(10, 0))
	require.NoError(t, UpdateOption(UpstreamCostPricesOption, `[{"channel_id":1,"model":"mapped","input":0,"output":0}]`))
	newRate, _ := CostPriceSnapshot(1, "mapped")
	require.EqualValues(t, 0, *newRate.EstimateMicros(100, 200, 0, 0, 0))
	require.Nil(t, newRate.EstimateMicros(100, 200, 10, 0, 0))
	require.EqualValues(t, 500, *r.EstimateMicros(100, 200, 0, 0, 0))
	unknown, _ := CostPriceSnapshot(2, "mapped")
	require.Nil(t, unknown)
	alias, _ := CostPriceSnapshot(1, "public-alias")
	require.Nil(t, alias)
	require.Error(t, UpdateOption(UpstreamCostPricesOption, `[{"channel_id":1,"model":"mapped","input":-1,"output":0}]`))
	var option Option
	require.NoError(t, db.First(&option, "key = ?", UpstreamCostPricesOption).Error)
	require.Contains(t, option.Value, `"input":0`)
	for _, bad := range []string{"null", `[{"channel_id":1,"model":"x","input":1}]`, `[{"channel_id":1,"model":"x","input":1,"output":0,"typo":4}]`, `[] []`} {
		require.Error(t, UpdateOption(UpstreamCostPricesOption, bad))
	}
}

func TestBusinessEconomicsSeparateCoveredAndPaid(t *testing.T) {
	db := economicsDB(t)
	logs := []Log{
		{CreatedAt: 100, UserId: 1, Type: LogTypeConsume, Quota: 5, RevenueMicros: int64ptr(10), UpstreamCostMicros: int64ptr(6)},
		{CreatedAt: 101, UserId: 1, Type: LogTypeConsume, Quota: 10, RevenueMicros: int64ptr(20)}, // unpriced
		{CreatedAt: 102, UserId: 2, Type: LogTypeConsume, Quota: 5},                               // historic
		{CreatedAt: 103, UserId: 3, Type: LogTypeTopup, Quota: 55},
		{CreatedAt: 104, Type: LogTypeUpstreamAttempt, AttemptOutcome: "http_error"},
	}
	require.NoError(t, db.Create(&logs).Error)
	r, err := GetBusinessLogStats(90, 110)
	require.NoError(t, err)
	require.EqualValues(t, 20, r.ConsumedQuota)
	require.EqualValues(t, 55, r.TopupQuota)
	require.EqualValues(t, 3, r.Requests)
	require.EqualValues(t, 3, r.ActiveUsers)
	require.EqualValues(t, 1, r.CostCoveredRequests)
	require.EqualValues(t, 10, r.CoveredRevenueMicros)
	require.EqualValues(t, 6, r.CoveredCostMicros)
	require.EqualValues(t, 4, *r.EstimatedGrossMarginMicros)
	unknown, err := GetBusinessLogStats(101, 102)
	require.NoError(t, err)
	require.Nil(t, unknown.EstimatedGrossMarginMicros)
	// Cost pricing remains private in ordinary user log JSON.
	raw, err := json.Marshal(logs[0])
	require.NoError(t, err)
	require.NotContains(t, string(raw), "upstream_cost")
	require.NotContains(t, string(raw), "revenue_micros")
	require.NoError(t, db.Create(&[]PaymentOrder{
		{ID: "usd", Provider: "stripe", Amount: 100, Currency: "usd", Quota: 42, CreditedAt: 101},
		{ID: "cny", Provider: "epay", Amount: 300, Currency: "cny", Quota: 12, CreditedAt: 101},
		{ID: "pending", Provider: "stripe", Amount: 500, Currency: "usd", Quota: 999, CreditedAt: 0},
	}).Error)
	totals, err := PaidOrderTotals(90, 110)
	require.NoError(t, err)
	require.Equal(t, []PaidCurrencyTotal{{Currency: "cny", Amount: 300, Orders: 1}, {Currency: "usd", Amount: 100, Orders: 1}}, totals)
}

func TestUpstreamHealthSamplesAndPrivateLogs(t *testing.T) {
	db := economicsDB(t)
	rows := []Log{
		{ChannelId: 1, ModelName: "m", CreatedAt: 104, Type: LogTypeUpstreamAttempt, AttemptOutcome: "success", ElapsedTime: 500, FirstByteMS: int64ptr(100)},
		{ChannelId: 1, ModelName: "m", CreatedAt: 105, Type: LogTypeUpstreamAttempt, AttemptOutcome: "success", ElapsedTime: 1000, FirstByteMS: int64ptr(200)},
		{ChannelId: 1, ModelName: "m", CreatedAt: 106, Type: LogTypeUpstreamAttempt, AttemptOutcome: "cancelled"},
		{ChannelId: 1, ModelName: "m", CreatedAt: 107, Type: LogTypeUpstreamAttempt, AttemptOutcome: "timeout", AttemptRetry: true},
		{ChannelId: 1, ModelName: "m", CreatedAt: 108, Type: LogTypeUpstreamAttempt, AttemptOutcome: "rate_limited", AttemptStatus: 429, AttemptRetry: true},
		{ChannelId: 1, ModelName: "m", CreatedAt: 1, Type: LogTypeUpstreamAttempt, AttemptOutcome: "success"},
		{ChannelId: 1, ModelName: "m", CreatedAt: 109, Type: LogTypeConsume},
	}
	require.NoError(t, db.Create(&rows).Error)
	health, err := GetUpstreamHealth(100)
	require.NoError(t, err)
	require.Equal(t, 5, health.Samples)
	require.Len(t, health.Rows, 1)
	row := health.Rows[0]
	require.Equal(t, 2, row.Success)
	require.Equal(t, 1, row.Cancelled)
	require.Equal(t, 2, row.Failed)
	require.Equal(t, 2, row.Retries)
	require.Equal(t, 1, row.Timeout)
	require.Equal(t, 1, row.RateLimited)
	require.Equal(t, "rate_limited", row.LastFailure)
	require.EqualValues(t, 1000, *row.P95LatencyMS)
	require.EqualValues(t, 200, *row.P95FirstByteMS)
	logs, err := GetAllLogs(LogTypeUnknown, 0, 0, "", "", "", 0, 10, 0)
	require.NoError(t, err)
	require.Len(t, logs, 1)
	RecordUpstreamAttempt(context.Background(), &Log{ChannelId: 2, ModelName: "test", AttemptOutcome: "success"})
}

func TestPaymentPackageOptionValidationAndFallback(t *testing.T) {
	economicsDB(t)
	raw := `[{"id":"small","name":"Small","amount":100,"quota":500000}]`
	env := "env"
	got, override := ConfiguredPaymentPackages(env)
	require.Equal(t, env, got)
	require.False(t, override)
	require.NoError(t, UpdateOption(PaymentPackagesOption, raw))
	got, override = ConfiguredPaymentPackages(env)
	require.True(t, override)
	require.Equal(t, raw, got)
	require.Error(t, UpdateOption(PaymentPackagesOption, `[{"id":"invalid","name":"Bad","amount":1,"quota":0}]`))
	got, override = ConfiguredPaymentPackages(env)
	require.True(t, override)
	require.Equal(t, raw, got)
	require.NoError(t, UpdateOption(PaymentPackagesOption, "[]"))
	got, override = ConfiguredPaymentPackages(env)
	require.True(t, override)
	require.Equal(t, "[]", got)
	require.NoError(t, UpdateOption(PaymentPackagesOption, ""))
	got, override = ConfiguredPaymentPackages(env)
	require.False(t, override)
	require.Equal(t, env, got)
}

func TestSubscriptionFixedFeeIsSeparate(t *testing.T) {
	db := economicsDB(t)
	require.NoError(t, db.Create(&[]UpstreamAccount{{Id: 1, Name: "active", Status: UpstreamAccountStatusEnabled}, {Id: 2, Name: "disabled", Status: UpstreamAccountStatusManuallyDisabled}, {Id: 3, Name: "unpriced", Status: UpstreamAccountStatusEnabled}}).Error)
	require.NoError(t, UpdateOption(SubscriptionCostsOption, `[{"account_id":1,"monthly_micros":20000000},{"account_id":2,"monthly_micros":30000000}]`))
	r, err := GetSubscriptionCostSummary()
	require.NoError(t, err)
	require.Equal(t, SubscriptionCostSummary{MonthlyMicros: 20000000, Configured: 1, EnabledAccounts: 2}, r)
	require.Error(t, UpdateOption(SubscriptionCostsOption, `[{"account_id":1,"monthly_micros":-1}]`))
}
