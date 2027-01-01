package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/InfinRatio/norma-e/harness"
	"github.com/InfinRatio/norma-e/llm"
	"github.com/InfinRatio/norma-e/permission"
	"github.com/InfinRatio/norma-e/subagent"
	normatool "github.com/InfinRatio/norma-e/tool"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/logger"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/native"
)

// relayProvider adapts the host's ModelInvoker to Norma's llm.Provider so a
// subagent's harness can drive its legs through the same gateway: protocol
// negotiation, upstream channels, billing and invocation persistence all stay
// in A1O. Subagent legs run with SkipContextAppend so they never touch the
// parent run's replayable context; their usage still settles per invocation.
type relayProvider struct {
	executor          ModelInvoker
	runID             int
	modelName         string
	maxTokens         int
	temperature, topP *float64

	mu    sync.Mutex
	calls []relayCall
}

// One provider owns each managed child conversation. Keep the mapping
// needed for replay and audit, keyed by a unique SDK tool ID across its legs.
type relayCall struct {
	id           string
	invocationID int
	// Original opaque reasoning for this assistant tool exchange, kept only
	// on its first call so SDK replay never exposes it as generated text.
	reasoning []Item
}

func (p *relayProvider) lookupCall(id string) relayCall {
	index, err := strconv.Atoi(id)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil || index < 0 || index >= len(p.calls) {
		return relayCall{id: id}
	}
	return p.calls[index]
}

// leg converts the harness conversation into Items and runs one model leg.
func (p *relayProvider) leg(ctx context.Context, req llm.CompletionRequest) (InvokeResult, error) {
	if req.Temperature == nil {
		req.Temperature = p.temperature
	}
	if req.TopP == nil {
		req.TopP = p.topP
	}
	if p.maxTokens > 0 && (req.MaxTokens <= 0 || req.MaxTokens > p.maxTokens) {
		req.MaxTokens = p.maxTokens
	}
	result, err := p.executor.Invoke(ctx, InvokeRequest{
		RunID:           p.runID,
		Model:           p.modelName,
		Instructions:    strings.Join(req.System, "\n\n"),
		Items:           p.messagesToItems(req.Messages),
		Tools:           providerTools(req.Tools),
		MaxOutputTokens: int64(req.MaxTokens),
		Temperature:     req.Temperature,
		TopP:            req.TopP,
		Thinking:        req.Thinking,
		ReasoningEffort: req.ReasoningEffort,
		ThinkingBudget:  req.ThinkingBudget,
		// Subagent context lives in the harness; only billing and the
		// invocation record belong to the parent run.
		SkipContextAppend: true,
	})
	if err != nil {
		return InvokeResult{}, err
	}
	result.Items = slices.Clone(result.Items)
	p.mu.Lock()
	defer p.mu.Unlock()
	var reasoning []Item
	for _, item := range result.Items {
		if item.Type == ItemReasoning {
			reasoning = append(reasoning, item)
		}
	}
	for i, item := range result.Items {
		if item.Type == ItemFunctionCall {
			result.Items[i].CallID = strconv.Itoa(len(p.calls))
			p.calls = append(p.calls, relayCall{id: item.CallID, invocationID: result.InvocationID, reasoning: reasoning})
			reasoning = nil
		}
	}
	return result, nil
}

// messagesToItems maps the harness message list onto the standard Item
// schema. The original signed/encrypted reasoning is retained on the first
// tool call of each provider leg rather than reconstructed from SDK text.
// Tool calls also carry their own Gemini signatures.
func (p *relayProvider) messagesToItems(messages []llm.Message) []Item {
	var items []Item
	for _, msg := range messages {
		switch msg.Role {
		case llm.RoleUser:
			var parts []ContentPart
			for _, b := range msg.Content {
				switch b.Type {
				case llm.BlockText:
					parts = append(parts, ContentPart{Type: PartInputText, Text: b.Text})
				case llm.BlockToolResult:
					callID := p.lookupCall(b.ToolUseID).id
					var text strings.Builder
					for _, part := range b.Content {
						if part.Type == llm.BlockText {
							text.WriteString(part.Text)
						}
					}
					items = append(items, Item{
						Type: ItemFunctionCallOutput, CallID: callID,
						Output: text.String(), Status: ItemStatusCompleted,
					})
					items = append(items, mediaResultItems(toolResult{Blocks: b.Content})...)
				default:
					if b.IsMedia() {
						parts = append(parts, sdkMediaPart(b))
					}
				}
			}
			if len(parts) > 0 {
				items = append(items, Item{
					Type: ItemMessage, Role: "user",
					Content: parts, Status: ItemStatusCompleted,
				})
			}
		case llm.RoleAssistant:
			// A compaction may drop entire exchanges. Restore opaque state
			// only when its original first tool call survived in this view.
			for _, b := range msg.Content {
				if b.Type == llm.BlockToolUse {
					items = append(items, p.lookupCall(b.ID).reasoning...)
					break
				}
			}
			var parts []ContentPart
			flush := func() {
				if len(parts) > 0 {
					items = append(items, Item{Type: ItemMessage, Role: "assistant", Content: parts, Status: ItemStatusCompleted})
					parts = nil
				}
			}
			for _, b := range msg.Content {
				switch b.Type {
				case llm.BlockText:
					parts = append(parts, ContentPart{Type: PartOutputText, Text: b.Text})
				case llm.BlockToolUse:
					flush()
					callID := p.lookupCall(b.ID).id
					items = append(items, Item{
						Type: ItemFunctionCall, Name: b.Name, CallID: callID, ThoughtSignature: b.ThoughtSignature,
						Arguments: string(b.Input), Status: ItemStatusCompleted,
					})
				}
			}
			flush()

		}
	}
	return items
}

func providerTools(schemas []llm.ToolSchema) []Tool {
	if len(schemas) == 0 {
		return nil
	}
	out := make([]Tool, 0, len(schemas))
	for _, schema := range schemas {
		raw, err := json.Marshal(schema.InputSchema)
		if err != nil {
			raw = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		out = append(out, Tool{Name: schema.Name, Description: schema.Description, Parameters: raw})
	}
	return out
}

func llmUsage(u native.Usage) llm.Usage {
	// Both native.Usage and Norma include cache reads and writes in input.
	return llm.Usage{
		InputTokens:      int(u.Input),
		OutputTokens:     int(u.Output),
		CacheReadTokens:  int(u.CacheRead),
		CacheWriteTokens: int(u.CacheCreation),
	}
}

// Stream implements llm.Provider. Legs are non-streaming internally (the
// subagent has no live consumer), so each leg yields one complete event
// burst; tool IDs are globally unique positionals the result converter maps
// back to provider call IDs on replay.
func (p *relayProvider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		result, err := p.leg(ctx, req)
		if err != nil {
			yield(llm.StreamEvent{}, err)
			return
		}
		var text strings.Builder
		callIndex := 0
		for _, item := range result.Items {
			switch item.Type {
			case ItemMessage:
				for _, part := range item.Content {
					if part.Type == PartOutputText {
						text.WriteString(part.Text)
					}
				}
			case ItemFunctionCall:
				if text.Len() > 0 {
					if !yield(llm.StreamEvent{Type: llm.SETextDelta, Text: text.String()}, nil) {
						return
					}
					text.Reset()
				}
				id := item.CallID
				if !yield(llm.StreamEvent{Type: llm.SEToolUseStart, ToolID: id, ToolName: item.Name, ToolIndex: callIndex}, nil) ||
					!yield(llm.StreamEvent{Type: llm.SEToolInputJSON, Text: item.Arguments, ToolIndex: callIndex, HasToolIndex: true}, nil) {
					return
				}
				if item.ThoughtSignature != "" && !yield(llm.StreamEvent{Type: llm.SEToolUseSignature, Text: item.ThoughtSignature, ToolIndex: callIndex, HasToolIndex: true}, nil) {
					return
				}
				callIndex++
			}
		}
		if text.Len() > 0 {
			if !yield(llm.StreamEvent{Type: llm.SETextDelta, Text: text.String()}, nil) {
				return
			}
		}
		stopReason := "end_turn"
		if result.Status == ItemStatusIncomplete {
			stopReason = "max_tokens"
		}
		yield(llm.StreamEvent{Type: llm.SEMessageDelta, StopReason: stopReason, Usage: llmUsage(result.Usage)}, nil)
		yield(llm.StreamEvent{Type: llm.SEMessageStop}, nil)
	}
}

// Complete implements the non-streaming half of llm.Provider (used by
// compaction summarizers and NonStreaming loops). The assistant message
// mirrors Stream's events with the same positional tool IDs.
func (p *relayProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	result, err := p.leg(ctx, req)
	if err != nil {
		return llm.Message{}, "", llm.Usage{}, err
	}
	var blocks []llm.ContentBlock
	for _, item := range result.Items {
		switch item.Type {
		case ItemMessage:
			for _, part := range item.Content {
				if part.Type == PartOutputText {
					blocks = append(blocks, llm.TextBlock(part.Text))
				}
			}
		case ItemFunctionCall:
			blocks = append(blocks, llm.ContentBlock{
				Type: llm.BlockToolUse, ID: item.CallID, ThoughtSignature: item.ThoughtSignature,
				Name: item.Name, Input: json.RawMessage(item.Arguments),
			})
		}
	}
	stopReason := "end_turn"
	if result.Status == ItemStatusIncomplete {
		stopReason = "max_tokens"
	}
	return llm.Message{Role: llm.RoleAssistant, Content: blocks}, stopReason, llmUsage(result.Usage), nil
}

// subagentRegistry builds a fresh registry for child agents. The parent
// loop's registry binds Run closures to the parent's positional call state,
// so children dispatch through direct execution instead: SDK tools call in
// process, host tools keep the persisted execution intent with the original provider
// call id.
func subagentRegistry(set *toolSet, run *model.AgentRun, p *relayProvider) *normatool.Registry {
	return subagentRegistryFor(set, run, func(context.Context) *relayProvider { return p })
}

func subagentRegistryFor(set *toolSet, run *model.AgentRun, provider func(context.Context) *relayProvider) *normatool.Registry {
	registry := normatool.NewRegistry()
	for _, def := range set.defs {
		if def.Name == CompleteTaskToolName || def.Name == subagentToolName {
			continue
		}
		var schema map[string]any
		if len(def.Parameters) > 0 {
			if err := json.Unmarshal(def.Parameters, &schema); err != nil {
				logger.SysError("subagent registry: skip tool " + def.Name + ": " + err.Error())
				continue
			}
		}
		fn := set.exec[def.Name]
		sdkTool := set.sdk[def.Name]
		spec := normatool.Spec{
			Name: def.Name, Description: def.Description, Schema: schema,
			Run: func(ctx context.Context, input json.RawMessage, tc *normatool.ToolContext) (normatool.Result, error) {
				p := provider(ctx)
				if p == nil {
					return normatool.Errorf("子代理执行上下文不可用"), nil
				}
				call := p.lookupCall(tc.ToolUseID)
				var sdkResult normatool.Result
				result := recordToolExecution(ctx, run, call.invocationID,
					Item{CallID: call.id, Name: def.Name}, string(input), func() toolResult {
						if sdkTool != nil {
							var err error
							sdkResult, err = sdkTool.Call(ctx, input, tc)
							if err != nil {
								return toolResult{Content: err.Error(), IsError: true}
							}
							return toolResult{Content: sdkResultText(sdkResult), Blocks: sdkResult.Content, IsError: sdkResult.IsError}
						}
						if fn == nil {
							return toolResult{Content: "工具不可用", IsError: true}
						}
						return fn(ctx, toolRequest{Name: def.Name, Arguments: string(input)})
					})
				out := result.sdkResult()
				if !result.IsError {
					out.Extra = sdkResult.Extra
				}
				return out, nil
			},
		}
		if sdkTool != nil {
			spec.ReadOnly = sdkTool.IsReadOnly
			spec.Permissions = sdkTool.CheckPermissions
			if raw, ok := sdkTool.(interface{ AcceptsRawInput() bool }); ok {
				spec.RawInput = raw.AcceptsRawInput()
			}
		}
		registry.Add(normatool.Build(spec))
	}
	return registry
}

type parentInvocationContext struct{}

type parentInvocation struct {
	invocationID int
	callID       string
}

type childRunKey struct {
	parent int
	child  string
}

// CancelSubagent cancels a currently active child on this process only.
// The caller must authorize the parent run first. Parent cancellation still
// cascades through Norma's context; this does not change durable Work status.
func (e *Engine) CancelSubagent(parentRunID int, childRunID string) bool {
	cancel, ok := e.children.Load(childRunKey{parentRunID, childRunID})
	if !ok {
		return false
	}
	cancel.(context.CancelFunc)()
	return true
}

const subagentToolName = "Agent"

// addSubagentTool registers the Norma Agent tool for work runs. Chat stays
// single-agent by design. Definitions are derived from the resolved tool
// set: a researcher gets the web pair only, a generalist inherits every
// parent tool except completion and delegation. Recursion is capped two
// levels below the parent.
func (e *Engine) addSubagentTool(ctx context.Context, set *toolSet, req WorkTurnRequest) {
	if !config.WorkSubagentEnabled {
		return
	}
	var providers sync.Map
	registry := subagentRegistryFor(set, req.Run, func(ctx context.Context) *relayProvider {
		info, ok := subagent.RunFromContext(ctx)
		if !ok {
			return nil
		}
		p, _ := providers.Load(info.RunID)
		if p == nil {
			return nil
		}
		return p.(*relayProvider)
	})
	emit := func(name string, payload map[string]any) {
		if req.Emit != nil {
			_ = e.emitEvent(req.Run, 0, name, payload, true, req.Emit)
		}
	}
	identity := func(ctx context.Context, info subagent.RunInfo) map[string]any {
		payload := map[string]any{"child_run_id": info.RunID, "parent_child_run_id": info.ParentRunID,
			"parent_tool_use_id": info.ParentToolUseID, "agent_type": info.AgentType}
		if parent, ok := ctx.Value(parentInvocationContext{}).(parentInvocation); ok {
			payload["parent_invocation_id"] = parent.invocationID
			payload["parent_provider_tool_call_id"] = parent.callID
		}
		return payload
	}
	callbacks := subagent.RunCallbacks{
		OnStart: func(ctx context.Context, info subagent.RunInfo, cancel context.CancelFunc) {
			e.children.Store(childRunKey{req.Run.Id, info.RunID}, cancel)
			emit("subagent.started", identity(ctx, info))
		},
		Resolve: func(_ context.Context, info subagent.RunInfo) (subagent.RunOptions, error) {
			if req.Executor == nil {
				return subagent.RunOptions{}, fmt.Errorf("子代理模型不可用")
			}
			p := &relayProvider{executor: req.Executor, runID: req.Run.Id, modelName: req.Run.Model}
			if req.AgentSpec != nil {
				p.temperature, p.topP, p.maxTokens = req.AgentSpec.Temperature, req.AgentSpec.TopP, req.AgentSpec.MaxTokens
			}
			providers.Store(info.RunID, p)
			return subagent.RunOptions{Provider: p, Cleanup: func() { providers.Delete(info.RunID) }}, nil
		},
		OnEvent: func(ctx context.Context, info subagent.RunInfo, event harness.Event) {
			if event.Kind != harness.KindUsage || event.Usage == nil {
				return
			}
			payload := identity(ctx, info)
			// Usage in SDK callbacks is cumulative within a child. This is
			// telemetry, not a second settlement of the billed model call.
			payload["usage"] = event.Usage
			emit("subagent.usage", payload)
		},
		OnFinish: func(ctx context.Context, result subagent.RunResult) {
			e.children.Delete(childRunKey{req.Run.Id, result.RunID})
			payload := identity(ctx, result.RunInfo)
			payload["reason"], payload["turns"] = result.Reason, result.Turns
			payload["usage"], payload["usage_known"] = result.Usage, result.UsageKnown
			emit("subagent.finished", payload)
		},
	}
	var names []string
	var webNames []string
	for _, def := range set.defs {
		if def.Name == CompleteTaskToolName || def.Name == subagentToolName {
			continue
		}
		names = append(names, def.Name)
		if def.Name == "web_search" || def.Name == "WebFetch" {
			webNames = append(webNames, def.Name)
		}
	}
	if len(names) == 0 {
		return
	}
	agents := map[string]subagent.Definition{
		"generalist": {
			Description:    "拥有与主代理相同工具集的通用子代理，适合并行处理独立子任务或隔离大体量中间输出。",
			Prompt:         []string{"你是工作运行中的子代理。专注完成交给你的子任务，自主使用可用工具，最终返回完整、自足的结果文本，不要调用 complete_task。"},
			Tools:          names,
			PermissionMode: permission.ModeDontAsk,
			MaxTurns:       config.WorkSubagentMaxTurns,
		},
	}
	if len(webNames) > 0 {
		agents["researcher"] = subagent.Definition{
			Description:    "只读网络研究子代理（web_search / WebFetch），适合检索资料并汇总来源。",
			Prompt:         []string{"你是网络研究子代理。用 web_search 和 WebFetch 检索并交叉验证，返回带来源的结论。"},
			Tools:          webNames,
			PermissionMode: permission.ModeDontAsk,
			MaxTurns:       config.WorkSubagentMaxTurns,
		}
	}
	set.addSDK(subagent.NewTool(subagent.Config{
		Runs:        callbacks,
		ParentTools: registry,
		Agents:      agents,
		MaxDepth:    3,
	}))
}
