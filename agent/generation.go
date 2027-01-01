package agent

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/InfinRatio/a1o-platform/relay/native"
)

// configureGeneration is the custom relay Provider counterpart of Norma's
// generation mapping. It runs only for internally supplied agent controls,
// after the generic bridge has produced the native wire. Provider validation
// remains authoritative; unsupported model-specific combinations fail rather
// than silently changing the requested parameters.
func configureGeneration(body []byte, protocol native.Protocol, model string, req InvokeRequest) ([]byte, error) {
	mode := req.Thinking
	if mode != "" && mode != "enabled" && mode != "disabled" {
		return nil, errors.New("unsupported thinking mode")
	}
	effort := ""
	if req.ReasoningEffort != nil && mode != "disabled" {
		effort = *req.ReasoningEffort
	}
	if mode == "" && effort == "" {
		return body, nil
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	switch protocol {
	case native.OpenAIResponses, native.OpenResponses:
		// Norma does not force a Responses model to disable reasoning.
		if effort != "" {
			fields["reasoning"] = map[string]string{"effort": effort}
		}
	case native.OpenAIChat:
		if mode != "" {
			fields["thinking"] = map[string]string{"type": mode}
		}
		if effort != "" {
			fields["reasoning_effort"] = effort
		}
	case native.Anthropic:
		if mode != "" {
			thinking := map[string]any{"type": mode}
			if mode == "enabled" && req.ThinkingBudget != nil {
				limit := req.MaxOutputTokens
				if limit <= 0 {
					if n, ok := fields["max_tokens"].(float64); ok {
						limit = int64(n)
					}
				}
				if *req.ThinkingBudget <= 0 || int64(*req.ThinkingBudget) >= limit {
					return nil, errors.New("thinking budget must be positive and below max_tokens")
				}
				thinking["budget_tokens"] = *req.ThinkingBudget
			}
			fields["thinking"] = thinking
		}
		if effort != "" {
			fields["output_config"] = map[string]string{"effort": effort}
		}
	case native.Gemini:
		config, _ := fields["generationConfig"].(map[string]any)
		if config == nil {
			config = map[string]any{}
		}
		thinking := map[string]any{"includeThoughts": mode == "enabled"}
		if mode == "disabled" {
			if strings.Contains(model, "gemini-2.5-flash") {
				thinking["thinkingBudget"] = 0
			}
		} else if effort != "" {
			thinking["thinkingLevel"] = strings.ToUpper(effort)
		}
		config["thinkingConfig"] = thinking
		fields["generationConfig"] = config
	default:
		return nil, errors.New("thinking controls unsupported for upstream protocol")
	}
	return json.Marshal(fields)
}
