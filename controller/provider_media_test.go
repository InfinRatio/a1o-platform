package controller

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/InfinRatio/a1o-platform/common/client"
	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	"github.com/InfinRatio/a1o-platform/middleware"
	"github.com/InfinRatio/a1o-platform/model"
	billingratio "github.com/InfinRatio/a1o-platform/relay/billing/ratio"
	"github.com/InfinRatio/a1o-platform/relay/channeltype"
	"github.com/InfinRatio/a1o-platform/relay/lifecycle"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProviderAudioWire(t *testing.T) {
	old, oldDownload := client.HTTPClient, studioMediaDownloadClient
	t.Cleanup(func() { client.HTTPClient, studioMediaDownloadClient = old, oldDownload })
	wav := []byte("RIFF\x04\x00\x00\x00WAVE")
	studioMediaDownloadClient = &http.Client{Transport: mediaTestTransport(func(req *http.Request) (*http.Response, error) {
		require.Empty(t, req.Header.Get("Authorization"))
		return convertedAudioResponse(wav, "audio/wav"), nil
	})}
	type fixture struct {
		kind                                                           int
		speechPath, speechResult, asrPath, asrResult, credentialHeader string
	}
	tests := map[string]fixture{
		"Google":     {channeltype.GoogleAudio, "/v1beta/interactions", `{"steps":[{"type":"model_output","content":[{"type":"audio","data":"` + base64.StdEncoding.EncodeToString(wav) + `"}]}]}`, "/v1beta/models/model:generateContent", `{"candidates":[{"content":{"parts":[{"text":"sample transcript"}]}}]}`, "X-Goog-Api-Key"},
		"DashScope":  {channeltype.DashScopeAudio, "/api/v1/services/audio/tts/SpeechSynthesizer", `{"output":{"audio":{"url":"https://assets.example/speech.wav"}}}`, "/api/v1/services/aigc/multimodal-generation/generation", `{"output":{"sentence":{"text":"sample transcript"}}}`, "Authorization"},
		"Doubao":     {channeltype.DoubaoAudio, "/api/v3/tts/unidirectional", `{"code":0,"data":"` + base64.StdEncoding.EncodeToString(wav) + `"}{"code":20000000}`, "/api/v3/auc/bigmodel/recognize/flash", `{"result":{"text":"sample transcript"}}`, "X-Api-Key"},
		"MiniMax":    {channeltype.MiniMaxMedia, "/v1/t2a_v2", `{"data":{"audio":"524946460400000057415645"},"base_resp":{"status_code":0}}`, "/v1/speech_to_text", `{"text":"sample transcript"}`, "Authorization"},
		"ElevenLabs": {channeltype.ElevenLabsAudio, "/v1/text-to-speech/voice-test", string(wav), "/v1/speech-to-text", `{"text":"sample transcript"}`, "Xi-Api-Key"},
	}
	for name, fixture := range tests {
		t.Run(name, func(t *testing.T) {
			client.HTTPClient = &http.Client{Transport: mediaTestTransport(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "provider.example", req.URL.Host)
				require.Contains(t, req.Header.Get(fixture.credentialHeader), "provider-key")
				require.Empty(t, req.Header.Get("Cookie"))
				body, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				var result string
				switch req.URL.Path {
				case fixture.speechPath:
					require.Contains(t, string(body), "say hello")
					result = fixture.speechResult
				case fixture.asrPath:
					if fixture.kind == channeltype.MiniMaxMedia {
						require.Equal(t, "en", req.Header.Get("Language"))
						require.Contains(t, string(body), "sample.wav")
					}
					result = fixture.asrResult
				default:
					t.Fatalf("unexpected path %s", req.URL.Path)
				}
				response := convertedAudioResponse([]byte(result), "application/json")
				response.Header.Set("X-Api-Status-Code", "20000000")
				return response, nil
			})}
			ch := lifecycle.Channel{Type: fixture.kind, BaseURL: "https://provider.example", APIKey: "provider-key"}
			audio, err := synthesizeProviderAudio(t.Context(), ch, "model", 12, providerSpeechInput{Input: "say hello", Voice: "voice-test", Format: "wav"})
			require.NoError(t, err)
			require.Equal(t, wav, audio)
			transcript, err := transcribeProviderAudio(t.Context(), ch, "model", 12,
				providerRecording{File: wav, Name: "sample.wav", MIME: "audio/wav", Language: "en"}, false)
			require.NoError(t, err)
			require.Equal(t, "sample transcript", transcript)
		})
	}
}

func TestMiniMaxVideoJobResumesAndSettlesOnce(t *testing.T) {
	t.Chdir(t.TempDir())
	db := setupChannelTypeTest(t)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.ImageGeneration{}, &model.ImageAsset{}, &model.ChatFile{}, &model.Log{}))
	user := model.User{Username: "video-owner", Group: "default", Status: model.UserStatusEnabled, Quota: 1000}
	require.NoError(t, db.Create(&user).Error)
	t.Setenv("MINIMAX_VIDEO_PRICES", `{"MiniMax-H3:768P":10,"MiniMax-H3:2K":20}`)
	channel := model.Channel{Type: channeltype.MiniMaxMedia, Status: model.ChannelStatusEnabled,
		Group: "default", Models: miniMaxVideoModel, Key: "minimax-key", Name: "MiniMax"}
	require.NoError(t, channel.Insert())
	old, oldDownload := client.HTTPClient, studioMediaDownloadClient
	t.Cleanup(func() { client.HTTPClient, studioMediaDownloadClient = old, oldDownload })
	var submissions, queries int
	client.HTTPClient = &http.Client{Transport: mediaTestTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "Bearer minimax-key", req.Header.Get("Authorization"))
		switch req.URL.Path {
		case "/v2/video_generation":
			submissions++
			var payload mediaFields
			require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
			require.Equal(t, "2K", payload["resolution"])
			require.Equal(t, "9:16", payload["ratio"])
			return convertedAudioResponse([]byte(`{"task_id":"minimax-123"}`), "application/json"), nil
		case "/v2/query/video_generation/minimax-123":
			queries++
			return convertedAudioResponse([]byte(`{"task":{"id":"minimax-123","status":"succeeded","content":{"url":"https://assets.example/clip.mp4"}}}`), "application/json"), nil
		default:
			t.Fatalf("unexpected MiniMax request %s", req.URL)
			return nil, nil
		}
	})}
	mp4 := append([]byte{0, 0, 0, 20}, []byte("ftypmp42\x00\x00\x00\x00mp42")...)
	studioMediaDownloadClient = &http.Client{Transport: mediaTestTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "/clip.mp4", req.URL.Path)
		require.Empty(t, req.Header.Get("Authorization"))
		return convertedAudioResponse(mp4, "video/mp4"), nil
	})}
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set(ctxkey.Id, user.Id) })
	engine.GET("/meta", GetImageMeta)
	engine.POST("/generate", CreateImageGeneration)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/meta", nil))
	require.Contains(t, recorder.Body.String(), `"MiniMax-H3":{"min_duration":4,"max_duration":15,"resolutions":["768P","2K"],"reference":true,"reference_sets_ratio":true}`)
	req := httptest.NewRequest(http.MethodPost, "/generate", strings.NewReader(
		`{"model":"MiniMax-H3","prompt":"A sunrise","size":"9:16","quality":"2K","video_duration":6,"idempotency_key":"minimax-test"}`))
	req.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	require.Contains(t, recorder.Body.String(), `"success":true`)
	gen, err := model.ClaimQueuedImageGeneration()
	require.NoError(t, err)
	require.NotNil(t, gen)
	executeImageGeneration(t.Context(), gen)
	stored, err := model.GetImageGeneration(gen.Id, user.Id)
	require.NoError(t, err)
	require.Equal(t, "minimax-123", stored.MediaTaskID)
	require.EqualValues(t, 120, stored.MediaQuota)
	poll, err := model.ClaimProviderVideoPoll()
	require.NoError(t, err)
	require.NotNil(t, poll)
	pollProviderVideo(t.Context(), poll)
	pollProviderVideo(t.Context(), poll)
	stored, err = model.GetImageGeneration(gen.Id, user.Id)
	require.NoError(t, err)
	require.Equal(t, model.ImageGenStatusCompleted, stored.Status)
	quota, err := model.GetUserQuota(user.Id)
	require.NoError(t, err)
	require.EqualValues(t, 880, quota)
	require.Equal(t, 1, submissions)
	require.Equal(t, 1, queries)
	assets, err := model.GetRunImageAssets(stored.Id, user.Id)
	require.NoError(t, err)
	require.Len(t, assets, 1)
	data, err := model.ReadImageAssetPayload(assets[0])
	require.NoError(t, err)
	require.True(t, bytes.Equal(mp4, data))
}

func TestProviderAudioGatewaySelectsCompatibleChannelAndCharges(t *testing.T) {
	db := setupChannelTypeTest(t)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Log{}))
	user := model.User{Username: "speech-user", Group: "default", Status: model.UserStatusEnabled, Quota: 10000}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "speech-user-token", Name: "speech", Status: model.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 10000}
	require.NoError(t, db.Create(&token).Error)
	previous := billingratio.ModelRatio2JSONString()
	t.Cleanup(func() { require.NoError(t, billingratio.UpdateModelRatioByJSONString(previous)) })
	require.NoError(t, billingratio.UpdateModelRatioByJSONString(`{"speech-alias":2,"eleven_v4":2}`))
	high := int64(10)
	mapping := `{"speech-alias":"eleven_v4"}`
	chatChannel := model.Channel{Type: channeltype.Gemini, Name: "chat channel", Priority: &high,
		Group: "default", Models: "speech-alias", Status: model.ChannelStatusEnabled, Key: "chat-key"}
	speechChannel := model.Channel{Type: channeltype.ElevenLabsAudio, Name: "audio channel", ModelMapping: &mapping,
		Group: "default", Models: "speech-alias", Status: model.ChannelStatusEnabled, Key: "speech-key"}
	require.NoError(t, chatChannel.Insert())
	require.NoError(t, speechChannel.Insert())
	previousClient := client.HTTPClient
	t.Cleanup(func() { client.HTTPClient = previousClient })
	var fail bool
	client.HTTPClient = &http.Client{Transport: mediaTestTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "api.elevenlabs.io", req.URL.Host)
		require.Equal(t, "/v1/text-to-speech/custom-voice", req.URL.Path)
		require.Equal(t, "speech-key", req.Header.Get("Xi-Api-Key"))
		var payload mediaFields
		require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
		require.Equal(t, "eleven_v4", payload["model_id"])
		if fail {
			return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader("provider unavailable"))}, nil
		}
		return convertedAudioResponse([]byte("ID3example"), "audio/mpeg"), nil
	})}
	engine := gin.New()
	engine.POST("/v1/audio/speech", middleware.TokenAuth(), middleware.Distribute(), RelayAudio)
	send := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(
			`{"model":"speech-alias","input":"hello","voice":"custom-voice"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer sk-"+token.Key)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, req)
		return response
	}
	response := send()
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "audio/mpeg", response.Header().Get("Content-Type"))
	require.Equal(t, "ID3example", response.Body.String())
	fail = true
	response = send()
	require.Equal(t, http.StatusBadGateway, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "provider unavailable")
	quota, err := model.GetUserQuota(user.Id)
	require.NoError(t, err)
	require.EqualValues(t, 9990, quota)
	require.NoError(t, db.First(&token, token.Id).Error)
	require.EqualValues(t, 9990, token.RemainQuota)
	var logs []model.Log
	require.NoError(t, db.Where("type = ?", model.LogTypeConsume).Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, speechChannel.Id, logs[0].ChannelId)
	require.EqualValues(t, 10, logs[0].Quota)
}
