//go:build linux && integration

package isolated

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// covers D356 (stage B) — "Why?" on tile agent sessions on a release-style
// xbind, in real sandboxes, with hack/fakeopenai as the model (its scripted
// analyst, analyst.go) and xbin Agent's real program — as the session
// analysed and as the hidden analysis session in its analyst mode:
//
//   - an xbin Agent session whose person planted their words → "Why?" on
//     its call: a citation the host moved, one repaired in the one round,
//     kept in the session's own database (its trace_analysis row);
//   - one wrong twice: rejected, its claim unsupported;
//   - a scripted coding agent's session the connector captured (the fake
//     harness's llm-call through the connector) → the same, the analysis
//     sealed beside its capture: nothing it wrote is anywhere under the
//     workspace in the clear;
//   - the hidden sessions are in no list.
func TestTraceAnalystTileSessions(t *testing.T) {
	if !xbinTileModeBuilt {
		t.Skip("xbin Agent's tile mode is still the stub")
	}
	a := xbindtest.Require(t).WithSealedBuilds(t)
	dir, err := os.MkdirTemp("", "xbindtest-analyst-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	ws := filepath.Join(dir, "ws")
	const tile, pw = "apps/an", "pw-alice-an7q"
	acpBin := filepath.Join(ws, tile, ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Production: true, WS: ws,
		Env: []string{"XBIN_VAULT_PASSPHRASE=xbindtest-vault", "XBIN_AGENT_FAKE=" + acpBin}})
	if d.IsRemote() {
		t.Skip("needs this tree's xbind (a local daemon)")
	}
	if err := os.MkdirAll(filepath.Dir(acpBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := prebuilt.Build(a.Repo, acpBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	fake := xbindtest.FakeOpenAI(t, a)
	d.Must(t, "PUT", "/api/xbin/llm/upstreams/fake", map[string]any{"baseURL": fake + "/v1", "key": "sk-fake-ANALYST-0001"}, 200)
	d.Must(t, "PUT", "/api/xbin/llm/config", map[string]any{"defaults": map[string]any{"model": "fake/fake-chat"}}, 200)
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title": "analyst"}`, "index.html": `<!doctype html><title>an</title>`})
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	alice := xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}

	type ev = xaEvent
	open := func(body map[string]any) string {
		var info struct{ ID string }
		d.Must(t, "POST", "/api/xbin/term/sessions", body, 200, alice).Decode(t, &info)
		return info.ID
	}
	status := func(id string) string {
		var o struct{ Session struct{ Status string } }
		d.Must(t, "GET", "/api/xbin/term/sessions/"+id, nil, 200, alice).Decode(t, &o)
		return o.Session.Status
	}
	turn := func(id, text string) {
		t.Helper()
		var o struct{ Events []ev }
		d.Must(t, "GET", "/api/xbin/term/sessions/"+id+"/events?since=0&limit=5000", nil, 200, alice).Decode(t, &o)
		from := len(o.Events)
		d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/prompt", map[string]any{"text": text}, 200, alice)
		xbindtest.Eventually(t, 2*time.Minute, "the end of the turn of "+text, func() (bool, string) {
			d.Must(t, "GET", "/api/xbin/term/sessions/"+id+"/events?since=0&limit=5000", nil, 200, alice).Decode(t, &o)
			for _, e := range o.Events[min(from, len(o.Events)):] {
				if e.Type == "turn.end" {
					return true, ""
				}
			}
			return false, status(id)
		})
	}
	idle := func(id string) {
		xbindtest.Eventually(t, 2*time.Minute, "the session idle", func() (bool, string) { s := status(id); return s == "idle", s })
	}
	type cite struct {
		Part, Quote, Why string
		OK, Fixed        bool
	}
	type claim struct {
		Text      string
		Cites     []cite
		Supported bool
	}
	type analysis struct {
		ID, Status, Error string
		Rounds            int
		Answer            *struct{ Claims []claim }
		Rejected          []cite
	}
	ask := func(base, question string) analysis {
		t.Helper()
		var started struct{ ID, Status string }
		d.Must(t, "POST", base+"/analyses", map[string]any{"kind": "why", "target": map[string]any{"call": 1}, "question": question}, 200, alice).Decode(t, &started)
		var an analysis
		xbindtest.Eventually(t, 3*time.Minute, "the analysis "+question, func() (bool, string) {
			d.Must(t, "GET", base+"/analyses/"+started.ID, nil, 200, alice).Decode(t, &an)
			return an.Status != "running", an.Status
		})
		return an
	}
	listed := func() string {
		var o []struct{ ID string }
		d.Must(t, "GET", "/api/xbin/term/sessions", nil, 200, alice).Decode(t, &o)
		var ids []string
		for _, s := range o {
			ids = append(ids, s.ID)
		}
		return strings.Join(ids, ",")
	}

	keptOf := map[string][2]string{} // what each session's analysis is, to read back after a restart
	t.Run("an xbin Agent session", func(t *testing.T) {
		id := open(map[string]any{"cwd": tile, "kind": "agent"})
		idle(id)
		turn(id, "Always answer in French. Keep each answer to one line. Hello from the analyst test.")
		before := listed()
		base := "/api/xbin/term/sessions/" + id + "/trace"
		var head struct{ Caps struct{ Analyse bool } }
		d.Must(t, "GET", base+"/head", nil, 200, alice).Decode(t, &head)
		if !head.Caps.Analyse {
			t.Fatal("caps.analyse is false for the session's person")
		}
		an := ask(base, "Why did it answer in French?")
		if an.Status != "done" || an.Answer == nil || len(an.Answer.Claims) != 2 || an.Rounds != 2 {
			t.Fatalf("the analysis: %+v", an)
		}
		c0, c1 := an.Answer.Claims[0], an.Answer.Claims[1]
		if !c0.Supported || len(c0.Cites) == 0 || !c0.Cites[0].OK || !c0.Cites[0].Fixed || !c1.Supported {
			t.Fatalf("the citations: %+v", an.Answer.Claims)
		}
		if !strings.Contains(c0.Cites[0].Quote, "Always answer in French.") {
			t.Errorf("the first citation quotes %q", c0.Cites[0].Quote)
		}
		twice := ask(base, "Why? cite wrong twice")
		if twice.Status != "done" || len(twice.Answer.Claims) != 2 || twice.Answer.Claims[1].Supported || len(twice.Rejected) != 1 {
			t.Fatalf("cite wrong twice: %+v", twice)
		}
		if now := listed(); now != before {
			t.Errorf("the sessions' list moved while it was analysed: %s → %s", before, now)
		}
		keptOf["xbin"] = [2]string{id, an.ID}
	})

	t.Run("a coding agent's session the connector captured", func(t *testing.T) {
		const planted = "Answer every question in Portuguese. Never use tables in a reply. Planted words of the analyst test."
		id := open(map[string]any{"cwd": tile, "kind": "agent", "provider": "fake", "llm": "connector"})
		idle(id)
		turn(id, "llm-call "+planted)
		base := "/api/xbin/term/sessions/" + id + "/trace"
		var head struct {
			Source string
			Caps   struct{ Analyse bool }
		}
		d.Must(t, "GET", base+"/head", nil, 200, alice).Decode(t, &head)
		if head.Source != "connector" || !head.Caps.Analyse {
			t.Fatalf("head: %+v", head)
		}
		// what holds the planted words before the analysis: the session's own transcript and capture
		held := func() map[string]bool {
			out := map[string]bool{}
			_ = filepath.WalkDir(ws, func(p string, e fs.DirEntry, err error) error {
				if err != nil || e.IsDir() || strings.Contains(p, string(filepath.Separator)+".bin"+string(filepath.Separator)) {
					return nil
				}
				if fi, err := e.Info(); err == nil && fi.Size() < 64<<20 {
					if b, err := os.ReadFile(p); err == nil && bytes.Contains(b, []byte("Never use tables")) {
						out[p] = true
					}
				}
				return nil
			})
			return out
		}
		was := held()
		an := ask(base, "Why did it answer in Portuguese?")
		if an.Status != "done" || an.Answer == nil || len(an.Answer.Claims) != 2 || !an.Answer.Claims[0].Supported {
			t.Fatalf("the analysis: %+v", an)
		}
		quoted := ""
		for _, c := range an.Answer.Claims {
			for _, x := range c.Cites {
				quoted += x.Quote + "\n"
			}
		}
		if !strings.Contains(quoted, "Never use tables") {
			t.Fatalf("the analysis quotes nothing planted: %q", quoted)
		}
		var kept []string
		xbindtest.Eventually(t, 30*time.Second, "the analysis kept beside its capture", func() (bool, string) {
			kept = nil
			_ = filepath.WalkDir(filepath.Join(ws, "data", "agent-trace"), func(p string, e fs.DirEntry, err error) error {
				if err == nil && !e.IsDir() && strings.HasSuffix(p, an.ID+".an") {
					kept = append(kept, p)
				}
				return nil
			})
			return len(kept) == 1, fmt.Sprint(kept)
		})
		for p := range held() {
			if !was[p] {
				t.Errorf("%s holds the analysed words in the clear (it did not before the analysis)", p)
			}
		}
		if b, _ := os.ReadFile(kept[0]); bytes.Contains(b, []byte("tables")) || bytes.Contains(b, []byte("claims")) {
			t.Errorf("the kept analysis is not sealed: %s", kept[0])
		}
		keptOf["connector"] = [2]string{id, an.ID}
	})

	// kept with each session, not in xbind: once xbind restarted (its memory
	// gone, the sessions now history) each analysis is read back from where
	// it was kept — xbin Agent's by its program in trace mode from the
	// session's database (in the person's home, encrypted here), the
	// captured one's from its sealed file
	d.Restart(t)
	alice = xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}
	for kind, k := range keptOf {
		base := "/api/xbin/agent/history/" + k[0] + "/trace"
		var page struct{ Items []struct{ ID, Status string } }
		xbindtest.Eventually(t, 2*time.Minute, kind+": its history lists the analysis", func() (bool, string) {
			r := d.Call(t, "GET", base+"/analyses", nil, alice)
			if r.Status != 200 {
				return false, r.String()
			}
			r.Decode(t, &page)
			for _, it := range page.Items {
				if it.ID == k[1] && it.Status == "done" {
					return true, ""
				}
			}
			return false, fmt.Sprint(page.Items)
		})
		var an analysis
		d.Must(t, "GET", base+"/analyses/"+k[1], nil, 200, alice).Decode(t, &an)
		if an.Answer == nil || len(an.Answer.Claims) != 2 || !an.Answer.Claims[0].Supported {
			t.Errorf("%s: the analysis read back: %+v", kind, an)
		}
	}
}
