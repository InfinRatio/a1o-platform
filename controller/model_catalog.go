package controller

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"

	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	"github.com/InfinRatio/a1o-platform/common/logger"
	"github.com/InfinRatio/a1o-platform/model"
	billingratio "github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/gin-gonic/gin"
)

type catalogModel struct {
	model.ModelMetadata
	Name               string          `json:"name"`
	MetadataConfigured bool            `json:"metadata_configured"`
	Groups             []string        `json:"groups"`
	Usable             bool            `json:"usable"`
	PricingStatus      string          `json:"pricing_status"`
	Price              *catalogPricing `json:"price,omitempty"`
}

type catalogPricing struct {
	Input        int64  `json:"input"`
	Output       int64  `json:"output"`
	CacheRead    *int64 `json:"cache_read,omitempty"`
	CacheWrite   *int64 `json:"cache_write,omitempty"`
	CacheWrite1h *int64 `json:"cache_write_1h,omitempty"`
}

func GetStudioModelCatalog(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	group, err := model.CacheGetUserGroup(c.GetInt(ctxkey.Id))
	if err != nil {
		logger.SysError("read model catalog user group: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"success": false})
		return
	}
	rows, err := model.ListEnabledModelGroups(c.Request.Context())
	if err != nil {
		logger.SysError("list model catalog: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"success": false})
		return
	}

	// Existing deployments may still declare context sizes by environment.
	// Explicit registry values take precedence. Neither source implies model
	// capability or a routing change.
	var limits map[string]int64
	if raw := os.Getenv("MODEL_CONTEXT_LIMITS"); raw != "" {
		if json.Unmarshal([]byte(raw), &limits) != nil {
			limits = nil
		}
	}
	metadata := model.ModelMetadataSnapshot()
	models := make([]catalogModel, 0)
	groupRatio := billingratio.GetGroupRatio(group)
	type modelPricingState struct {
		first              *catalogPricing
		unpriced, variable bool
	}
	priceByModel := map[string]modelPricingState{}
	for _, row := range rows {
		if len(models) == 0 || models[len(models)-1].Name != row.Model {
			entry, configured := metadata[row.Model]
			if entry.Category == "" {
				entry.Category = "unknown"
			}
			if entry.ContextTokens == 0 && limits[row.Model] > 0 {
				entry.ContextTokens = limits[row.Model]
			}
			models = append(models, catalogModel{Name: row.Model, ModelMetadata: entry, MetadataConfigured: configured, PricingStatus: "restricted"})
		}
		entry := &models[len(models)-1]
		if len(entry.Groups) == 0 || entry.Groups[len(entry.Groups)-1] != row.Group {
			entry.Groups = append(entry.Groups, row.Group)
		}
		if row.Group == group {
			entry.Usable = true
			entry.PricingStatus = "unknown"
			switch entry.Category {
			case "chat", "retrieval", "unknown":
				// Billing charges the upstream mapped name, not the public ID.
				// Only advertise a single rate when every eligible channel
				// uses the same price. Never guess which route will win.
				mapped := row.Model
				var mapping map[string]string
				mappingOK := row.ModelMapping == nil || *row.ModelMapping == "" || json.Unmarshal([]byte(*row.ModelMapping), &mapping) == nil
				if mapping[row.Model] != "" {
					mapped = mapping[row.Model]
				}
				price := tokenModelPrice(mapped, groupRatio)
				state := priceByModel[row.Model]
				if !mappingOK || !price.Priced {
					state.unpriced = true
				} else {
					rate := &catalogPricing{Input: price.QuotaPerMillion, Output: price.OutputQuotaPerMillion, CacheRead: price.CacheReadQuotaPerMillion, CacheWrite: price.CacheWriteQuotaPerMillion, CacheWrite1h: price.CacheWrite1hQuotaPerMillion}
					if state.first != nil && !reflect.DeepEqual(state.first, rate) {
						state.variable = true
					}
					if state.first == nil {
						state.first = rate
					}
				}
				priceByModel[row.Model] = state
			case "image", "video", "audio":
				entry.PricingStatus = "operation"
			}
		}
	}
	for i := range models {
		state, found := priceByModel[models[i].Name]
		if !found {
			continue
		}
		if state.unpriced {
			models[i].PricingStatus = "unknown"
			continue
		}
		if state.variable {
			models[i].PricingStatus = "variable"
			continue
		}
		if state.first != nil {
			models[i].PricingStatus = "token"
			models[i].Price = state.first
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"group": group, "models": models}})
}
