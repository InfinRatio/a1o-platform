package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/helper"
	billingratio "github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/InfinRatio/a1o-platform/relay/channeltype"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ConfigSnapshotVersion = 1

var configurationExportKeys = []string{"ModelRatio", "CompletionRatio", "GroupRatio", "ModelCachePrices", "ModelMetadata"}

// Deliberately omit keys, endpoint URLs (which may contain credentials),
// provider Config, prompts, and subscription IDs. This is safe metadata,
// not a substitute for an encrypted disaster recovery backup.
type ChannelTemplate struct {
	Name         string  `json:"name"`
	Type         int     `json:"type"`
	Models       string  `json:"models"`
	Group        string  `json:"group"`
	Weight       *uint   `json:"weight,omitempty"`
	Priority     *int64  `json:"priority,omitempty"`
	ModelMapping *string `json:"model_mapping,omitempty"`
}

type ConfigurationSnapshot struct {
	Version  int                        `json:"version"`
	Options  map[string]json.RawMessage `json:"options"`
	Channels []ChannelTemplate          `json:"channels,omitempty"`
}

type ConfigurationChange struct {
	Key    string          `json:"key"`
	Before json.RawMessage `json:"before"`
	After  json.RawMessage `json:"after"`
}

type ConfigurationPreview struct {
	Revision string                `json:"revision"`
	Changes  []ConfigurationChange `json:"changes"`
	Drafts   []ChannelTemplate     `json:"drafts"`
}

type ConfigurationApplyResult struct {
	Previous          ConfigurationSnapshot `json:"previous"`
	CreatedChannelIDs []int                 `json:"created_channel_ids"`
	UpdatedOptions    int                   `json:"updated_options"`
}

// Parse before applying: all permitted values must validate without modifying
// the runtime price books. The existing per-option mutators are used only
// after every DB write has committed.
func normalPriceOption(key string, value json.RawMessage) (json.RawMessage, error) {
	if !slices.Contains(configurationExportKeys, key) {
		return nil, errors.New("option is not importable")
	}
	rateOK := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1e9 }
	if key == "ModelMetadata" {
		metadata, err := ParseModelMetadata(string(value))
		if err != nil {
			return nil, err
		}
		return json.Marshal(metadata)
	}
	if key == "ModelCachePrices" {
		var table map[string]*billingratio.CachePrices
		decoder := json.NewDecoder(bytes.NewReader(value))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&table) != nil || table == nil {
			return nil, errors.New("invalid cache price table")
		}
		for name, p := range table {
			if name == "" || len(name) > 200 || p == nil {
				return nil, errors.New("invalid model name")
			}
			for _, v := range []*float64{p.Read, p.Write, p.Write1h} {
				if v != nil && !rateOK(*v) {
					return nil, errors.New("invalid cache price")
				}
			}
		}
		return json.Marshal(table)
	}
	var table map[string]*float64
	if json.Unmarshal(value, &table) != nil || table == nil {
		return nil, errors.New("invalid ratio table")
	}
	for name, v := range table {
		if name == "" || len(name) > 200 || v == nil || !rateOK(*v) {
			return nil, errors.New("invalid ratio")
		}
	}
	return json.Marshal(table)
}

func validateTemplate(draft ChannelTemplate) error {
	if strings.TrimSpace(draft.Name) == "" || len(draft.Name) > 200 || !channeltype.IsValid(draft.Type) || len(draft.Models) > 12000 || len(draft.Group) > 32 {
		return errors.New("invalid channel template")
	}
	models, groups := strings.Split(draft.Models, ","), strings.Split(draft.Group, ",")
	if len(models) > 500 || len(groups) > 16 {
		return errors.New("too many model/group entries")
	}
	for _, name := range append(models, groups...) {
		if strings.TrimSpace(name) == "" || len(name) > 200 || name != strings.TrimSpace(name) {
			return errors.New("invalid model/group entry")
		}
	}
	if draft.ModelMapping != nil && *draft.ModelMapping != "" {
		var m map[string]string
		if len(*draft.ModelMapping) > 1024 || json.Unmarshal([]byte(*draft.ModelMapping), &m) != nil || m == nil {
			return errors.New("invalid channel model mapping")
		}
	}
	return nil
}

func currentConfiguration(db *gorm.DB) (ConfigurationSnapshot, map[string]string, error) {
	snapshot := ConfigurationSnapshot{Version: ConfigSnapshotVersion, Options: map[string]json.RawMessage{}, Channels: []ChannelTemplate{}}
	var options []Option
	values := make([]interface{}, len(configurationExportKeys))
	for i, key := range configurationExportKeys {
		values[i] = key
	}
	if err := db.Where(clause.IN{Column: clause.Column{Name: "key"}, Values: values}).Find(&options).Error; err != nil {
		return snapshot, nil, err
	}
	stored := map[string]string{}
	for _, option := range options {
		stored[option.Key] = option.Value
	}
	config.OptionMapRWMutex.RLock()
	for _, key := range configurationExportKeys {
		value, ok := stored[key]
		if !ok {
			value, ok = config.OptionMap[key]
		}
		if ok {
			snapshot.Options[key] = json.RawMessage(value)
		}
	}
	config.OptionMapRWMutex.RUnlock()
	for key, value := range snapshot.Options {
		normalized, err := normalPriceOption(key, value)
		if err != nil {
			return snapshot, nil, fmt.Errorf("existing %s configuration is invalid", key)
		}
		snapshot.Options[key] = normalized
	}
	err := db.Model(&Channel{}).Select("name", "type", "models", "group", "weight", "priority", "model_mapping").Order("id ASC").Limit(1001).Find(&snapshot.Channels).Error
	if err == nil && len(snapshot.Channels) > 1000 {
		err = errors.New("channel export exceeds 1000 entries")
	}
	return snapshot, stored, err
}

func ExportConfiguration() (ConfigurationSnapshot, error) {
	optionReloadMu.Lock()
	defer optionReloadMu.Unlock()
	snapshot, _, err := currentConfiguration(DB)
	return snapshot, err
}

func previewConfiguration(current, proposed ConfigurationSnapshot, includeChannels bool) (ConfigurationPreview, error) {
	preview := ConfigurationPreview{Changes: []ConfigurationChange{}, Drafts: []ChannelTemplate{}}
	if proposed.Version != ConfigSnapshotVersion {
		return preview, errors.New("unsupported configuration snapshot version")
	}
	raw, err := json.Marshal(current)
	if err != nil {
		return preview, err
	}
	sum := sha256.Sum256(raw)
	preview.Revision = hex.EncodeToString(sum[:])
	for key, value := range proposed.Options {
		normalized, err := normalPriceOption(key, value)
		if err != nil {
			return preview, fmt.Errorf("%s: %w", key, err)
		}
		before := current.Options[key]
		if !bytes.Equal(before, normalized) {
			if before == nil {
				before = json.RawMessage("null")
			}
			preview.Changes = append(preview.Changes, ConfigurationChange{Key: key, Before: before, After: normalized})
		}
	}
	slices.SortFunc(preview.Changes, func(a, b ConfigurationChange) int { return strings.Compare(a.Key, b.Key) })
	if !includeChannels {
		return preview, nil
	}
	if len(proposed.Channels) > 1000 {
		return preview, errors.New("too many channel templates")
	}
	found := map[string]bool{}
	for _, channel := range current.Channels {
		found[fmt.Sprint(channel.Type, ":", strings.TrimSpace(channel.Name))] = true
	}
	for _, draft := range proposed.Channels {
		if err := validateTemplate(draft); err != nil {
			return preview, err
		}
		key := fmt.Sprint(draft.Type, ":", strings.TrimSpace(draft.Name))
		if !found[key] {
			preview.Drafts = append(preview.Drafts, draft)
			found[key] = true
		}
	}
	return preview, nil
}

func PreviewConfiguration(snapshot ConfigurationSnapshot, includeChannels bool) (ConfigurationPreview, error) {
	current, err := ExportConfiguration()
	if err != nil {
		return ConfigurationPreview{}, err
	}
	return previewConfiguration(current, snapshot, includeChannels)
}

func ApplyConfiguration(snapshot ConfigurationSnapshot, includeChannels bool, revision string) (result ConfigurationApplyResult, err error) {
	optionReloadMu.Lock()
	defer optionReloadMu.Unlock()
	var preview ConfigurationPreview
	groups := []string{}
	err = DB.Transaction(func(tx *gorm.DB) error {
		current, stored, err := currentConfiguration(tx)
		if err != nil {
			return err
		}
		preview, err = previewConfiguration(current, snapshot, includeChannels)
		if err != nil {
			return err
		}
		if revision == "" || preview.Revision != revision {
			return errors.New("configuration changed; preview again")
		}
		result.Previous = current
		for _, change := range preview.Changes {
			if old, ok := stored[change.Key]; ok {
				result := tx.Model(&Option{}).Where(&Option{Key: change.Key, Value: old}).Update("value", string(change.After))
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected != 1 {
					return errors.New("configuration changed; preview again")
				}
			} else if err := tx.Create(&Option{Key: change.Key, Value: string(change.After)}).Error; err != nil {
				return err
			}
			result.UpdatedOptions++
		}
		for _, draft := range preview.Drafts {
			channel := Channel{Name: draft.Name, Type: draft.Type, Models: draft.Models, Group: draft.Group, Weight: draft.Weight, Priority: draft.Priority, ModelMapping: draft.ModelMapping, Status: ChannelStatusManuallyDisabled, CreatedTime: helper.GetTimestamp()}
			if err := tx.Create(&channel).Error; err != nil {
				return err
			}
			abilities := []Ability{}
			seen := map[[2]string]bool{}
			for _, name := range strings.Split(draft.Models, ",") {
				for _, group := range strings.Split(draft.Group, ",") {
					key := [2]string{name, group}
					if !seen[key] {
						abilities = append(abilities, Ability{Group: group, Model: name, ChannelId: channel.Id, Enabled: false, Priority: channel.Priority})
						seen[key] = true
					}
				}
			}
			if err := tx.CreateInBatches(&abilities, 100).Error; err != nil {
				return err
			}
			groups = append(groups, channel.Group)
			result.CreatedChannelIDs = append(result.CreatedChannelIDs, channel.Id)
		}
		return nil
	})
	if err != nil {
		return ConfigurationApplyResult{}, err
	}
	for _, change := range preview.Changes {
		if err := updateOptionMap(change.Key, string(change.After)); err != nil {
			return result, fmt.Errorf("configuration committed; reload required: %w", err)
		}
	}
	if len(groups) > 0 {
		refreshChannelCache(groups...)
	}
	return result, nil
}
