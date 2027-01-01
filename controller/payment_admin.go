package controller

import (
	"net/http"
	"os"
	"strconv"

	"github.com/InfinRatio/a1o-platform/common/logger"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
)

// PaymentOrderAdmin never includes checkout URLs, payer identities or provider
// credentials. Provider IDs are settlement references for reconciliation by admins.
type PaymentOrderAdmin struct {
	ID          string  `json:"id"`
	UserID      int     `json:"user_id"`
	PackageName string  `json:"package_name"`
	Provider    string  `json:"provider"`
	ProviderID  *string `json:"provider_id"`
	Amount      int64   `json:"amount"`
	Currency    string  `json:"currency"`
	Quota       int64   `json:"quota"`
	State       string  `json:"state"`
	CreatedAt   int64   `json:"created_at"`
	CreditedAt  int64   `json:"credited_at"`
}

func ListAdminPayments(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 100000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid page"})
		return
	}
	query := model.DB.WithContext(c.Request.Context()).Model(&model.PaymentOrder{})
	if state := c.Query("state"); state != "" {
		query = query.Where("state = ?", state)
	}
	if provider := c.Query("provider"); provider != "" {
		query = query.Where("provider = ?", provider)
	}
	if reference := c.Query("reference"); reference != "" {
		query = query.Where("id = ? OR provider_id = ?", reference, reference)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		logger.Error(c.Request.Context(), "unable to read payment orders")
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "payment orders unavailable"})
		return
	}
	rows := []PaymentOrderAdmin{}
	if err := query.Select("id,user_id,package_name,provider,provider_id,amount,currency,quota,state,created_at,credited_at").
		Order("created_at desc,id desc").Limit(50).Offset((page - 1) * 50).Scan(&rows).Error; err != nil {
		logger.Error(c.Request.Context(), "unable to read payment orders")
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "payment orders unavailable"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"orders": rows, "total": total, "page_size": 50}})
}

// GetAdminPaymentConfig is root-only and returns only nonsensitive package
// definitions and provider names. Runtime keys and callback secrets never leave.
func GetAdminPaymentConfig(c *gin.Context) {
	raw, override := model.ConfiguredPaymentPackages(os.Getenv("PAYMENT_PACKAGES"))
	var packages []model.PaymentPackage
	valid := true
	if raw == "" {
		packages = []model.PaymentPackage{}
	} else {
		var err error
		packages, err = model.ParsePaymentPackages(raw)
		valid = err == nil
	}
	cfg, err := loadPaymentConfig()
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"packages": packages, "override": override, "valid": valid && err == nil, "providers": cfg.providers,
	}})
}
