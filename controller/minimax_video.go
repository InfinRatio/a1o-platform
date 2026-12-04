package controller

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/infinmalum/a1o-platform/model"
	"github.com/infinmalum/a1o-platform/relay/channeltype"
)

const miniMaxVideoModel = "MiniMax-H3"

func miniMaxVideoName(name string) bool { return strings.EqualFold(name, miniMaxVideoModel) }

type providerVideoStatus struct {
	State string
	URL   string
}

type miniMaxVideoResult struct {
	TaskID string `json:"task_id"`
	Task   struct {
		ID      string
		Status  string
		Content struct{ URL string }
	}
	Base struct {
		Code int `json:"status_code"`
	} `json:"base_resp"`
}

func miniMaxVideoRequest(ctx context.Context, channel *model.Channel, method, path string, body mediaFields) (miniMaxVideoResult, int, error) {
	var result miniMaxVideoResult
	base := channel.GetBaseURL()
	if base == "" {
		base = channeltype.BaseURL(channeltype.MiniMaxMedia)
	}
	response, err := mediaJSONRequest(ctx, method, base, path, body, mediaBearer(channel.Key))
	if err != nil {
		return result, 0, err
	}
	err = decodeMediaJSON(response, mediaJobResponseLimit, &result)
	if err == nil && result.Base.Code != 0 {
		err = errors.New("MiniMax video request failed")
	}
	return result, response.StatusCode, err
}

func submitMiniMaxVideo(ctx context.Context, gen *model.ImageGeneration, channel *model.Channel, ref, modelName string) (string, int, error) {
	if !miniMaxVideoName(modelName) {
		return "", http.StatusBadRequest, errors.New("MiniMax channel must map to MiniMax-H3")
	}
	content := []mediaFields{{"type": "text", "text": gen.Prompt}}
	if ref != "" {
		content = append(content, mediaFields{"type": "image_url", "role": "first_frame", "image_url": mediaFields{"url": ref}})
	}
	input := mediaFields{"model": modelName, "content": content, "duration": gen.VideoDuration, "resolution": gen.Quality, "ratio": gen.Size}
	if ref != "" {
		delete(input, "ratio")
	}
	result, status, err := miniMaxVideoRequest(ctx, channel, http.MethodPost, "/v2/video_generation", input)
	return result.TaskID, status, err
}
