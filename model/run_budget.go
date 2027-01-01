package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

const (
	MaxWorkModelTokenBudget int64 = 1_000_000_000
	// Keep values exactly representable in JavaScript and safe to sum.
	MaxWorkModelQuotaBudget int64 = 1_000_000_000_000
)

var (
	ErrWorkModelTokenBudget  = errors.New("模型调用 token 已达停止阈值")
	ErrWorkModelQuotaBudget  = errors.New("模型调用已达额度停止阈值")
	ErrWorkModelUsageUnknown = errors.New("模型调用用量或结算尚未完整确认，已停止后续调用以避免超出预算")
)

type runModelUsage struct {
	Input      int64
	Output     int64
	Seen       bool
	Partial    bool
	UsageState string `json:"usage_state"`
	Quota      *int64 `json:"quota"`
}

func decodeRunModelUsage(raw *string) (runModelUsage, bool) {
	var usage runModelUsage
	if raw == nil || json.Unmarshal([]byte(*raw), &usage) != nil {
		return usage, false
	}
	return usage, true
}

// RunModelSpentQuota reports billed model invocations only. The boolean
// distinguishes a known zero charge from absent, pending or invalid charges.
// Independent tools such as media generation are not in this projection.
func RunModelSpentQuota(calls []ModelInvocation) (int64, bool) {
	var spent int64
	known := true
	for _, call := range calls {
		usage, ok := decodeRunModelUsage(call.Usage)
		if !ok || call.Status == InvocationStatusPending || call.Status == InvocationStatusUnknown ||
			usage.Quota == nil || *usage.Quota < 0 || *usage.Quota > math.MaxInt64-spent {
			known = false
			continue
		}
		spent += *usage.Quota
	}
	return spent, known
}

// CheckRunModelTokenBudget is a conservative between-call stop threshold for
// Work, not a hard in-flight limit or total task currency cap. Billed invocation
// rows include the main agent, delegated agents and summary calls. Cache counts
// are included in Input and must not be added again. Unknown/partial/pending
// usage stops further calls rather than treating an unverified call as free.
// Media and independent tool calls are not represented in this ledger.
func CheckRunModelTokenBudget(run *AgentRun) error {
	if run == nil || run.Kind != "work" || (run.ModelTokenBudget <= 0 && run.ModelQuotaBudget <= 0) {
		return nil
	}
	var calls []ModelInvocation
	if err := DB.Model(&ModelInvocation{}).Select("status", "usage").
		Where("run_id = ?", run.Id).Find(&calls).Error; err != nil {
		return fmt.Errorf("检查运行预算失败: %w", err)
	}
	if run.ModelQuotaBudget > 0 {
		spent, known := RunModelSpentQuota(calls)
		if !known {
			return ErrWorkModelUsageUnknown
		}
		if spent >= run.ModelQuotaBudget {
			return ErrWorkModelQuotaBudget
		}
	}
	if run.ModelTokenBudget <= 0 {
		return nil
	}
	var used int64
	for _, call := range calls {
		usage, ok := decodeRunModelUsage(call.Usage)
		if !ok || call.Status == InvocationStatusPending || call.Status == InvocationStatusUnknown ||
			!usage.Seen || usage.Partial || usage.UsageState != "reported" ||
			usage.Input < 0 || usage.Output < 0 ||
			usage.Input > math.MaxInt64-usage.Output {
			return ErrWorkModelUsageUnknown
		}
		total := usage.Input + usage.Output
		if total >= run.ModelTokenBudget-used {
			return ErrWorkModelTokenBudget
		}
		used += total
	}
	return nil
}
