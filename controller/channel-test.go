package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/infinmalum/a1o-platform/common/client"
	"github.com/infinmalum/a1o-platform/common/config"
	"github.com/infinmalum/a1o-platform/common/helper"
	"github.com/infinmalum/a1o-platform/common/logger"
	"github.com/infinmalum/a1o-platform/common/message"
	"github.com/infinmalum/a1o-platform/model"
	"github.com/infinmalum/a1o-platform/monitor"
	"github.com/infinmalum/a1o-platform/relay"
	"github.com/infinmalum/a1o-platform/relay/adaptor"
	"github.com/infinmalum/a1o-platform/relay/adaptor/openai"
	"github.com/infinmalum/a1o-platform/relay/bridge"
	"github.com/infinmalum/a1o-platform/relay/channeltype"
	relaycontroller "github.com/infinmalum/a1o-platform/relay/controller"
	"github.com/infinmalum/a1o-platform/relay/meta"
	relaymodel "github.com/infinmalum/a1o-platform/relay/model"
	"github.com/infinmalum/a1o-platform/relay/native"
	"github.com/infinmalum/a1o-platform/relay/relaymode"
)

func buildTestRequest(model string) *relaymodel.TextRequest {
	if model == "" {
		model = "gpt-3.5-turbo"
	}
	testRequest := &relaymodel.TextRequest{
		Model: model,
	}
	testMessage := relaymodel.Message{
		Role:    "user",
		Content: config.TestPrompt,
	}
	testRequest.Messages = append(testRequest.Messages, testMessage)
	return testRequest
}

func parseTestResponse(resp string) (*openai.TextResponse, string, error) {
	var response openai.TextResponse
	err := json.Unmarshal([]byte(resp), &response)
	if err != nil {
		return nil, "", err
	}
	if len(response.Choices) == 0 {
		return nil, "", errors.New("response has no choices")
	}
	stringContent, ok := response.Choices[0].Content.(string)
	if !ok {
		return nil, "", errors.New("response content is not string")
	}
	return &response, stringContent, nil
}

func testChannel(ctx context.Context, channel *model.Channel, request *relaymodel.TextRequest) (responseMessage string, err error, openaiErr *relaymodel.Error) {
	startTime := time.Now()
	switch channel.Type {
	case channeltype.OpenAIResponses, channeltype.Vercel:
		return testResponsesWireChannel(ctx, channel, request, startTime)
	case channeltype.OpenAI, channeltype.Azure, channeltype.OpenRouter, channeltype.Cloudflare:
		return testNativeChatChannel(ctx, channel, request, startTime, native.OpenAIChat)
	case channeltype.Anthropic, channeltype.AwsClaude:
		return testNativeChatChannel(ctx, channel, request, startTime, native.Anthropic)
	case channeltype.Gemini:
		return testNativeChatChannel(ctx, channel, request, startTime, native.Gemini)
	case channeltype.VertextAI:
		// The wire follows the model family the same way the relay dispatch
		// does; a channel test names one model, so resolve it directly.
		modelName := strings.SplitN(channel.Models+",", ",", 2)[0]
		if request.Model != "" && strings.Contains(channel.Models, request.Model) {
			modelName = request.Model
		}
		if replacement := channel.GetModelMapping()[modelName]; replacement != "" {
			modelName = replacement
		}
		if strings.HasPrefix(modelName, "gemini") {
			return testNativeChatChannel(ctx, channel, request, startTime, native.Gemini)
		}
		if strings.HasPrefix(modelName, "claude") {
			return testNativeChatChannel(ctx, channel, request, startTime, native.Anthropic)
		}
		return "", fmt.Errorf("VertexAI model %q resolves to no supported family; configure gemini-* or claude-* models", modelName), nil
	}
	recorder := httptest.NewRecorder()
	testRequest := &http.Request{
		Method: "POST",
		URL:    &url.URL{Path: "/v1/chat/completions"},
		Body:   http.NoBody,
		Header: make(http.Header),
	}
	// The upstream call inherits this context (DoRequestHelper builds its
	// request with c.Request.Context()), so sweep deadlines/cancellations
	// apply to the actual outbound request.
	testRequest = testRequest.WithContext(ctx)
	testRequest.Header.Set("Content-Type", "application/json")
	transport := adaptor.NewContext(testRequest, recorder)
	apiType := channeltype.ToAPIType(channel.Type)
	adaptor := relay.GetAdaptor(apiType)
	if adaptor == nil {
		return "", fmt.Errorf("invalid api type: %d, adaptor is nil", apiType), nil
	}
	cfg, _ := channel.LoadConfig()
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		baseURL = channeltype.BaseURL(channel.Type)
	}
	meta := &meta.Meta{
		Mode: relaymode.ChatCompletions, ChannelType: channel.Type, ChannelId: channel.Id,
		BaseURL: baseURL, APIKey: channel.Key, APIType: apiType, Config: cfg,
		RequestURLPath: "/v1/chat/completions", StartTime: startTime,
	}
	adaptor.Init(meta)
	modelName := request.Model
	modelMap := channel.GetModelMapping()
	if modelName == "" || !strings.Contains(channel.Models, modelName) {
		modelNames := strings.Split(channel.Models, ",")
		if len(modelNames) > 0 {
			modelName = modelNames[0]
		}
	}
	if modelMap != nil && modelMap[modelName] != "" {
		modelName = modelMap[modelName]
	}
	meta.OriginModelName, meta.ActualModelName = request.Model, modelName
	request.Model = modelName
	conversion := &relaymodel.ConversionInput{Mode: relaymode.ChatCompletions, Request: request, APIKey: channel.Key}
	convertedRequest, err := adaptor.ConvertRequest(conversion)
	if err != nil {
		return "", err, nil
	}
	for key, value := range conversion.Values {
		transport.Set(key, value)
	}
	jsonData, err := json.Marshal(convertedRequest)
	if err != nil {
		return "", err, nil
	}
	defer func() {
		logContent := fmt.Sprintf("渠道 %s 测试成功，响应：%s", channel.Name, responseMessage)
		if err != nil || openaiErr != nil {
			errorMessage := ""
			if err != nil {
				errorMessage = err.Error()
			} else {
				errorMessage = openaiErr.Message
			}
			logContent = fmt.Sprintf("渠道 %s 测试失败，错误：%s", channel.Name, errorMessage)
		}
		go model.RecordTestLog(context.WithoutCancel(ctx), &model.Log{
			ChannelId:   channel.Id,
			ModelName:   modelName,
			Content:     logContent,
			ElapsedTime: helper.CalcElapsedTime(startTime),
		})
	}()
	logger.SysLog(string(jsonData))
	requestBody := bytes.NewBuffer(jsonData)
	resp, err := adaptor.DoRequest(transport, meta, requestBody)
	if err != nil {
		return "", err, nil
	}
	if resp != nil && resp.StatusCode != http.StatusOK {
		err := relaycontroller.RelayErrorHandler(resp)
		errorMessage := err.Error.Message
		if errorMessage != "" {
			errorMessage = ", error message: " + errorMessage
		}
		return "", fmt.Errorf("http status code: %d%s", resp.StatusCode, errorMessage), &err.Error
	}
	usage, respErr := adaptor.DoResponse(transport, resp, meta)
	if respErr != nil {
		return "", fmt.Errorf("%s", respErr.Error.Message), &respErr.Error
	}
	if usage == nil {
		return "", errors.New("usage is nil"), nil
	}
	rawResponse := recorder.Body.String()
	_, responseMessage, err = parseTestResponse(rawResponse)
	if err != nil {
		logger.SysError(fmt.Sprintf("failed to parse error: %s, \nresponse: %s", err.Error(), rawResponse))
		return "", err, nil
	}
	return responseMessage, nil, nil
}

// testResponsesWireChannel drives the console test for the Responses-wire
// kinds (OpenAI Responses and the Vercel OpenResponses gateway), which have
// no provider adapter: the chat test request is bridged onto /v1/responses
// and the reply converted back, mirroring the native relay path so the
// operator's test button exercises the same route real traffic takes.
func testResponsesWireChannel(ctx context.Context, channel *model.Channel, request *relaymodel.TextRequest, startTime time.Time) (responseMessage string, err error, openaiErr *relaymodel.Error) {
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		baseURL = channeltype.BaseURL(channel.Type)
	}
	modelName := request.Model
	modelMap := channel.GetModelMapping()
	if modelName == "" || !strings.Contains(channel.Models, modelName) {
		modelNames := strings.Split(channel.Models, ",")
		if len(modelNames) > 0 {
			modelName = modelNames[0]
		}
	}
	if modelMap != nil && modelMap[modelName] != "" {
		modelName = modelMap[modelName]
	}
	defer func() {
		logContent := fmt.Sprintf("渠道 %s 测试成功，响应：%s", channel.Name, responseMessage)
		if err != nil || openaiErr != nil {
			errorMessage := ""
			if err != nil {
				errorMessage = err.Error()
			} else {
				errorMessage = openaiErr.Message
			}
			logContent = fmt.Sprintf("渠道 %s 测试失败，错误：%s", channel.Name, errorMessage)
		}
		go model.RecordTestLog(context.WithoutCancel(ctx), &model.Log{
			ChannelId:   channel.Id,
			ModelName:   modelName,
			Content:     logContent,
			ElapsedTime: helper.CalcElapsedTime(startTime),
		})
	}()
	originModel := request.Model
	request.Model = modelName
	converter, err := bridge.For(native.OpenAIChat, native.OpenAIResponses)
	if err != nil {
		return "", err, nil
	}
	body, err := json.Marshal(request)
	if err != nil {
		return "", err, nil
	}
	upstreamBody, err := converter.Request(body, modelName)
	if err != nil {
		return "", err, nil
	}
	systemPrompt := ""
	if channel.SystemPrompt != nil {
		systemPrompt = *channel.SystemPrompt
	}
	req, err := native.BuildRequest(ctx, native.Request{
		Protocol: native.OpenAIResponses, ChannelType: channel.Type, BaseURL: baseURL,
		Model: modelName, APIKey: channel.Key, SystemPrompt: systemPrompt, Body: upstreamBody,
	})
	if err != nil {
		return "", err, nil
	}
	httpClient := client.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req.WithContext(ctx))
	if err != nil {
		return "", err, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		handlerErr := relaycontroller.RelayErrorHandler(resp)
		errorMessage := handlerErr.Error.Message
		if errorMessage != "" {
			errorMessage = ", error message: " + errorMessage
		}
		return "", fmt.Errorf("http status code: %d%s", resp.StatusCode, errorMessage), &handlerErr.Error
	}
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return "", err, nil
	}
	converted, _, convertErr := converter.Response(responseBody, originModel)
	if convertErr != nil {
		return "", convertErr, nil
	}
	_, responseMessage, err = parseTestResponse(string(converted))
	if err != nil {
		logger.SysError(fmt.Sprintf("failed to parse error: %s, \nresponse: %s", err.Error(), string(converted)))
		return "", err, nil
	}
	return responseMessage, nil, nil
}

// testNativeChatChannel drives the console test for kinds the native
// lifecycle serves: the chat test request is converted (or passed through)
// onto the channel's upstream protocol and the reply converted back,
// mirroring the native relay path so the operator's test button exercises
// the same route real traffic takes.
func testNativeChatChannel(ctx context.Context, channel *model.Channel, request *relaymodel.TextRequest, startTime time.Time, upstream native.Protocol) (responseMessage string, err error, openaiErr *relaymodel.Error) {
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		baseURL = channeltype.BaseURL(channel.Type)
	}
	modelName := request.Model
	modelMap := channel.GetModelMapping()
	if modelName == "" || !strings.Contains(channel.Models, modelName) {
		modelNames := strings.Split(channel.Models, ",")
		if len(modelNames) > 0 {
			modelName = modelNames[0]
		}
	}
	if modelMap != nil && modelMap[modelName] != "" {
		modelName = modelMap[modelName]
	}
	defer func() {
		logContent := fmt.Sprintf("渠道 %s 测试成功，响应：%s", channel.Name, responseMessage)
		if err != nil || openaiErr != nil {
			errorMessage := ""
			if err != nil {
				errorMessage = err.Error()
			} else {
				errorMessage = openaiErr.Message
			}
			logContent = fmt.Sprintf("渠道 %s 测试失败，错误：%s", channel.Name, errorMessage)
		}
		go model.RecordTestLog(context.WithoutCancel(ctx), &model.Log{
			ChannelId:   channel.Id,
			ModelName:   modelName,
			Content:     logContent,
			ElapsedTime: helper.CalcElapsedTime(startTime),
		})
	}()
	originModel := request.Model
	request.Model = modelName
	converter, err := bridge.For(native.OpenAIChat, upstream)
	if err != nil {
		return "", err, nil
	}
	body, err := json.Marshal(request)
	if err != nil {
		return "", err, nil
	}
	upstreamBody := body
	if converter != nil {
		upstreamBody, err = converter.Request(body, modelName)
		if err != nil {
			return "", err, nil
		}
	}
	systemPrompt := ""
	if channel.SystemPrompt != nil {
		systemPrompt = *channel.SystemPrompt
	}
	nativeRequest := native.Request{
		Protocol: upstream, ChannelType: channel.Type, BaseURL: baseURL,
		Model: modelName, APIKey: channel.Key, SystemPrompt: systemPrompt, Body: upstreamBody,
		Stream: false, ChannelID: channel.Id,
	}
	if cfg, err := channel.LoadConfig(); err == nil {
		nativeRequest.Version = cfg.APIVersion
		nativeRequest.Region, nativeRequest.AccessKey, nativeRequest.SecretKey = cfg.Region, cfg.AK, cfg.SK
		nativeRequest.VertexProject, nativeRequest.VertexADC = cfg.VertexAIProjectID, cfg.VertexAIADC
		nativeRequest.CloudflareAcct = cfg.UserID
		nativeRequest.CloudflareGatewayID = cfg.CloudflareGatewayID
		nativeRequest.CloudflareGatewayToken = cfg.CloudflareGatewayToken
	}
	var resp *http.Response
	if native.UsesProviderTransport(channel.Type) {
		// Bedrock owns the wire; the transport returns the synthetic response
		// (errors included) the shared handling below reads.
		resp, err = native.BedrockInvoke(ctx, nativeRequest)
		if err != nil {
			return "", err, nil
		}
	} else {
		var req *http.Request
		req, err = native.BuildRequest(ctx, nativeRequest)
		if err != nil {
			return "", err, nil
		}
		httpClient := client.HTTPClient
		if httpClient == nil {
			httpClient = http.DefaultClient
		}
		resp, err = httpClient.Do(req.WithContext(ctx))
		if err != nil {
			return "", err, nil
		}
	}
	defer resp.Body.Close()
	if channel.Type == channeltype.Cloudflare {
		resp = native.NormalizeCloudflareResponse(resp, nativeRequest)
	}
	if resp.StatusCode != http.StatusOK {
		handlerErr := relaycontroller.RelayErrorHandler(resp)
		errorMessage := handlerErr.Error.Message
		if errorMessage != "" {
			errorMessage = ", error message: " + errorMessage
		}
		return "", fmt.Errorf("http status code: %d%s", resp.StatusCode, errorMessage), &handlerErr.Error
	}
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return "", err, nil
	}
	converted := responseBody
	if converter != nil {
		converted, _, err = converter.Response(responseBody, originModel)
		if err != nil {
			return "", err, nil
		}
	}
	_, responseMessage, err = parseTestResponse(string(converted))
	if err != nil {
		logger.SysError(fmt.Sprintf("failed to parse error: %s, \nresponse: %s", err.Error(), string(converted)))
		return "", err, nil
	}
	return responseMessage, nil, nil
}

func TestChannel(c *gin.Context) {
	ctx := c.Request.Context()
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	channel, err := model.GetChannelById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if channeltype.ProviderAudio(channel.Type) || channel.Type == channeltype.VolcengineArk {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Test this media channel from the Studio audio or image and video workbench."})
		return
	}
	modelName := c.Query("model")
	testRequest := buildTestRequest(modelName)
	tik := time.Now()
	responseMessage, err, _ := testChannel(ctx, channel, testRequest)
	tok := time.Now()
	milliseconds := tok.Sub(tik).Milliseconds()
	if err != nil {
		milliseconds = 0
	}
	go channel.UpdateResponseTime(milliseconds)
	consumedTime := float64(milliseconds) / 1000.0
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success":   false,
			"message":   err.Error(),
			"time":      consumedTime,
			"modelName": modelName,
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"message":   responseMessage,
		"time":      consumedTime,
		"modelName": modelName,
	})
	return
}

var testAllChannelsLock sync.Mutex
var testAllChannelsRunning bool = false

func testChannels(ctx context.Context, notify bool, scope string) error {
	if config.RootUserEmail == "" {
		config.RootUserEmail = model.GetRootUserEmail()
	}
	testAllChannelsLock.Lock()
	if testAllChannelsRunning {
		testAllChannelsLock.Unlock()
		return errors.New("测试已在运行中")
	}
	testAllChannelsRunning = true
	testAllChannelsLock.Unlock()
	channels, err := model.GetAllChannels(0, 0, scope)
	if err != nil {
		testAllChannelsLock.Lock()
		testAllChannelsRunning = false
		testAllChannelsLock.Unlock()
		return err
	}
	var disableThreshold = int64(config.ChannelDisableThreshold * 1000)
	if disableThreshold == 0 {
		disableThreshold = 10000000 // a impossible value
	}
	// Run detached from the triggering request and bound each channel probe
	// with a timeout: without them a hung upstream stalls the sweep forever,
	// and an admin closing the browser tab cancels the remaining channels.
	perTestTimeout := time.Duration(config.RelayTimeout) * time.Second
	if perTestTimeout <= 0 {
		perTestTimeout = 60 * time.Second
	}
	runCtx := context.WithoutCancel(ctx)
	go func() {
		for _, channel := range channels {
			if channeltype.ProviderAudio(channel.Type) || channel.Type == channeltype.VolcengineArk {
				continue
			}
			isChannelEnabled := channel.Status == model.ChannelStatusEnabled
			tik := time.Now()
			testRequest := buildTestRequest("")
			channelCtx, cancel := context.WithTimeout(runCtx, perTestTimeout)
			_, err, openaiErr := testChannel(channelCtx, channel, testRequest)
			cancel()
			tok := time.Now()
			milliseconds := tok.Sub(tik).Milliseconds()
			if isChannelEnabled && milliseconds > disableThreshold {
				err = fmt.Errorf("响应时间 %.2fs 超过阈值 %.2fs", float64(milliseconds)/1000.0, float64(disableThreshold)/1000.0)
				if config.AutomaticDisableChannelEnabled {
					monitor.DisableChannel(channel.Id, channel.Name, err.Error())
				} else {
					_ = message.Notify(message.ByAll, fmt.Sprintf("渠道 %s （%d）测试超时", channel.Name, channel.Id), "", err.Error())
				}
			}
			if isChannelEnabled && monitor.ShouldDisableChannel(openaiErr, -1) {
				monitor.DisableChannel(channel.Id, channel.Name, err.Error())
			}
			if !isChannelEnabled && monitor.ShouldEnableChannel(err, openaiErr) {
				monitor.EnableChannel(channel.Id, channel.Name)
			}
			channel.UpdateResponseTime(milliseconds)
			time.Sleep(config.RequestInterval)
		}
		testAllChannelsLock.Lock()
		testAllChannelsRunning = false
		testAllChannelsLock.Unlock()
		if notify {
			err := message.Notify(message.ByAll, "渠道测试完成", "", "渠道测试完成，如果没有收到禁用通知，说明所有渠道都正常")
			if err != nil {
				logger.SysError(fmt.Sprintf("failed to send email: %s", err.Error()))
			}
		}
	}()
	return nil
}

func TestChannels(c *gin.Context) {
	ctx := c.Request.Context()
	scope := c.Query("scope")
	if scope == "" {
		scope = "all"
	}
	err := testChannels(ctx, true, scope)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func AutomaticallyTestChannels(frequency int) {
	ctx := context.Background()
	for {
		time.Sleep(time.Duration(frequency) * time.Minute)
		logger.SysLog("testing all channels")
		_ = testChannels(ctx, false, "all")
		logger.SysLog("channel test finished")
	}
}
