package main

// harness_usage.go — the account and plan usage a coding agent's adapter
// reports over ACP in the sandboxes this agent runs (sdk/acp
// accountclient.go: auth/status, quota/status, their updates, a turn's
// -32003), as xbind keeps it for its own sessions (D358): the backend
// calls no provider and reads no credential file — it keeps what the
// adapters it already runs say.
//
// The same rules as xbind's: per sign-in source — a saved sign-in (by its
// id) or the sandbox's own login (per coding agent) — the last snapshot,
// in memory only, never logged, never in a conversation's record; never
// for the workspace's LLM connector (no plan); kept only in a person's own
// partition (the shared space's sandboxes are no one's), and served on
// GET /prefs/harness-usage to that person alone (signinsCaller: the saved
// sign-ins' own gate — never another person, a tile's code or the shared
// space).
//
//	GET /prefs/harness-usage   → {usage: [{key, harness, source: saved|sandbox, signin?,
//	                               state?, account?, accountAt?, quota?, quotaAt?, exceeded?, exceededAt?}]}

import (
	"net/http"
	"sort"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/acp"
)

// usageSnap is one source's last word (times: Unix ms).
type usageSnap struct {
	Key        string             `json:"key"`
	Harness    string             `json:"harness"`
	Source     string             `json:"source"` // saved | sandbox
	Signin     string             `json:"signin,omitempty"`
	State      string             `json:"state,omitempty"`
	Account    *acp.Account       `json:"account,omitempty"`
	AccountAt  int64              `json:"accountAt,omitempty"`
	Quota      *acp.QuotaStatus   `json:"quota,omitempty"`
	QuotaAt    int64              `json:"quotaAt,omitempty"`
	Exceeded   *acp.QuotaExceeded `json:"exceeded,omitempty"`
	ExceededAt int64              `json:"exceededAt,omitempty"`
}

const maxUsageKeys = 64

// usageBook is this process's: one person's (user mode), by source key.
type usageBook struct {
	mu sync.Mutex
	by map[string]*usageSnap
}

var harnessUsage usageBook

// usageHook is a harness session's Account option: nil — nothing kept —
// outside a person's own partition or on the workspace's LLM connector.
// cred answers the saved sign-in it runs on now ("" the sandbox's own
// login: a sign-in the adapter refused is taken away mid-start).
func usageHook(harness string, cred func() string, connector bool) func(acp.Config, acp.AccountReport) {
	if !userMode() || connector {
		return nil
	}
	return func(_ acp.Config, r acp.AccountReport) {
		at := usageSnap{Key: "sandbox:" + harness, Harness: harness, Source: "sandbox"}
		if id := cred(); id != "" {
			at = usageSnap{Key: "saved:" + id, Harness: harness, Source: "saved", Signin: id}
		}
		harnessUsage.apply(at, r, time.Now())
	}
}

func (b *usageBook) apply(at usageSnap, r acp.AccountReport, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.by == nil {
		b.by = map[string]*usageSnap{}
	}
	s := b.by[at.Key]
	if s == nil {
		if len(b.by) >= maxUsageKeys {
			return // bounded: a new source waits for an old one to go with the process
		}
		s = &at
		b.by[at.Key] = s
	}
	ms := now.UnixMilli()
	switch {
	case r.Status != nil:
		s.State, s.Account, s.AccountAt = r.Status.State, nil, ms
		if a := r.Status.Primary(); a != nil && r.Status.State != "unauthenticated" {
			cp := *a
			s.Account = &cp
		}
	case r.Quota != nil:
		q := *r.Quota
		s.Quota, s.QuotaAt = &q, ms
		if s.Exceeded != nil && !quotaUsedUp(q) {
			s.Exceeded, s.ExceededAt = nil, 0
		}
	case r.Exceeded != nil:
		e := *r.Exceeded
		s.Exceeded, s.ExceededAt = &e, ms
	}
}

func quotaUsedUp(q acp.QuotaStatus) bool {
	for _, p := range q.Pools {
		if p.State == "exhausted" {
			return true
		}
		for _, m := range p.Meters {
			if m.Status == "exceeded" {
				return true
			}
		}
	}
	return false
}

// all is every snapshot, by key; a used-up plan past its reset is no longer said.
func (b *usageBook) all(now time.Time) []usageSnap {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []usageSnap{}
	for _, s := range b.by {
		cp := *s
		if cp.Exceeded != nil && cp.Exceeded.ResetsAt != "" {
			if t, err := time.Parse(time.RFC3339, cp.Exceeded.ResetsAt); err == nil && !now.Before(t) {
				cp.Exceeded, cp.ExceededAt = nil, 0
			}
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// handleHarnessUsage — GET /prefs/harness-usage: the person's own.
func handleHarnessUsage(w http.ResponseWriter, r *http.Request) {
	if _, ok := signinsCaller(w, r); !ok {
		return
	}
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"usage": harnessUsage.all(time.Now())})
}

// attachUsageHook is usageHook for a session taken over from an earlier
// process: only one on a saved sign-in (cred) is known not to run on the
// connector, so only its reports are kept until the session starts again.
func attachUsageHook(harness, cred string) func(acp.Config, acp.AccountReport) {
	if cred == "" {
		return nil
	}
	return usageHook(harness, func() string { return cred }, false)
}
