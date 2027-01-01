package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/native"
	"github.com/InfinRatio/norma-e/llm"
	"github.com/stretchr/testify/require"
)

func TestGenerationOverrides(t *testing.T) {
	zero, temp := 0.0, 0.4
	effort, budget := "high", 1024
	request := InvokeRequest{
		Model: "test", Items: []Item{{Type: ItemMessage, Role: "user", Content: []ContentPart{{Type: PartInputText, Text: "hello"}}}},
		TopP: &zero, Temperature: &temp, MaxOutputTokens: 4096,
		Thinking: "enabled", ThinkingBudget: &budget, ReasoningEffort: &effort,
	}
	body, err := buildResponsesRequest(request, native.OpenAIResponses)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(body, &got))
	require.Equal(t, float64(0), got["top_p"])
	require.Equal(t, temp, got["temperature"])

	for _, tc := range []struct {
		protocol   native.Protocol
		model, key string
		want       any
	}{
		{native.OpenAIResponses, "test", "reasoning", map[string]any{"effort": "high"}},
		{native.OpenAIChat, "test", "thinking", map[string]any{"type": "enabled"}},
		{native.Anthropic, "test", "thinking", map[string]any{"type": "enabled", "budget_tokens": float64(1024)}},
		{native.Gemini, "gemini-3-pro", "generationConfig", map[string]any{"thinkingConfig": map[string]any{"includeThoughts": true, "thinkingLevel": "HIGH"}}},
	} {
		result, err := configureGeneration([]byte("{}"), tc.protocol, tc.model, request)
		require.NoError(t, err)
		got = nil
		require.NoError(t, json.Unmarshal(result, &got))
		require.Equal(t, tc.want, got[tc.key])
	}
	request.Thinking = "disabled"
	body, err = configureGeneration([]byte("{}"), native.Anthropic, "test", request)
	require.NoError(t, err)
	require.JSONEq(t, `{"thinking":{"type":"disabled"}}`, string(body))
	body, err = configureGeneration([]byte(`{"messages":[{"tool_input":{"large":9007199254740993}}]}`), native.Anthropic, "test", request)
	require.NoError(t, err)
	require.Contains(t, string(body), "9007199254740993")
}

func TestChatAndWorkApplyAgentSamplingSettings(t *testing.T) {
	zero, temp := 0.0, 0.4
	t.Run("chat", func(t *testing.T) {
		setupChatDB(t)
		session, run, history := newTurnFixture(t, "sample")
		session.TopP, session.Temperature, session.MaxTokens = &zero, &temp, 512
		executor := &fakeExecutor{responses: []InvokeResult{assistantLeg("done")}}
		require.NoError(t, (&Engine{}).RunChat(t.Context(), func(EventEnvelope) error { return nil }, ChatTurnRequest{
			Run: run, Session: session, History: history, Executor: executor,
		}))
		require.Len(t, executor.requests, 1)
		require.Equal(t, &zero, executor.requests[0].TopP)
		require.Equal(t, &temp, executor.requests[0].Temperature)
		require.Equal(t, int64(512), executor.requests[0].MaxOutputTokens)
	})
	t.Run("work", func(t *testing.T) {
		openWorkTestDB(t)
		task, run := newWorkFixture(t, 1)
		fencing := claimFixture(t, run)
		executor := &fakeExecutor{responses: []InvokeResult{assistantLeg("done")}}
		require.NoError(t, (&Engine{}).RunWork(t.Context(), WorkTurnRequest{
			Run: run, Task: task, Fencing: fencing, Executor: executor,
			AgentSpec: &model.AgentVersionSpec{Temperature: &temp, TopP: &zero, MaxTokens: 512},
		}))
		require.Len(t, executor.requests, 1)
		require.Equal(t, &zero, executor.requests[0].TopP)
		require.Equal(t, &temp, executor.requests[0].Temperature)
		require.Equal(t, int64(512), executor.requests[0].MaxOutputTokens)
	})
	t.Run("child", func(t *testing.T) {
		invoker := &fakeInvoker{results: []InvokeResult{assistantLeg("done")}}
		p := &relayProvider{executor: invoker, maxTokens: 512, temperature: &temp, topP: &zero}
		_, _, _, err := p.Complete(context.Background(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("go")}, MaxTokens: 1024, Thinking: "disabled"})
		require.NoError(t, err)
		require.Equal(t, &zero, invoker.calls[0].TopP)
		require.Equal(t, &temp, invoker.calls[0].Temperature)
		require.Equal(t, int64(512), invoker.calls[0].MaxOutputTokens)
		require.Equal(t, "disabled", invoker.calls[0].Thinking)
	})
}

func TestDefaultReasoningEffort(t *testing.T) {
	t.Setenv("AGENT_DEFAULT_REASONING_EFFORT", "low")
	req := InvokeRequest{}
	require.NoError(t, applyDefaultReasoning(&req))
	require.Equal(t, "low", *req.ReasoningEffort)
	body, err := configureGeneration([]byte("{}"), native.OpenAIChat, "test", req)
	require.NoError(t, err)
	require.JSONEq(t, `{"reasoning_effort":"low"}`, string(body))
	body, err = configureGeneration([]byte("{}"), native.Anthropic, "test", req)
	require.NoError(t, err)
	require.JSONEq(t, `{"output_config":{"effort":"low"}}`, string(body))
	req.Thinking = "disabled"
	req.ReasoningEffort = nil
	require.NoError(t, applyDefaultReasoning(&req))
	require.Nil(t, req.ReasoningEffort)
	explicit := "high"
	req = InvokeRequest{ReasoningEffort: &explicit}
	require.NoError(t, applyDefaultReasoning(&req))
	require.Equal(t, "high", *req.ReasoningEffort)
	t.Setenv("AGENT_DEFAULT_REASONING_EFFORT", "invalid")
	require.Error(t, applyDefaultReasoning(&InvokeRequest{}))
}
