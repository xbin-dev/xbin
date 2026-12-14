// ws_budget.go — how much of a conversation a workspace agent keeps
// (D246; xbin's delegation/budget.go, /docs/protocol/delegation.md §The
// switches): the workspace's setting (GET /delegate/state's contextBudget,
// 1 000 000 unless an admin or the host set another), applied as
// min(setting, what the model's window allows) — the larger of the rule
// before the setting (compact.go's budgetForWindow: 60 % of the window, at
// least 32 000, never above 80 % of it) and the window less a margin of
// 64 000 tokens, a window an admin set in the LLM connector alike; for a
// window its provider doesn't list, the assumed budget under the setting
// (compact.go's budget: 32 000, or the agent's own prompt and 24 000 of
// conversation where that is more; D332) — and none while the window isn't
// known yet. The margin:
// compaction is judged before each model call from the size the provider
// reported for the previous one, so the next call carries one step's
// growth — the reply and its tools' results, each capped at a few thousand
// tokens here — and needs room for the next reply. xbind's
// delegation.EffectiveBudget holds the same numbers (TestEffectiveBudget
// there, TestWsContextBudget here: the same vectors).
//
// It is not a spend limit: the connector's metering and quotas are.
package main

import (
	"fmt"
	"sync/atomic"
)

// wsBudgetMargin is what the budget stays below a known window.
const wsBudgetMargin = 64000

// wsBudgetSet is the workspace's setting as xbind last said it (0: an
// xbind before it — the window-derived rule alone).
var wsBudgetSet atomic.Int64

// wsBudgetSetting is the setting in force for this process: 0 outside
// workspace mode, or from an xbind that doesn't say one. Not known yet (the
// first step after a start, before a model call read the state): the state
// is read now — the read every model call makes, cached a second.
func wsBudgetSetting() int {
	if !wsMode() {
		return 0
	}
	if n := wsBudgetSet.Load(); n > 0 {
		return int(n)
	}
	_ = wsOffCached()
	return int(wsBudgetSet.Load())
}

// wsEffectiveBudget is what a conversation keeps under setting on a model
// whose window is window tokens (0: not listed — before the assumed budget
// is raised to fit the agent's own prompt, compact.go's budget).
func wsEffectiveBudget(setting, window int) int {
	if window <= 0 {
		return min(setting, budgetFloor)
	}
	return min(setting, max(budgetForWindow(window), window-wsBudgetMargin))
}

// wsBudgetFrom says where a workspace agent's budget came from, for the
// compaction's journal, on a window that is known or not known yet (an
// assumed budget's words are compact.go's assumedFrom).
func wsBudgetFrom(setting int, w windowFact, model string) string {
	if !w.known() {
		return fmt.Sprintf("the workspace's setting (%d), under %s's window, which isn't known yet — its provider's model list couldn't be read just now — so nothing is compacted for size until it is", setting, bareModel(model))
	}
	return fmt.Sprintf("the workspace's setting (%d), under %s's %d-token window%s less %d", setting, bareModel(model), w.Tokens, windowWho(w), wsBudgetMargin)
}
