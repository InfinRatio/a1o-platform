package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"strings"

	"github.com/InfinRatio/a1o-platform/common/config"
)

const UpstreamCostPricesOption = "UpstreamCostPrices"

// UpstreamCostPrice describes the operator's estimated upstream rate. All
// rates are USD millionths per million tokens, e.g. $1.25/M is 1,250,000.
// Nil cache rates mean unknown, not zero. Rates are keyed by the actual
// provider's mapped model id and channel, not the public alias.
type UpstreamCostPrice struct {
	ChannelID    int    `json:"channel_id"`
	Model        string `json:"model"`
	Input        *int64 `json:"input"`
	Output       *int64 `json:"output"`
	CacheRead    *int64 `json:"cache_read,omitempty"`
	CacheWrite   *int64 `json:"cache_write,omitempty"`
	CacheWrite1h *int64 `json:"cache_write_1h,omitempty"`
}

type costKey struct {
	ChannelID int
	Model     string
}

// Protected by the option map lock. Replace the map atomically on reload.
var upstreamCostPrices map[costKey]UpstreamCostPrice

func parseUpstreamCostPrices(raw string) (map[costKey]UpstreamCostPrice, error) {
	if len(raw) > 1<<20 {
		return nil, errors.New("upstream cost configuration exceeds 1 MiB")
	}
	var entries []UpstreamCostPrice
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&entries); err != nil || entries == nil || len(entries) > 2500 {
		return nil, errors.New("upstream costs must be an array of at most 2500 rate entries")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("unexpected data after upstream cost entries")
	}
	prices := make(map[costKey]UpstreamCostPrice, len(entries))
	for _, p := range entries {
		if p.ChannelID <= 0 || p.Model == "" || strings.TrimSpace(p.Model) != p.Model || len(p.Model) > 255 || p.Input == nil || p.Output == nil {
			return nil, errors.New("upstream cost requires a channel id, exact upstream model and input/output rates")
		}
		for _, rate := range []*int64{p.Input, p.Output, p.CacheRead, p.CacheWrite, p.CacheWrite1h} {
			if rate != nil && (*rate < 0 || *rate > 1_000_000_000_000) {
				return nil, errors.New("upstream cost rates must be integer USD micros between 0 and 1,000,000,000,000")
			}
		}
		key := costKey{p.ChannelID, p.Model}
		if _, ok := prices[key]; ok {
			return nil, fmt.Errorf("duplicate upstream price for channel %d model %q", p.ChannelID, p.Model)
		}
		prices[key] = p
	}
	return prices, nil
}

func setUpstreamCostPrices(raw string) error {
	prices, err := parseUpstreamCostPrices(raw)
	if err != nil {
		return err
	}
	upstreamCostPrices = prices
	return nil
}

// CostPriceSnapshot captures cost and quota valuation at the beginning of
// an attempt. A later pricing edit therefore cannot change past requests.
func CostPriceSnapshot(channelID int, model string) (*UpstreamCostPrice, float64) {
	config.OptionMapRWMutex.RLock()
	defer config.OptionMapRWMutex.RUnlock()
	unit := config.QuotaPerUnit
	price, ok := upstreamCostPrices[costKey{channelID, model}]
	if !ok {
		return nil, unit
	}
	// Never let a consumer mutate published pricing entries.
	clone := func(v *int64) *int64 {
		if v == nil {
			return nil
		}
		n := *v
		return &n
	}
	price.Input, price.Output = clone(price.Input), clone(price.Output)
	price.CacheRead, price.CacheWrite, price.CacheWrite1h = clone(price.CacheRead), clone(price.CacheWrite), clone(price.CacheWrite1h)
	return &price, unit
}

// EstimateMicros requires a known price for every token category actually
// consumed. Missing cache rates and malformed/incomplete counts are unknown.
func (p *UpstreamCostPrice) EstimateMicros(input, output, cacheRead, cacheWrite, cacheWrite1h int64) *int64 {
	if p == nil || min(input, output, cacheRead, cacheWrite, cacheWrite1h) < 0 ||
		cacheRead > input || cacheWrite > input-cacheRead || cacheWrite1h > cacheWrite {
		return nil
	}
	parts := []struct {
		tokens int64
		rate   *int64
	}{
		{input - cacheRead - cacheWrite, p.Input}, {output, p.Output},
		{cacheRead, p.CacheRead}, {cacheWrite - cacheWrite1h, p.CacheWrite}, {cacheWrite1h, p.CacheWrite1h},
	}
	total := new(big.Int)
	for _, part := range parts {
		if part.tokens == 0 {
			continue
		}
		if part.rate == nil {
			return nil
		}
		total.Add(total, new(big.Int).Mul(big.NewInt(part.tokens), big.NewInt(*part.rate)))
	}
	// Round the entire amount to the nearest micro-dollar, not each bucket.
	total.Add(total, big.NewInt(500_000)).Quo(total, big.NewInt(1_000_000))
	if !total.IsInt64() {
		return nil
	}
	value := total.Int64()
	return &value
}

// RevenueMicros values consumed credits at the quota conversion in effect
// when the request was reserved. It is not cash collected.
func RevenueMicros(quota int64, unit float64) *int64 {
	if quota < 0 || unit <= 0 || math.IsNaN(unit) || math.IsInf(unit, 0) {
		return nil
	}
	value := new(big.Rat).SetInt64(quota)
	value.Mul(value, big.NewRat(1_000_000, 1))
	value.Quo(value, new(big.Rat).SetFloat64(unit))
	value.Add(value, big.NewRat(1, 2))
	rounded := new(big.Int).Quo(value.Num(), value.Denom())
	if !rounded.IsInt64() {
		return nil
	}
	micros := rounded.Int64()
	return &micros
}
