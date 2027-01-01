package controller

import (
	"context"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/InfinRatio/a1o-platform/agent"
	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/InfinRatio/a1o-platform/relay/credential"
	"github.com/gin-gonic/gin"
)

// RuntimeDiagnostics is root-only. Never serialize connection strings,
// provider keys, process output, paths or driver errors into the response.
func RuntimeDiagnostics(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 4*time.Second)
	defer cancel()
	checks := map[string]bool{}
	db, err := model.DB.DB()
	checks["database"] = err == nil && db.PingContext(ctx) == nil
	if common.RedisEnabled {
		checks["redis"] = common.RDB != nil && common.RDB.Ping(ctx).Err() == nil
	}
	var channels []model.Channel
	channelErr := model.DB.WithContext(ctx).Model(&model.Channel{}).Select("id,models,model_mapping,test_time,response_time").Where("status = ?", model.ChannelStatusEnabled).Find(&channels).Error
	checks["channels"] = channelErr == nil && len(channels) > 0
	configuredModels, pricedModels, observedTests := 0, 0, 0
	for _, channel := range channels {
		if channel.TestTime > 0 {
			observedTests++
		}
		mapping := channel.GetModelMapping()
		seen := map[string]bool{}
		for _, raw := range strings.Split(channel.Models, ",") {
			name := strings.TrimSpace(raw)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			configuredModels++
			if mapped := mapping[name]; mapped != "" {
				name = mapped
			}
			_, in := ratio.LookupModelRatio(name)
			_, out := ratio.LookupCompletionRatio(name)
			if in && out {
				pricedModels++
			}
		}
	}
	checks["model_prices"] = channelErr == nil && configuredModels > 0 && pricedModels == configuredModels
	store, err := credential.DefaultStore()
	checks["UPSTREAM_CREDENTIAL_KEYS"] = err == nil && store != nil
	for _, bin := range []string{"python3", "node", "bwrap", "prlimit", "pdftotext"} {
		_, err := exec.LookPath(bin)
		checks[bin] = err == nil
	}
	checks["isolation"] = (&agent.Sandbox{}).Available()
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"checks": checks, "driver": model.DB.Dialector.Name(), "sandbox": config.ChatSandboxEnabled, "network": config.ChatSandboxNetworkEnabled, "enabled_channels": len(channels), "configured_models": configuredModels, "priced_models": pricedModels, "tested_channels": observedTests}})
}
