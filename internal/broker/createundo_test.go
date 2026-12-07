package broker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/util"
)

// lateFx is inertFx with a removed tile's state planted under path's names —
// its terminal layer (moved aside by a create) and, for an admin, its
// deployment record and journal (reset by a create, D119i) — through a real
// deployments plane.
func lateFx(t *testing.T, path string, admin bool) (*Broker, *deployments.Plane, auth.Principal) {
	t.Helper()
	b, st := inertFx(t)
	root := b.Reg.Root
	nsWrite(t, root, map[string]string{".xbin/term/" + util.CompKey(path) + "/upper/etc/left": "a removed tile's layer"})
	who := principalFor(t, st, "mallory")
	var dp *deployments.Plane
	if admin {
		who = auth.Principal{Owner: true}
		key := util.TileKey(path)
		nsWrite(t, root, map[string]string{
			"data/deployments/" + key + ".json":         fmt.Sprintf(`{"tile":%q,"owner":"","seq":1}`, path),
			"data/deployments/" + key + "/pending.json": `{"next":2}`,
		})
		dp = &deployments.Plane{Root: root, OwnerRef: st.Owner}
		if err := dp.Boot(); err != nil {
			t.Fatal(err)
		}
		b.DeploymentHooks = DeploymentHooks{ResetDeploymentState: dp.ResetDeploymentState,
			SetAsideDeploymentState: dp.SetAsideDeploymentState, DeploymentLeftovers: dp.DeploymentLeftovers}
		b.ImportPlane = dp // POST /imports goes through the same plane (imports_test.go)
	}
	_ = b.Reg.Rescan()
	return b, dp, who
}

// Fifth review F4: a refusal after each route's writer went through (a
// write failing midway: ENOSPC, EDQUOT, EIO — injected right after the
// writer) leaves the workspace as it was on all five routes: what the writer
// added is removed (the directory too when the route made it, never what was
// there before), the removed tile's runtime state and deployment state are
// put back, the claim dropped. Git import's late refusal is its clone
// failing (no network here).
func TestALateRefusalChangesNothing(t *testing.T) {
	for _, admin := range []bool{false, true} {
		for _, there := range []bool{false, true} {
			if there && !admin {
				continue // a member makes no tile of a directory that holds files (adoptRefusal)
			}
			for _, rt := range createRoutes(t) {
				t.Run(fmt.Sprintf("admin=%v/there=%v/%s", admin, there, rt.name), func(t *testing.T) {
					const path = "apps/late"
					b, dp, who := lateFx(t, path, admin)
					root := b.Reg.Root
					if there {
						nsWrite(t, root, map[string]string{path + "/notes/old.txt": "was there", path + "/empty/.keep": ""})
					}
					testLateRefusal = func(p string) error { return fmt.Errorf("%s: no space left on device (injected)", p) }
					t.Cleanup(func() { testLateRefusal = nil })
					before := wsSnapshot(t, root)
					var was deployments.RecordState
					if dp != nil {
						was = dp.Lookup(path).State
					}
					code, body := rt.call(b, who, path)
					if code < 400 {
						t.Fatalf("premise: not refused: %d %.200s", code, body)
					}
					if d := snapshotDiff(before, wsSnapshot(t, root)); len(d) > 0 {
						t.Errorf("%d %.160s — changed:\n  %s", code, body, strings.Join(d, "\n  "))
					}
					if h, _ := b.Reg.NameHolder(path); h != "" {
						t.Errorf("the claim stayed: %q", h)
					}
					if dp != nil && dp.Lookup(path).State != was {
						t.Errorf("the removed tile's deployment record isn't back in the index: %v, was %v", dp.Lookup(path).State, was)
					}
				})
			}
		}
	}
}

// A create that panics after its claim (a bug in a handler) is undone by
// the route's deferred finish, as a refusal would be (fifth review F4c).
func TestAPanickingCreateIsUndone(t *testing.T) {
	for _, rt := range createRoutes(t) {
		if rt.name == "git import" {
			continue // its writer needs the network
		}
		t.Run(rt.name, func(t *testing.T) {
			const path = "apps/panics"
			b, _, who := lateFx(t, path, true)
			root := b.Reg.Root
			testLateRefusal = func(string) error { panic("a handler's bug") }
			t.Cleanup(func() { testLateRefusal = nil })
			before := wsSnapshot(t, root)
			func() {
				defer func() { _ = recover() }()
				rt.call(b, who, path)
			}()
			if d := snapshotDiff(before, wsSnapshot(t, root)); len(d) > 0 {
				t.Errorf("changed:\n  %s", strings.Join(d, "\n  "))
			}
		})
	}
}

// The reviewer's probe (fifth review F4a): the scaffold failing midway — a
// read-only directory where backend/main.go goes — after xbin.json,
// index.html and go.mod are written. Nothing stays: the next scan makes no
// tile of a partial tree, nor an inert entry.
func TestScaffoldFailingMidwayChangesNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes into a 0555 directory")
	}
	b, _ := keysFixture(t)
	root := b.Reg.Root
	const path = "apps/partial"
	nsWrite(t, root, map[string]string{".xbin/term/" + util.CompKey(path) + "/upper/etc/left": "a removed tile's layer"})
	if err := os.MkdirAll(filepath.Join(root, path, "backend"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, path, "backend"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, path, "backend"), 0o755) })
	_ = b.Reg.Rescan()
	before := wsSnapshot(t, root)
	w := call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"`+path+`","runtime":"go"}`, nil)
	if w.Code < 400 {
		t.Fatalf("premise: not refused: %d %s", w.Code, w.Body)
	}
	if d := snapshotDiff(before, wsSnapshot(t, root)); len(d) > 0 {
		t.Errorf("a refused create changed:\n  %s", strings.Join(d, "\n  "))
	}
	_ = b.Reg.Rescan()
	if _, reg := b.Reg.Component(path); reg {
		t.Error("the partial tree is a tile")
	}
	if _, inert := b.Reg.NameRefusalOf(path); inert {
		t.Error("the partial tree is an inert entry")
	}
}

// A create that goes through drops what it set aside of the removed tile's
// deployment state: the new tile starts in the zero state (D119i).
func TestACreateKeepsTheResetDeploymentState(t *testing.T) {
	const path = "apps/fresh"
	b, dp, who := lateFx(t, path, true)
	if code, body := createRoutes(t)[1].call(b, who, path); code != 200 { // a builtin: it resets before it writes
		t.Fatalf("import: %d %s", code, body)
	}
	if dp.Lookup(path).State != deployments.RecordNone || len(dp.DeploymentLeftovers(path)) > 0 {
		t.Errorf("the removed tile's record survived the create: %v %v", dp.Lookup(path).State, dp.DeploymentLeftovers(path))
	}
	if m, _ := filepath.Glob(filepath.Join(b.Reg.Root, "data", "deployments", ".aside-*")); len(m) != 0 {
		t.Errorf("left aside: %v", m)
	}
	if _, err := os.Stat(filepath.Join(b.Reg.Root, "data", "deployments", util.TileKey(path), "pending.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the removed tile's journal survived the create: %v", err)
	}
}
