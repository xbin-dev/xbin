package broker

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// The Code panel's git answers are only shown: a diff or a history says as
// much as the tile's writers made the change say. Past their bound (the
// whole of it was held in xbind's memory up to v0.3.85) a diff is cut at a
// line and a history leaves out the commit it cut into — no churn counted
// short — each answer saying so (truncated, and a note in words); under it
// nothing changes.
func TestCodeGitShownBound(t *testing.T) {
	b := testBroker(t)
	root := b.Reg.Root
	dir := filepath.Join(root, "apps", "calendar")
	if err := gitInitComponent(root, dir); err != nil {
		t.Skipf("no git here: %v", err)
	}
	commit := func(files map[string]string, msg string) {
		t.Helper()
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, args := range [][]string{{"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", msg}} {
			if _, err := tileGit(root, dir, nil, args...); err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
		}
	}
	many := map[string]string{}
	for i := range 40 {
		many[fmt.Sprintf("f%02d.txt", i)] = "x\n"
	}
	commit(many, "forty files")
	commit(map[string]string{"one.txt": "1\n"}, "one file")
	if err := os.WriteFile(filepath.Join(dir, "one.txt"), []byte(strings.Repeat("a line of the change\n", 40)), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func(path string) map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r = r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{Owner: true}))
		w := httptest.NewRecorder()
		if strings.HasPrefix(path, "/git/log") {
			b.apiGitLog(w, r)
		} else {
			b.apiGitDiff(w, r)
		}
		var out map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return out
	}
	const diffQ, logQ = "/git/diff?component=apps/calendar", "/git/log?component=apps/calendar"
	full, fullLog := get(diffQ), get(logQ)
	commits := fullLog["commits"].([]any)
	if full["truncated"] != nil || full["note"] != nil || fullLog["truncated"] != nil || len(commits) != 3 {
		t.Fatalf("under the bound: diff %v, log %v", full, fullLog)
	}

	defer func(n int) { codeShownMax = n }(codeShownMax)
	codeShownMax = 300
	d := get(diffQ)
	diff, whole := d["diff"].(string), full["diff"].(string)
	if d["truncated"] != true || len(diff) > 300 || len(diff) == 0 || !strings.HasSuffix(diff, "\n") || !strings.HasPrefix(whole, diff) {
		t.Errorf("a diff over its bound: %q truncated %v; want its first lines, within 300 bytes, truncated", diff, d["truncated"])
	}
	if want := "the diff is over 300 bytes: only its first 300 bytes are shown"; d["note"] != want {
		t.Errorf("a diff over its bound: note %q, want %q", d["note"], want)
	}

	// the newest commit fits; the forty-file one past it is cut into
	codeShownMax = 250
	l := get(logQ)
	cut := l["commits"].([]any)
	if l["truncated"] != true || len(cut) != 1 || fmt.Sprint(cut[0]) != fmt.Sprint(commits[0]) {
		t.Errorf("a history over its bound: %v truncated %v; want the newest commit whole, the one cut into left out", cut, l["truncated"])
	}
	if want := "the history's file lists are over 250 bytes: only the 1 newest commits that fit are listed"; l["note"] != want {
		t.Errorf("a history over its bound: note %q, want %q", l["note"], want)
	}
}
