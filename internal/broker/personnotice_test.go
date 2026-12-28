package broker

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/imports"
)

// noticeBoard is what people have in front of them: what they were told and
// nothing has ended since — the inbox's side of a broker's notices.
type noticeBoard struct {
	mu sync.Mutex
	up map[[3]string]PersonNotice // user, tile, ref
	n  int
}

func boardOf(b *Broker) *noticeBoard {
	n := &noticeBoard{up: map[[3]string]PersonNotice{}}
	b.SetPartitionNotice(func(p PersonNotice) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.n++
		n.up[[3]string{p.User, p.Tile, p.Ref}] = p
	})
	b.SetNoticeDone(func(user, tile, ref string) {
		n.mu.Lock()
		defer n.mu.Unlock()
		for k := range n.up {
			if ref != "" && k[1] == tile && k[2] == ref && (user == "" || user == k[0]) {
				delete(n.up, k)
			}
		}
	})
	return n
}

// who has a notice of kind, sorted, with what it asks of them.
func (n *noticeBoard) who(kind string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	for _, p := range n.up {
		if p.Kind != kind {
			continue
		}
		s := p.User
		for word, on := range map[string]bool{"quiet": p.Quiet, "important": p.Important} {
			if on {
				s += " " + word
			}
		}
		if p.Needs {
			s += " needs"
		}
		if p.Unpushed {
			s += " unpushed"
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// covers D438 — a partition mode request stands before every manager until
// it is decided, whoever of them does and however, or the code withdraws it;
// one that is told late, of a request that no longer waits, tells nobody.
func TestSwitchNoticeUntilDecided(t *testing.T) {
	f := newSwitchFx(t)
	f.fill()
	n := boardOf(f.b)
	now := time.Now()
	withSeam(t, &partitionNow, func() time.Time { return now })
	const kind = "tile.partition-switch"
	const managers = "bob important needs, owner important needs, root2 important needs"
	ask := func(partition string) {
		t.Helper()
		f.write(map[string]string{"apps/docs/xbin.json": `{"runtime":"go"` + partition + `,"uses":[{"target":"res:apps/docs/db","role":"writer"}]}`})
		f.rescan()
	}
	stands := func(when, want string) {
		t.Helper()
		waitFor(t, func() bool { return n.who(kind) == want }, when+": want "+want+", have "+n.who(kind))
	}
	ask(`,"partition":["user"]`)
	stands("a request", managers)
	if on, known := f.b.NoticeStands("bob", "apps/docs", switchRef("apps/docs")); !on || !known {
		t.Fatal("a request that waits reads as decided")
	}
	if code, out := f.act(principalFor(t, f.st, "root2"), keepUser); code != 200 {
		t.Fatalf("root2 keeps: %d %v", code, out)
	}
	if got := n.who(kind); got != "" {
		t.Fatalf("decided by root2, it stands before %s", got)
	}
	if on, known := f.b.NoticeStands("bob", "apps/docs", switchRef("apps/docs")); on || !known {
		t.Fatal("a decided request reads as waiting")
	}

	// another within the quiet time: told, not pushed; the code withdraws it
	ask(`,"partition":["user","global"]`)
	stands("another request", strings.ReplaceAll(managers, "needs", "needs unpushed"))
	ask("")
	stands("withdrawn by the code", "")
	// the word of a request that runs after its withdrawal's
	f.b.partitionModeChanged("apps/docs", modeHistory{Op: modeOpRequest, To: &userSpec})
	if got := n.who(kind); got != "" {
		t.Fatalf("told of a request that was withdrawn: %s", got)
	}

	// and the switch itself, by the root token
	now = now.Add(partitionPushQuiet + time.Minute)
	ask(`,"partition":["user"]`)
	stands("a third request", managers)
	if code, out := f.act(auth.Principal{Owner: true}, switchUser); code != 200 {
		t.Fatalf("switch: %d %v", code, out)
	}
	if got := n.who(kind); got != "" {
		t.Fatalf("switched, it stands before %s", got)
	}
}

// covers D438 — another tile's ask for a person's data stands before them
// until they allow it, on whatever page; a second ask after it isn't told.
func TestConsentNoticeUntilAllowed(t *testing.T) {
	f := newEdgeFx(t)
	b := f.b
	n := boardOf(b)
	partRouteConsent(f.partWS, true)
	if d := f.route(instanceOf("apps/q", "user:alice"), "apps/pg"); d.Deny == nil {
		t.Fatal("reached without a consent")
	}
	const kind = "tile.partition-consent"
	waitFor(t, func() bool { return n.who(kind) == "alice important needs" }, "alice is asked")
	ref := consentRef("apps/q", "apps/pg")
	if on, known := b.NoticeStands("alice", "apps/pg", ref); !on || !known {
		t.Fatal("an ask that waits reads as answered")
	}
	if r := call(t, b.apiConsentsAdd, personP(t, f.partWS, "alice"), "POST", "/partitions/consents", `{"from":"apps/q","to":"apps/pg"}`, nil); r.Code != 200 {
		t.Fatalf("allow: %d %s", r.Code, r.Body)
	}
	if got := n.who(kind); got != "" {
		t.Fatalf("allowed, it stands before %s", got)
	}
	if on, known := b.NoticeStands("alice", "apps/pg", ref); on || !known {
		t.Fatal("an allowed ask reads as waiting")
	}
	b.promptConsent("alice", "apps/q", "apps/pg") // the prompt that was on its way
	if got := n.who(kind); got != "" {
		t.Fatalf("asked after she allowed it: %s", got)
	}
}

// covers D438 — a credential made for someone is held before them until they
// answer it, or a newer one takes its place; unanswered for its day, it says
// it took effect, and stands as something they must know. One that isn't
// held is told as that at once.
func TestCredentialNoticeUntilAnswered(t *testing.T) {
	f := newOpsFx(t)
	b := f.b
	b.InstallCredentialGate()
	t.Cleanup(func() { b.Users.SetInviteGate(nil) })
	n := boardOf(b)
	bob, alice := personP(t, f.partWS, "bob"), personP(t, f.partWS, "alice")
	const kind = "account.credential"
	invite := func() {
		t.Helper()
		mustCode(t, call(t, b.apiUsersInvite, bob, "POST", "/", "", map[string]string{"id": "alice"}), 200, "invite alice")
	}
	stands := func(when, want string) {
		t.Helper()
		if got := n.who(kind); got != want {
			t.Fatalf("%s: %q stands, want %q", when, got, want)
		}
	}
	partRouteCredPolicy(t, f.partWS, true)
	invite()
	stands("held", "alice important needs")
	first := b.heldOf("alice")[0].ID
	invite()
	stands("a newer link in its place", "alice important needs")
	id := b.heldOf("alice")[0].ID
	if on, known := b.NoticeStands("alice", "", credentialRef(first)); id == first || on || !known {
		t.Fatal("the replaced link's hold stands")
	}
	mustCode(t, call(t, b.apiCredentialConfirm, alice, "POST", "/", `{"id":"`+id+`","allow":false}`, nil), 200, "refuse")
	stands("refused", "")
	invite()
	b.lapseHeldCredentials(time.Now().Add(credentialHoldFor + time.Minute))
	stands("a day without an answer", "alice")
	partRouteCredPolicy(t, f.partWS, false)
	n.up = map[[3]string]PersonNotice{}
	invite()
	stands("not held", "alice")
}

// covers D438 — an import's notice goes with its alert: an update that is
// there is quiet, one that failed or only a manager may install stands, and
// each ends once nothing waits; a word that comes after its alert changed is
// not said.
func TestImportNoticeFollowsItsAlert(t *testing.T) {
	b, _, _, _ := importFx(t)
	n := boardOf(b)
	now := time.Now()
	withSeam(t, &partitionNow, func() time.Time { return now })
	in := b.ImportNotifier()
	tell := func(kind string) {
		in.Alert("apps/cal", &imports.Alert{Level: "warn", Kind: kind, Message: "m"})
		in.Push("apps/cal", "tile."+kind, "t", "m")
	}
	for kind, want := range map[string]string{
		imports.AlertUpdate: "owner quiet", imports.AlertReview: "owner needs", imports.AlertMoved: "owner needs",
		imports.AlertFailed: "owner", imports.AlertUnreachable: "owner",
	} {
		now = now.Add(partitionPushQuiet)
		tell(kind)
		if got := n.who("tile." + kind); !strings.Contains(", "+got+",", ", "+want+",") {
			t.Errorf("%s: %q, want %q among them", kind, got, want)
		}
		in.Alert("apps/cal", nil)
		if got := n.who("tile." + kind); got != "" {
			t.Errorf("%s, over: %q stands", kind, got)
		}
	}
	tell(imports.AlertFailed)
	now = now.Add(time.Minute)
	tell(imports.AlertReview) // within the quiet time: it takes the first's place, unpushed
	if got := n.who("tile." + imports.AlertReview); !strings.Contains(got, "owner needs unpushed") || n.who("tile."+imports.AlertFailed) != "" {
		t.Errorf("one after another: %q", got)
	}
	in.Alert("apps/cal", nil)
	was := n.n
	in.Push("apps/cal", "tile."+imports.AlertReview, "late", "m")
	in.Alert("apps/cal", &imports.Alert{Kind: imports.AlertUpdate})
	in.Push("apps/cal", "tile."+imports.AlertReview, "late", "m")
	if n.n != was {
		t.Error("told of what no longer stands")
	}
}

// covers D438 — the same through the update service: a version that waits is
// told quietly, and its install by one of them ends it for all.
func TestImportNoticeUntilInstalled(t *testing.T) {
	x := newE2E(t)
	n := boardOf(x.b)
	x.importAs("mallory", "calendar", "apps/cal", `,"policy":{"mode":"notify"}`)
	x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"})
	x.check("mallory", "apps/cal", true)
	const kind = "tile.import-update"
	if got := n.who(kind); !strings.Contains(got, "mallory quiet") || !strings.Contains(got, "owner quiet") {
		t.Fatalf("a version waits: %q", got)
	}
	code, out := x.act("admin", "update", `{"tile":"apps/cal"}`)
	if code != 200 {
		t.Fatalf("update: %d %v", code, out)
	}
	x.finish("apps/cal", out)
	if got := n.who(kind); got != "" {
		t.Fatalf("installed by the owner, it stands before %s", got)
	}
}

// covers D438 — what people were told of a deleted tile ends when it is no
// longer so: a wipe postponed takes back the two that say when; a restore
// takes back all; the wipe takes back all and says its own.
func TestDeletedTileNoticesUntilOver(t *testing.T) {
	gone := func(l *noticeLog) string {
		l.mu.Lock()
		defer l.mu.Unlock()
		var out []string
		for _, r := range l.ended {
			out = append(out, r[strings.LastIndexByte(r, ':')+1:])
		}
		l.ended = nil
		return strings.Join(out, " ")
	}
	del := func(f *delFx) string {
		t.Helper()
		code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
		if code != 200 {
			t.Fatal(code, out)
		}
		return out["id"].(string)
	}
	f := newWipeFx(t)
	heard := listen(f.b)
	id := del(f)
	if w := call(t, f.b.apiTilePostpone, f.admin(), "POST", "/", `{"days":3}`, map[string]string{"id": id}); w.Code != 200 {
		t.Fatalf("postpone: %d %s", w.Code, w.Body)
	}
	if got := gone(heard); got != "soon grace" {
		t.Errorf("postponed: %q", got)
	}
	if code, out := f.restore(f.admin(), id); code != 200 {
		t.Fatalf("restore: %d %v", code, out)
	}
	if got := gone(heard); got != "deleted partitions soon grace failed" {
		t.Errorf("restored: %q", got)
	}

	f = newWipeFx(t)
	heard = listen(f.b)
	id = del(f)
	rec, _ := f.b.tdel().area.Load(id)
	clock := &fakeWipeClock{}
	startedAt(f.b, clock, rec.Committed.Add(time.Minute))
	clock.set(rec.WipeAt.Add(time.Second))
	f.b.wipePass(context.Background())
	f.assertWiped(id)
	if got := gone(heard); got != "deleted partitions soon grace failed" {
		t.Errorf("wiped: %q", got)
	}
	if k := heard.kinds("admin"); k[len(k)-1] != "tile.wiped" {
		t.Errorf("the admin heard %v", k)
	}
	refs := map[string]bool{}
	for _, m := range heard.sent {
		refs[m.Ref] = true
	}
	if !refs[toldRef(id, toldDeleted)] { // the refs it ends are the ones it told
		t.Errorf("the refs told: %v", refs)
	}
}
