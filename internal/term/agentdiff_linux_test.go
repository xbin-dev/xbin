//go:build linux && integration

// Run with: go test -tags=integration -run '^TestAgentDiff' ./internal/term/
// Needs user namespaces and an unpacked rootfs with git (XBIN_TEST_ROOTFS, or
// the repo's .rootfs from `make rootfs`); skips otherwise.
package term

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// covers D257 (C4) — an agent session's "changed files" never carry a file
// from outside the session's directory. The session runs on a repository in
// the person's tile; in the middle of a turn their terminal there replaces
// a directory ABOVE the session's own with a link (mv a a.real; ln -s … a —
// no race, nothing is checked again), so the path of the session's
// directory now names xbind's data/, or another person's home. The turn's
// snapshot binds the directory from the workspace root without following a
// link: it fails, the session's diffs go off, and neither the turn's
// files.changed event nor the full-patch route says a word of the users
// file, the vault or that home. (It bound the path as it stood: the event's
// patch held them.) An ordinary turn is reported as before.
//
// Every case guards one line, snapper.snapshot's
// confine.ROIn(s.root, s.work) (agentdiff.go): with that bind by the plain
// path each of them carries its secret (red-binds.log, runs 4 and 22). The
// link is above the session's directory in all three, where only the walk
// from the root refuses it. A session directory that is ITSELF made a link
// is not here: a plain bind refuses that too (a last component is opened
// without following it), which is the sandbox's own to prove
// (TestBindSourceFinalLink) — as cases here they passed with the fix
// reverted and proved nothing of it.
func TestAgentDiffStaysInTheSessionDir(t *testing.T) {
	r := newSwapRig(t)
	fake, bx, bins := homeBins(t)
	t.Setenv(agent.FakeEnv, fake)
	r.m.BxPath = bx
	r.m.ExtraBinds = []sandbox.Bind{{Src: bins, Dst: bins, RO: true}} // bind-ok: the test's own binaries
	for _, c := range []struct {
		name, cwd string
		swap      func()
		leaks     []string // what the path names after the swap: never in an event or a patch
	}{
		// …/a/data is xbind's data/
		{"a link to the workspace root above the session's directory", "apps/mine/a/data",
			func() { r.link(t, "apps/mine/a", r.root) }, []string{"USERS-FILE-SECRET", "VAULT-SECRET", "users.json", "vault/dek"}},
		// …/a/victim is another person's home
		{"a link to homes above the session's directory", "apps/mine/a/victim",
			func() { r.link(t, "apps/mine/a", r.at("homes")) }, []string{"VICTIM-HOME-SECRET", `"key"`}},
		// the same data/, by a link that names no path outside the tile
		{"a relative link climbing out of the tile above the session's directory", "apps/mine/a/data",
			func() { r.link(t, "apps/mine/a", "../..") }, []string{"USERS-FILE-SECRET", "VAULT-SECRET", "users.json", "vault/dek"}},
	} {
		for _, user := range []string{"admin", "alice"} {
			t.Run(c.name+"/"+user, func(t *testing.T) {
				r.reset(t)
				if err := os.MkdirAll(r.at(c.cwd), 0o755); err != nil {
					t.Fatal(err)
				}
				gitRepo(t, r.at(c.cwd)) // the session's directory is a repository of the tile's
				info, code, err := r.m.OpenAgentWith(r.who[user], AgentOpen{Cwd: c.cwd, Provider: "fake", Net: "none"})
				if err != nil || code != 200 {
					t.Fatalf("open the agent session: %d %v", code, err)
				}
				defer func() {
					r.m.Kill(info.ID)
					waitNoSessions(t, r.m)
				}()
				_, st, err := r.m.agentOf(info.ID)
				if err != nil {
					t.Fatal(err)
				}
				// turn runs the fake agent's two-second script, with during in
				// its middle, and answers the turn's events once its snapshot ran
				turn := func(during func()) string {
					t.Helper()
					_, from, _, _ := r.m.AgentEvents(info.ID, 0)
					if _, err := r.m.AgentPrompt(context.Background(), info.ID, "slow"); err != nil {
						t.Fatalf("prompt: %v", err)
					}
					// the turn's base is in before during: the prompt waits
					// for it only 2 s (turnStart), and a snapshot — two
					// confined git runs — on a loaded machine takes longer; a
					// change made before it lands is the base's, by design
					st.snap.syncFor(60 * time.Second)
					during()
					var all strings.Builder
					for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(20 * time.Millisecond) {
						evs, next, _, err := r.m.AgentEvents(info.ID, from)
						if err != nil {
							t.Fatalf("events: %v", err)
						}
						from = next
						ended := false
						for _, e := range evs {
							ended = ended || e.Type == agent.EvTurnEnd
						}
						if ended {
							break
						}
						if time.Now().After(deadline) {
							t.Fatal("the turn did not end")
						}
					}
					st.snap.syncFor(60 * time.Second) // the turn's snapshot ran (or failed)
					evs, _, _, _ := r.m.AgentEvents(info.ID, 0)
					for _, e := range evs {
						b, _ := json.Marshal(e)
						all.Write(b)
						all.WriteByte('\n')
					}
					return all.String()
				}
				// an ordinary turn: the tile's terminal adds a file meanwhile
				out := turn(func() {
					if err := os.WriteFile(r.at(c.cwd)+"/added.txt", []byte("ADDED-IN-THE-TURN\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				})
				if !strings.Contains(out, EvFilesChanged) || !strings.Contains(out, "added.txt") || !strings.Contains(out, "ADDED-IN-THE-TURN") {
					t.Fatalf("an ordinary turn's change is not reported:\n%s", tail(out))
				}
				// the swap, mid-turn
				out = turn(c.swap)
				for f, secret := range swapSecrets {
					if strings.Contains(out, secret) {
						t.Errorf("the session's events carry %s", f)
					}
				}
				for _, leak := range c.leaks {
					if strings.Contains(out, leak) {
						t.Errorf("the session's events carry %s, of what the link leads to", leak)
					}
				}
				for n := int64(1); n <= 2; n++ {
					patch, _, err := r.m.AgentDiff(context.Background(), info.ID, "", n, "")
					for f, secret := range swapSecrets {
						if strings.Contains(string(patch), secret) {
							t.Errorf("the full patch of turn %d carries %s (err %v)", n, f, err)
						}
					}
					for _, leak := range c.leaks {
						if strings.Contains(string(patch), leak) {
							t.Errorf("the full patch of turn %d carries %s (err %v)", n, leak, err)
						}
					}
				}
				r.intact(t, user, "")
			})
		}
	}
}
