package main

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// covers D292 — on an imported tile live reload never goes onto main, and
// goes onto any other deployment as on every tile. The state's caller-level
// resume is judged for the deployment live reload returns to by default —
// main, while no deployment ever followed the work tree — so it says the
// lock's sentence; bx asks the named deployment's own permission instead of
// refusing a resume the daemon would run.
func TestBxLiveReloadResumeOntoAnImportsDeployment(t *testing.T) {
	locked := map[string]any{"ok": false, "kind": "policy", "refusal": "imported",
		"why": "apps/x runs example.com/acme/x: its code changes by updating the import. To change it, get your change into the repository, or stop following it."}
	mainCan := map[string]any{"deploy": locked, "rollback": locked, "attach": locked, "restart": dlOK}
	st := dlPaused(dlCP).with("lastLiveReload", "", "workTree", map[string]any{"changed": 1, "since": dlCP},
		"deployments", []any{dlDep("main", dlCP, true, mainCan), dlDevDep("c:1111111")},
		"caller", dlCallerCan(map[string]any{"pause": locked, "resume": locked, "reloadNow": locked}))
	after := st.with("seq", 5, "liveReload", "dev", "lastLiveReload", "dev")

	f := newDLFake().on(dlGet, 200, st.json()).
		on(dlPost+"live-reload/resume dry", 200, dlAnswer(st, "impact", dlImpact("c:1111111", "work-tree", false, "deployment"))).
		on(dlPost+"live-reload/resume", 200, dlAnswer(after))
	srv := httptest.NewServer(f)
	defer srv.Close()
	res := dlRun(t, srv.URL, false, "", "live-reload", "resume", "apps/x", "--to", "dev", "--yes")
	if res.code != 0 {
		t.Fatalf("resume onto dev: exit %d\n%s%s", res.code, res.out, res.err)
	}
	want := []string{dlGetURI,
		`POST /api/xbin/deployments/live-reload/resume {"deployment":"dev","dryRun":true,"tile":"apps/x"}`,
		`POST /api/xbin/deployments/live-reload/resume {"deployment":"dev","tile":"apps/x"}`}
	if got := f.take(); len(got) < 3 || !reflect.DeepEqual(got[:3], want) {
		t.Errorf("requests\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}

	// onto main, named or by default: the lock's sentence, and nothing sent
	for _, args := range [][]string{
		{"live-reload", "resume", "apps/x", "--yes"},
		{"live-reload", "resume", "apps/x", "--to", "main", "--yes"},
	} {
		f := newDLFake().on(dlGet, 200, st.json())
		srv := httptest.NewServer(f)
		res := dlRun(t, srv.URL, false, "", args...)
		srv.Close()
		if res.code != exitRefused || !strings.Contains(res.err, "its code changes by updating the import") {
			t.Errorf("%v: exit %d, stderr %q", args, res.code, res.err)
		}
		if got := f.take(); !reflect.DeepEqual(got, []string{dlGetURI}) {
			t.Errorf("%v sent %v", args, got)
		}
	}
}
