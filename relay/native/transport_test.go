package native

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/InfinRatio/a1o-platform/relay/channeltype"
)

func TestNativeChatChannelProfiles(t *testing.T) {
	for _, fixture := range []struct {
		kind    int
		baseURL string
		version string
		path    string
		query   string
		header  string
	}{
		// The official default base keeps the versioned path.
		{channeltype.OpenAI, "https://api.openai.com", "", "/v1/chat/completions", "", "Authorization"},
		// A vendor base URL carries the version prefix itself, so the /v1
		// path prefix is stripped on every OpenAI wire operation.
		{channeltype.OpenAI, "https://example.com/openai", "", "/openai/chat/completions", "", "Authorization"},
		{channeltype.OpenAI, "https://example.com/v1", "", "/v1/chat/completions", "", "Authorization"},
		// OpenRouter's fixed unified base carries /api/v1, so the path drops
		// its version prefix outright and the base's own version remains.
		{channeltype.OpenRouter, "https://openrouter.ai/api/v1", "", "/api/v1/chat/completions", "", "Authorization"},
		{channeltype.Azure, "https://example.com", "2026-01-01", "/openai/deployments/upstream/chat/completions", "2026-01-01", "api-key"},
	} {
		request, err := BuildRequest(context.Background(), Request{Protocol: OpenAIChat, ChannelType: fixture.kind,
			BaseURL: fixture.baseURL, Version: fixture.version, Model: "upstream", APIKey: "provider-key",
			Body: []byte(`{"model":"upstream","messages":[{"role":"user","content":"hi"}]}`)})
		if err != nil {
			t.Fatalf("channel %d: %v", fixture.kind, err)
		}
		if request.URL.Path != fixture.path || request.URL.Query().Get("api-version") != fixture.query || request.Header.Get(fixture.header) == "" {
			t.Fatalf("channel %d produced %s and headers %v", fixture.kind, request.URL, request.Header)
		}
		if fixture.kind == channeltype.Azure && request.Header.Get("Authorization") != "" {
			t.Fatal("Azure request forwarded a bearer credential")
		}
	}
}

func TestOpenRouterMessagesPassThroughWithBearer(t *testing.T) {
	request, err := BuildRequest(context.Background(), Request{Protocol: Anthropic, ChannelType: channeltype.OpenRouter,
		BaseURL: "https://openrouter.ai/api/v1", Model: "upstream-model", APIKey: "sk-or-test",
		Body: []byte(`{"model":"client-model","max_tokens":20}`)})
	if err != nil {
		t.Fatal(err)
	}
	if request.URL.String() != "https://openrouter.ai/api/v1/messages" {
		t.Fatalf("OpenRouter Messages request produced %s", request.URL)
	}
	if request.Header.Get("x-api-key") != "" || request.Header.Get("Authorization") != "Bearer sk-or-test" {
		t.Fatalf("OpenRouter Messages must authenticate with the bearer key, got %v", request.Header)
	}
}

// The Vercel gateway base carries /v1 itself, so the Responses path drops its
// version prefix and lands on the bare /responses suffix with the gateway's
// bearer key.
func TestVercelResponsesRouteUsesBareSuffix(t *testing.T) {
	for _, baseURL := range []string{"https://ai-gateway.vercel.sh/v1", "https://proxy.example.com/vercel"} {
		request, err := BuildRequest(context.Background(), Request{Protocol: OpenAIResponses, ChannelType: channeltype.Vercel,
			BaseURL: baseURL, Model: "openai/gpt-5", APIKey: "vercel-key",
			Body: []byte(`{"model":"openai/gpt-5","input":"hello","stream":true}`)})
		if err != nil {
			t.Fatal(err)
		}
		if got := request.URL.String(); got != baseURL+"/responses" {
			t.Fatalf("Vercel Responses request produced %s, want %s/responses", got, baseURL)
		}
		if request.Header.Get("Authorization") != "Bearer vercel-key" || request.Header.Get("Accept") != "text/event-stream" {
			t.Fatalf("Vercel request must authenticate with the gateway bearer key: %v", request.Header)
		}
	}
}

func TestAnthropicRequestPreservesExtensionsAndReplacesCredential(t *testing.T) {
	t.Setenv("NATIVE_TEST_UPSTREAM_IDENTITY", "upstream-fixture-value")
	original := []byte(`{"model":"client-model","max_tokens":20,"stream":true,"thinking":{"type":"enabled","budget_tokens":100},"future_field":{"nested":true}}`)
	request, err := BuildRequest(context.Background(), Request{
		Protocol: Anthropic,
		BaseURL:  "https://example.com/proxy",
		Model:    "upstream-model",
		APIKey:   os.Getenv("NATIVE_TEST_UPSTREAM_IDENTITY"),
		Body:     original,
		Headers: http.Header{
			"Anthropic-Version": {"2023-06-01"},
			"Anthropic-Beta":    {"new-feature"},
			"Authorization":     {"Bearer gateway-secret"},
			"X-Api-Key":         {"gateway-secret"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := request.URL.String(); got != "https://example.com/proxy/v1/messages" {
		t.Fatalf("unexpected URL: %s", got)
	}
	if request.Header.Get("x-api-key") != "upstream-fixture-value" || request.Header.Get("Authorization") != "" || request.Header.Get("anthropic-beta") != "new-feature" {
		t.Fatal("request headers did not replace the gateway credential")
	}
	body, _ := io.ReadAll(request.Body)
	var got map[string]json.RawMessage
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if string(got["model"]) != `"upstream-model"` || string(got["future_field"]) != `{"nested":true}` {
		t.Fatalf("model mapping lost an extension: %s", body)
	}
}

func TestAnthropicUnmappedRequestKeepsExactBody(t *testing.T) {
	body := []byte("{\n  \"model\": \"same\", \"stream\": false, \"new\": 1\n}")
	request, err := BuildRequest(context.Background(), Request{Protocol: Anthropic, BaseURL: "https://example.com", Model: "same", APIKey: "key", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	forwarded, _ := io.ReadAll(request.Body)
	if !bytes.Equal(body, forwarded) {
		t.Fatalf("request was changed: %s", forwarded)
	}
}

func TestNativeSystemPromptRewritesOnlyProtocolField(t *testing.T) {
	tests := []struct {
		name     string
		request  Request
		field    string
		expected string
	}{
		{
			name:    "Anthropic",
			request: Request{Protocol: Anthropic, BaseURL: "https://example.com", Model: "claude", APIKey: "key", SystemPrompt: "configured", Body: []byte(`{"model":"claude","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}}]}],"system":[{"type":"text","text":"old"}],"future":{"keep":true}}`)},
			field:   "system", expected: `"configured"`,
		},
		{
			name:    "Gemini",
			request: Request{Protocol: Gemini, BaseURL: "https://example.com", Version: "v1", Model: "gemini-next", Action: "generateContent", APIKey: "key", SystemPrompt: "configured", Body: []byte(`{"contents":[{"parts":[{"inlineData":{"mimeType":"image/png","data":"aGVsbG8="}}]}],"systemInstruction":{"parts":[{"text":"old"}]},"future":{"keep":true}}`)},
			field:   "systemInstruction", expected: `{"parts":[{"text":"configured"}]}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request, err := BuildRequest(context.Background(), test.request)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(body, &fields); err != nil {
				t.Fatal(err)
			}
			if string(fields[test.field]) != test.expected || string(fields["future"]) != `{"keep":true}` {
				t.Fatalf("system prompt rewrite changed other fields: %s", body)
			}
		})
	}
}

func TestGeminiRequestPathAndAuth(t *testing.T) {
	request, err := BuildRequest(context.Background(), Request{
		Protocol: Gemini, BaseURL: "https://example.com", Version: "v1beta", Model: "gemini-future-preview",
		Action: "streamGenerateContent", APIKey: "provider-key", Body: []byte(`{"contents":[],"newField":42}`),
		Headers: http.Header{"X-Goog-Api-Key": {"gateway-secret"}},
		Query:   url.Values{"key": {"gateway-secret"}, "custom": {"kept"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := request.URL.String(); got != "https://example.com/v1beta/models/gemini-future-preview:streamGenerateContent?alt=sse&custom=kept" {
		t.Fatalf("unexpected URL: %s", got)
	}
	if request.Header.Get("x-goog-api-key") != "provider-key" || request.Header.Get("Accept") != "text/event-stream" {
		t.Fatalf("incorrect provider headers: %v", request.Header)
	}
}

func TestCopyAnthropicStreamPreservesNamedEventsAndCountsUsage(t *testing.T) {
	events := "event: message_start\r\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5,\"cache_read_input_tokens\":2}}}\r\n\r\n" +
		"event: content_block_delta\r\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"secret\"}}\r\n\r\n" +
		"event: message_delta\r\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":9}}\r\n\r\n"
	w := httptest.NewRecorder()
	usage, err := CopyResponse(w, strings.NewReader(events), Anthropic, true)
	if err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != events || !usage.Seen || usage.Input != 7 || usage.Output != 9 {
		t.Fatalf("stream or usage changed: %+v %q", usage, w.Body.String())
	}
}

func TestCopyGeminiStreamPreservesUnknownFields(t *testing.T) {
	events := "data: {\"candidates\":[],\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":4,\"thoughtsTokenCount\":2,\"totalTokenCount\":10},\"future\":true}\n\n"
	w := httptest.NewRecorder()
	usage, err := CopyResponse(w, strings.NewReader(events), Gemini, true)
	if err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != events || usage.Input != 3 || usage.Output != 7 || usage.Complete || !usage.Partial {
		t.Fatalf("stream or usage changed: %+v %q", usage, w.Body.String())
	}
}

func TestCopyGeminiStreamTracksFinishAndFinalUsageSeparately(t *testing.T) {
	partial := "data: {\"candidates\":[{\"index\":0},{\"index\":1}],\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":1}}\n\n"
	firstFinish := "data: {\"candidates\":[{\"index\":0,\"finishReason\":\"STOP\"}]}\n\n"
	lastFinish := "data: {\"candidates\":[{\"index\":1,\"finishReason\":\"STOP\"}]}\n\n"
	finalUsage := "data: {\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":4}}\n\n"
	for _, tc := range []struct {
		name, events      string
		complete, partial bool
		output            int64
	}{
		{"missing candidate finish", partial + firstFinish, false, true, 1},
		{"finished generation with partial usage", partial + firstFinish + lastFinish, true, true, 1},
		{"finished generation with final usage", partial + firstFinish + lastFinish + finalUsage, true, false, 4},
		{"prompt blocked without candidates", "data: {\"promptFeedback\":{\"blockReason\":\"SAFETY\"}}\n\n", true, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			usage, err := CopyResponse(w, strings.NewReader(tc.events), Gemini, true)
			if err != nil || w.Body.String() != tc.events || usage.Complete != tc.complete || usage.Partial != tc.partial || usage.Output != tc.output {
				t.Fatalf("usage=%+v body=%q err=%v", usage, w.Body.String(), err)
			}
		})
	}
}

func TestOpenAIResponsesRequestAndEvents(t *testing.T) {
	t.Setenv("NATIVE_TEST_PROVIDER_IDENTITY", "provider-fixture-value")
	body := []byte(`{"model":"alias","input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,aGVsbG8="}]}],"stream":true,"future":{"keep":true}}`)
	request, err := BuildRequest(context.Background(), Request{
		Protocol: OpenAIResponses, BaseURL: "https://example.com", Model: "upstream-model",
		APIKey: os.Getenv("NATIVE_TEST_PROVIDER_IDENTITY"), SystemPrompt: "configured", Body: body,
		Headers: http.Header{"Authorization": {"Bearer gateway-key"}, "Openai-Beta": {"future-feature"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if request.URL.Path != "/v1/responses" || request.Header.Get("Authorization") != "Bearer provider-fixture-value" || request.Header.Get("Accept") != "text/event-stream" || request.Header.Get("OpenAI-Beta") != "future-feature" {
		t.Fatalf("Responses route or headers are incorrect: %s %v", request.URL, request.Header)
	}
	forwarded, err := io.ReadAll(request.Body)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(forwarded, &fields); err != nil || string(fields["model"]) != `"upstream-model"` || string(fields["instructions"]) != `"configured"` || string(fields["future"]) != `{"keep":true}` || !bytes.Contains(fields["input"], []byte("input_image")) {
		t.Fatalf("Responses request lost fields: %s %v", forwarded, err)
	}
	events := "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\",\"future\":true}\n\n" +
		"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":7,\"output_tokens\":11,\"output_tokens_details\":{\"reasoning_tokens\":3}}}}\n\n"
	w := httptest.NewRecorder()
	usage, err := CopyResponse(w, strings.NewReader(events), OpenAIResponses, true)
	if err != nil || w.Body.String() != events || !usage.Seen || !usage.Complete || usage.Input != 7 || usage.Output != 11 {
		t.Fatalf("Responses stream or usage changed: %+v %q %v", usage, w.Body.String(), err)
	}
}

func TestOpenAIResponsesUnmappedBodyAndNormalUsage(t *testing.T) {
	body := []byte("{\n  \"model\": \"same\", \"input\": \"hello\", \"future\": true\n}")
	request, err := BuildRequest(context.Background(), Request{Protocol: OpenAIResponses, BaseURL: "https://example.com", Model: "same", APIKey: "key", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	forwarded, _ := io.ReadAll(request.Body)
	if !bytes.Equal(forwarded, body) {
		t.Fatalf("unmapped Responses body changed: %s", forwarded)
	}
	response := `{"object":"response","status":"completed","usage":{"input_tokens":2,"output_tokens":3},"future":true}`
	w := httptest.NewRecorder()
	usage, err := CopyResponse(w, strings.NewReader(response), OpenAIResponses, false)
	if err != nil || w.Body.String() != response || usage.Input != 2 || usage.Output != 3 {
		t.Fatalf("normal Responses output or usage changed: %+v %q %v", usage, w.Body.String(), err)
	}
}

func TestOpenAIResponsesTerminalEventsKeepTheirUsage(t *testing.T) {
	for _, eventType := range []string{"response.failed", "response.incomplete"} {
		events := "event: " + eventType + "\ndata: {\"type\":\"" + eventType + "\",\"response\":{\"usage\":{\"input_tokens\":9,\"output_tokens\":2}}}\n\n"
		w := httptest.NewRecorder()
		usage, err := CopyResponse(w, strings.NewReader(events), OpenAIResponses, true)
		if err != nil || w.Body.String() != events || !usage.Complete || !usage.Seen || usage.Input != 9 || usage.Output != 2 {
			t.Fatalf("%s lost the terminal event or usage: %+v %q %v", eventType, usage, w.Body.String(), err)
		}
	}
}

func TestOpenAIChatPreservesUnmappedBodyAndStreamUsage(t *testing.T) {
	body := []byte("{\n  \"model\": \"same\", \"messages\": [{\"role\":\"user\",\"content\":\"hello\"}], \"future\": true\n}")
	request, err := BuildRequest(context.Background(), Request{Protocol: OpenAIChat, BaseURL: "https://example.com", Model: "same", APIKey: "provider-key", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	forwarded, _ := io.ReadAll(request.Body)
	if request.URL.Path != "/v1/chat/completions" || request.Header.Get("Authorization") != "Bearer provider-key" || !bytes.Equal(body, forwarded) {
		t.Fatalf("unmapped OpenAI Chat request changed: %s %v", forwarded, request.Header)
	}
	events := "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":5}}\n\n" + "data: [DONE]\n\n"
	w := httptest.NewRecorder()
	usage, err := CopyResponse(w, strings.NewReader(events), OpenAIChat, true)
	if err != nil || w.Body.String() != events || !usage.Seen || !usage.Complete || usage.Input != 3 || usage.Output != 5 {
		t.Fatalf("OpenAI Chat stream or usage changed: %+v %q %v", usage, w.Body.String(), err)
	}
}

func TestOpenAIChatSystemPromptPreservesOtherFields(t *testing.T) {
	body := []byte(`{"model":"alias","messages":[{"role":"system","content":"old","future":true},{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"search"}}],"future":{"keep":true}}`)
	request, err := BuildRequest(context.Background(), Request{Protocol: OpenAIChat, BaseURL: "https://example.com", Model: "upstream", APIKey: "key", SystemPrompt: "configured", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	forwarded, _ := io.ReadAll(request.Body)
	var fields struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
			Future  bool   `json:"future"`
		} `json:"messages"`
		Tools  json.RawMessage `json:"tools"`
		Future json.RawMessage `json:"future"`
	}
	if err := json.Unmarshal(forwarded, &fields); err != nil || fields.Model != "upstream" || len(fields.Messages) != 2 || fields.Messages[0].Content != "configured" || !fields.Messages[0].Future || len(fields.Tools) == 0 || string(fields.Future) != `{"keep":true}` {
		t.Fatalf("OpenAI Chat system prompt changed unrelated fields: %s %v", forwarded, err)
	}
}

func TestOpenAIEmbeddingsPreserveFieldsAndLargeUsage(t *testing.T) {
	body := []byte(`{"model":"alias","input":["first","second"],"dimensions":256,"encoding_format":"base64","future":{"keep":true}}`)
	unmapped, err := BuildRequest(context.Background(), Request{Protocol: OpenAIEmbeddings, BaseURL: "https://example.com", Model: "alias", APIKey: "provider-key", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	unmappedBody, _ := io.ReadAll(unmapped.Body)
	if !bytes.Equal(unmappedBody, body) {
		t.Fatalf("unmapped embedding request changed: %s", unmappedBody)
	}
	compatible, err := BuildRequest(context.Background(), Request{Protocol: OpenAIEmbeddings, ChannelType: channeltype.OpenAI, BaseURL: "https://example.com/v1", Model: "alias", APIKey: "provider-key", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if compatible.URL.Path != "/v1/embeddings" {
		t.Fatalf("compatible embedding request lost the version prefix: %s", compatible.URL)
	}
	request, err := BuildRequest(context.Background(), Request{Protocol: OpenAIEmbeddings, BaseURL: "https://example.com", Model: "upstream", APIKey: "provider-key", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	forwarded, _ := io.ReadAll(request.Body)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(forwarded, &fields); err != nil || request.URL.Path != "/v1/embeddings" || request.Header.Get("Authorization") != "Bearer provider-key" || string(fields["model"]) != `"upstream"` || string(fields["input"]) != `["first","second"]` || string(fields["future"]) != `{"keep":true}` {
		t.Fatalf("embedding request changed: %s %v", forwarded, err)
	}
	large := `{"object":"list","data":[{"embedding":[` + strings.Repeat("0.123456,", 300000) + `0.123456]}],"usage":{"prompt_tokens":13,"total_tokens":13}}`
	w := httptest.NewRecorder()
	usage, err := CopyResponse(w, strings.NewReader(large), OpenAIEmbeddings, false)
	if err != nil || w.Body.String() != large || !usage.Seen || usage.Input != 13 || usage.Output != 0 {
		t.Fatalf("large embedding response lost usage: %+v len=%d err=%v", usage, w.Body.Len(), err)
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("upstream interrupted") }

func TestNonStreamingCopyReportsUpstreamReadFailure(t *testing.T) {
	w := httptest.NewRecorder()
	usage, err := CopyResponse(w, io.MultiReader(strings.NewReader(`{"data":[`), brokenReader{}), OpenAIEmbeddings, false)
	if err == nil || usage.Complete || w.Body.String() != `{"data":[` {
		t.Fatalf("read failure was hidden: usage %+v body %q err %v", usage, w.Body.String(), err)
	}
}

func TestSystemOneRequestAuthModelPatchAndUsage(t *testing.T) {
	body := []byte(`{"model":"jev-latest","state":"payout failing","questions":{"is_urgent":{"type":"noul","instructions":"urgent?"}},"future":{"keep":true}}`)
	unmapped, err := BuildRequest(context.Background(), Request{Protocol: SystemOne, BaseURL: "https://api.typesafe.ai", Model: "jev-latest", APIKey: "provider-key", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	unmappedBody, _ := io.ReadAll(unmapped.Body)
	if unmapped.URL.Path != "/v1/systemone" || unmapped.Header.Get("Authorization") != "Bearer provider-key" || !bytes.Equal(unmappedBody, body) {
		t.Fatalf("unmapped SystemOne request changed: %s %v", unmappedBody, unmapped.Header)
	}
	mapped, err := BuildRequest(context.Background(), Request{Protocol: SystemOne, BaseURL: "https://api.typesafe.ai", Model: "jev-1.13.0", APIKey: "provider-key", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	forwarded, _ := io.ReadAll(mapped.Body)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(forwarded, &fields); err != nil || string(fields["model"]) != `"jev-1.13.0"` || string(fields["state"]) != `"payout failing"` || string(fields["future"]) != `{"keep":true}` {
		t.Fatalf("SystemOne model mapping lost fields: %s %v", forwarded, err)
	}
	if _, err := BuildRequest(context.Background(), Request{Protocol: SystemOne, BaseURL: "https://api.typesafe.ai", Model: "jev-1.13.0", APIKey: "provider-key", Body: []byte(`{"model":"jev-1.13.0","questions":{}}`)}); err == nil {
		t.Fatal("SystemOne request without state was accepted")
	}
	response := `{"model":"jev-1.13.0","answers":{"is_urgent":{"type":"noul","noul":0.95}},"usage":{"input_tokens":307,"output_tokens":20},"future":true}`
	w := httptest.NewRecorder()
	usage, err := CopyResponse(w, strings.NewReader(response), SystemOne, false)
	if err != nil || w.Body.String() != response || !usage.Seen || usage.Input != 307 || usage.Output != 20 {
		t.Fatalf("SystemOne response lost usage: %+v body %q err %v", usage, w.Body.String(), err)
	}
}
