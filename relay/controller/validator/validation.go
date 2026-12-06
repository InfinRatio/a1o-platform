package validator

import (
	"errors"
	"github.com/InfinRatio/a1o-platform/relay/model"
	"github.com/InfinRatio/a1o-platform/relay/relaymode"
	"math"
)

func ValidateTextRequest(textRequest *model.TextRequest, relayMode int) error {
	if textRequest.MaxTokens < 0 || textRequest.MaxTokens > math.MaxInt32/2 {
		return errors.New("max_tokens is invalid")
	}
	if textRequest.Model == "" {
		return errors.New("model is required")
	}
	switch relayMode {
	case relaymode.ChatCompletions:
		if textRequest.Messages == nil || len(textRequest.Messages) == 0 {
			return errors.New("field messages is required")
		}
	case relaymode.Embeddings:
	case relaymode.Moderations:
		if textRequest.Input == "" {
			return errors.New("field input is required")
		}
	}
	return nil
}
