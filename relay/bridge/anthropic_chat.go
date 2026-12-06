package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/InfinRatio/a1o-platform/relay/native"
)

// AnthropicToChatRequest converts the Messages subset that Chat Completions
// can represent. Unsupported fields fail before the upstream call. Streaming
// requests convert their body; the response stream uses the paired
// StreamConverter.
func AnthropicToChatRequest(body []byte, model string) ([]byte, error) {
	if model == "" {
		return nil, errors.New("model is required")
	}
	fields, err := messagesObject(body, "model", "messages", "max_tokens", "system", "stream", "temperature", "top_p", "stop_sequences", "tools", "tool_choice")
	if err != nil {
		return nil, err
	}
	var stream bool
	if err := decode(fields["stream"], &stream); err != nil {
		return nil, errors.New("stream must be boolean")
	}
	var limit int64
	if err := json.Unmarshal(fields["max_tokens"], &limit); err != nil || limit <= 0 {
		return nil, errors.New("positive max_tokens is required")
	}
	var messages []json.RawMessage
	if err := json.Unmarshal(fields["messages"], &messages); err != nil || len(messages) == 0 {
		return nil, errors.New("messages must be a non-empty array")
	}
	converted := map[string]any{"model": model, "max_completion_tokens": limit}
	if stream {
		converted["stream"] = true
		converted["stream_options"] = map[string]bool{"include_usage": true}
	}
	var chatMessages []any
	if len(fields["system"]) != 0 {
		text, err := messagesText(fields["system"])
		if err != nil {
			return nil, fmt.Errorf("system: %w", err)
		}
		chatMessages = append(chatMessages, map[string]any{"role": "system", "content": text})
	}
	for _, raw := range messages {
		message, err := object(raw, "role", "content")
		if err != nil {
			return nil, err
		}
		var role string
		if err := json.Unmarshal(message["role"], &role); err != nil || (role != "user" && role != "assistant") {
			return nil, errors.New("Messages role must be user or assistant")
		}
		var plain string
		if json.Unmarshal(message["content"], &plain) == nil {
			chatMessages = append(chatMessages, map[string]any{"role": role, "content": plain})
			continue
		}
		var blocks []json.RawMessage
		if json.Unmarshal(message["content"], &blocks) != nil || len(blocks) == 0 {
			return nil, errors.New("Messages content must be text or a non-empty block array")
		}
		var textParts []any
		var toolCalls []any
		var thinking []string
		flushUserText := func() {
			if len(textParts) > 0 {
				chatMessages = append(chatMessages, map[string]any{"role": "user", "content": textParts})
				textParts = nil
			}
		}
		for _, blockRaw := range blocks {
			block, err := messagesObject(blockRaw, "type", "text", "source", "id", "name", "input", "tool_use_id", "content", "is_error", "thinking", "signature")
			if err != nil {
				return nil, err
			}
			var kind string
			_ = json.Unmarshal(block["type"], &kind)
			switch kind {
			case "text":
				if len(block) != 2 || (role == "assistant" && len(toolCalls) > 0) {
					return nil, errors.New("text block has fields that Chat cannot represent")
				}
				var text string
				if json.Unmarshal(block["text"], &text) != nil {
					return nil, errors.New("text block text must be a string")
				}
				textParts = append(textParts, map[string]string{"type": "text", "text": text})
			case "thinking":
				// Visible thinking text rides the Chat wire's
				// reasoning_content slot. The signature has no Chat slot and
				// no meaning for a Chat upstream, so it is not carried here;
				// signature-faithful replay requires the Anthropic or
				// Responses endpoint.
				if role != "assistant" {
					return nil, errors.New("thinking blocks must be assistant content")
				}
				var thought string
				if json.Unmarshal(block["thinking"], &thought) != nil || thought == "" {
					return nil, errors.New("thinking block requires text")
				}
				thinking = append(thinking, thought)
			case "redacted_thinking":
				return nil, errors.New("redacted thinking is an opaque Anthropic blob and cannot cross to a Chat upstream; use the Anthropic or Responses endpoint")
			case "image":
				if role != "user" || len(block) != 2 {
					return nil, errors.New("image must be a user block with only a source")
				}
				part, err := anthropicImageToChat(block["source"])
				if err != nil {
					return nil, err
				}
				textParts = append(textParts, part)
			case "tool_use":
				if role != "assistant" || len(block) != 4 {
					return nil, errors.New("tool_use must be an assistant block with id, name, and input")
				}
				var id, name string
				_ = json.Unmarshal(block["id"], &id)
				_ = json.Unmarshal(block["name"], &name)
				var input map[string]any
				if id == "" || name == "" || json.Unmarshal(block["input"], &input) != nil || input == nil {
					return nil, errors.New("tool_use requires an object input")
				}
				arguments, _ := json.Marshal(input)
				toolCalls = append(toolCalls, map[string]any{"id": id, "type": "function", "function": map[string]string{"name": name, "arguments": string(arguments)}})
			case "tool_result":
				if role != "user" || len(block) != 3 {
					return nil, errors.New("tool_result cannot be represented in this message")
				}
				var id string
				_ = json.Unmarshal(block["tool_use_id"], &id)
				content, err := messagesText(block["content"])
				if id == "" || err != nil {
					return nil, errors.New("tool_result requires a tool_use_id and text content")
				}
				flushUserText()
				chatMessages = append(chatMessages, map[string]any{"role": "tool", "tool_call_id": id, "content": content})
			default:
				return nil, fmt.Errorf("Messages content block %q cannot be converted", kind)
			}
		}
		if role == "assistant" {
			message := map[string]any{"role": "assistant", "content": nil}
			if len(textParts) > 0 {
				message["content"] = textParts
			}
			if len(toolCalls) > 0 {
				message["tool_calls"] = toolCalls
			}
			if len(thinking) > 0 {
				message["reasoning_content"] = strings.Join(thinking, "\n")
			}
			if len(textParts) == 0 && len(toolCalls) == 0 && len(thinking) == 0 {
				return nil, errors.New("assistant content is empty")
			}
			chatMessages = append(chatMessages, message)
		} else {
			flushUserText()
		}
	}
	converted["messages"] = chatMessages
	for _, key := range []string{"temperature", "top_p"} {
		if len(fields[key]) != 0 {
			converted[key] = json.RawMessage(fields[key])
		}
	}
	if len(fields["stop_sequences"]) != 0 {
		var stop []string
		if json.Unmarshal(fields["stop_sequences"], &stop) != nil {
			return nil, errors.New("stop_sequences must be an array of strings")
		}
		converted["stop"] = stop
	}
	if len(fields["tools"]) != 0 {
		var tools []json.RawMessage
		if json.Unmarshal(fields["tools"], &tools) != nil {
			return nil, errors.New("tools must be an array")
		}
		var chatTools []any
		for _, raw := range tools {
			tool, err := messagesObject(raw, "name", "description", "input_schema")
			if err != nil {
				return nil, err
			}
			var name string
			_ = json.Unmarshal(tool["name"], &name)
			var schema map[string]any
			if name == "" || json.Unmarshal(tool["input_schema"], &schema) != nil || schema == nil {
				return nil, errors.New("client tool requires a name and object input_schema")
			}
			function := map[string]any{"name": name, "parameters": schema}
			if len(tool["description"]) != 0 {
				function["description"] = json.RawMessage(tool["description"])
			}
			chatTools = append(chatTools, map[string]any{"type": "function", "function": function})
		}
		converted["tools"] = chatTools
	}
	if len(fields["tool_choice"]) != 0 {
		choice, err := object(fields["tool_choice"], "type", "name")
		if err != nil {
			return nil, err
		}
		var kind string
		_ = json.Unmarshal(choice["type"], &kind)
		switch kind {
		case "auto", "none":
			if len(choice) != 1 {
				return nil, errors.New("tool_choice has unsupported fields")
			}
			converted["tool_choice"] = kind
		case "any":
			if len(choice) != 1 {
				return nil, errors.New("tool_choice has unsupported fields")
			}
			converted["tool_choice"] = "required"
		case "tool":
			var name string
			_ = json.Unmarshal(choice["name"], &name)
			if name == "" || len(choice) != 2 {
				return nil, errors.New("named tool_choice requires a name")
			}
			converted["tool_choice"] = map[string]any{"type": "function", "function": map[string]string{"name": name}}
		default:
			return nil, fmt.Errorf("tool_choice %q cannot be converted", kind)
		}
	}
	return json.Marshal(converted)
}

func ChatToAnthropicResponse(body []byte, requestedModel string) ([]byte, native.Usage, error) {
	fields, extras, err := responseObject(body, "id", "object", "created", "model", "choices", "usage")
	if err != nil {
		return nil, native.Usage{}, err
	}
	metadata := newProviderMetadata(extras)
	var id string
	_ = json.Unmarshal(fields["id"], &id)
	var objectType string
	_ = json.Unmarshal(fields["object"], &objectType)
	var choices []json.RawMessage
	if id == "" || objectType != "chat.completion" || json.Unmarshal(fields["choices"], &choices) != nil || len(choices) != 1 {
		return nil, native.Usage{}, errors.New("Chat response requires an id, chat.completion object, and one choice")
	}
	choice, choiceExtras, err := responseObject(choices[0], "index", "message", "finish_reason")
	if err != nil {
		return nil, native.Usage{}, err
	}
	metadata.absorb(choiceExtras)
	var index int
	if json.Unmarshal(choice["index"], &index) != nil || index != 0 {
		return nil, native.Usage{}, errors.New("Chat response choice index must be zero")
	}
	var finish string
	_ = json.Unmarshal(choice["finish_reason"], &finish)
	stop := ""
	switch finish {
	case "stop":
		stop = "end_turn"
	case "length":
		stop = "max_tokens"
	case "tool_calls":
		stop = "tool_use"
	case "content_filter":
		stop = "refusal"
	default:
		return nil, native.Usage{}, fmt.Errorf("Chat finish_reason %q cannot be converted", finish)
	}
	message, messageExtras, err := responseObject(choice["message"], "role", "content", "tool_calls", "refusal", "reasoning_content")
	if err != nil {
		return nil, native.Usage{}, err
	}
	metadata.absorb(messageExtras)
	var role string
	_ = json.Unmarshal(message["role"], &role)
	if role != "assistant" {
		return nil, native.Usage{}, errors.New("Chat response message must be assistant")
	}
	blocks, err := chatTextBlocks(message["content"])
	if err != nil {
		return nil, native.Usage{}, err
	}
	// Visible thinking text maps onto a thinking block; the refusal string
	// becomes its own text block so neither is silently lost.
	if reasoning := rawString(message["reasoning_content"]); reasoning != "" {
		blocks = append([]any{map[string]any{"type": "thinking", "thinking": reasoning}}, blocks...)
	}
	if refusal := rawString(message["refusal"]); refusal != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": refusal})
		if stop == "end_turn" {
			stop = "refusal"
		}
	}
	if len(message["tool_calls"]) != 0 {
		calls, err := chatToolCalls(message["tool_calls"])
		if err != nil {
			return nil, native.Usage{}, err
		}
		for _, call := range calls {
			input, err := chatToolArgsObject(call.Arguments)
			if err != nil {
				return nil, native.Usage{}, err
			}
			blocks = append(blocks, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": input})
		}
	}
	if len(blocks) == 0 {
		// An empty completion is legal: an upstream may return no content
		// alongside a finish reason, and Anthropic clients expect an empty
		// content array rather than a failed request.
		blocks = []any{}
	}
	// DeepSeek-compatible providers report cache hits as dedicated usage
	// fields instead of prompt_tokens_details. A response without usage still
	// converts: billing falls back to the reserved quota when usage is unseen.
	usage := native.Usage{Complete: true}
	messageUsage := map[string]any{"input_tokens": 0, "output_tokens": 0}
	if nonNull(fields["usage"]) {
		usageFields, usageExtras, err := responseObject(fields["usage"], "prompt_tokens", "completion_tokens", "total_tokens", "prompt_tokens_details", "completion_tokens_details", "prompt_cache_hit_tokens", "prompt_cache_miss_tokens")
		if err != nil {
			return nil, native.Usage{}, err
		}
		metadata.absorb(usageExtras)
		var source struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
			PromptDetails    struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			CompletionDetails struct {
				ReasoningTokens int64 `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
			PromptCacheHitTokens  int64 `json:"prompt_cache_hit_tokens"`
			PromptCacheMissTokens int64 `json:"prompt_cache_miss_tokens"`
		}
		if json.Unmarshal(fields["usage"], &source) != nil || len(usageFields["prompt_tokens"]) == 0 || len(usageFields["completion_tokens"]) == 0 || source.PromptDetails.CachedTokens < 0 || source.PromptCacheHitTokens < 0 || source.PromptCacheMissTokens < 0 || source.PromptTokens < 0 || source.CompletionTokens < 0 {
			return nil, native.Usage{}, errors.New("invalid Chat usage")
		}
		cached := max(source.PromptDetails.CachedTokens, source.PromptCacheHitTokens)
		if source.PromptTokens < cached {
			return nil, native.Usage{}, errors.New("invalid Chat usage")
		}
		usage.Input = source.PromptTokens
		usage.Output = source.CompletionTokens
		usage.CacheRead = cached
		usage.Reasoning = source.CompletionDetails.ReasoningTokens
		usage.Seen = true
		messageUsage = anthropicUsageEnvelope(usage)
	}
	result := map[string]any{
		"id": id, "type": "message", "role": "assistant", "model": requestedModel,
		"content": blocks, "stop_reason": stop, "stop_sequence": nil, "usage": messageUsage,
	}
	if m := metadata.value(); m != nil {
		result["provider_metadata"] = m
	}
	converted, err := json.Marshal(result)
	return converted, usage, err
}

// messagesText reads Anthropic system or tool_result content, which is either
// a plain string or an array of text blocks.
func messagesText(raw json.RawMessage) (string, error) {
	if text, ok := chatContentString(raw); ok {
		return text, nil
	}
	var blocks []json.RawMessage
	if json.Unmarshal(raw, &blocks) != nil {
		return "", errors.New("Messages content must be text or text blocks")
	}
	var content strings.Builder
	for _, rawBlock := range blocks {
		block, err := messagesObject(rawBlock, "type", "text")
		if err != nil {
			return "", err
		}
		var text string
		if rawString(block["type"]) != "text" || json.Unmarshal(block["text"], &text) != nil {
			return "", errors.New("Messages text block requires text")
		}
		content.WriteString(text)
	}
	return content.String(), nil
}
