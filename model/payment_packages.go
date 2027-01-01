package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/InfinRatio/a1o-platform/common/config"
)

const PaymentPackagesOption = "OnlinePaymentPackages"

type PaymentPackage struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Amount    int64  `json:"amount"`
	CNYAmount int64  `json:"cny_amount,omitempty"`
	Quota     int64  `json:"quota"`
}

var validPackageID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func ParsePaymentPackages(raw string) ([]PaymentPackage, error) {
	var packages []PaymentPackage
	if len(raw) > 32768 || json.Unmarshal([]byte(raw), &packages) != nil || packages == nil || len(packages) > 24 {
		return nil, errors.New("invalid payment packages (expected array of at most 24)")
	}
	ids := map[string]bool{}
	for _, pack := range packages {
		if !validPackageID.MatchString(pack.ID) || ids[pack.ID] || strings.TrimSpace(pack.Name) == "" ||
			len(pack.Name) > 100 || (pack.Amount == 0 && pack.CNYAmount == 0) ||
			(pack.Amount != 0 && (pack.Amount < 50 || pack.Amount > 99999999)) ||
			(pack.CNYAmount != 0 && (pack.CNYAmount < 1 || pack.CNYAmount > 99999999)) ||
			pack.Quota < 1 || pack.Quota > 1_000_000_000_000 {
			return nil, fmt.Errorf("invalid payment package %q", pack.ID)
		}
		ids[pack.ID] = true
	}
	return packages, nil
}

// An empty option value means fall back to the environment. An explicitly
// empty JSON array disables packages for new orders without affecting old ones.
func ConfiguredPaymentPackages(fallback string) (raw string, override bool) {
	config.OptionMapRWMutex.RLock()
	defer config.OptionMapRWMutex.RUnlock()
	raw = config.OptionMap[PaymentPackagesOption]
	if raw == "" {
		return fallback, false
	}
	return raw, true
}

type PaidCurrencyTotal struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
	Orders   int64  `json:"orders"`
}

func PaidOrderTotals(start, end int64) ([]PaidCurrencyTotal, error) {
	totals := []PaidCurrencyTotal{}
	err := DB.Model(&PaymentOrder{}).Select("currency, SUM(amount) AS amount, COUNT(*) AS orders").
		Where("credited_at > 0 AND credited_at BETWEEN ? AND ?", start, end).
		Group("currency").Order("currency").Scan(&totals).Error
	return totals, err
}
