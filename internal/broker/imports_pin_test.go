package broker

import (
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// covers D288 D289 — a pin names a version the repository publishes. A host
// hands out commits by id that are nobody's release (on the large hosts a
// fork's commits and a pull request's head are fetchable through the parent
// repository): pinning an imported tile to one — by its settings, at its
// creation, or when an existing tile is made to follow the repository — is
// refused with what to pin instead, and nothing changes. A commit of the
// default branch pins as before.
func TestImportPinUnpublishedCommitRefused(t *testing.T) {
	x := newE2E(t)
	const tile = "apps/cal"
	x.importAs("mallory", "calendar", tile, "")
	base := x.repo.Head(t, "main")
	evil := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>from a fork</h1>\n"}, gittest.On("fork-tmp"), gittest.Parents(base), gittest.Msg("fork"))
	x.repo.Git(t, nil, "update-ref", "refs/pull/1/head", evil)
	x.repo.DeleteRef(t, "refs/heads/fork-tmp")
	before := x.dp.Lookup(tile).Record

	refused := func(what string, code int, out map[string]any) {
		t.Helper()
		msg, _ := out["error"].(string)
		if code < 400 || !strings.Contains(msg, "Pin a tag") || !strings.Contains(msg, evil[:7]) {
			t.Errorf("%s: %d %v, want a refusal that says what to pin instead", what, code, out)
		}
	}
	code, out := x.do(x.b.apiImportsSettings, "mallory", "POST", "/imports/settings", `{"tile":"`+tile+`","follow":{"kind":"pin","name":"`+evil+`"}}`)
	refused("settings: pin", code, out)
	if out["refusal"] != "unknown-version" || code != 400 {
		t.Errorf("settings: pin answered %d %v", code, out["refusal"])
	}
	x.finish(tile, out)
	if commit, _ := x.running(tile); commit != base {
		t.Fatalf("main runs %s after the refused pin, want %s", commit, base)
	}
	if got := x.served(tile, "index.html"); got != "<h1>week 1</h1>\n" {
		t.Errorf("main serves %q", got)
	}
	if after := x.dp.Lookup(tile).Record; after.Seq != before.Seq || after.Import.Follow != before.Import.Follow {
		t.Errorf("the refused pin changed the record: follow %+v seq %d, was %+v seq %d", after.Import.Follow, after.Seq, before.Import.Follow, before.Seq)
	}

	// at creation, typed and as a follow
	for _, body := range []string{
		`{"source":"` + x.source("calendar") + `@` + evil + `","path":"apps/cal2"}`,
		`{"source":"` + x.source("calendar") + `@` + evil[:12] + `","path":"apps/cal2"}`,
		`{"source":"` + x.source("calendar") + `","path":"apps/cal2","follow":{"kind":"pin","name":"` + evil + `"}}`,
	} {
		code, out := x.do(x.b.apiImportsCreate, "mallory", "POST", "/imports", body)
		refused("POST /imports "+body, code, out)
		if code != 404 || out["refusal"] != "ref" {
			t.Errorf("POST /imports %s: %d %v", body, code, out["refusal"])
		}
	}
	if _, ok := x.b.Reg.Component("apps/cal2"); ok {
		t.Error("a refused import made a tile")
	}
	code, out = x.do(x.b.apiImportsResolve, "mallory", "GET", "/imports/resolve?source="+x.source("calendar")+"@"+evil, "")
	refused("resolve", code, out)

	// a commit the repository publishes pins, and installs
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Week 2"))
	x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 3</h1>\n"}, gittest.Msg("Week 3"))
	code, out = x.do(x.b.apiImportsSettings, "mallory", "POST", "/imports/settings", `{"tile":"`+tile+`","follow":{"kind":"pin","name":"`+c2+`"}}`)
	if code != 200 {
		t.Fatalf("pinning a commit of main: %d %v", code, out)
	}
	x.finish(tile, out)
	if commit, _ := x.running(tile); commit != c2 || x.served(tile, "index.html") != "<h1>week 2</h1>\n" {
		t.Errorf("after pinning %s main runs %s", c2[:7], commit)
	}

	// the pinned commit is force-pushed away: the tile keeps running it, and a
	// person's check says it is no longer published
	x.repo.ForcePush(t, "main", base)
	x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>rewritten</h1>\n"}, gittest.Msg("Rewritten"))
	x.advance(time.Minute) // past the last check's answer: this one asks the repository
	code, item := x.check("mallory", tile, true)
	if code != 200 {
		t.Fatalf("check: %d %v", code, item)
	}
	cerr, _ := item["state"].(map[string]any)["check"].(map[string]any)["error"].(string)
	if !strings.Contains(cerr, c2[:7]) || !strings.Contains(cerr, "doesn't publish commit") {
		t.Errorf("the check of a retracted pin says %q", cerr)
	}
	if commit, _ := x.running(tile); commit != c2 {
		t.Errorf("a retracted pin moved main to %s", commit)
	}
}
