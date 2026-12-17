package acp

// account.go — what the agent says of the account it runs on, for display
// only (ACP auth/status and auth/status_update; the older
// _auth/status_update), parsed into Account. Its plan usage is quota.go,
// and the client's side of both (the hook, the asks after a session opens)
// is accountclient.go.
//
// What the pinned adapters send (read in their packages, 2026-12-17):
//
//   - claude-agent-acp 0.117.1 (dist/auth-status.js:74-96): one account,
//     {label, active: true, description?, email?, organization?,
//     _meta: {claudeCode: {kind, detail?, plan?}}} — a /login subscription
//     is "Claude Max" with its email; a setup-token (CLAUDE_CODE_OAUTH_TOKEN)
//     is "Claude subscription", description "OAuth token", and no email
//     (:201-207). It never sends name.
//   - codex-acp 2.15.0 (dist/index.js:37047-37061): {label, active: true,
//     description?, email?, organization?} — "ChatGPT Plus" with the
//     email and the workspace's name; "OpenAI API key" for a key.
//
// ACP asks clients not to log name, email or organization, nor send them
// elsewhere: nothing here logs a value, and an embedder keeps Account out
// of anything others read (xbind: its person alone, never a session's
// events).

import (
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// The account methods (ACP v1, stable since 2026-12-07; schema v1
// AGENT_METHODS.auth_status, CLIENT_METHODS.auth_status_update).
const (
	MAuthState       = "auth/status"        // client → agent: the account(s) it runs on
	MAuthStateUpdate = "auth/status_update" // agent → client: the same, pushed when it changes
)

// AccountStatus is what auth/status (or one of its updates) said: whether
// the agent can start a session unsigned-in (State: authenticated |
// unauthenticated | not_required | unknown — a word this client doesn't
// know is unknown), and the accounts it holds, for display only.
type AccountStatus struct {
	State    string    `json:"state"`
	Accounts []Account `json:"accounts,omitempty"`
}

// Account is one account or credential the agent says it has. Every field
// is the adapter's own words, cleaned (one line, bounded); none is a stable
// identifier and none is a secret (ACP forbids one there).
type Account struct {
	Label        string `json:"label"`                  // "Claude Max", "ChatGPT Plus", "OpenAI API key"
	Description  string `json:"description,omitempty"`  // "OAuth token", "ANTHROPIC_API_KEY"
	Active       bool   `json:"active,omitempty"`       // the agent uses it now
	Name         string `json:"name,omitempty"`         // the person's name, where the adapter says it
	Email        string `json:"email,omitempty"`        // their email, where it says it
	Organization string `json:"organization,omitempty"` // the organisation or workspace it bills
	// Kind and Plan are the adapter's extension words where it sends them
	// (claude-agent-acp's _meta.claudeCode.kind and .plan; the older
	// status's kind and account.plan): account | api_key | gateway |
	// external, and the vendor's raw plan word ("max", "plus").
	Kind string `json:"kind,omitempty"`
	Plan string `json:"plan,omitempty"`
}

// The bounds of what is kept of a report: an adapter is not trusted to keep
// its words short.
const (
	maxAccounts = 8
	maxPools    = 16
	maxMeters   = 16
	maxWord     = 120 // a label, a description, a name
	maxEmail    = 254
)

// Primary is the account the agent uses (the first active one, else the
// first); nil without accounts.
func (s *AccountStatus) Primary() *Account {
	if s == nil || len(s.Accounts) == 0 {
		return nil
	}
	for i := range s.Accounts {
		if s.Accounts[i].Active {
			return &s.Accounts[i]
		}
	}
	return &s.Accounts[0]
}

// ParseAccountStatus reads auth/status's answer or an auth/status_update's
// params. Fields it doesn't know are left out; an account without a label,
// or one that isn't an object, is skipped; params that aren't an object
// with a state are not a status (false).
func ParseAccountStatus(raw json.RawMessage) (AccountStatus, bool) {
	var w struct {
		State    *string           `json:"state"`
		Accounts []json.RawMessage `json:"accounts"`
	}
	if json.Unmarshal(raw, &w) != nil || w.State == nil {
		return AccountStatus{}, false
	}
	out := AccountStatus{State: token(*w.State)}
	if out.State == "" {
		out.State = "unknown"
	}
	for _, r := range w.Accounts {
		if len(out.Accounts) == maxAccounts {
			break
		}
		var a struct {
			Label        string `json:"label"`
			Description  string `json:"description"`
			Active       bool   `json:"active"`
			Name         string `json:"name"`
			Email        string `json:"email"`
			Organization string `json:"organization"`
			Meta         struct {
				ClaudeCode struct {
					Kind string `json:"kind"`
					Plan string `json:"plan"`
				} `json:"claudeCode"`
			} `json:"_meta"`
		}
		if json.Unmarshal(r, &a) != nil {
			continue // a malformed account: the others stand
		}
		acc := Account{Label: word(a.Label, maxWord), Description: word(a.Description, maxWord), Active: a.Active,
			Name: word(a.Name, maxWord), Email: email(a.Email), Organization: word(a.Organization, maxWord),
			Kind: token(a.Meta.ClaudeCode.Kind), Plan: token(a.Meta.ClaudeCode.Plan)}
		if acc.Label == "" {
			continue
		}
		out.Accounts = append(out.Accounts, acc)
	}
	return out, true
}

// ParseLegacyAuthStatus reads the older _auth/status_update's params
// ({authStatus: {kind, label, detail?, account?: {email, plan,
// organization}}}, claude-agent-acp dist/auth-status-reporter.js:63-80,
// codex-acp dist/index.js:58032) as the AccountStatus ACP would say: kind
// "none" is unauthenticated with no account.
func ParseLegacyAuthStatus(raw json.RawMessage) (AccountStatus, bool) {
	var w struct {
		AuthStatus *struct {
			Kind    string `json:"kind"`
			Label   string `json:"label"`
			Detail  string `json:"detail"`
			Account struct {
				Email        string `json:"email"`
				Plan         string `json:"plan"`
				Organization string `json:"organization"`
			} `json:"account"`
		} `json:"authStatus"`
	}
	if json.Unmarshal(raw, &w) != nil || w.AuthStatus == nil || w.AuthStatus.Kind == "" {
		return AccountStatus{}, false
	}
	st := w.AuthStatus
	if st.Kind == "none" {
		return AccountStatus{State: "unauthenticated"}, true
	}
	acc := Account{Label: word(st.Label, maxWord), Description: word(st.Detail, maxWord), Active: true,
		Email: email(st.Account.Email), Organization: word(st.Account.Organization, maxWord),
		Kind: token(st.Kind), Plan: token(st.Account.Plan)}
	if acc.Label == "" {
		return AccountStatus{}, false
	}
	return AccountStatus{State: "authenticated", Accounts: []Account{acc}}, true
}

// word is s on one line, without control characters, trimmed and cut to n
// runes.
func word(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// email is s if it reads as one address, else "".
func email(s string) string {
	s = word(s, maxEmail)
	if strings.ContainsAny(s, " <>\"") || strings.Count(s, "@") != 1 || strings.HasPrefix(s, "@") || strings.HasSuffix(s, "@") {
		return ""
	}
	return s
}

var tokenRe = regexp.MustCompile(`^[a-z0-9_.:-]{1,48}$`)

// token is an enum word (a state, a status, a kind, a plan), lower-cased;
// "" for anything else.
func token(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !tokenRe.MatchString(s) {
		return ""
	}
	return s
}

var durationRe = regexp.MustCompile(`^P(\d{1,4}[YMWD]){0,4}(T(\d{1,5}[HMS]){1,3})?$`)

// duration is an ISO 8601 duration ("PT5H", "P7D", "P1M"); "" otherwise.
func duration(s string) string {
	if s == "P" || s == "PT" || !durationRe.MatchString(s) {
		return ""
	}
	return s
}

// instant is an RFC 3339 time, as UTC to the second; "" otherwise.
func instant(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return ""
	}
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

// amount is a finite number within ±1e15; nil otherwise.
func amount(f *float64) *float64 {
	if f == nil || math.IsNaN(*f) || math.IsInf(*f, 0) || math.Abs(*f) > 1e15 {
		return nil
	}
	v := *f
	return &v
}
