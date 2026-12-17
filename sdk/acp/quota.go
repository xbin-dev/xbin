package acp

// quota.go — the agent's word on its account's plan usage (ACP
// quota/status and quota/status_update, UNSTABLE: "not part of the spec
// yet", SDK 2.14.0), and the turn a used-up plan refused (-32003, Quota
// exceeded). Parsed into QuotaStatus and QuotaExceeded; the client's side
// is accountclient.go.
//
// What the pinned adapters send (read in their packages, 2026-12-17):
//
//   - claude-agent-acp 0.117.1 (dist/quota-status.js): pool "plan" ("Plan
//     usage") with meters five_hour ("5-hour limit", PT5H) and seven_day
//     ("Weekly limit", P7D) — usedPercent, resetsAt, status ok | warning |
//     exceeded (:27-52, :93-117); a model's weekly pool; "extra_usage"
//     with a monthly spend meter in a currency (:304-339). Filled by Claude
//     Code's rate-limit events on each turn: no pools before the first. Its
//     -32003 data: {poolId, meterId, resetsAt, errorKind: "rate_limit",
//     rateLimit} (:189-207).
//   - codex-acp 2.15.0 (dist/index.js:40729-40871): pool "codex" with
//     meters primary ("5h limit", PT5H) and secondary ("Weekly limit",
//     P7D); "credits" (balance, a monthly spend cap). An API key has none.
//     Its -32003 data: {poolId, meterId?, resetsAt?} (:40897-40912).

import (
	"encoding/json"
	"errors"
)

// The quota methods and the error a used-up plan answers a turn with.
const (
	MQuota            = "quota/status"        // client → agent: the snapshot, sessionless
	MQuotaUpdate      = "quota/status_update" // agent → client: a full snapshot, replacing the last
	CodeQuotaExceeded = -32003                // "Quota exceeded": data names the pool, the meter, when it resets
)

// QuotaStatus is one full snapshot of the agent's plan usage: every pool it
// knows of, in display order. No pools: it knows nothing (yet).
type QuotaStatus struct {
	Pools []QuotaPool `json:"pools"`
}

// QuotaPool is one allowance usage counts against (a plan's windows, a
// model's weekly window, credits, extra usage). State: available |
// exhausted | unavailable | "" (not said); a word this client doesn't
// know reads as unavailable.
type QuotaPool struct {
	PoolID      string       `json:"poolId"`
	Label       string       `json:"label,omitempty"`
	Description string       `json:"description,omitempty"`
	State       string       `json:"state,omitempty"`
	Meters      []QuotaMeter `json:"meters"`
}

// QuotaMeter is one measurement of a pool: a window's used percentage, an
// amount against a limit, a balance. Every value is what the provider
// reported, none made up; nil and "" are "not reported".
type QuotaMeter struct {
	MeterID     string   `json:"meterId"`
	Label       string   `json:"label,omitempty"`       // "5-hour limit", "Weekly limit"
	UsedPercent *float64 `json:"usedPercent,omitempty"` // 0–100, above 100 over the limit
	Used        *float64 `json:"used,omitempty"`
	Limit       *float64 `json:"limit,omitempty"`
	Remaining   *float64 `json:"remaining,omitempty"`
	Unit        string   `json:"unit,omitempty"`     // "USD", "credits"
	Window      string   `json:"window,omitempty"`   // ISO 8601: "PT5H", "P7D"
	ResetsAt    string   `json:"resetsAt,omitempty"` // RFC 3339, UTC
	Status      string   `json:"status,omitempty"`   // ok | warning | exceeded
}

// QuotaExceeded is a turn the plan's limit refused (-32003): the pool and
// meter that bind, and when that meter resets — each "" when the agent
// didn't say.
type QuotaExceeded struct {
	PoolID   string `json:"poolId,omitempty"`
	MeterID  string `json:"meterId,omitempty"`
	ResetsAt string `json:"resetsAt,omitempty"`
}

// QuotaExceededText is what a session's own record says of such a turn —
// the same words for everyone who may read the session. When the limit
// resets is plan usage, its person's alone (the embedder shows it to them
// from AccountReport.Exceeded).
const QuotaExceededText = "The plan's usage limit was reached: the coding agent takes no more turns until it resets."

// ParseQuotaStatus reads quota/status's answer or a quota/status_update's
// params. Fields it doesn't know are left out; a pool without an id or a
// meter without one, or one that isn't an object, is skipped; params
// without a pools list are not a snapshot (false).
func ParseQuotaStatus(raw json.RawMessage) (QuotaStatus, bool) {
	var w struct {
		Pools *[]json.RawMessage `json:"pools"`
	}
	if json.Unmarshal(raw, &w) != nil || w.Pools == nil {
		return QuotaStatus{}, false
	}
	out := QuotaStatus{Pools: []QuotaPool{}}
	for _, r := range *w.Pools {
		if len(out.Pools) == maxPools {
			break
		}
		var p struct {
			PoolID      string            `json:"poolId"`
			Label       string            `json:"label"`
			Description string            `json:"description"`
			State       string            `json:"state"`
			Meters      []json.RawMessage `json:"meters"`
		}
		if json.Unmarshal(r, &p) != nil || word(p.PoolID, maxWord) == "" {
			continue
		}
		pool := QuotaPool{PoolID: word(p.PoolID, maxWord), Label: word(p.Label, maxWord), Description: word(p.Description, maxWord),
			State: token(p.State), Meters: []QuotaMeter{}}
		for _, mr := range p.Meters {
			if len(pool.Meters) == maxMeters {
				break
			}
			if m, ok := parseMeter(mr); ok {
				pool.Meters = append(pool.Meters, m)
			}
		}
		out.Pools = append(out.Pools, pool)
	}
	return out, true
}

func parseMeter(raw json.RawMessage) (QuotaMeter, bool) {
	var m struct {
		MeterID     string   `json:"meterId"`
		Label       string   `json:"label"`
		UsedPercent *float64 `json:"usedPercent"`
		Used        *float64 `json:"used"`
		Limit       *float64 `json:"limit"`
		Remaining   *float64 `json:"remaining"`
		Unit        string   `json:"unit"`
		Window      string   `json:"window"`
		ResetsAt    string   `json:"resetsAt"`
		Status      string   `json:"status"`
	}
	if json.Unmarshal(raw, &m) != nil || word(m.MeterID, maxWord) == "" {
		return QuotaMeter{}, false
	}
	out := QuotaMeter{MeterID: word(m.MeterID, maxWord), Label: word(m.Label, maxWord), Used: amount(m.Used), Limit: amount(m.Limit),
		Remaining: amount(m.Remaining), Unit: word(m.Unit, 16), Window: duration(m.Window), ResetsAt: instant(m.ResetsAt), Status: token(m.Status)}
	if p := amount(m.UsedPercent); p != nil && *p >= 0 && *p <= 1000 {
		out.UsedPercent = p
	}
	return out, true
}

// QuotaExceededOf reads a turn's error as the agent's Quota exceeded
// (-32003, or an error wrapping one); false for any other.
func QuotaExceededOf(err error) (QuotaExceeded, bool) {
	var re *Error
	if !errors.As(err, &re) || re.Code != CodeQuotaExceeded {
		return QuotaExceeded{}, false
	}
	var d struct {
		PoolID   string `json:"poolId"`
		MeterID  string `json:"meterId"`
		ResetsAt string `json:"resetsAt"`
	}
	_ = json.Unmarshal(re.Data, &d) // data is optional: the code alone says it
	return QuotaExceeded{PoolID: word(d.PoolID, maxWord), MeterID: word(d.MeterID, maxWord), ResetsAt: instant(d.ResetsAt)}, true
}
