package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/InfinRatio/a1o-platform/relay/native"
)

// ChatToAnthropic converts the representable Chat Completions subset. It
// rejects fields that would otherwise be silently discarded. Streaming
// requests convert their body; the response stream uses the paired
// StreamConverter.
func ChatToAnthropic(body []byte, model string) ([]byte, error) {
	c := chatAnthropic{}
	return c.Request(body, model)
}

func chatToAnthropic(head *chatRequestHead, model string) ([]byte, error) {
	fields, messages := head.fields, head.messages
	request := map[string]any{"model": model, "max_tokens": head.limit}
	if head.limit == 0 {
		request["max_tokens"] = DefaultAnthropicBridgeMaxTokens
	}
	if head.stream {
		request["stream"] = true
	}
	var system []string
	var systemBlocks []any
	var structuredSystem bool
	var converted []any
	for _, raw := range messages {
		message, err := object(raw, "role", "content", "tool_calls", "tool_call_id", "reasoning_content")
		if err != nil {
			return nil, fmt.Errorf("invalid Chat message: %w", err)
		}
		var role string
		if err := json.Unmarshal(message["role"], &role); err != nil {
			return nil, errors.New("Chat message role is required")
		}
		switch role {
		case "system", "developer":
			if len(converted) > 0 {
				return nil, errors.New("system and developer messages must precede conversation messages")
			}
			var text string
			if json.Unmarshal(message["content"], &text) == nil {
				system = append(system, text)
			} else {
				structuredSystem = true
			}
			blocks, err := chatInputBlocks(message["content"], false)
			if err != nil {
				return nil, fmt.Errorf("invalid Chat system content: %w", err)
			}
			systemBlocks = append(systemBlocks, blocks...)
		case "user", "assistant":
			if len(message["tool_call_id"]) != 0 {
				return nil, errors.New("tool_call_id is only valid on tool messages")
			}
			blocks, err := chatInputBlocks(message["content"], role == "user")
			if err != nil {
				return nil, err
			}
			if role == "assistant" {
				// History reasoning_content is visible thinking text; it is
				// carried as a signature-less thinking block so reasoning
				// context survives the bridge. Signature-bearing replay
				// requires the Anthropic or Responses endpoint.
				if reasoning := rawString(message["reasoning_content"]); reasoning != "" {
					blocks = append([]any{map[string]any{"type": "thinking", "thinking": reasoning}}, blocks...)
				}
			}
			if len(message["tool_calls"]) != 0 {
				if role != "assistant" {
					return nil, errors.New("tool_calls require an assistant message")
				}
				calls, err := chatToolCalls(message["tool_calls"])
				if err != nil {
					return nil, err
				}
				for _, call := range calls {
					input, err := chatToolArgsObject(call.Arguments)
					if err != nil {
						return nil, err
					}
					blocks = append(blocks, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": input})
				}
			}
			if len(blocks) == 0 {
				return nil, errors.New("Chat message content is empty")
			}
			converted = append(converted, map[string]any{"role": role, "content": blocks})
		case "tool":
			if len(message["tool_calls"]) != 0 {
				return nil, errors.New("tool messages cannot contain tool_calls")
			}
			var id, content string
			_ = json.Unmarshal(message["tool_call_id"], &id)
			if id == "" || json.Unmarshal(message["content"], &content) != nil {
				return nil, errors.New("tool messages require tool_call_id and text content")
			}
			converted = append(converted, map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": content}}})
		default:
			return nil, fmt.Errorf("Chat role %q is not supported by Anthropic conversion", role)
		}
	}
	request["messages"] = converted
	if structuredSystem {
		request["system"] = systemBlocks
	} else if len(system) > 0 {
		request["system"] = joinSystem(system)
	}
	for _, key := range []string{"temperature", "top_p"} {
		if len(fields[key]) != 0 {
			request[key] = json.RawMessage(fields[key])
		}
	}
	if len(fields["stop"]) != 0 {
		stops, err := chatStopSequences(fields["stop"])
		if err != nil {
			return nil, err
		}
		request["stop_sequences"] = stops
	}
	if len(fields["tools"]) != 0 {
		var tools []json.RawMessage
		if json.Unmarshal(fields["tools"], &tools) != nil {
			return nil, errors.New("tools must be an array")
		}
		var convertedTools []any
		for _, raw := range tools {
			tool, err := object(raw, "type", "function")
			if err != nil {
				return nil, err
			}
			var kind string
			_ = json.Unmarshal(tool["type"], &kind)
			if kind != "function" {
				return nil, errors.New("only function tools can be converted")
			}
			function, err := object(tool["function"], "name", "description", "parameters")
			if err != nil {
				return nil, err
			}
			var name string
			_ = json.Unmarshal(function["name"], &name)
			if name == "" {
				return nil, errors.New("function tool name is required")
			}
			var schema map[string]any
			if json.Unmarshal(function["parameters"], &schema) != nil || schema == nil {
				return nil, errors.New("function tool parameters must be a JSON object")
			}
			convertedTool := map[string]any{"name": name, "input_schema": json.RawMessage(function["parameters"])}
			if len(function["description"]) != 0 {
				convertedTool["description"] = json.RawMessage(function["description"])
			}
			convertedTools = append(convertedTools, convertedTool)
		}
		request["tools"] = convertedTools
	}
	if len(fields["tool_choice"]) != 0 {
		var choice string
		if json.Unmarshal(fields["tool_choice"], &choice) == nil {
			switch choice {
			case "auto", "none":
				request["tool_choice"] = map[string]string{"type": choice}
			case "required":
				request["tool_choice"] = map[string]string{"type": "any"}
			default:
				return nil, errors.New("unsupported tool_choice")
			}
		} else {
			choiceObject, err := object(fields["tool_choice"], "type", "function")
			if err != nil {
				return nil, err
			}
			var kind string
			_ = json.Unmarshal(choiceObject["type"], &kind)
			function, err := object(choiceObject["function"], "name")
			if err != nil || kind != "function" {
				return nil, errors.New("only named function tool_choice can be converted")
			}
			var name string
			_ = json.Unmarshal(function["name"], &name)
			if name == "" {
				return nil, errors.New("named function tool_choice requires a name")
			}
			request["tool_choice"] = map[string]string{"type": "tool", "name": name}
		}
	}
	if tools, ok := request["tools"].([]any); head.parallelTools != nil && !*head.parallelTools && ok && len(tools) > 0 {
		choice, _ := request["tool_choice"].(map[string]string)
		if choice == nil {
			choice = map[string]string{"type": "auto"}
			request["tool_choice"] = choice
		}
		if choice["type"] != "none" {
			converted := make(map[string]any, len(choice)+1)
			for key, value := range choice {
				converted[key] = value
			}
			converted["disable_parallel_tool_use"] = true
			request["tool_choice"] = converted
		}
	}
	return json.Marshal(request)
}

func AnthropicToChat(body []byte, requestedModel string) ([]byte, native.Usage, error) {
	fields, extras, err := responseObject(body, "id", "type", "role", "model", "content", "stop_reason", "stop_sequence", "usage")
	if err != nil {
		return nil, native.Usage{}, err
	}
	metadata := newProviderMetadata(extras)
	if matched := rawString(fields["stop_sequence"]); matched != "" {
		metadata.set("matched_stop_sequence", matched)
	}
	var rawBlocks []json.RawMessage
	if json.Unmarshal(fields["content"], &rawBlocks) != nil {
		return nil, native.Usage{}, errors.New("Anthropic content must be an array")
	}
	var response struct {
		ID         string `json:"id"`
		Type       string `json:"type"`
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type      string            `json:"type"`
			Text      string            `json:"text"`
			ID        string            `json:"id"`
			Name      string            `json:"name"`
			Input     json.RawMessage   `json:"input"`
			Thinking  string            `json:"thinking"`
			Signature string            `json:"signature"`
			Data      string            `json:"data"`
			Citations []json.RawMessage `json:"citations"`
		} `json:"content"`
		Usage *native.AnthropicUsage `json:"usage"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.Type != "message" || response.ID == "" {
		return nil, native.Usage{}, errors.New("invalid Anthropic message response")
	}
	var role string
	if len(fields["role"]) != 0 && (json.Unmarshal(fields["role"], &role) != nil || role != "assistant") {
		return nil, native.Usage{}, errors.New("Anthropic response role must be assistant")
	}

	var seenTool bool
	for _, block := range response.Content {
		if block.Type == "tool_use" {
			seenTool = true
		} else if block.Type == "text" && seenTool {
			return nil, native.Usage{}, errors.New("interleaved Anthropic text and tool blocks cannot be converted")
		}
	}
	finish, err := mapAnthropicStopReason(response.StopReason)
	if err != nil {
		return nil, native.Usage{}, err
	}
	message := map[string]any{"role": "assistant", "content": nil}
	var text, reasoning string
	var toolCalls []any
	for _, block := range response.Content {
		switch block.Type {
		case "text":
			if len(block.Citations) > 0 {
				return nil, native.Usage{}, errors.New("Anthropic citations cannot be represented in the Chat wire; use the Anthropic or Responses endpoint")
			}
			text += block.Text
		case "thinking":
			// Visible thinking text maps onto the Chat wire's
			// reasoning_content slot; the signature rides in
			// provider_metadata because the Chat wire has no slot for it.
			reasoning += block.Thinking
			if block.Signature != "" {
				metadata.set("thinking_signature", block.Signature)
			}
		case "redacted_thinking":
			return nil, native.Usage{}, errors.New("Anthropic redacted thinking cannot round-trip through the Chat wire; use the Anthropic or Responses endpoint")
		case "tool_use":
			if block.ID == "" || block.Name == "" || len(block.Input) == 0 {
				return nil, native.Usage{}, errors.New("invalid Anthropic tool_use block")
			}
			var input map[string]any
			if json.Unmarshal(block.Input, &input) != nil || input == nil {
				return nil, native.Usage{}, errors.New("Anthropic tool_use input must be an object")
			}
			arguments, err := json.Marshal(json.RawMessage(block.Input))
			if err != nil {
				return nil, native.Usage{}, err
			}
			toolCalls = append(toolCalls, map[string]any{"id": block.ID, "type": "function", "function": map[string]string{"name": block.Name, "arguments": string(arguments)}})
		default:
			return nil, native.Usage{}, fmt.Errorf("Anthropic content block %q cannot be converted", block.Type)
		}
	}
	if text != "" {
		message["content"] = text
	}
	if reasoning != "" {
		message["reasoning_content"] = reasoning
	}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
	}
	usage := native.Usage{Complete: true}
	if response.Usage != nil && !response.Usage.Apply(&usage) {
		return nil, native.Usage{}, errors.New("invalid Anthropic usage")
	}
	result := map[string]any{
		"id": response.ID, "object": "chat.completion", "created": time.Now().Unix(), "model": requestedModel,
		"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": finish}},
	}
	if usage.Seen {
		result["usage"] = chatUsageEnvelope(usage)
	}
	if m := metadata.value(); m != nil {
		result["provider_metadata"] = m
	}
	converted, err := json.Marshal(result)
	return converted, usage, err
}

// object parses a JSON object and returns only the permitted keys; unknown
// fields fail the conversion. Request conversion uses it so a field the
// client asked for is never silently discarded.
func object(raw []byte, allowed ...string) (map[string]json.RawMessage, error) {
	var value map[string]json.RawMessage
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return nil, errors.New("expected a JSON object")
	}
	permitted := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		permitted[key] = true
	}
	for key := range value {
		if !permitted[key] {
			return nil, fmt.Errorf("field %q cannot be converted", key)
		}
	}
	return value, nil
}

// responseObject is the upstream-response counterpart of object: unknown
// fields are collected as extras so the converter can carry them opaquely in
// provider_metadata, and content-shape errors still fail their converters.
func responseObject(raw []byte, allowed ...string) (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	fields, extras, err := rawObject(raw, allowed...)
	if err != nil {
		return nil, nil, err
	}
	return fields, extras, nil
}

func decode(raw json.RawMessage, out any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func joinSystem(parts []string) string {
	result := parts[0]
	for _, part := range parts[1:] {
		result += "\n\n" + part
	}
	return result
}
