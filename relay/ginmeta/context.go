package ginmeta

import (
	"strings"
	"time"

	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/channeltype"
	"github.com/InfinRatio/a1o-platform/relay/meta"
	"github.com/InfinRatio/a1o-platform/relay/relaymode"
	"github.com/gin-gonic/gin"
)

// Get is the Gin edge for the protocol-neutral request metadata shared by
// native and legacy relay paths.
func Get(c *gin.Context) *meta.Meta {
	result := &meta.Meta{
		Mode:        relaymode.GetByPath(c.Request.URL.Path),
		ChannelType: c.GetInt(ctxkey.Channel), ChannelId: c.GetInt(ctxkey.ChannelId),
		TokenId: c.GetInt(ctxkey.TokenId), TokenName: c.GetString(ctxkey.TokenName),
		UserId: c.GetInt(ctxkey.Id), Group: c.GetString(ctxkey.Group),
		ModelMapping:       c.GetStringMapString(ctxkey.ModelMapping),
		OriginModelName:    c.GetString(ctxkey.RequestModel),
		BaseURL:            c.GetString(ctxkey.BaseURL),
		APIKey:             strings.TrimPrefix(c.Request.Header.Get("Authorization"), "Bearer "),
		UpstreamAccountID:  c.GetInt(ctxkey.UpstreamAccountID),
		RequestURLPath:     c.Request.URL.String(),
		ForcedSystemPrompt: c.GetString(ctxkey.SystemPrompt), StartTime: time.Now(),
	}
	if config, ok := c.Get(ctxkey.Config); ok {
		result.Config = config.(model.ChannelConfig)
	}
	if result.BaseURL == "" {
		result.BaseURL = channeltype.BaseURL(result.ChannelType)
	}
	result.APIType = channeltype.ToAPIType(result.ChannelType)
	return result
}
