package term

import (
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/signins"
)

// noticeWith is the notice of session id whose text holds want: its data
// (nil when the session logged none).
func noticeWith(t *testing.T, m *Manager, id, want string) map[string]any {
	t.Helper()
	evs, _, _, err := m.AgentEvents(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.Type != EvNotice {
			continue
		}
		if d := edata(e); strings.Contains(d["text"].(string), want) {
			return d
		}
	}
	return nil
}

// A notice that is information alone — who serves the session's model
// calls, why the connector doesn't, what it signs in with — says so
// (`info`), and a client may let its person hide it; one that asks the
// person's trust, says a sign-in failed or expired, or that the connector
// refused a call, never does.
func TestNoticeInfo(t *testing.T) {
	t.Run("the connector", func(t *testing.T) {
		r, f := llmRig(t)
		info := r.openLLM(t, owner, AgentOpen{})
		if d := noticeWith(t, r.m, info.ID, "go through this workspace's LLM connector"); d == nil || d["info"] != true {
			t.Errorf("the connector serves it: %v", d)
		}
		f.mu.Lock()
		refused := f.refused
		f.mu.Unlock()
		refused(429, "xbin_llm_quota_exceeded", "your daily token quota is reached")
		r.until(t, func(e SessionEvent) bool {
			text, _ := edata(e.Event)["text"].(string)
			return e.ID == info.ID && e.Type == EvNotice && strings.Contains(text, "refused a model call")
		})
		if d := noticeWith(t, r.m, info.ID, "refused a model call"); d == nil || d["info"] != nil {
			t.Errorf("a refusal is not information alone: %v", d)
		}
		r.endSession(t, info.ID)

		// it can't have the connector it otherwise would: why, as information
		f.offer.Model = ""
		info = r.openLLM(t, owner, AgentOpen{}) // (said once it is listed: before its agent is idle)
		if d := noticeWith(t, r.m, info.ID, "has no model to start"); d == nil || d["info"] != true {
			t.Errorf("why the connector doesn't serve it: %v", d)
		}
		r.endSession(t, info.ID)
	})

	t.Run("the saved sign-in", func(t *testing.T) {
		r, f, _ := signinRig(t, "--require-login")
		f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
		alice := termAdmin("alice")
		info := r.openLLM(t, alice, AgentOpen{})
		if d := noticeWith(t, r.m, info.ID, "Using your saved sign-in Personal."); d == nil || d["info"] != true {
			t.Errorf("the saved sign-in it uses: %v", d)
		}
		r.endSession(t, info.ID)

		// expired: sign in again — not information alone
		f.set(func() { f.by["alice\x00fake"].ExpiresAt = time.Now().Add(-time.Hour).UnixMilli() })
		info = r.openLLM(t, alice, AgentOpen{})
		if d := noticeWith(t, r.m, info.ID, "expired on"); d == nil || d["info"] != nil {
			t.Errorf("an expired sign-in: %v", d)
		}
		r.endSession(t, info.ID)
		f.set(func() { f.by["alice\x00fake"].ExpiresAt = 0 })

		// a tile someone else can change: xbin asks her trust — not hidden
		f.set(func() { f.owner = "user:bob" })
		info = r.openLLM(t, alice, AgentOpen{})
		d := noticeWith(t, r.m, info.ID, "isn't used here")
		if d == nil || d["info"] != nil || !strings.Contains(d["text"].(string), "say you trust this tile's source") {
			t.Errorf("a trust question: %v", d)
		}
		r.endSession(t, info.ID)
	})
}
