package agent

import (
	"encoding/json"
	"errors"
	"os"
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
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	// Retain all other fields as raw JSON so arbitrary tool arguments,
	// provider state and integers above float64's exact range survive.
	set := func(target map[string]json.RawMessage, key string, value any) {
		raw, _ := json.Marshal(value)
		target[key] = raw
	}
	switch protocol {
	case native.OpenAIResponses, native.OpenResponses:
		// Norma does not force a Responses model to disable reasoning.
		if effort != "" {
			set(fields, "reasoning", map[string]string{"effort": effort})
		}
	case native.OpenAIChat:
		if mode != "" {
			set(fields, "thinking", map[string]string{"type": mode})
		}
		if effort != "" {
			set(fields, "reasoning_effort", effort)
		}
	case native.Anthropic:
		if mode != "" {
			thinking := map[string]any{"type": mode}
			if mode == "enabled" && req.ThinkingBudget != nil {
				limit := req.MaxOutputTokens
				if limit <= 0 {
					_ = json.Unmarshal(fields["max_tokens"], &limit)
				}
				if *req.ThinkingBudget <= 0 || int64(*req.ThinkingBudget) >= limit {
					return nil, errors.New("thinking budget must be positive and below max_tokens")
				}
				thinking["budget_tokens"] = *req.ThinkingBudget
			}
			set(fields, "thinking", thinking)
		}
		if effort != "" {
			set(fields, "output_config", map[string]string{"effort": effort})
		}
	case native.Gemini:
		var config map[string]json.RawMessage
		if raw := fields["generationConfig"]; len(raw) > 0 {
			if err := json.Unmarshal(raw, &config); err != nil {
				return nil, err
			}
		}
		if config == nil {
			config = map[string]json.RawMessage{}
		}
		thinking := map[string]any{"includeThoughts": mode == "enabled"}
		if mode == "disabled" {
			if strings.Contains(model, "gemini-2.5-flash") {
				thinking["thinkingBudget"] = 0
			}
		} else if effort != "" {
			thinking["thinkingLevel"] = strings.ToUpper(effort)
		}
		set(config, "thinkingConfig", thinking)
		set(fields, "generationConfig", config)
	default:
		return nil, errors.New("thinking controls unsupported for upstream protocol")
	}
	return json.Marshal(fields)
}

// applyDefaultReasoning allows operators to explicitly choose an effort for
// built-in agent calls (including tool follow-ups and summarization). An
// explicit request setting wins over the default. Empty preserves provider
// defaults, and invalid deployment configuration fails before dispatch.
func applyDefaultReasoning(req *InvokeRequest) error {
	if req.ReasoningEffort != nil || req.Thinking == "disabled" {
		return nil
	}
	effort := os.Getenv("AGENT_DEFAULT_REASONING_EFFORT")
	switch effort {
	case "":
		return nil
	case "low", "medium", "high":
		req.ReasoningEffort = &effort
		return nil
	default:
		return errors.New("AGENT_DEFAULT_REASONING_EFFORT must be low, medium, high or empty")
	}
}
