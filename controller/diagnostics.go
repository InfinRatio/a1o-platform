package controller

import (
	"context"
	"net/http"
	"os/exec"
	"time"

	"github.com/InfinRatio/a1o-platform/agent"
	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/model"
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
	var count int64
	checks["channels"] = model.DB.WithContext(ctx).Model(&model.Channel{}).Where("status = ?", model.ChannelStatusEnabled).Count(&count).Error == nil && count > 0
	store, err := credential.DefaultStore()
	checks["UPSTREAM_CREDENTIAL_KEYS"] = err == nil && store != nil
	for _, bin := range []string{"python3", "node", "bwrap", "prlimit", "pdftotext"} {
		_, err := exec.LookPath(bin)
		checks[bin] = err == nil
	}
	checks["isolation"] = (&agent.Sandbox{}).Available()
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"checks": checks, "driver": model.DB.Dialector.Name(), "sandbox": config.ChatSandboxEnabled, "network": config.ChatSandboxNetworkEnabled}})
}
