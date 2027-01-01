package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

const MaxWorkModelTokenBudget int64 = 1_000_000_000

var (
	ErrWorkModelTokenBudget  = errors.New("模型调用 token 已达停止阈值")
	ErrWorkModelUsageUnknown = errors.New("模型调用用量尚未完整确认，已停止后续调用以避免超出预算")
)

// CheckRunModelTokenBudget is a conservative between-call stop threshold for
// Work, not a hard in-flight limit or currency cap. Billed invocation rows
// include the main agent, delegated agents and summary calls. Cache counts
// are included in Input and must not be added again. Unknown/partial/pending
// usage stops further calls rather than treating an unverified call as free.
// Media and independent tool calls are not represented in this ledger.
func CheckRunModelTokenBudget(run *AgentRun) error {
	if run == nil || run.Kind != "work" || run.ModelTokenBudget <= 0 {
		return nil
	}
	var calls []struct {
		Status string
		Usage  *string
	}
	if err := DB.Model(&ModelInvocation{}).Select("status", "usage").
		Where("run_id = ?", run.Id).Find(&calls).Error; err != nil {
		return fmt.Errorf("检查运行 token 预算失败: %w", err)
	}
	var used int64
	for _, call := range calls {
		if call.Status == InvocationStatusPending || call.Status == InvocationStatusUnknown || call.Usage == nil {
			return ErrWorkModelUsageUnknown
		}
		var usage struct {
			Input      int64
			Output     int64
			Seen       bool
			Partial    bool
			UsageState string `json:"usage_state"`
		}
		if err := json.Unmarshal([]byte(*call.Usage), &usage); err != nil ||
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
