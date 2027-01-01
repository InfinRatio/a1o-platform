package model

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/logger"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	dbLogger "gorm.io/gorm/logger"
)

var (
	TokenCacheSeconds         = config.SyncFrequency
	UserId2GroupCacheSeconds  = config.SyncFrequency
	UserId2QuotaCacheSeconds  = config.SyncFrequency
	UserId2StatusCacheSeconds = config.SyncFrequency
	GroupModelsCacheSeconds   = config.SyncFrequency
)

// Credential authorization is always read from the database, not the
// expiring Redis token cache. A rotation/deletion is effective immediately
// on every node, and new plaintext keys never appear in Redis cache keys.
func CacheGetTokenByKey(key string) (*Token, error) {
	var token Token
	db := DB.Session(&gorm.Session{Logger: dbLogger.Default.LogMode(dbLogger.Silent)})
	digest := HashTokenKey(key)
	err := db.Where(&Token{Key: digest}).First(&token).Error
	expected := digest
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Backward compatibility: existing plaintext credentials remain valid
		// until the owner explicitly rotates them.
		err = db.Where(&Token{Key: key}).First(&token).Error
		expected = key
	}
	// Some databases use case-insensitive collations by default: a
	// credential must still match exactly, not according to SQL collation.
	if err == nil && subtle.ConstantTimeCompare([]byte(token.Key), []byte(expected)) != 1 {
		err = gorm.ErrRecordNotFound
	}
	return &token, err
}

func CacheGetUserGroup(id int) (group string, err error) {
	if !common.RedisEnabled {
		return GetUserGroup(id)
	}
	group, err = common.RedisGet(fmt.Sprintf("user_group:%d", id))
	if err != nil {
		group, err = GetUserGroup(id)
		if err != nil {
			return "", err
		}
		err = common.RedisSet(fmt.Sprintf("user_group:%d", id), group, time.Duration(UserId2GroupCacheSeconds)*time.Second)
		if err != nil {
			logger.SysError("Redis set user group error: " + err.Error())
		}
	}
	return group, err
}

func fetchAndUpdateUserQuota(ctx context.Context, id int) (quota int64, err error) {
	quota, err = GetUserQuota(id)
	if err != nil {
		return 0, err
	}
	err = common.RedisSet(fmt.Sprintf("user_quota:%d", id), fmt.Sprintf("%d", quota), time.Duration(UserId2QuotaCacheSeconds)*time.Second)
	if err != nil {
		logger.Error(ctx, "Redis set user quota error: "+err.Error())
	}
	return
}

func CacheGetUserQuota(ctx context.Context, id int) (quota int64, err error) {
	if !common.RedisEnabled {
		return GetUserQuota(id)
	}
	quotaString, err := common.RedisGet(fmt.Sprintf("user_quota:%d", id))
	if err != nil {
		return fetchAndUpdateUserQuota(ctx, id)
	}
	quota, err = strconv.ParseInt(quotaString, 10, 64)
	if err != nil {
		// A malformed cache entry must not read as "no quota": refresh from
		// the database, which also repairs the cached value.
		logger.Infof(ctx, "user %d's cached quota is malformed, refreshing from db", id)
		return fetchAndUpdateUserQuota(ctx, id)
	}
	if quota <= config.PreConsumedQuota { // when user's quota is less than pre-consumed quota, we need to fetch from db
		logger.Infof(ctx, "user %d's cached quota is too low: %d, refreshing from db", id, quota)
		return fetchAndUpdateUserQuota(ctx, id)
	}
	return quota, nil
}

// CacheRefreshUserQuota replaces a provisional cached balance with the
// committed database balance after a native relay settles or refunds quota.
func CacheRefreshUserQuota(ctx context.Context, id int) error {
	if !common.RedisEnabled {
		return nil
	}
	_, err := fetchAndUpdateUserQuota(ctx, id)
	return err
}

func CacheDecreaseUserQuota(id int, quota int64) error {
	if !common.RedisEnabled {
		return nil
	}
	err := common.RedisDecrease(fmt.Sprintf("user_quota:%d", id), int64(quota))
	return err
}

func CacheIsUserEnabled(userId int) (bool, error) {
	if !common.RedisEnabled {
		return IsUserEnabled(userId)
	}
	enabled, err := common.RedisGet(fmt.Sprintf("user_enabled:%d", userId))
	if err == nil {
		return enabled == "1", nil
	}

	userEnabled, err := IsUserEnabled(userId)
	if err != nil {
		return false, err
	}
	enabled = "0"
	if userEnabled {
		enabled = "1"
	}
	err = common.RedisSet(fmt.Sprintf("user_enabled:%d", userId), enabled, time.Duration(UserId2StatusCacheSeconds)*time.Second)
	if err != nil {
		logger.SysError("Redis set user enabled error: " + err.Error())
	}
	return userEnabled, err
}

func CacheGetGroupModels(ctx context.Context, group string) ([]string, error) {
	if !common.RedisEnabled {
		return GetGroupModels(ctx, group)
	}
	modelsStr, err := common.RedisGet(fmt.Sprintf("group_models:%s", group))
	if err == nil {
		return strings.Split(modelsStr, ","), nil
	}
	models, err := GetGroupModels(ctx, group)
	if err != nil {
		return nil, err
	}
	err = common.RedisSet(fmt.Sprintf("group_models:%s", group), strings.Join(models, ","), time.Duration(GroupModelsCacheSeconds)*time.Second)
	if err != nil {
		logger.SysError("Redis set group models error: " + err.Error())
	}
	return models, nil
}

var group2model2channels map[string]map[string][]*Channel
var channelSyncLock sync.RWMutex
var channelRefreshLock sync.Mutex
var channelCacheVersion string

func currentChannelCacheVersion() (string, error) {
	version, err := common.RedisGet("channel_cache_version")
	if errors.Is(err, redis.Nil) {
		return "0", nil
	}
	return version, err
}

func InitChannelCache() {
	channelRefreshLock.Lock()
	defer channelRefreshLock.Unlock()
	version := "0"
	if common.RedisEnabled {
		var err error
		version, err = currentChannelCacheVersion()
		if err != nil {
			logger.SysError("failed to read channel cache version: " + err.Error())
			version = ""
		}
	}
	var channels []*Channel
	if err := DB.Where("status = ?", ChannelStatusEnabled).Find(&channels).Error; err != nil {
		logger.SysError("failed to reload channels: " + err.Error())
		return
	}
	var abilities []*Ability
	if err := DB.Find(&abilities).Error; err != nil {
		logger.SysError("failed to reload channel abilities: " + err.Error())
		return
	}
	groups := make(map[string]bool)
	for _, ability := range abilities {
		groups[ability.Group] = true
	}
	newGroup2model2channels := make(map[string]map[string][]*Channel)
	for group := range groups {
		newGroup2model2channels[group] = make(map[string][]*Channel)
	}
	for _, channel := range channels {
		groups := strings.Split(channel.Group, ",")
		for _, group := range groups {
			models := strings.Split(channel.Models, ",")
			for _, model := range models {
				if _, ok := newGroup2model2channels[group][model]; !ok {
					newGroup2model2channels[group][model] = make([]*Channel, 0)
				}
				newGroup2model2channels[group][model] = append(newGroup2model2channels[group][model], channel)
			}
		}
	}

	// sort by priority
	for group, model2channels := range newGroup2model2channels {
		for model, channels := range model2channels {
			sort.Slice(channels, func(i, j int) bool {
				return channels[i].GetPriority() > channels[j].GetPriority()
			})
			newGroup2model2channels[group][model] = channels
		}
	}

	channelSyncLock.Lock()
	group2model2channels = newGroup2model2channels
	channelCacheVersion = version
	channelSyncLock.Unlock()
	logger.SysLog("channels synced from database")
}

func SyncChannelCache(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		logger.SysLog("syncing channels from database")
		InitChannelCache()
	}
}

func CacheGetRandomSatisfiedChannel(group string, model string, ignoreFirstPriority bool, source ChannelSource) (*Channel, error) {
	return CacheGetSatisfiedChannel(group, model, ignoreFirstPriority, source, "")
}

func CacheGetSatisfiedChannel(group string, model string, ignoreFirstPriority bool, source ChannelSource, affinity string) (*Channel, error) {
	if !config.MemoryCacheEnabled || !common.RedisEnabled {
		return GetSatisfiedChannel(group, model, nil, ignoreFirstPriority, nil, source, affinity)
	}
	version, err := currentChannelCacheVersion()
	if err != nil {
		return GetSatisfiedChannel(group, model, nil, ignoreFirstPriority, nil, source, affinity)
	}
	channelSyncLock.RLock()
	stale := channelCacheVersion != version
	channelSyncLock.RUnlock()
	if stale {
		InitChannelCache()
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	channels := group2model2channels[group][model]
	filtered := make([]*Channel, 0, len(channels))
	for _, channel := range channels {
		matches := true
		switch source {
		case ChannelSourceAPIOnly:
			matches = channel.UpstreamAccountID == nil
		case ChannelSourceSubscriptionOnly:
			matches = channel.UpstreamAccountID != nil
		}
		if matches {
			filtered = append(filtered, channel)
		}
	}
	channels = filtered
	if len(channels) == 0 {
		return nil, errors.New("channel not found")
	}
	endIdx := len(channels)
	// choose by priority
	firstChannel := channels[0]
	if firstChannel.GetPriority() > 0 {
		for i := range channels {
			if channels[i].GetPriority() != firstChannel.GetPriority() {
				endIdx = i
				break
			}
		}
	}
	if ignoreFirstPriority && endIdx < len(channels) {
		channels = channels[endIdx:]
	} else {
		channels = channels[:endIdx]
	}
	idx := selectChannelIndex(len(channels), affinity, func(i int) int { return channels[i].Id })
	return channels[idx], nil
}
