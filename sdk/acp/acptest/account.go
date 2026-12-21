package acptest

// account.go — --account[=codex]: the fake says what account it runs on
// and that account's plan usage, as the pinned adapters do (sdk/acp
// account.go, quota.go cite the lines): it advertises auth.status and
// quota, pushes the older _auth/status_update and auth/status_update once
// its session opens, answers auth/status and quota/status, and pushes a
// quota/status_update after each turn. Shapes are claude-agent-acp
// 0.117.1's, or codex-acp 2.15.0's with =codex. Each answer and push is
// read and written under acctWire: on the wire they come in the order of
// what they say, as an adapter's (one thread) do.
//
// The account follows the sign-in a turn uses (account()): a setup-token
// in CLAUDE_CODE_OAUTH_TOKEN is "Claude subscription" ("OAuth token", no
// email, no usage before a turn); ANTHROPIC_API_KEY (codex: a key) is an
// API key, with no plan usage ever; $HOME's login — or any, without
// --require-login — is the subscription $HOME/.fakeacp/account.json names
// ({label, email, organization, plan}; default "Claude Max" /
// "ChatGPT Plus", you@example.test). The windows' percentages come from
// $HOME/.fakeacp/quota.json ({"five_hour": 23, "seven_day": 41.5}, the
// default) — read at each push.
//
// Without the flag, a home holding $HOME/.fakeacp/account.json turns it on
// (accountMode). Its scripts (only then):
//
//	quota N     a quota/status_update mid-turn with the 5-hour window at N
//	            (warning from 80, exceeded from 100), then "quota: N"
//	quota-out   the 5-hour window at 100 (exceeded) from then on, then
//	            the prompt fails with -32003 Quota exceeded naming the
//	            pool, meter and reset
//	quota-bad   a malformed quota/status_update and auth/status_update,
//	            then "quota-bad: still here"

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

func (f *fake) codexShapes() bool { return f.accountMode() == "codex" }

// accountMode is --account's shapes ("claude", "codex") — or, without the
// flag, "claude" (account.json's "shapes": "codex" for codex's) once
// $HOME/.fakeacp/account.json exists when it is first asked: a harness
// turns it on per person's home. "": off. Not under mu.
func (f *fake) accountMode() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.acctRead {
		f.acctRead, f.acct = true, f.o.Account
		if b, err := os.ReadFile(filepath.Join(f.getenv("HOME"), ".fakeacp", "account.json")); f.acct == "" && err == nil {
			var a struct {
				Shapes string `json:"shapes"`
			}
			_ = json.Unmarshal(b, &a)
			f.acct = "claude"
			if a.Shapes == "codex" {
				f.acct = "codex"
			}
		}
	}
	return f.acct
}

// withAccountCaps adds auth.status and quota to initialize's answer.
func (f *fake) withAccountCaps(res initializeResult) initializeResult {
	if f.accountMode() == "" {
		return res
	}
	if res.AgentCapabilities == nil {
		res.AgentCapabilities = &acp.AgentCapabilities{}
	}
	res.AgentCapabilities.Auth = &acp.AuthCapabilities{Status: &struct{}{}, Logout: &struct{}{}}
	res.AgentCapabilities.Quota = &struct{}{}
	return res
}

// legacyStatus is the older status's authStatus for the sign-in in use.
func (f *fake) legacyStatus() map[string]any {
	switch who := f.account(); {
	case who == "none" && f.o.RequireLogin:
		return map[string]any{"kind": "none", "label": "Not logged in"}
	case strings.HasPrefix(who, "token") && f.getenv("CLAUDE_CODE_OAUTH_TOKEN") != "":
		return map[string]any{"kind": "account", "label": "Claude subscription", "detail": "OAuth token"}
	case strings.HasPrefix(who, "token") || strings.HasPrefix(who, "key"):
		if f.codexShapes() {
			return map[string]any{"kind": "api_key", "label": "OpenAI API key"}
		}
		return map[string]any{"kind": "api_key", "label": "Anthropic API key", "detail": "ANTHROPIC_API_KEY"}
	}
	a := f.homeAccount()
	acc := map[string]any{"plan": a.Plan}
	if a.Email != "" {
		acc["email"] = a.Email
	}
	if a.Organization != "" && !f.codexShapes() {
		acc["organization"] = a.Organization
	}
	return map[string]any{"kind": "account", "label": a.Label, "account": acc}
}

type fakeAccount struct {
	Label        string `json:"label"`
	Email        string `json:"email"`
	Organization string `json:"organization"`
	Plan         string `json:"plan"`
}

// homeAccount is the subscription $HOME/.fakeacp/account.json names.
func (f *fake) homeAccount() fakeAccount {
	a := fakeAccount{Label: "Claude Max", Email: "you@example.test", Plan: "max"}
	if f.codexShapes() {
		a = fakeAccount{Label: "ChatGPT Plus", Email: "you@example.test", Plan: "plus"}
	}
	if b, err := os.ReadFile(filepath.Join(f.getenv("HOME"), ".fakeacp", "account.json")); err == nil {
		_ = json.Unmarshal(b, &a)
	}
	return a
}

// acpStatus is auth/status's answer: claude-agent-acp's toAcpAuthStatus
// (with _meta.claudeCode), or codex-acp's (organization only for ChatGPT).
func (f *fake) acpStatus() map[string]any {
	st := f.legacyStatus()
	if st["kind"] == "none" {
		return map[string]any{"state": "unauthenticated"}
	}
	acc := map[string]any{"label": st["label"], "active": true}
	if d, ok := st["detail"]; ok {
		acc["description"] = d
	}
	meta := map[string]any{"kind": st["kind"]}
	if a, ok := st["account"].(map[string]any); ok {
		if e, ok := a["email"]; ok {
			acc["email"] = e
		}
		if o, ok := a["organization"]; ok {
			acc["organization"] = o
		}
		meta["plan"] = a["plan"]
		if org := f.homeAccount().Organization; f.codexShapes() && org != "" {
			acc["organization"] = org // codex: the ChatGPT workspace's name
		}
	}
	if !f.codexShapes() {
		acc["_meta"] = map[string]any{"claudeCode": meta}
	}
	return map[string]any{"state": "authenticated", "accounts": []any{acc}}
}

// pushAccount is what both adapters push once a session opens: the older
// status, then ACP's.
func (f *fake) pushAccount() {
	if f.accountMode() == "" {
		return
	}
	f.acctWire.Lock()
	defer f.acctWire.Unlock()
	_ = f.conn.Notify(acp.MAuthStatus, map[string]any{"authStatus": f.legacyStatus()})
	_ = f.conn.Notify(acp.MAuthStateUpdate, f.acpStatus())
}

// planned reports a sign-in with plan usage: a subscription, not a key.
func (f *fake) planned() bool {
	st := f.legacyStatus()
	return st["kind"] == "account"
}

// quotaNow is the snapshot: no pools before a turn ran (claude) or for a
// key; else the 5-hour and weekly windows (five overrides the 5-hour one).
func (f *fake) quotaNow(five float64) map[string]any {
	f.mu.Lock()
	turned := f.quotaTurns > 0
	f.mu.Unlock()
	if !f.planned() || (!turned && !f.codexShapes()) {
		return map[string]any{"pools": []any{}}
	}
	pc := map[string]float64{"five_hour": 23, "seven_day": 41.5}
	if b, err := os.ReadFile(filepath.Join(f.getenv("HOME"), ".fakeacp", "quota.json")); err == nil {
		_ = json.Unmarshal(b, &pc)
	}
	f.mu.Lock()
	if five < 0 && f.quotaSet {
		five = f.quotaFive // the last `quota N`'s, while the session lives
	}
	f.mu.Unlock()
	if five >= 0 {
		pc["five_hour"] = five
	}
	now := time.Now().UTC().Truncate(time.Hour)
	fiveAt, weekAt := now.Add(3*time.Hour).Format("2006-01-02T15:04:05.000Z"), now.Add(4*24*time.Hour).Format("2006-01-02T15:04:05.000Z")
	status := func(p float64) string {
		switch {
		case p >= 100:
			return "exceeded"
		case p >= 80:
			return "warning"
		}
		return "ok"
	}
	if f.codexShapes() { // dist/index.js:40807-40812, :40835
		meter := func(id string, p float64, window, label, at string) map[string]any {
			m := map[string]any{"meterId": id, "usedPercent": p, "window": window, "label": label, "resetsAt": at}
			if p >= 100 {
				m["status"] = "exceeded"
			}
			return m
		}
		return map[string]any{"pools": []any{map[string]any{"poolId": "codex", "meters": []any{
			meter("primary", pc["five_hour"], "PT5H", "5h limit", fiveAt), meter("secondary", pc["seven_day"], "P7D", "Weekly limit", weekAt)}}}}
	}
	state := "available"
	if pc["five_hour"] >= 100 || pc["seven_day"] >= 100 {
		state = "exhausted"
	}
	return map[string]any{"pools": []any{map[string]any{"poolId": "plan", "label": "Plan usage", "state": state, "meters": []any{ // quota-status.js:27-52
		map[string]any{"meterId": "five_hour", "label": "5-hour limit", "usedPercent": pc["five_hour"], "window": "PT5H", "resetsAt": fiveAt, "status": status(pc["five_hour"])},
		map[string]any{"meterId": "seven_day", "label": "Weekly limit", "usedPercent": pc["seven_day"], "window": "P7D", "resetsAt": weekAt, "status": status(pc["seven_day"])}}}}}
}

// accountRequest answers auth/status and quota/status itself (false: not
// one, or not advertised): read and written under acctWire, as every push
// of the account's is, so an answer read before a turn's push never goes
// out after it — a real adapter answers from what it holds, in one go.
func (f *fake) accountRequest(m *acp.Message) bool {
	if f.accountMode() == "" {
		return false
	}
	f.acctWire.Lock()
	defer f.acctWire.Unlock()
	switch m.Method {
	case acp.MAuthState:
		_ = f.conn.Reply(m.ID, f.acpStatus(), nil)
	case acp.MQuota:
		_ = f.conn.Reply(m.ID, f.quotaNow(-1), nil)
	default:
		return false
	}
	return true
}

// afterTurn: a turn ran — the adapters push the usage it moved.
func (f *fake) afterTurnQuota() {
	if f.accountMode() == "" {
		return
	}
	f.acctWire.Lock()
	defer f.acctWire.Unlock()
	f.mu.Lock()
	f.quotaTurns++
	f.mu.Unlock()
	if f.planned() {
		_ = f.conn.Notify(acp.MQuotaUpdate, f.quotaNow(-1))
	}
}

// quotaScript plays quota N, quota-out and quota-bad; false: the turn has
// already been answered.
func (f *fake) quotaScript(text string) bool {
	switch {
	case strings.HasPrefix(text, "quota-out"):
		// the push and the refusal under acctWire, and used up from here on:
		// a quota/status answered after says so too
		f.acctWire.Lock()
		defer f.acctWire.Unlock()
		f.mu.Lock()
		f.quotaTurns++
		f.quotaFive, f.quotaSet = 100, true
		id := f.prompt
		f.prompt, f.cur = nil, nil
		f.mu.Unlock()
		q := f.quotaNow(-1)
		_ = f.conn.Notify(acp.MQuotaUpdate, q)
		var reset any
		if pools := q["pools"].([]any); len(pools) > 0 {
			reset = pools[0].(map[string]any)["meters"].([]any)[0].(map[string]any)["resetsAt"]
		}
		data := map[string]any{"poolId": "plan", "meterId": "five_hour", "resetsAt": reset, "errorKind": "rate_limit"} // quota-status.js:201-206
		msg := "Claude AI usage limit reached"
		if f.codexShapes() {
			data, msg = map[string]any{"poolId": "codex", "meterId": "primary", "resetsAt": reset}, "You've hit your usage limit."
		}
		raw, _ := json.Marshal(data)
		_ = f.conn.Reply(id, nil, &acp.Error{Code: acp.CodeQuotaExceeded, Message: msg, Data: raw})
		return false
	case strings.HasPrefix(text, "quota-bad"):
		_ = f.conn.Notify(acp.MQuotaUpdate, map[string]any{"pools": "all of them"})
		_ = f.conn.Notify(acp.MAuthStateUpdate, "broken")
		f.say("quota-bad: still here")
	default:
		n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(text, "quota")), 64)
		if err != nil {
			n = 50
		}
		f.acctWire.Lock()
		f.mu.Lock()
		f.quotaTurns++
		f.quotaFive, f.quotaSet = n, true
		f.mu.Unlock()
		_ = f.conn.Notify(acp.MQuotaUpdate, f.quotaNow(n))
		f.acctWire.Unlock()
		f.say(fmt.Sprintf("quota: %g", n))
	}
	return true
}
