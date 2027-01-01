package middleware

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
)

var relayLimiter struct {
	mu     sync.Mutex
	minute int64
	counts map[string]int
}

// Retain the stricter of the site and token limits. Zero means no limit,
// not permission to override a site limit.
func effectiveTokenRPM(site, token int) int {
	if site <= 0 {
		return token
	}
	if token <= 0 || site < token {
		return site
	}
	return token
}

func relayRequestAllowed(c *gin.Context, key string, limit int) (bool, error) {
	if limit <= 0 {
		return true, nil
	}
	if common.RedisEnabled {
		if common.RDB == nil {
			return false, fmt.Errorf("rate limiter datastore unavailable")
		}
		// Atomic per-key counter with expiration, shared across all instances.
		// A fixed window keyed by the UTC minute bounds counter storage; use
		// this same window for every node and let Redis expire old counters.
		counter := fmt.Sprintf("relay:rpm:%s:%d", key, time.Now().Unix()/60)
		const script = "local n=redis.call('INCR', KEYS[1]); if n==1 then redis.call('EXPIRE', KEYS[1], 120) end; return n"
		count, err := common.RDB.Eval(c.Request.Context(), script, []string{counter}).Int64()
		return count <= int64(limit), err
	}
	return allowInMemoryRelayRequest(key, limit, time.Now().Unix()/60), nil
}

func allowInMemoryRelayRequest(key string, limit int, minute int64) bool {
	relayLimiter.mu.Lock()
	defer relayLimiter.mu.Unlock()
	if minute != relayLimiter.minute || relayLimiter.counts == nil {
		relayLimiter.minute, relayLimiter.counts = minute, make(map[string]int)
	}
	if relayLimiter.counts[key] >= limit {
		return false
	}
	relayLimiter.counts[key]++
	return true
}

func allowTokenRequest(c *gin.Context, token *model.Token) bool {
	for _, bucket := range []struct {
		key   string
		limit int
	}{
		{fmt.Sprintf("user:%d", token.UserId), config.APIUserRPM},
		{fmt.Sprintf("token:%d", token.Id), effectiveTokenRPM(config.APITokenRPM, token.RateLimitRPM)},
	} {
		ok, err := relayRequestAllowed(c, bucket.key, bucket.limit)
		if err != nil {
			abortWithMessage(c, http.StatusServiceUnavailable, "request limit unavailable")
			return false
		}
		if !ok {
			c.Header("Retry-After", fmt.Sprintf("%d", 60-time.Now().Unix()%60))
			abortWithMessage(c, http.StatusTooManyRequests, "request rate limit exceeded")
			return false
		}
	}
	return true
}
