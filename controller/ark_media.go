package controller

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/channeltype"
)

var arkImageSizes = []string{"2048x2048", "2816x1584", "1584x2816"}
var arkVideoRatios = []string{"16:9", "9:16"}

const arkVideoResolution = "720p"
const arkVideoTasks = "/contents/generations/tasks"

func arkImageName(name string) bool { return strings.HasPrefix(name, "doubao-seedream-") }
func arkVideoName(name string) bool { return strings.HasPrefix(name, "doubao-seedance-") }

func validateArkMedia(req imageCreateRequest) bool {
	if req.N != 1 || len(req.Prompt) > 4096 {
		return false
	}
	if arkVideoName(req.Model) {
		return req.VideoDuration >= 5 && req.VideoDuration <= 8 && req.Quality == arkVideoResolution &&
			slices.Contains(arkVideoRatios, req.Size)
	}
	return req.VideoDuration == 0 && req.Quality == "" && slices.Contains(arkImageSizes, req.Size)
}

type arkMediaResult struct {
	ID      string            `json:"id"`
	Status  string            `json:"status"`
	Data    []imageResultItem `json:"data"`
	Content struct {
		VideoURL string `json:"video_url"`
	} `json:"content"`
}

func arkMediaRequest(ctx context.Context, channel *model.Channel, method, path string, data map[string]any) (arkMediaResult, int, error) {
	var result arkMediaResult
	var input any
	if data != nil {
		input = data
	}
	response, err := mediaJSONRequest(ctx, method, channeltype.BaseURL(channeltype.VolcengineArk), path, input, mediaBearer(channel.Key))
	if err != nil {
		return result, 0, err
	}
	err = decodeMediaJSON(response, mediaJobResponseLimit, &result)
	return result, response.StatusCode, err
}

func submitArkMedia(ctx context.Context, gen *model.ImageGeneration, channel *model.Channel, ref, upstreamModel string) (arkMediaResult, int, error) {
	path := "/images/generations"
	var body map[string]any
	if gen.VideoDuration > 0 {
		if !arkVideoName(gen.Model) {
			return arkMediaResult{}, http.StatusBadRequest, errors.New("invalid Ark video model")
		}
		content := []map[string]any{{"type": "text", "text": gen.Prompt}}
		if ref != "" {
			content = append(content, map[string]any{"type": "image_url", "role": "first_frame", "image_url": map[string]string{"url": ref}})
		}
		path = arkVideoTasks
		body = map[string]any{"model": upstreamModel, "content": content, "duration": gen.VideoDuration,
			"resolution": gen.Quality, "ratio": gen.Size, "watermark": true}
	} else {
		if !arkImageName(gen.Model) || !slices.Contains(arkImageSizes, gen.Size) || gen.N != 1 {
			return arkMediaResult{}, http.StatusBadRequest, errors.New("invalid Ark image settings")
		}
		body = map[string]any{"model": upstreamModel, "prompt": gen.Prompt, "size": gen.Size, "response_format": "url", "watermark": true}
		if ref != "" {
			body["image"] = ref
		}
	}
	return arkMediaRequest(ctx, channel, http.MethodPost, path, body)
}
