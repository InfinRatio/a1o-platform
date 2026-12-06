package controller

import (
	"context"
	"net/http"
	"strings"

	"github.com/InfinRatio/a1o-platform/relay/adaptor/openai"
	"github.com/InfinRatio/a1o-platform/relay/channeltype"
	"github.com/InfinRatio/a1o-platform/relay/meta"
	relaymodel "github.com/InfinRatio/a1o-platform/relay/model"
	"github.com/InfinRatio/a1o-platform/relay/relaymode"
)

func getPromptTokens(textRequest *relaymodel.TextRequest, relayMode int) int {
	switch relayMode {
	case relaymode.ChatCompletions:
		return openai.CountTokenMessages(textRequest.Messages, textRequest.Model)
	case relaymode.Moderations:
		return openai.CountTokenInput(textRequest.Input, textRequest.Model)
	}
	return 0
}

func getMappedModelName(modelName string, mapping map[string]string) (string, bool) {
	if mapping == nil {
		return modelName, false
	}
	mappedModelName := mapping[modelName]
	if mappedModelName != "" {
		return mappedModelName, true
	}
	return modelName, false
}

func isErrorHappened(meta *meta.Meta, resp *http.Response) bool {
	if resp == nil {
		if meta.ChannelType == channeltype.AwsClaude {
			return false
		}
		return true
	}
	if resp.StatusCode != http.StatusOK &&
		// replicate returns 201 to create a task
		resp.StatusCode != http.StatusCreated {
		return true
	}

	if meta.IsStream && strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") &&
		// Even if stream mode is enabled, replicate will first return a task info in JSON format,
		// requiring the client to request the stream endpoint in the task info
		meta.ChannelType != channeltype.Replicate {
		return true
	}
	return false
}

func setSystemPrompt(ctx context.Context, request *relaymodel.TextRequest, prompt string) (reset bool) {
	if prompt == "" {
		return false
	}
	if len(request.Messages) == 0 {
		return false
	}
	if request.Messages[0].Role == "system" {
		request.Messages[0].Content = prompt
		return true
	}
	request.Messages = append([]relaymodel.Message{{
		Role:    "system",
		Content: prompt,
	}}, request.Messages...)
	return true
}
