package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/infinmalum/a1o-platform/common"
	"github.com/infinmalum/a1o-platform/common/ctxkey"
	"github.com/infinmalum/a1o-platform/common/logger"
	"github.com/infinmalum/a1o-platform/model"
	"github.com/infinmalum/a1o-platform/relay/channeltype"
	"github.com/infinmalum/a1o-platform/relay/lifecycle"
	"github.com/infinmalum/a1o-platform/relay/relaymode"
)

type ModelRequest struct {
	Model string `json:"model" form:"model"`
}

func Distribute() func(c *gin.Context) {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		userId := c.GetInt(ctxkey.Id)
		userGroup, _ := model.CacheGetUserGroup(userId)
		c.Set(ctxkey.Group, userGroup)
		source := lifecycle.InitialSource()
		var requestModel string
		var channel *model.Channel
		channelId, ok := c.Get(ctxkey.SpecificChannelId)
		if ok {
			id, err := strconv.Atoi(channelId.(string))
			if err != nil || id <= 0 {
				abortWithMessage(c, http.StatusBadRequest, "无效的渠道 Id")
				return
			}
			selected, selectErr := lifecycle.SelectChannel(lifecycle.Selection{Group: userGroup, Model: c.GetString(ctxkey.RequestModel), Type: -1, SpecificID: id, Source: source})
			if selectErr != nil {
				abortWithMessage(c, selectErr.Status, selectErr.Message)
				return
			}
			channel = selected
		} else {
			requestModel = c.GetString(ctxkey.RequestModel)
			var affinity string
			path := c.Request.URL.Path
			if c.Request.Method == http.MethodPost &&
				(strings.HasSuffix(path, "/chat/completions") || strings.HasSuffix(path, "/responses") || strings.HasSuffix(path, "/messages")) {
				if body, err := common.GetRequestBody(c); err == nil {
					affinity = lifecycle.RequestAffinity(body, userId, c.GetInt(ctxkey.TokenId))
				}
			}
			selection := lifecycle.Selection{Group: userGroup, Model: requestModel, Type: -1, Source: source, Affinity: affinity}
			selected, selectErr := lifecycle.SelectChannel(selection)
			if selectErr == nil {
				if match := mediaChannelFilter(path); match != nil && !match(selected.Type) {
					for kind := 1; kind < channeltype.Dummy; kind++ {
						if channeltype.IsValid(kind) && match(kind) {
							selection.Types = append(selection.Types, kind)
						}
					}
					// When a model name is shared, select a channel that can
					// carry this operation. Otherwise preserve the relay's error.
					if compatible, err := lifecycle.SelectChannel(selection); err == nil {
						selected = compatible
					}
				}
			}
			if selectErr != nil {
				message := fmt.Sprintf("当前分组 %s 下对于模型 %s 无可用渠道", userGroup, requestModel)
				abortWithMessage(c, http.StatusServiceUnavailable, message)
				return
			}
			channel = selected
		}
		logger.Debugf(ctx, "user id %d, user group: %s, request model: %s, using channel #%d", userId, userGroup, requestModel, channel.Id)
		SetupContextForSelectedChannel(c, channel, requestModel)
		c.Next()
	}
}

func SetupContextForSelectedChannel(c *gin.Context, channel *model.Channel, modelName string) {
	c.Set(ctxkey.Channel, channel.Type)
	c.Set(ctxkey.ChannelId, channel.Id)
	c.Set(ctxkey.ChannelName, channel.Name)
	if channel.UpstreamAccountID != nil {
		// Subscription channels resolve their credential per attempt; the
		// account ID travels with the request into the relay lifecycle.
		c.Set(ctxkey.UpstreamAccountID, *channel.UpstreamAccountID)
	}
	if channel.SystemPrompt != nil && *channel.SystemPrompt != "" {
		c.Set(ctxkey.SystemPrompt, *channel.SystemPrompt)
	}
	c.Set(ctxkey.ModelMapping, channel.GetModelMapping())
	c.Set(ctxkey.OriginalModel, modelName) // for retry
	c.Request.Header.Set("Authorization", fmt.Sprintf("Bearer %s", channel.Key))
	c.Set(ctxkey.BaseURL, channel.GetBaseURL())
	cfg, _ := channel.LoadConfig()
	c.Set(ctxkey.Config, cfg)
}

func mediaChannelFilter(path string) func(int) bool {
	switch path {
	case "/v1/audio/speech", "/v1/audio/transcriptions":
		return func(kind int) bool {
			return channeltype.ProviderAudio(kind) || channeltype.OpenAIWireSupportsOperation(kind, relaymode.AudioSpeech)
		}
	case "/v1/audio/translations":
		return func(kind int) bool {
			return kind == channeltype.GoogleAudio || channeltype.OpenAIWireSupportsOperation(kind, relaymode.AudioTranslation)
		}
	case "/v1/chat/completions", "/v1/messages", "/v1/responses":
		return func(kind int) bool { return !channeltype.ProviderAudio(kind) }
	default:
		return nil
	}
}
