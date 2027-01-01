package agent

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/model"
)

// A Work run's raw history is the lease-fenced durable record. Only the
// current worker's provider-facing view is compacted; future calls on this
// worker reuse the summary. A resumed claim can reconstruct the view from
// raw history even if a process crashes before publishing a compact event.
type itemContextProjection struct {
	label    string
	through  int
	summary  string
	guidance []Item
	failures int
}

func (p *itemContextProjection) prefix(items []Item, pinned int) []Item {
	out := append([]Item(nil), items[:pinned]...)
	if p.summary != "" {
		out = append(out, Item{Type: ItemMessage, Role: "user", Content: []ContentPart{
			{Type: PartInputText, Text: p.label + "\n" + p.summary},
		}})
		out = append(out, p.guidance...)
	}
	return out
}

func (p *itemContextProjection) compactWork(ctx context.Context, e *Engine, req WorkTurnRequest, tools *toolSet, items []Item, pinned int) []Item {
	return p.project(ctx, items, pinned, config.ChatContextBudgetTokens, req.Run.Model, workInvokeInstructions(req, tools), tools,
		func(ctx context.Context, requestItems []Item) (string, error) {
			maxTokens := compactSummarizerTokens
			var temperature, topP *float64
			if req.AgentSpec != nil {
				temperature, topP = req.AgentSpec.Temperature, req.AgentSpec.TopP
				if req.AgentSpec.MaxTokens > 0 && int64(req.AgentSpec.MaxTokens) < maxTokens {
					maxTokens = int64(req.AgentSpec.MaxTokens)
				}
			}
			return summarizeItems(ctx, req.Executor, InvokeRequest{
				RunID: req.Run.Id, Model: req.Run.Model, Instructions: workInvokeInstructions(req, tools),
				Items: requestItems, Tools: tools.defs, MaxOutputTokens: maxTokens,
				Temperature: temperature, TopP: topP, SkipContextAppend: true, FencingToken: req.Fencing,
			})
		}, func(summary string, through int) {
			_ = e.emitEvent(req.Run, 0, model.RunEventContextCompacted,
				map[string]any{"content": summary, "kind": "work", "through_items": through}, true, req.Emit)
		})
}

// project retains raw Item order and writes only a transient SDK compaction
// view. Both Chat and Work use it between model legs, preserving the
// existing durable database history and allowing cache-aware summarizers.
func (p *itemContextProjection) project(ctx context.Context, items []Item, pinned, budget int, modelName, instructions string,
	tools *toolSet, summarize func(context.Context, []Item) (string, error), onCompact func(string, int)) []Item {
	if pinned < 0 || pinned > len(items) || p.through > len(items) {
		return items
	}
	if p.through == 0 {
		p.through = pinned
	}
	prefix := p.prefix(items, pinned)
	tail := items[p.through:]
	working := append(append([]Item(nil), prefix...), tail...)
	if budget <= 0 || p.failures >= 3 || len(tail) < 2 {
		return working
	}
	raw, _ := json.Marshal(working)
	schemas, _ := json.Marshal(tools.defs)
	total := estimateText(string(raw), modelName) + estimateText(string(schemas), "") + estimateText(instructions, "")
	if total <= budget {
		return working
	}
	units := workUnits(tail, modelName)
	if len(units) < 2 {
		return working
	}
	attempted := false
	split, summary, ok := compactWithSDK(ctx, units, budget, func(ctx context.Context, split int) (string, error) {
		attempted = true
		requestItems := append(append([]Item(nil), prefix...), tail[:split]...)
		requestItems = append(requestItems, Item{Type: ItemMessage, Role: "user", Content: []ContentPart{
			{Type: PartInputText, Text: compactPrompt},
		}})
		return summarize(ctx, requestItems)
	})

	if !ok {
		if attempted {
			p.failures++
		}
		return working
	}
	p.failures = 0
	// Skill guidance that fell into the summarized head must remain verbatim
	// in the provider view. Identify it by the same SDK marker that the
	// normal Skill registry emits; no models gain new tools or permissions.
	for _, item := range tail[:split] {
		if item.Type != ItemMessage || item.Role != "user" || len(item.Content) != 1 {
			continue
		}
		trusted := false
		for _, guidance := range tools.skillGuidance {
			if guidance.text == item.Content[0].Text {
				trusted = true
				break
			}
		}
		if !trusted {
			continue
		}
		found := false
		for _, prior := range p.guidance {
			if prior.Content[0].Text == item.Content[0].Text {
				found = true
				break
			}
		}
		if !found {
			p.guidance = append(p.guidance, item)
		}
	}
	p.summary, p.through = summary, p.through+split
	if onCompact != nil {
		onCompact(summary, p.through)
	}
	return append(p.prefix(items, pinned), items[p.through:]...)
}

// workUnits makes only complete provider exchanges eligible to be cut. In
// particular never detach a tool call from its result, signed reasoning from
// the following assistant item, or a generated image from its tool result.
func workUnits(items []Item, modelName string) []compactionUnit {
	var units []compactionUnit
	pending := map[string]int{}
	start := 0
	for i, item := range items {
		switch item.Type {
		case ItemFunctionCall:
			pending[item.CallID]++
		case ItemFunctionCallOutput:
			if pending[item.CallID] > 1 {
				pending[item.CallID]--
			} else {
				delete(pending, item.CallID)
			}
		}
		if len(pending) > 0 || item.Type == ItemReasoning {
			continue
		}
		if i+1 < len(items) {
			next := items[i+1]
			if next.Type == ItemFunctionCall || next.Type == ItemFunctionCallOutput {
				continue
			}
			if item.Type == ItemFunctionCallOutput && isToolMediaMessage(next) {
				// Keep synthetic tool-result media attached to its result.
				continue
			}
		}
		raw, _ := json.Marshal(items[start : i+1])
		units = append(units, compactionUnit{items: items[start : i+1], tokens: estimateText(string(raw), modelName), end: i + 1})
		start = i + 1
	}
	if start < len(items) {
		raw, _ := json.Marshal(items[start:])
		units = append(units, compactionUnit{items: items[start:], tokens: estimateText(string(raw), modelName), end: len(items)})
	}
	return units
}

func isToolMediaMessage(item Item) bool {
	if item.Type != ItemMessage || item.Role != "user" || len(item.Content) == 0 {
		return false
	}
	for _, part := range item.Content {
		if part.Type != PartInputImage && (part.Type != PartInputText || !strings.HasPrefix(part.Text, "[未传递附件：")) {
			return false
		}
	}
	return true
}
