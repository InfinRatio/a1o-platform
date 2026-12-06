package controller

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"time"

	"github.com/InfinRatio/a1o-platform/common/client"
	"github.com/InfinRatio/a1o-platform/common/logger"
	"github.com/InfinRatio/a1o-platform/model"
	billingratio "github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/InfinRatio/a1o-platform/relay/channeltype"
	"github.com/InfinRatio/a1o-platform/relay/lifecycle"
)

const providerMaxVideoBytes = 64 << 20
const mediaJobResponseLimit = 1 << 20

var studioMediaDownloadClient = client.NewPublicContentClient()
var providerTaskID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func selectProviderMedia(name, group, resolution string, quantity int) (*model.Channel, int64, error) {
	kind, env, priceKey := channeltype.VolcengineArk, "ARK_MEDIA_PRICES", name
	if miniMaxVideoName(name) {
		kind, env, priceKey = channeltype.MiniMaxMedia, "MINIMAX_VIDEO_PRICES", name+":"+resolution
	}
	channel, selectionErr := lifecycle.SelectChannel(lifecycle.Selection{
		Group: group, Model: name, Type: kind, Source: model.ChannelSourceAPIOnly,
	})
	if selectionErr != nil {
		return nil, 0, errors.New(selectionErr.Message)
	}
	price, err := providerMediaPrice(env, priceKey, group, quantity)
	return channel, price, err
}

func providerMediaPrice(env, key, group string, quantity int) (int64, error) {
	var prices map[string]int64
	raw := os.Getenv(env)
	if len(raw) > 32768 || json.Unmarshal([]byte(raw), &prices) != nil || prices[key] <= 0 {
		return 0, fmt.Errorf("configure a positive price for %s in %s", key, env)
	}
	total := math.Ceil(float64(prices[key]) * float64(quantity) * billingratio.GetGroupRatio(group))
	if total < 1 || total >= 1_000_000_000_000 || math.IsNaN(total) {
		return 0, errors.New("invalid media quota")
	}
	return int64(total), nil
}

func providerMediaReference(gen *model.ImageGeneration) (string, error) {
	payload, err := imageReferencePayload(gen.UserId, gen.ReferenceAssetId, gen.ReferenceFileId)
	if err != nil || len(payload) == 0 {
		return "", err
	}
	mime := http.DetectContentType(payload)
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		return "", errors.New("invalid reference MIME type")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(payload), nil
}

func startProviderMedia(ctx context.Context, gen *model.ImageGeneration) error {
	group, err := model.CacheGetUserGroup(gen.UserId)
	if err != nil {
		return err
	}
	channel, quota, err := selectProviderMedia(gen.Model, group, gen.Quality, max(1, gen.VideoDuration))
	if err != nil {
		return err
	}
	ref, err := providerMediaReference(gen)
	if err != nil {
		return err
	}
	upstreamModel := channel.GetModelMapping()[gen.Model]
	if upstreamModel == "" {
		upstreamModel = gen.Model
	}
	if err := model.ReserveProviderMedia(ctx, gen, channel.Id, quota); err != nil {
		return err
	}
	refreshMediaQuota(gen)
	requestCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if channel.Type == channeltype.MiniMaxMedia {
		task, status, err := submitMiniMaxVideo(requestCtx, gen, channel, ref, upstreamModel)
		return recordProviderVideoSubmission(gen, task, status, err)
	}
	result, status, err := submitArkMedia(requestCtx, gen, channel, ref, upstreamModel)
	if gen.VideoDuration > 0 {
		return recordProviderVideoSubmission(gen, result.ID, status, err)
	}
	if err != nil {
		return providerSubmissionFailure(gen, status, err)
	}
	// Save the provider result before consuming the reservation. Retrying a
	// failed save can reuse this response without a second generation.
	if len(result.Data) != 1 || result.Data[0].URL == "" {
		return providerMediaUncertain(gen, errors.New("Ark did not return one image URL"))
	}
	if err := persistImageProducts(ctx, gen, result.Data); err != nil {
		raw, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			return providerMediaUncertain(gen, marshalErr)
		}
		saved := string(raw)
		return settleProviderMedia(gen, model.ImageGenStatusSaveFailed, err.Error(), &saved)
	}
	return finishProviderMedia(gen, true, "")
}

func recordProviderVideoSubmission(gen *model.ImageGeneration, task string, status int, err error) error {
	if err != nil {
		return providerSubmissionFailure(gen, status, err)
	}
	if !providerTaskID.MatchString(task) {
		return providerMediaUncertain(gen, errors.New("video provider did not return a valid task ID"))
	}
	if err := retryImageWrite(func(ctx context.Context) error {
		return model.StoreProviderVideoTask(ctx, gen.Id, task)
	}); err != nil {
		return providerMediaUncertain(gen, err)
	}
	return nil
}

func providerSubmissionFailure(gen *model.ImageGeneration, status int, err error) error {
	if status >= 400 && status < 500 && status != http.StatusRequestTimeout {
		return finishProviderMedia(gen, false, "Provider rejected the generation request")
	}
	return providerMediaUncertain(gen, err)
}

func pollProviderVideo(ctx context.Context, gen *model.ImageGeneration) {
	if err := checkProviderVideo(ctx, gen); err != nil {
		logger.Error(ctx, fmt.Sprintf("provider video %d: %v", gen.Id, err))
		if time.Since(time.Unix(gen.CreatedTime, 0)) > 48*time.Hour {
			if writeErr := providerMediaUncertain(gen, err); writeErr != nil {
				logger.Errorf(ctx, "provider video %d: persist reconciliation state: %v", gen.Id, writeErr)
			}
			return
		}
		if err := model.ScheduleProviderVideoPoll(gen, 30*time.Second); err != nil {
			logger.Error(ctx, "reschedule provider video: "+err.Error())
		}
	}
}

func checkProviderVideo(ctx context.Context, gen *model.ImageGeneration) error {
	slots, err := model.GetRunImageAssetSlots(gen.Id, gen.UserId)
	if err != nil {
		return err
	}
	if slots[0] {
		return finishProviderMedia(gen, true, "")
	}
	channel, err := model.GetChannelById(gen.MediaChannelID, true)
	if err != nil {
		return errors.New("original video channel unavailable")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := queryProviderVideo(queryCtx, channel, gen.MediaTaskID)
	if err != nil {
		return err
	}
	switch result.State {
	case "queued", "running", "preparing", "processing", "queueing":
		return model.ScheduleProviderVideoPoll(gen, 15*time.Second)
	case "failed", "expired", "cancelled", "canceled":
		return finishProviderMedia(gen, false, "Video generation "+result.State)
	case "succeeded":
		if err := downloadProviderVideo(ctx, gen, result.URL); err != nil {
			return err
		}
		return finishProviderMedia(gen, true, "")
	default:
		return errors.New("unknown provider video state")
	}
}

func downloadProviderVideo(ctx context.Context, gen *model.ImageGeneration, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || req.URL.Scheme != "https" {
		return errors.New("invalid provider video URL")
	}
	response, err := studioMediaDownloadClient.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > providerMaxVideoBytes {
		return fmt.Errorf("provider video download unavailable (HTTP %d, %d bytes)", response.StatusCode, response.ContentLength)
	}
	return model.SaveProviderVideoAsset(gen, response.Body, providerMaxVideoBytes)
}

func finishProviderMedia(gen *model.ImageGeneration, completed bool, message string) error {
	status := model.ImageGenStatusFailed
	if completed {
		status = model.ImageGenStatusCompleted
	}
	return settleProviderMedia(gen, status, message, nil)
}

func settleProviderMedia(gen *model.ImageGeneration, status, message string, results *string) error {
	var finished bool
	err := retryImageWrite(func(ctx context.Context) error {
		var err error
		finished, err = model.FinishProviderMedia(ctx, gen, status, message, results)
		return err
	})
	if err == nil && finished {
		refreshMediaQuota(gen)
		if status != model.ImageGenStatusFailed {
			model.RecordConsumeLog(context.Background(), &model.Log{UserId: gen.UserId, ModelName: gen.Model, ChannelId: gen.MediaChannelID,
				Quota: int(gen.MediaQuota), TokenName: model.ChatTokenName, Content: "Studio media generation"})
		}
	}
	return err
}

func refreshMediaQuota(gen *model.ImageGeneration) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := model.CacheRefreshUserQuota(ctx, gen.UserId); err != nil {
		logger.Error(ctx, "refresh provider media quota: "+err.Error())
	}
}

func providerMediaUncertain(gen *model.ImageGeneration, reason error) error {
	logger.SysError(fmt.Sprintf("provider media %d needs reconciliation: %v", gen.Id, reason))
	return retryImageWrite(func(ctx context.Context) error {
		return model.MarkProviderMediaUncertain(ctx, gen.Id)
	})
}

func queryProviderVideo(ctx context.Context, channel *model.Channel, taskID string) (providerVideoStatus, error) {
	switch channel.Type {
	case channeltype.MiniMaxMedia:
		result, _, err := miniMaxVideoRequest(ctx, channel, http.MethodGet, "/v2/query/video_generation/"+url.PathEscape(taskID), nil)
		if err != nil {
			return providerVideoStatus{}, err
		}
		if result.Task.ID != taskID {
			return providerVideoStatus{}, errors.New("MiniMax returned a different task")
		}
		return providerVideoStatus{State: result.Task.Status, URL: result.Task.Content.URL}, nil
	case channeltype.VolcengineArk:
		result, _, err := arkMediaRequest(ctx, channel, http.MethodGet, arkVideoTasks+"/"+url.PathEscape(taskID), nil)
		if err != nil {
			return providerVideoStatus{}, err
		}
		if result.ID != taskID {
			return providerVideoStatus{}, errors.New("Ark returned a different task")
		}
		return providerVideoStatus{State: result.Status, URL: result.Content.VideoURL}, nil
	}
	return providerVideoStatus{}, errors.New("original video channel unavailable")
}
