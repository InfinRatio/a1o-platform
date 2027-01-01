package model

import (
	"encoding/json"
	"testing"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	billingratio "github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestConfigurationSnapshotRedactsAndImportsDisabledDrafts(t *testing.T) {
	oldDB, oldRedis, oldCache := DB, common.RedisEnabled, config.MemoryCacheEnabled
	oldOptions := config.OptionMap
	oldRatio := billingratio.ModelRatio2JSONString()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Channel{}, &Ability{}, &Option{}))
	DB, common.RedisEnabled, config.MemoryCacheEnabled = db, false, false
	config.OptionMap = map[string]string{"ModelRatio": "{\"a\":2}", "SMTPToken": "sensitive"}
	t.Cleanup(func() {
		DB, common.RedisEnabled, config.MemoryCacheEnabled = oldDB, oldRedis, oldCache
		config.OptionMap = oldOptions
		require.NoError(t, billingratio.UpdateModelRatioByJSONString(oldRatio))
	})
	base := "https://example.test?secret=sensitive"
	require.NoError(t, db.Create(&Channel{Name: "current", Type: 1, Models: "a", Group: "default", Key: "sensitive", Config: "sensitive", BaseURL: &base}).Error)
	snapshot, err := ExportConfiguration()
	require.NoError(t, err)
	raw, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "sensitive")
	proposed := ConfigurationSnapshot{Version: 1, Options: map[string]json.RawMessage{"ModelRatio": json.RawMessage(`{"a":3}`)}, Channels: []ChannelTemplate{{Name: "new", Type: 1, Models: "a,b", Group: "default"}}}
	preview, err := PreviewConfiguration(proposed, true)
	require.NoError(t, err)
	require.Len(t, preview.Changes, 1)
	require.Len(t, preview.Drafts, 1)
	_, err = ApplyConfiguration(proposed, true, "stale")
	require.Error(t, err)
	result, err := ApplyConfiguration(proposed, true, preview.Revision)
	require.NoError(t, err)
	require.Equal(t, 1, result.UpdatedOptions)
	require.Len(t, result.CreatedChannelIDs, 1)
	var channel Channel
	require.NoError(t, db.First(&channel, result.CreatedChannelIDs[0]).Error)
	require.Equal(t, ChannelStatusManuallyDisabled, channel.Status)
	require.Empty(t, channel.Key)
	var abilities []Ability
	require.NoError(t, db.Where("channel_id = ?", channel.Id).Find(&abilities).Error)
	require.Len(t, abilities, 2)
	require.False(t, abilities[0].Enabled)
	require.False(t, abilities[1].Enabled)
	_, err = ApplyConfiguration(proposed, true, preview.Revision)
	require.Error(t, err)
	proposed.Options["SMTPToken"] = json.RawMessage(`"never"`)
	_, err = PreviewConfiguration(proposed, false)
	require.Error(t, err)
}
