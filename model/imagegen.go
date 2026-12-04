package model

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/infinmalum/a1o-platform/common/helper"
	"gorm.io/gorm"
)

// Image workbench (studio proposal §7): one ImageGeneration per submitted
// prompt, driven by a same-process worker over the database queue. Status
// distinguishes "upstream failed" (failed), "upstream succeeded but the
// products could not be saved" (save_failed — only the save may be retried,
// never a regeneration), and "upstream outcome unknown" (needs_reconciliation
// after a restart interrupted a running row).
const (
	ImageGenStatusQueued              = "queued"
	ImageGenStatusRunning             = "running"
	ImageGenStatusCompleted           = "completed"
	ImageGenStatusSaveFailed          = "save_failed"
	ImageGenStatusFailed              = "failed"
	ImageGenStatusCancelled           = "cancelled"
	ImageGenStatusNeedsReconciliation = "needs_reconciliation"
)

// ErrImageGenConflict reports a reused idempotency key with a different
// request fingerprint.
var ErrImageGenConflict = errors.New("图像生成幂等键已用于不同的请求")

type ImageGeneration struct {
	Id               int    `json:"id"`
	UserId           int    `json:"user_id" gorm:"index;uniqueIndex:idx_imagegen_idem,priority:1"`
	Model            string `json:"model" gorm:"type:varchar(255)"`
	Prompt           string `json:"prompt" gorm:"type:text"`
	Size             string `json:"size" gorm:"type:varchar(32)"`
	Quality          string `json:"quality" gorm:"type:varchar(16)"`
	N                int    `json:"n"`
	ReferenceAssetId int    `json:"reference_asset_id" gorm:"default:0"`
	ReferenceFileId  int    `json:"reference_file_id" gorm:"default:0"`
	VideoDuration    int    `json:"video_duration,omitempty" gorm:"default:0"`
	MediaTaskID      string `json:"-" gorm:"column:ark_task_id;size:128;default:''"`
	MediaChannelID   int    `json:"-" gorm:"column:ark_channel_id;default:0"`
	MediaQuota       int64  `json:"-" gorm:"column:ark_quota;default:0"`
	MediaNextPoll    int64  `json:"-" gorm:"column:ark_next_poll;default:0"`
	LeaseExpiresAt   int64  `json:"-" gorm:"not null;default:0"`
	Status           string `json:"status" gorm:"type:varchar(24);index"`
	Error            string `json:"error" gorm:"type:text"`
	SaveError        string `json:"save_error" gorm:"type:text"`
	// Results holds the raw upstream data array JSON so retry-save can
	// re-attempt persistence without a second billed generation.
	Results        *string `json:"-" gorm:"type:text"`
	ConsumeLogId   int     `json:"consume_log_id" gorm:"default:0"`
	InputHash      string  `json:"-" gorm:"type:varchar(64)"`
	IdempotencyKey string  `json:"-" gorm:"type:varchar(255);uniqueIndex:idx_imagegen_idem,priority:2"`
	CreatedTime    int64   `json:"created_time" gorm:"bigint"`
	UpdatedTime    int64   `json:"updated_time" gorm:"bigint"`
}

// ImageAsset is one persisted product of an ImageGeneration: metadata in the
// database, bytes in the media directory (never base64 in message text).
// Slot is the product's index in the upstream data array so a retry-save
// fills exactly the missing positions instead of duplicating.
type ImageAsset struct {
	Id          int    `json:"id"`
	UserId      int    `json:"user_id" gorm:"index"`
	RunId       int    `json:"run_id" gorm:"index"`
	Slot        int    `json:"slot"`
	Mime        string `json:"mime" gorm:"type:varchar(64)"`
	Size        int64  `json:"size" gorm:"bigint"`
	Path        string `json:"-" gorm:"type:varchar(255)"`
	CreatedTime int64  `json:"created_time" gorm:"bigint"`
}

func imageGenInputHash(modelName, prompt, size, quality string, n int) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%d", modelName, prompt, size, quality, n)))
	return hex.EncodeToString(digest[:])
}

// CreateImageGeneration inserts the queued row. A reused key with the same
// fingerprint returns the existing row (created=false); different content
// conflicts.
func CreateImageGeneration(gen *ImageGeneration) (existing *ImageGeneration, created bool, err error) {
	now := helper.GetTimestamp()
	gen.CreatedTime, gen.UpdatedTime = now, now
	gen.Status = ImageGenStatusQueued
	gen.InputHash = imageGenInputHash(gen.Model, gen.Prompt, gen.Size, gen.Quality, gen.N)
	if gen.ReferenceAssetId != 0 || gen.ReferenceFileId != 0 {
		digest := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d", gen.InputHash, gen.ReferenceAssetId, gen.ReferenceFileId)))
		gen.InputHash = hex.EncodeToString(digest[:])
	}
	if gen.VideoDuration != 0 {
		digest := sha256.Sum256([]byte(fmt.Sprintf("%s:video:%d", gen.InputHash, gen.VideoDuration)))
		gen.InputHash = hex.EncodeToString(digest[:])
	}
	if gen.IdempotencyKey == "" {
		return nil, false, errors.New("图像生成请求缺少幂等键")
	}
	var prior ImageGeneration
	lookup := DB.Where("user_id = ? AND idempotency_key = ?", gen.UserId, gen.IdempotencyKey).First(&prior)
	if lookup.Error == nil {
		if prior.InputHash != gen.InputHash {
			return nil, false, ErrImageGenConflict
		}
		return &prior, false, nil
	}
	if !errors.Is(lookup.Error, gorm.ErrRecordNotFound) {
		return nil, false, lookup.Error
	}
	if err := DB.Create(gen).Error; err != nil {
		return nil, false, err
	}
	return gen, true, nil
}

const ImageGenerationLease = 90 * time.Second

// ClaimQueuedImageGeneration gives one worker the initial execution lease.
func ClaimQueuedImageGeneration() (*ImageGeneration, error) {
	for attempts := 0; attempts < 8; attempts++ {
		// Find (not First) keeps the empty-queue poll from logging a
		// not-found error on every beat, mirroring the work queue.
		var candidates []*ImageGeneration
		if err := DB.Where("status = ?", ImageGenStatusQueued).
			Order("id asc").Limit(1).Find(&candidates).Error; err != nil {
			return nil, err
		}
		if len(candidates) == 0 {
			return nil, nil
		}
		candidate := candidates[0]
		now := time.Now()
		expires := now.Add(ImageGenerationLease).Unix()
		claim := DB.Model(&ImageGeneration{Id: candidate.Id}).
			Where("status = ?", ImageGenStatusQueued).
			Updates(map[string]any{"status": ImageGenStatusRunning, "updated_time": now.Unix(), "lease_expires_at": expires})
		if claim.Error != nil {
			return nil, claim.Error
		}
		if claim.RowsAffected == 1 {
			candidate.Status = ImageGenStatusRunning
			candidate.LeaseExpiresAt = expires
			return candidate, nil
		}
		// Another worker claimed it between the read and the write; try the
		// next queued row.
	}
	return nil, nil
}

func GetImageGeneration(id, userId int) (*ImageGeneration, error) {
	var gen ImageGeneration
	if err := DB.Where("id = ? AND user_id = ?", id, userId).First(&gen).Error; err != nil {
		return nil, err
	}
	return &gen, nil
}

func GetUserImageGenerations(userId int, limit int) ([]*ImageGeneration, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []*ImageGeneration
	err := DB.Omit("results").Where("user_id = ?", userId).Order("id desc").Limit(limit).Find(&rows).Error
	return rows, err
}

// CountActiveImageGenerations counts the caller's queued+running rows for
// the per-user concurrency cap.
func CountActiveImageGenerations(userId int) (int64, error) {
	var count int64
	err := DB.Model(&ImageGeneration{}).Where("user_id = ? AND status IN ?", userId,
		[]string{ImageGenStatusQueued, ImageGenStatusRunning}).Count(&count).Error
	return count, err
}

// CancelQueuedImageGeneration cancels a row that has not been claimed yet;
// a running row cannot be cancelled because the upstream call cannot be
// withdrawn.
func CancelQueuedImageGeneration(id, userId int) error {
	claim := DB.Model(&ImageGeneration{Id: id}).
		Where("user_id = ? AND status = ?", userId, ImageGenStatusQueued).
		Updates(map[string]any{"status": ImageGenStatusCancelled, "updated_time": helper.GetTimestamp()})
	if claim.Error != nil {
		return claim.Error
	}
	if claim.RowsAffected == 0 {
		return errors.New("仅排队中的生成可以取消；已提交上游的请求无法撤回")
	}
	return nil
}

func completeImageGeneration(id int, values map[string]any) error {
	values["updated_time"] = helper.GetTimestamp()
	return DB.Model(&ImageGeneration{Id: id}).Updates(values).Error
}

// CompleteImageGeneration records a fully succeeded generation.
func CompleteImageGeneration(id int, consumeLogId int) error {
	return completeImageGeneration(id, map[string]any{
		"status": ImageGenStatusCompleted, "results": nil,
		"consume_log_id": consumeLogId, "error": "", "save_error": "",
	})
}

// MarkImageGenerationSaveFailed records that the upstream succeeded and was
// charged, but the products could not be persisted; retry-save may proceed.
func MarkImageGenerationSaveFailed(id int, results, saveError string, consumeLogId int) error {
	return completeImageGeneration(id, map[string]any{
		"status": ImageGenStatusSaveFailed, "results": results,
		"consume_log_id": consumeLogId, "save_error": saveError,
	})
}

func RenewImageGenerationLease(ctx context.Context, id int, now time.Time) (bool, error) {
	update := DB.WithContext(ctx).Model(&ImageGeneration{Id: id}).
		Where("status = ? AND lease_expires_at > ?", ImageGenStatusRunning, now.Unix()).
		UpdateColumn("lease_expires_at", now.Add(ImageGenerationLease).Unix())
	return update.RowsAffected == 1, update.Error
}

func StoreImageGenerationResult(ctx context.Context, id int, results string, consumeLogId int) error {
	return updateRunningImageGeneration(ctx, id, map[string]any{"results": results, "consume_log_id": consumeLogId})
}

func FinishImageGeneration(ctx context.Context, id int, status, message string, consumeLogId int) error {
	values := map[string]any{"status": status, "error": message, "consume_log_id": consumeLogId, "lease_expires_at": 0}
	if status == ImageGenStatusSaveFailed {
		values["error"], values["save_error"] = "", message
	}
	if status == ImageGenStatusCompleted {
		values["results"], values["save_error"] = nil, ""
	}
	return updateRunningImageGeneration(ctx, id, values)
}

func updateRunningImageGeneration(ctx context.Context, id int, values map[string]any) error {
	values["updated_time"] = helper.GetTimestamp()
	update := DB.WithContext(ctx).Model(&ImageGeneration{Id: id}).
		Where("status = ?", ImageGenStatusRunning).Updates(values)
	if update.Error == nil && update.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return update.Error
}

// Recover expired claims without replaying an upstream request.
func ReconcileStuckImageGenerations() (int64, error) {
	now := time.Now()
	const recoverable = "CASE WHEN results IS NOT NULL AND results <> '' AND ark_quota = 0 THEN ? ELSE ? END"
	result := DB.Model(&ImageGeneration{}).
		Where("status = ? AND (ark_task_id = ? OR ark_task_id IS NULL)", ImageGenStatusRunning, "").
		// Older rows have no lease. Give an in-flight worker time to finish.
		Where("(lease_expires_at > 0 AND lease_expires_at <= ?) OR (lease_expires_at = 0 AND updated_time <= ?)",
			now.Unix(), now.Add(-10*time.Minute).Unix()).
		Updates(map[string]any{
			"status":           gorm.Expr(recoverable, ImageGenStatusSaveFailed, ImageGenStatusNeedsReconciliation),
			"save_error":       gorm.Expr(recoverable, "保存未完成，可以重试保存", ""),
			"error":            gorm.Expr(recoverable, "", "上一次生成结果待核对"),
			"updated_time":     now.Unix(),
			"lease_expires_at": 0,
		})
	return result.RowsAffected, result.Error
}

func CreateImageAsset(asset *ImageAsset) error {
	asset.CreatedTime = helper.GetTimestamp()
	return DB.Create(asset).Error
}

func GetRunImageAssetSlots(runId, userId int) (map[int]bool, error) {
	var assets []*ImageAsset
	if err := DB.Where("run_id = ? AND user_id = ?", runId, userId).Find(&assets).Error; err != nil {
		return nil, err
	}
	slots := make(map[int]bool, len(assets))
	for _, asset := range assets {
		slots[asset.Slot] = true
	}
	return slots, nil
}

// SaveImageAssetPayload persists one product's bytes into the media
// directory: the row is created first so the file name can carry its id,
// and a failed write removes the row again instead of leaving a phantom.
func SaveImageAssetPayload(userId, runId, slot int, payload []byte) (*ImageAsset, error) {
	asset := &ImageAsset{
		UserId: userId, RunId: runId, Slot: slot,
		Mime: http.DetectContentType(payload),
		Size: int64(len(payload)),
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(asset).Error; err != nil {
			return err
		}
		dir := imageAssetRoot()
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		path := filepath.Join(dir, fmt.Sprintf("%d_%d", userId, asset.Id))
		if err := os.WriteFile(path, payload, 0600); err != nil {
			return err
		}
		asset.Path = path
		return tx.Model(asset).Update("path", asset.Path).Error
	})
	if err != nil {
		return nil, err
	}
	return asset, nil
}

func imageAssetRoot() string {
	return filepath.Join("data", "image-assets")
}

// ReadImageAssetPayload loads one product's bytes for owner-checked serving.
func ReadImageAssetPayload(asset *ImageAsset) ([]byte, error) {
	return os.ReadFile(asset.Path)
}

func GetImageAsset(id, userId int) (*ImageAsset, error) {
	var asset ImageAsset
	if err := DB.Where("id = ? AND user_id = ?", id, userId).First(&asset).Error; err != nil {
		return nil, err
	}
	return &asset, nil
}

func GetRunImageAssets(runId, userId int) ([]*ImageAsset, error) {
	var assets []*ImageAsset
	err := DB.Where("run_id = ? AND user_id = ?", runId, userId).Order("id asc").Find(&assets).Error
	return assets, err
}

// GetImageAssetsForRuns groups owned products for the generation list.
func GetImageAssetsForRuns(userId int, runIDs []int) (map[int][]*ImageAsset, error) {
	grouped := make(map[int][]*ImageAsset)
	if len(runIDs) == 0 {
		return grouped, nil
	}
	var assets []*ImageAsset
	err := DB.Where("user_id = ? AND run_id IN ?", userId, runIDs).
		Order("slot asc").Find(&assets).Error
	for _, asset := range assets {
		grouped[asset.RunId] = append(grouped[asset.RunId], asset)
	}
	return grouped, err
}

// DeleteCompletedImageAsset removes a product whose run no longer needs
// save retries. The run and its billing history remain available.
func DeleteCompletedImageAsset(id, userId int) error {
	imageThumbnailLock.Lock()
	defer imageThumbnailLock.Unlock()
	return DB.Transaction(func(tx *gorm.DB) error {
		var asset ImageAsset
		if err := tx.Where("id = ? AND user_id = ?", id, userId).First(&asset).Error; err != nil {
			return err
		}
		var run ImageGeneration
		if err := tx.Select("id", "status").Where("id = ? AND user_id = ?", asset.RunId, userId).First(&run).Error; err != nil {
			return err
		}
		if run.Status != ImageGenStatusCompleted {
			return errors.New("请先完成图片保存")
		}
		if err := os.Remove(asset.Path + ".thumb.jpg"); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Remove(asset.Path); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := tx.Model(&run).Update("results", nil).Error; err != nil {
			return err
		}
		return tx.Delete(&asset).Error
	})
}

// GetImageAssetPage returns newest owned products before an optional cursor.
func GetImageAssetPage(userID, beforeID, limit int) ([]*ImageAsset, error) {
	var assets []*ImageAsset
	query := DB.Where("user_id = ?", userID)
	if beforeID > 0 {
		query = query.Where("id < ?", beforeID)
	}
	err := query.Order("id desc").Limit(limit).Find(&assets).Error
	return assets, err
}

// GetUserImageAssets lists the most recent products for the gallery, newest
// first.
func GetUserImageAssets(userId int, limit int) ([]*ImageAsset, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	var assets []*ImageAsset
	err := DB.Where("user_id = ?", userId).Order("id desc").Limit(limit).Find(&assets).Error
	return assets, err
}
