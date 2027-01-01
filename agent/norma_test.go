package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/InfinRatio/a1o-platform/model"
)

func TestNormaStopsDispatchAfterToolResultPersistenceFails(t *testing.T) {
	tools := newToolSet()
	var executions atomic.Int32
	tools.add(Tool{Name: "test_tool"}, func(context.Context, toolRequest) toolResult {
		executions.Add(1)
		return toolResult{Content: "ok"}
	})

	saveErr := errors.New("tool result could not be saved")
	legs := 0
	err := normaLoop(t.Context(), nil, tools, 2, func(context.Context) (InvokeResult, []Item, error) {
		legs++
		return InvokeResult{}, []Item{
			{CallID: "first", Name: "test_tool", Arguments: "{}"},
			{CallID: "second", Name: "test_tool", Arguments: "{}"},
		}, nil
	}, func(_ InvokeResult, call Item, result toolResult) error {
		if call.CallID != "first" || result.IsError || result.Content != "ok" {
			t.Fatalf("unexpected result for %q: %+v", call.CallID, result)
		}
		return saveErr
	})

	if !errors.Is(err, saveErr) || legs != 1 || executions.Load() != 1 {
		t.Fatalf("got err=%v, model legs=%d, tool executions=%d", err, legs, executions.Load())
	}
}

func TestToolExecutionIntentFailurePreventsSideEffect(t *testing.T) {
	setupChatDB(t)
	_, run, _ := newTurnFixture(t, "test")
	if err := model.DB.Migrator().DropTable(&model.ToolExecution{}); err != nil {
		t.Fatal(err)
	}
	executed := false
	result := recordToolExecution(t.Context(), run, 0, Item{CallID: "test", Name: "echo"}, "{}", func() toolResult {
		executed = true
		return toolResult{Content: "executed"}
	})
	if executed || !result.IsError {
		t.Fatalf("intent failure allowed side effect: %v %+v", executed, result)
	}
}
