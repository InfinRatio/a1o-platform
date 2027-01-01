package model

import (
	"errors"
	"testing"
)

func TestWorkModelTokenBudget(t *testing.T) {
	db := openAgentRunTestDB(t)
	old := DB
	DB = db
	t.Cleanup(func() { DB = old })
	run := &AgentRun{UserId: 1, Kind: "work", ModelTokenBudget: 100, IdempotencyKey: "budget"}
	if err := CreateAgentRun(run); err != nil {
		t.Fatal(err)
	}
	if err := CheckRunModelTokenBudget(run); err != nil {
		t.Fatal(err)
	}
	add := func(raw string) *ModelInvocation {
		t.Helper()
		call := &ModelInvocation{RunId: run.Id}
		if err := CreateModelInvocation(call); err != nil {
			t.Fatal(err)
		}
		call.Status = InvocationStatusSucceeded
		call.Usage = &raw
		if err := CompleteModelInvocation(call); err != nil {
			t.Fatal(err)
		}
		return call
	}
	add(`{"Input":40,"Output":10,"Seen":true,"CacheRead":25,"usage_state":"reported"}`)
	if err := CheckRunModelTokenBudget(run); err != nil {
		t.Fatalf("cached input counted twice: %v", err)
	}
	call := add(`{"Input":40,"Output":10,"Seen":true,"usage_state":"reported"}`)
	if err := CheckRunModelTokenBudget(run); !errors.Is(err, ErrWorkModelTokenBudget) {
		t.Fatalf("threshold not enforced: %v", err)
	}
	partial := `{"Input":10,"Seen":true,"Partial":true,"usage_state":"partial"}`
	call.Usage = &partial
	if err := CompleteModelInvocation(call); err != nil {
		t.Fatal(err)
	}
	if err := CheckRunModelTokenBudget(run); !errors.Is(err, ErrWorkModelUsageUnknown) {
		t.Fatalf("partial usage not stopped: %v", err)
	}
	run.ModelTokenBudget = 0
	if err := CheckRunModelTokenBudget(run); err != nil {
		t.Fatal(err)
	}
}

func TestWorkModelQuotaBudget(t *testing.T) {
	db := openAgentRunTestDB(t)
	old := DB
	DB = db
	t.Cleanup(func() { DB = old })
	run := &AgentRun{UserId: 1, Kind: "work", ModelQuotaBudget: 500, IdempotencyKey: "money-budget"}
	if err := CreateAgentRun(run); err != nil {
		t.Fatal(err)
	}
	if err := CheckRunModelTokenBudget(run); err != nil {
		t.Fatal(err)
	}
	raw := `{"Input":100,"Output":50,"Seen":true,"quota":500,"usage_state":"reported"}`
	call := &ModelInvocation{RunId: run.Id}
	if err := CreateModelInvocation(call); err != nil {
		t.Fatal(err)
	}
	if err := CheckRunModelTokenBudget(run); !errors.Is(err, ErrWorkModelUsageUnknown) {
		t.Fatalf("unsettled call: %v", err)
	}
	call.Status = InvocationStatusSucceeded
	call.Usage = &raw
	if err := CompleteModelInvocation(call); err != nil {
		t.Fatal(err)
	}
	if err := CheckRunModelTokenBudget(run); !errors.Is(err, ErrWorkModelQuotaBudget) {
		t.Fatalf("spent quota: %v", err)
	}
	calls, err := GetRunInvocations(run.Id)
	if err != nil {
		t.Fatal(err)
	}
	if spent, known := RunModelSpentQuota(calls); spent != 500 || !known {
		t.Fatalf("spent=%d known=%v", spent, known)
	}
}
