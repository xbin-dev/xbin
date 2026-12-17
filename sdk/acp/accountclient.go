package acp

// accountclient.go — the client's side of the agent's account and plan
// usage (account.go, quota.go): the reports an embedder's
// ClientOptions.Account hears, and where they come from —
//
//   - auth/status_update and quota/status_update, whenever the agent
//     pushes one (each a full snapshot);
//   - the older _auth/status_update, from an agent that doesn't advertise
//     auth/status and hasn't sent one (claude-agent-acp before ACP's
//     auth/status; both pinned adapters send both, the ACP one wins);
//   - once a session is open, one auth/status and one quota/status asked
//     of an agent that advertised them (agentCapabilities.auth.status,
//     .quota) — a running adapter answers from what it holds; the client
//     never starts anything to learn either;
//   - a turn the plan's limit refused (-32003): its pool, meter and reset.
//
// None of it is an Event: a session's events are read by whoever may read
// the session, and the account's name, email, organisation and usage are
// its person's alone — the embedder decides who sees a report. Nothing
// here logs a value (ACP: "Clients SHOULD NOT log name, email, or
// organization"). An agent that sends none of it produces no report, and a
// malformed one is dropped without a word in the session.

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// AccountReport is one thing the agent said about its account: exactly one
// of Status, Quota and Exceeded is set.
type AccountReport struct {
	// Status: the account(s) it runs on (auth/status, an update, or — with
	// Legacy — the older _auth/status_update).
	Status *AccountStatus
	Legacy bool
	// Quota: a full snapshot of its plan usage, replacing the last.
	Quota *QuotaStatus
	// Exceeded: a turn the plan's limit refused just now.
	Exceeded *QuotaExceeded
}

// AuthCapabilities is agentCapabilities.auth: status ({}: auth/status and
// its updates), logout.
type AuthCapabilities struct {
	Status *struct{} `json:"status,omitempty"`
	Logout *struct{} `json:"logout,omitempty"`
}

// accountAskTimeout bounds each ask after a session opens: an adapter's
// auth/status may run its CLI's own probe (claude-agent-acp: 5 s).
const accountAskTimeout = 20 * time.Second

// accountState is a client's share: what the agent advertised and whether
// it spoke ACP's auth/status yet.
type accountState struct {
	mu         sync.Mutex
	authStatus bool // agentCapabilities.auth.status
	quota      bool // agentCapabilities.quota
	acpSeen    bool // an auth/status answer or update came: the older status is not used again
}

// noteAccountCaps keeps what initialize advertised.
func (c *Client) noteAccountCaps(caps *AgentCapabilities) {
	c.acct.mu.Lock()
	defer c.acct.mu.Unlock()
	c.acct.authStatus = caps != nil && caps.Auth != nil && caps.Auth.Status != nil
	c.acct.quota = caps != nil && caps.Quota != nil
}

// onAccountNotify takes auth/status_update and quota/status_update; false
// for any other notification.
func (c *Client) onAccountNotify(m *Message) bool {
	switch m.Method {
	case MAuthStateUpdate:
		if st, ok := ParseAccountStatus(m.Params); ok {
			c.acct.mu.Lock()
			c.acct.acpSeen = true
			c.acct.mu.Unlock()
			c.reportStatus(st, false)
		}
		return true
	case MQuotaUpdate:
		if q, ok := ParseQuotaStatus(m.Params); ok {
			c.reportAccount(AccountReport{Quota: &q})
		}
		return true
	}
	return false
}

// onLegacyAuth is the older _auth/status_update, as an account report from
// an agent that speaks no auth/status.
func (c *Client) onLegacyAuth(params json.RawMessage) {
	c.acct.mu.Lock()
	use := !c.acct.authStatus && !c.acct.acpSeen
	c.acct.mu.Unlock()
	if !use {
		return
	}
	if st, ok := ParseLegacyAuthStatus(params); ok {
		c.reportStatus(st, true)
	}
}

// reportStatus hands a status on — except "signed out" or "unknown" while
// the agent runs on the host's own credential (credential.go): its probe
// isn't believed then, as for AuthState, and the last word stands.
func (c *Client) reportStatus(st AccountStatus, legacy bool) {
	if st.State != "authenticated" && st.State != "not_required" && c.injected() {
		return
	}
	if st.State == "unknown" && len(st.Accounts) == 0 {
		return // it knows nothing yet: no word
	}
	c.reportAccount(AccountReport{Status: &st, Legacy: legacy})
}

func (c *Client) reportAccount(r AccountReport) {
	if c.opts.Account != nil {
		c.opts.Account(c.cfg, r)
	}
}

// askAccount asks a freshly opened session's agent, once, for its account
// and its plan usage — what it advertised, nothing else — and reports the
// answers. In the background: a slow answer holds up nothing.
func (c *Client) askAccount() {
	if c.opts.Account == nil {
		return
	}
	c.acct.mu.Lock()
	auth, quota := c.acct.authStatus, c.acct.quota
	c.acct.mu.Unlock()
	if !auth && !quota {
		return
	}
	go func() {
		if auth {
			var raw json.RawMessage
			ctx, cancel := context.WithTimeout(context.Background(), accountAskTimeout)
			err := c.conn.CallCtx(ctx, MAuthState, struct{}{}, &raw)
			cancel()
			if st, ok := ParseAccountStatus(raw); err == nil && ok {
				c.acct.mu.Lock()
				c.acct.acpSeen = true
				c.acct.mu.Unlock()
				c.reportStatus(st, false)
			}
		}
		if quota {
			var raw json.RawMessage
			ctx, cancel := context.WithTimeout(context.Background(), accountAskTimeout)
			err := c.conn.CallCtx(ctx, MQuota, struct{}{}, &raw)
			cancel()
			if q, ok := ParseQuotaStatus(raw); err == nil && ok {
				c.reportAccount(AccountReport{Quota: &q})
			}
		}
	}()
}

// turnError is a failed turn's words for the session's record, and its
// kind: a Quota exceeded is reported (when it resets is its person's, not
// the record's) and reads QuotaExceededText, kind "quota_exceeded"; any
// other error is authHint's.
func (c *Client) turnError(err error) (detail, kind string) {
	if q, ok := QuotaExceededOf(err); ok {
		c.reportAccount(AccountReport{Exceeded: &q})
		return QuotaExceededText, "quota_exceeded"
	}
	return c.authHint(err).Error(), ""
}
