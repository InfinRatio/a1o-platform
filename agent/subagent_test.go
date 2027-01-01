package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/InfinRatio/norma-e/llm"
	"github.com/InfinRatio/norma-e/permission"
	"github.com/InfinRatio/norma-e/subagent"
	normatool "github.com/InfinRatio/norma-e/tool"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/native"
)

type fakeInvoker struct {
	results []InvokeResult
	calls   []InvokeRequest
}

func (f *fakeInvoker) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	f.calls = append(f.calls, req)
	result := f.results[len(f.calls)-1]
	return result, nil
}

func TestRelayProviderStreamEvents(t *testing.T) {
	invoker := &fakeInvoker{results: []InvokeResult{{
		InvocationID: 7,
		Status:       ItemStatusCompleted,
		Items: []Item{
			{Type: ItemMessage, Role: "assistant", Content: []ContentPart{{Type: PartOutputText, Text: "先查一下。"}}},
			{Type: ItemFunctionCall, Name: "web_search", CallID: "call_real_1", Arguments: `{"query":"norma"}`},
		},
		Usage: native.Usage{Input: 100, Output: 20, CacheRead: 40},
	}}}
	p := &relayProvider{executor: invoker, runID: 1, modelName: "gpt-test"}
	req := llm.CompletionRequest{
		System:    []string{"sys-a", "sys-b"},
		Messages:  []llm.Message{llm.UserText("开始")},
		MaxTokens: 512,
	}
	var events []llm.StreamEvent
	for ev, err := range p.Stream(context.Background(), req) {
		if err != nil {
			t.Fatalf("stream error: %v", err)
		}
		events = append(events, ev)
	}
	if len(events) != 5 {
		t.Fatalf("expected 5 events, got %d: %+v", len(events), events)
	}
	if events[0].Type != llm.SETextDelta || events[0].Text != "先查一下。" {
		t.Fatalf("unexpected text event: %+v", events[0])
	}
	if events[1].Type != llm.SEToolUseStart || events[1].ToolID != "0" || events[1].ToolName != "web_search" {
		t.Fatalf("unexpected tool start: %+v", events[1])
	}
	if events[2].Type != llm.SEToolInputJSON || events[2].Text != `{"query":"norma"}` {
		t.Fatalf("unexpected tool input: %+v", events[2])
	}
	if events[3].Type != llm.SEMessageDelta || events[3].StopReason != "end_turn" || events[3].Usage.OutputTokens != 20 {
		t.Fatalf("unexpected message delta: %+v", events[3])
	}
	if events[4].Type != llm.SEMessageStop {
		t.Fatalf("expected message stop: %+v", events[4])
	}
	leg := invoker.calls[0]
	if leg.Instructions != "sys-a\n\nsys-b" || leg.Model != "gpt-test" || leg.RunID != 1 {
		t.Fatalf("unexpected invoke request: %+v", leg)
	}
	if leg.MaxOutputTokens != 512 || !leg.SkipContextAppend {
		t.Fatalf("unexpected invoke options: %+v", leg)
	}
}

func TestRelayProviderToolReplayMapping(t *testing.T) {
	invoker := &fakeInvoker{results: []InvokeResult{
		{Items: []Item{
			{Type: ItemFunctionCall, Name: "web_search", CallID: "call_real_1", Arguments: "{}"},
		}},
		{Items: []Item{{Type: ItemMessage, Role: "assistant", Content: []ContentPart{{Type: PartOutputText, Text: "done"}}}}},
	}}
	p := &relayProvider{executor: invoker, runID: 1, modelName: "m"}
	ctx := context.Background()
	for range p.Stream(ctx, llm.CompletionRequest{Messages: []llm.Message{llm.UserText("go")}}) {
	}
	// Second leg: harness replays the assistant tool_use (positional id) and
	// the tool result under the same id.
	replay := []llm.Message{
		llm.UserText("go"),
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{
			Type: llm.BlockToolUse, ID: "0", Name: "web_search", Input: []byte("{}"),
		}}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{llm.ToolResultText("0", "结果", false)}},
	}
	for range p.Stream(ctx, llm.CompletionRequest{Messages: replay}) {
	}
	items := invoker.calls[1].Items
	var call, output *Item
	for i := range items {
		switch items[i].Type {
		case ItemFunctionCall:
			call = &items[i]
		case ItemFunctionCallOutput:
			output = &items[i]
		}
	}
	if call == nil || call.CallID != "call_real_1" {
		t.Fatalf("replayed function_call should carry the real provider id: %+v", call)
	}
	if output == nil || output.CallID != "call_real_1" || output.Output != "结果" {
		t.Fatalf("replayed output should map back to the real call id: %+v", output)
	}
}

func TestAddSubagentTool(t *testing.T) {
	setupExecutorDB(t)
	previousEnabled := config.WorkSubagentEnabled
	previousTurns := config.WorkSubagentMaxTurns
	config.WorkSubagentEnabled = true
	config.WorkSubagentMaxTurns = 4
	t.Cleanup(func() {
		config.WorkSubagentEnabled = previousEnabled
		config.WorkSubagentMaxTurns = previousTurns
	})
	setWebTools(t, false)
	setMemoryTools(t, false)
	engine := &Engine{}
	req := WorkTurnRequest{
		Run:      &model.AgentRun{Id: 5, UserId: 1, Model: "gpt-test"},
		Executor: &fakeInvoker{},
	}
	set := engine.resolveWorkTools(context.Background(), req)
	if !defsContain(set.defs, subagentToolName) {
		t.Fatalf("Agent tool missing from work toolset: %v", set.defs)
	}

	config.WorkSubagentEnabled = false
	set = engine.resolveWorkTools(context.Background(), req)
	if defsContain(set.defs, subagentToolName) {
		t.Fatalf("Agent tool registered while disabled")
	}
}

func TestSubagentRegistryExcludesControlTools(t *testing.T) {
	p := &relayProvider{}
	set := newToolSet()
	set.add(completeTaskToolDef(), func(context.Context, toolRequest) toolResult { return toolResult{} })
	set.add(Tool{Name: subagentToolName, Description: "self"}, nil)
	registry := subagentRegistry(set, &model.AgentRun{Id: 1}, p)
	for _, tool := range registry.List() {
		if tool.Name() == CompleteTaskToolName || tool.Name() == subagentToolName {
			t.Fatalf("control tool %q must not reach subagents", tool.Name())
		}
	}
}

func TestRelayProviderSignedCallsAcrossChildren(t *testing.T) {
	usage := native.Usage{Input: 100, CacheRead: 40, CacheCreation: 15, Output: 20}
	want := llm.Usage{InputTokens: 100, CacheReadTokens: 40, CacheWriteTokens: 15, OutputTokens: 20}
	call := func(id string) Item {
		return Item{Type: ItemFunctionCall, CallID: id, Name: "search", Arguments: "{}", ThoughtSignature: "sig-" + id}
	}
	invoker := &fakeInvoker{results: []InvokeResult{
		{InvocationID: 7, Items: []Item{call("a"), call("b")}, Usage: usage},
		{InvocationID: 8, Items: []Item{call("c")}, Usage: usage},
	}}
	p := &relayProvider{executor: invoker}
	acc := llm.NewAccumulator()
	for event, err := range p.Stream(t.Context(), llm.CompletionRequest{}) {
		if err != nil {
			t.Fatal(err)
		}
		acc.Add(event)
	}
	first := acc.Message()
	second, _, got, err := p.Complete(t.Context(), llm.CompletionRequest{})
	if err != nil || got != want || acc.Usage != want {
		t.Fatalf("usage stream=%+v complete=%+v err=%v", acc.Usage, got, err)
	}
	if len(first.Content) != 2 || len(second.Content) != 1 {
		t.Fatalf("unexpected messages %+v %+v", first, second)
	}
	for i, block := range []llm.ContentBlock{second.Content[0], first.Content[1], first.Content[0]} {
		id := []string{"c", "b", "a"}[i]
		result := llm.ToolResultText(block.ID, "ok", false)
		items := p.messagesToItems([]llm.Message{
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{block}},
			{Role: llm.RoleUser, Content: []llm.ContentBlock{result}},
		})
		if len(items) != 2 || items[0].CallID != id || items[1].CallID != id || items[0].ThoughtSignature != "sig-"+id || p.lookupCall(block.ID).invocationID != []int{8, 7, 7}[i] {
			t.Fatalf("wrong replay for %s: %+v", id, items)
		}
	}
}

func TestNormaMediaReplay(t *testing.T) {
	image := llm.ImageBlock("image/png", "YQ==")
	blocks := []llm.ContentBlock{image,
		{Type: llm.BlockImage, Source: &llm.BlockSource{Type: "stored", FileID: "private"}},
		{Type: llm.BlockImage, Source: &llm.BlockSource{Type: "url", URL: "https://example.org/private"}},
		llm.AudioBlock("audio/wav", "private"), llm.VideoBlock("video/mp4", "private")}
	result := toolResult{Content: "asset link", Blocks: blocks}
	sdk := result.sdkResult()
	if len(sdk.Content) != 6 || sdkResultText(sdk) != "asset link" {
		t.Fatalf("lost link: %+v", sdk)
	}
	tool := llm.ContentBlock{Type: llm.BlockToolResult, ToolUseID: "id", Content: sdk.Content}
	items := (&relayProvider{}).messagesToItems([]llm.Message{{Role: llm.RoleUser, Content: blocks}, {Role: llm.RoleUser, Content: []llm.ContentBlock{tool}}})
	if len(items) != 3 || items[1].Output != "asset link" {
		t.Fatalf("bad replay: %+v", items)
	}
	for _, msg := range []Item{items[0], items[2], mediaResultItems(result)[0]} {
		if len(msg.Content) != 5 || msg.Content[0].ImageURL != "data:image/png;base64,YQ==" {
			t.Fatalf("missing image: %+v", msg)
		}
		for _, part := range msg.Content[1:] {
			if part.Type != PartInputText || part.Text == "" || strings.Contains(part.Text, "private") || part.ImageURL != "" {
				t.Fatalf("invalid fallback: %+v", part)
			}
		}
	}
}

func TestSubagentHarnessReplaysSignedMediaTools(t *testing.T) {
	invoker := &fakeInvoker{}
	p := &relayProvider{executor: invoker, modelName: "gemini-test"}
	set := newToolSet()
	set.add(Tool{Name: "picture"}, func(context.Context, toolRequest) toolResult {
		return toolResult{Content: "asset link", Blocks: []llm.ContentBlock{llm.ImageBlock("image/png", "YQ==")}}
	})
	cfg := subagent.Config{Provider: p, ParentTools: subagentRegistry(set, nil, p), Agents: map[string]subagent.Definition{
		"child": {Tools: []string{"picture"}, PermissionMode: permission.ModeDontAsk, MaxTurns: 3},
	}}
	for _, id := range []string{"first", "second"} {
		invoker.results = append(invoker.results,
			InvokeResult{Status: ItemStatusCompleted, Items: []Item{{Type: ItemFunctionCall, Name: "picture", CallID: id, ThoughtSignature: "signed-" + id, Arguments: "{}"}}},
			InvokeResult{Status: ItemStatusCompleted, Items: []Item{{Type: ItemMessage, Role: "assistant", Content: []ContentPart{{Type: PartOutputText, Text: "done"}}}}},
		)
		// Mirror normaLoop: the enclosing query permits the resolved tools.
		ctx := permission.WithParentPolicy(t.Context(), permission.Context{Mode: permission.ModeDontAsk, Allowed: []string{"picture"}}, nil)
		answer, err := subagent.Run(ctx, cfg, "child", "draw", "")
		if err != nil || answer != "done" {
			t.Fatalf("answer=%q err=%v", answer, err)
		}
		items := invoker.calls[len(invoker.calls)-1].Items
		if len(items) != 4 || items[1].CallID != id || items[1].ThoughtSignature != "signed-"+id || items[2].CallID != id || items[2].Output != "asset link" || len(items[3].Content) != 1 || items[3].Content[0].ImageURL != "data:image/png;base64,YQ==" {
			t.Fatalf("child %s replayed %+v", id, items)
		}
	}
}

func TestManagedSubagentRunEventsAndCancellation(t *testing.T) {
	openWorkTestDB(t)
	task, run := newWorkFixture(t, 1)
	fencing := claimFixture(t, run)
	previous := config.WorkSubagentEnabled
	config.WorkSubagentEnabled = true
	t.Cleanup(func() { config.WorkSubagentEnabled = previous })
	engine := &Engine{}
	set := newToolSet()
	set.add(Tool{Name: "echo", Description: "echo"}, func(context.Context, toolRequest) toolResult {
		return toolResult{Content: "ok"}
	})
	invoker := &fakeInvoker{results: []InvokeResult{assistantLeg("done")}}
	var events []EventEnvelope
	cancelChild := false
	var childID string
	req := WorkTurnRequest{Run: run, Task: task, Fencing: fencing, Executor: invoker, Emit: func(event EventEnvelope) error {
		events = append(events, event)
		if event.Type == "subagent.started" {
			var payload map[string]any
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			childID = payload["child_run_id"].(string)
			if cancelChild && !engine.CancelSubagent(run.Id, childID) {
				t.Fatal("child cancel handle not registered")
			}
		}
		return nil
	}}
	engine.addSubagentTool(t.Context(), set, req)
	ctx := permission.WithParentPolicy(t.Context(), permission.Context{
		Mode: permission.ModeDontAsk, Allowed: []string{"echo", subagentToolName},
	}, nil)
	tool := set.sdk[subagentToolName]
	input := json.RawMessage(`{"agent_type":"generalist","prompt":"task"}`)
	result, err := tool.Call(ctx, input, &normatool.ToolContext{ToolUseID: "parent-call"})
	if err != nil || result.IsError || sdkResultText(result) != "done" || len(invoker.calls) != 1 {
		t.Fatalf("managed child: result=%+v err=%v calls=%d", result, err, len(invoker.calls))
	}
	if childID == "" || engine.CancelSubagent(run.Id, childID) {
		t.Fatal("child cancel handle not cleaned up")
	}
	firstID := childID
	cancelChild = true
	result, err = tool.Call(ctx, input, &normatool.ToolContext{ToolUseID: "parent-call-2"})
	if err != nil || !result.IsError || len(invoker.calls) != 1 {
		t.Fatalf("cancelled before setup: result=%+v err=%v calls=%d", result, err, len(invoker.calls))
	}
	if childID == firstID || engine.CancelSubagent(run.Id, childID) {
		t.Fatal("child identity reused or cleanup failed")
	}
	if !contains(eventTypes(events), "subagent.started") || !contains(eventTypes(events), "subagent.finished") {
		t.Fatalf("missing lifecycle events: %v", eventTypes(events))
	}
}

func TestChildRetainsOpaqueReasoningWithOriginalToolCall(t *testing.T) {
	opaque := Item{Type: ItemReasoning, EncryptedContent: "sealed-state"}
	invoker := &fakeInvoker{results: []InvokeResult{
		{Items: []Item{opaque, {Type: ItemFunctionCall, Name: "echo", CallID: "original", Arguments: "{}"}}},
		assistantLeg("done"),
	}}
	p := &relayProvider{executor: invoker}
	first, _, _, err := p.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("go")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Content) != 1 || first.Content[0].Type != llm.BlockToolUse {
		t.Fatalf("opaque state must not be exposed as model text: %+v", first)
	}
	_, _, _, err = p.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{
		llm.UserText("go"), first, {Role: llm.RoleUser, Content: []llm.ContentBlock{llm.ToolResultText(first.Content[0].ID, "ok", false)}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	items := invoker.calls[1].Items
	if len(items) != 4 || items[1].EncryptedContent != opaque.EncryptedContent || items[2].CallID != "original" {
		t.Fatalf("opaque state lost during replay: %+v", items)
	}
}
