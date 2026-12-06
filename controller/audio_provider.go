package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/InfinRatio/a1o-platform/common"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	billingratio "github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/InfinRatio/a1o-platform/relay/channeltype"
	"github.com/InfinRatio/a1o-platform/relay/ginmeta"
	"github.com/InfinRatio/a1o-platform/relay/lifecycle"
	"github.com/InfinRatio/a1o-platform/relay/native"
	"github.com/gin-gonic/gin"
)

const providerAudioLimit = 16 << 20

type providerSpeechInput struct {
	Model  string `json:"model"`
	Input  string `json:"input"`
	Voice  string `json:"voice"`
	Format string `json:"response_format"`
}

type providerRecording struct {
	File     []byte
	Name     string
	MIME     string
	Language string
	Format   string
}

func audioProviderBase(ch lifecycle.Channel) string {
	if ch.BaseURL != "" {
		return strings.TrimRight(ch.BaseURL, "/")
	}
	return channeltype.BaseURL(ch.Type)
}

func readProviderRecording(body []byte, contentType string) (providerRecording, error) {
	var recording providerRecording
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return recording, errors.New("multipart audio file is required")
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return recording, err
		}
		switch part.FormName() {
		case "file":
			if recording.File != nil {
				return recording, errors.New("only one audio file is supported")
			}
			recording.File, err = readMediaBody(part, providerAudioLimit)
			recording.Name = part.FileName()
			recording.MIME = mime.TypeByExtension(strings.ToLower(filepath.Ext(recording.Name)))
			if ext := strings.ToLower(filepath.Ext(recording.Name)); ext == ".wav" || ext == ".flac" || ext == ".m4a" || ext == ".aac" || ext == ".ogg" || ext == ".opus" {
				recording.MIME = "audio/" + ext[1:]
			}
			if i := strings.Index(recording.MIME, ";"); i >= 0 {
				recording.MIME = recording.MIME[:i]
			}
			if !strings.HasPrefix(recording.MIME, "audio/") && recording.MIME != "video/mp4" && recording.MIME != "video/webm" {
				return recording, errors.New("unsupported audio file type")
			}
		case "language", "response_format", "stream":
			var data []byte
			data, err = readMediaBody(part, 128)
			switch part.FormName() {
			case "language":
				recording.Language = string(data)
			case "response_format":
				recording.Format = string(data)
			case "stream":
				if string(data) == "true" {
					return recording, errors.New("streaming is unavailable on this audio channel")
				}
			}
		}
		if err != nil {
			return recording, err
		}
	}
	if len(recording.File) == 0 || (recording.Format != "" && recording.Format != "json" && recording.Format != "text") {
		return recording, errors.New("provide an audio file and select json or text output")
	}
	return recording, nil
}

func convertedAudioResponse(data []byte, contentType string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(bytes.NewReader(data))}
}

func relayProviderAudio(c *gin.Context, protocol native.Protocol) {
	metadata := ginmeta.Get(c)
	body, err := common.GetRequestBody(c)
	if err != nil || len(body) > providerAudioLimit+(64<<10) {
		writeNativeError(c, protocol, http.StatusBadRequest, errors.New("invalid or oversized audio request"))
		return
	}
	name := c.GetString(ctxkey.RequestModel)
	mapped := mappedModelOf(metadata, name)
	request := lifecycle.Request{Protocol: protocol, Model: name,
		Channel:   lifecycle.Channel{ID: metadata.ChannelId, Type: metadata.ChannelType, BaseURL: metadata.BaseURL, APIKey: metadata.APIKey, ModelMapping: metadata.ModelMapping},
		Principal: lifecycle.Principal{UserID: metadata.UserId, Group: metadata.Group, TokenID: metadata.TokenId, TokenName: metadata.TokenName, SpecificChannel: true},
	}
	price, err := billingratio.GetModelRatio(mapped)
	if err != nil {
		writeNativeError(c, protocol, http.StatusForbidden, err)
		return
	}
	price *= billingratio.GetGroupRatio(metadata.Group)
	var speech providerSpeechInput
	var recording providerRecording
	switch protocol {
	case native.OpenAIAudioSpeech:
		if json.Unmarshal(body, &speech) != nil || name == "" || strings.TrimSpace(speech.Input) == "" || len(speech.Input) > 4096 || len(speech.Voice) > 128 {
			writeNativeError(c, protocol, http.StatusBadRequest, errors.New("provide text up to 4096 bytes and a valid voice"))
			return
		}
		if speech.Format == "" {
			speech.Format = "mp3"
			if metadata.ChannelType == channeltype.GoogleAudio {
				speech.Format = "wav"
			}
		}
		if (speech.Format != "mp3" && speech.Format != "wav") || (metadata.ChannelType == channeltype.GoogleAudio && speech.Format != "wav") {
			writeNativeError(c, protocol, http.StatusBadRequest, errors.New("unsupported speech output format for this channel"))
			return
		}
		request.FixedQuota = max(1, int64(float64(len(speech.Input))*price))
		request.FixedPromptTokens = true
	case native.OpenAIAudioTranscriptions, native.OpenAIAudioTranslations:
		if protocol == native.OpenAIAudioTranslations && metadata.ChannelType != channeltype.GoogleAudio {
			writeNativeError(c, protocol, http.StatusBadRequest, errors.New("recording translation is unavailable on this channel"))
			return
		}
		recording, err = readProviderRecording(body, c.GetHeader("Content-Type"))
		if err != nil {
			writeNativeError(c, protocol, http.StatusBadRequest, err)
			return
		}
		if recording.Format == "" {
			recording.Format = "json"
		}
		request.FixedQuota = max(1, int64(float64(config.PreConsumedQuota)*price))
		chargeTranscript := audioResponseCharge(recording.Format, mapped)
		request.ResponseCharge = func(header http.Header, payload []byte) (int64, int64, error) {
			_, tokens, err := chargeTranscript(header, payload)
			return max(1, int64(float64(tokens)*price)), tokens, err
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	failure := lifecycle.ForwardFixedAdapter(ctx, c.Writer, request, func(ch lifecycle.Channel, model string) lifecycle.AdapterResult {
		var data []byte
		var contentType string
		if protocol == native.OpenAIAudioSpeech {
			data, err = synthesizeProviderAudio(ctx, ch, model, metadata.UserId, speech)
			contentType = "audio/mpeg"
			if speech.Format == "wav" {
				contentType = "audio/wav"
			}
		} else {
			var transcript string
			transcript, err = transcribeProviderAudio(ctx, ch, model, metadata.UserId, recording, protocol == native.OpenAIAudioTranslations)
			if recording.Format == "text" {
				data, contentType = []byte(transcript), "text/plain; charset=utf-8"
			} else {
				data, _ = json.Marshal(map[string]string{"text": transcript})
				contentType = "application/json"
			}
		}
		if err != nil {
			return lifecycle.AdapterResult{Err: &lifecycle.HTTPError{Status: http.StatusBadGateway, Message: "audio provider could not complete the request"}}
		}
		return lifecycle.AdapterResult{Response: convertedAudioResponse(data, contentType)}
	})
	if failure != nil {
		writeNativeError(c, protocol, failure.Status, errors.New(failure.Message))
	}
}
