package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/stretchr/testify/require"
)

func TestWorkCompactionUsesBilledSummaryWithoutMutatingRawHistory(t *testing.T) {
	openWorkTestDB(t)
	task, run := newWorkFixture(t, 1)
	fencing := claimFixture(t, run)
	oldBudget := config.ChatContextBudgetTokens
	config.ChatContextBudgetTokens = 900
	t.Cleanup(func() { config.ChatContextBudgetTokens = oldBudget })
	context := []Item{
		{Type: ItemMessage, Role: "user", Content: []ContentPart{{Type: PartInputText, Text: "initial goal"}}},
		{Type: ItemMessage, Role: "assistant", Content: []ContentPart{{Type: PartOutputText, Text: "old-marker " + strings.Repeat("old finding ", 1200)}}},
		{Type: ItemFunctionCall, CallID: "previous", Name: "echo", Arguments: "{}"},
		{Type: ItemFunctionCallOutput, CallID: "previous", Output: strings.Repeat("tool evidence ", 1000)},
		{Type: ItemMessage, Role: "user", Content: []ContentPart{{Type: PartInputText, Text: "follow-up"}}},
	}
	raw, err := json.Marshal(context)
	require.NoError(t, err)
	ok, err := model.UpdateAgentRunContextFenced(run.Id, fencing, string(raw))
	require.NoError(t, err)
	require.True(t, ok)
	executor := &fakeExecutor{responses: []InvokeResult{assistantLeg("Concise previous finding."), assistantLeg("new response")}}
	engine := &Engine{}
	require.NoError(t, engine.RunWork(t.Context(), WorkTurnRequest{Run: run, Task: task, Fencing: fencing, Executor: executor}))
	require.Len(t, executor.requests, 2)
	require.True(t, executor.requests[0].SkipContextAppend)
	require.Equal(t, "initial goal", executor.requests[1].Items[0].Content[0].Text)
	require.Contains(t, executor.requests[1].Items[1].Content[0].Text, "Concise previous finding.")
	require.Equal(t, "follow-up", executor.requests[1].Items[2].Content[0].Text)
	working, err := json.Marshal(executor.requests[1].Items)
	require.NoError(t, err)
	require.NotContains(t, string(working), "old-marker")
	// The underlying Work transcript remains the durable audit source.
	row, err := model.GetAgentRunById(run.Id)
	require.NoError(t, err)
	require.Contains(t, *row.ContextItems, "old-marker")
}

func TestWorkCompactionGroupsSignedToolExchange(t *testing.T) {
	units := workUnits([]Item{
		{Type: ItemReasoning, Signature: "sig"},
		{Type: ItemMessage, Role: "assistant"},
		{Type: ItemFunctionCall, CallID: "a"},
		{Type: ItemFunctionCall, CallID: "b"},
		{Type: ItemFunctionCallOutput, CallID: "a"},
		{Type: ItemFunctionCallOutput, CallID: "b"},
		{Type: ItemMessage, Role: "user", Content: []ContentPart{{Type: PartInputImage, ImageURL: "image"}}},
		{Type: ItemMessage, Role: "assistant"},
	}, "gpt-test")
	require.Len(t, units, 2)
	require.Equal(t, 7, units[0].end)
	require.Equal(t, 8, units[1].end)
}
