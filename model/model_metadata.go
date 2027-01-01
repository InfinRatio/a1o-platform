package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/InfinRatio/a1o-platform/common/config"
)

// ModelMetadataOption is an operator-maintained registry keyed by the exact
// public model ID. It describes capabilities, not authorization or routing.
// Aliases are search/display synonyms and do not rewrite API request IDs.
const ModelMetadataOption = "ModelMetadata"

const maxModelMetadataBytes = 1 << 20

type ModelMetadata struct {
	DisplayName     string          `json:"display_name,omitempty"`
	Description     string          `json:"description,omitempty"`
	Aliases         []string        `json:"aliases,omitempty"`
	Category        string          `json:"category,omitempty"`
	ContextTokens   int64           `json:"context_tokens,omitempty"`
	MaxOutputTokens int64           `json:"max_output_tokens,omitempty"`
	Capabilities    map[string]bool `json:"capabilities,omitempty"`
	Recommended     bool            `json:"recommended,omitempty"`
}

var modelCategories = map[string]bool{
	"chat": true, "image": true, "video": true, "audio": true,
	"retrieval": true, "other": true, "unknown": true,
}

var modelCapabilities = map[string]bool{
	"vision": true, "documents": true, "tools": true, "streaming": true,
	"reasoning": true, "structured_output": true, "audio_input": true,
	"video_input": true, "chat": true, "image_generation": true,
	"video_generation": true, "speech": true, "transcription": true, "translation": true,
}

func metadataTextOK(s string, maxRunes int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxRunes &&
		!strings.ContainsFunc(s, unicode.IsControl)
}

// ParseModelMetadata validates the complete registry before any persisted or
// in-memory setting changes. Absent capability keys mean unknown, not false.
func ParseModelMetadata(raw string) (map[string]ModelMetadata, error) {
	if len(raw) > maxModelMetadataBytes || !utf8.ValidString(raw) {
		return nil, errors.New("model metadata must be valid UTF-8 JSON (at most 1 MiB)")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var entries map[string]json.RawMessage
	if err := decoder.Decode(&entries); err != nil {
		return nil, fmt.Errorf("invalid model metadata: %w", err)
	}
	if entries == nil {
		return nil, errors.New("model metadata must be an object keyed by model ID")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("unexpected trailing model metadata")
	}
	if len(entries) > 5000 {
		return nil, errors.New("model metadata may contain at most 5,000 models")
	}
	metadata := make(map[string]ModelMetadata, len(entries))
	for name, encoded := range entries {
		var entry ModelMetadata
		if len(encoded) == 0 || encoded[0] != '{' {
			return nil, fmt.Errorf("metadata for model %q must be an object", name)
		}
		validated := json.NewDecoder(strings.NewReader(string(encoded)))
		validated.DisallowUnknownFields()
		if err := validated.Decode(&entry); err != nil {
			return nil, fmt.Errorf("invalid metadata for model %q: %w", name, err)
		}
		// JSON null must not be interpreted as a known false capability.
		var states struct {
			Capabilities map[string]*bool `json:"capabilities"`
		}
		if err := json.Unmarshal(encoded, &states); err != nil {
			return nil, err
		}
		for capability, state := range states.Capabilities {
			if state == nil {
				return nil, fmt.Errorf("model %q capability %q must be true or false (omit unknown)", name, capability)
			}
		}
		metadata[name] = entry
		if name == "" || name != strings.TrimSpace(name) || !metadataTextOK(name, 256) {
			return nil, errors.New("invalid model ID in metadata")
		}
		if entry.Category != "" && !modelCategories[entry.Category] {
			return nil, fmt.Errorf("model %q has an invalid category", name)
		}
		if !metadataTextOK(entry.DisplayName, 128) || !metadataTextOK(entry.Description, 500) {
			return nil, fmt.Errorf("model %q has invalid display metadata", name)
		}
		if entry.ContextTokens < 0 || entry.MaxOutputTokens < 0 || entry.ContextTokens > 1_000_000_000 || entry.MaxOutputTokens > 1_000_000_000 ||
			(entry.ContextTokens > 0 && entry.MaxOutputTokens > entry.ContextTokens) {
			return nil, fmt.Errorf("model %q has invalid token limits", name)
		}
		if len(entry.Aliases) > 32 {
			return nil, fmt.Errorf("model %q has too many aliases", name)
		}
		aliases := make(map[string]bool, len(entry.Aliases))
		for _, alias := range entry.Aliases {
			key := strings.ToLower(alias)
			if alias == "" || alias != strings.TrimSpace(alias) || !metadataTextOK(alias, 128) || aliases[key] {
				return nil, fmt.Errorf("model %q has an invalid or duplicate alias", name)
			}
			aliases[key] = true
		}
		for capability := range entry.Capabilities {
			if !modelCapabilities[capability] {
				return nil, fmt.Errorf("model %q has an invalid capability %q", name, capability)
			}
		}
	}
	return metadata, nil
}

// ModelMetadataSnapshot is a consistent operator configuration snapshot. An
// unconfigured model has unknown capabilities; never infer them from its ID.
func ModelMetadataSnapshot() map[string]ModelMetadata {
	config.OptionMapRWMutex.RLock()
	raw := config.OptionMap[ModelMetadataOption]
	config.OptionMapRWMutex.RUnlock()
	if raw == "" {
		return nil
	}
	metadata, err := ParseModelMetadata(raw)
	if err != nil {
		return nil
	}
	return metadata
}
