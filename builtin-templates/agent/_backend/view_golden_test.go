package main

// The paged view without ?compacted=1 is what it was before the option
// existed (D322): every page of the fixture of view_page_test.go, at several
// sizes, against testdata/view_pages.golden.json — written by the code from
// before the option, its transcript-shaped fields compared whole, and the
// page's own key list. Times that move with the clock (a run's created and
// updated, the cursor) are left out. XBIN_UPDATE_GOLDEN=1 writes it again —
// only ever for a change that is meant to move what a page without the
// option answers.

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"
)

const viewGolden = "testdata/view_pages.golden.json"

// pagesOf walks every page of run id newest first with query extra, each
// page normalised: its transcript fields, its top-level keys.
func pagesOf(t *testing.T, id int64, limit int, extra string) []map[string]any {
	t.Helper()
	var out []map[string]any
	q := fmt.Sprintf("?limit=%d%s", limit, extra)
	for guard := 0; guard < 40; guard++ {
		w := serve(handleView, "GET", fmt.Sprintf("/runs/%d/view%s", id, q), id, nil, "")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
		var raw map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		keys := make([]string, 0, len(raw))
		for k := range raw {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		p := map[string]any{"keys": keys}
		for _, k := range []string{"messages", "steps", "links", "messageFiles", "hasOlder", "nextBefore", "compacted", "linkCount", "summaries"} {
			if v, ok := raw[k]; ok {
				p[k] = untimed(v)
			}
		}
		out = append(out, p)
		if raw["hasOlder"] != true {
			break
		}
		q = fmt.Sprintf("?limit=%d&before=%v%s", limit, raw["nextBefore"], extra)
	}
	return out
}

// untimed is v with every clock reading (a number past 2001-09-09 in
// seconds) made 0: the fixture's own times are small.
func untimed(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = untimed(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = untimed(e)
		}
		return out
	case float64:
		if x >= 1e9 {
			return 0.0
		}
	}
	return v
}

func TestViewPagesWithoutTheOptionAsBefore(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	fx := buildPaged(t, ag)
	got := map[string]any{}
	for _, limit := range []int{1, 2, 3, 5, 8, 50} {
		got[fmt.Sprint(limit)] = pagesOf(t, fx.id, limit, "")
	}
	b, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("XBIN_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(viewGolden, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(viewGolden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(b)+"\n" {
		t.Fatalf("a page without ?compacted=1 is not what it was (%s); got:\n%s", viewGolden, b)
	}
	// …and ?compacted=0 is the same as no option
	for _, limit := range []int{2, 50} {
		a, _ := json.Marshal(pagesOf(t, fx.id, limit, ""))
		z, _ := json.Marshal(pagesOf(t, fx.id, limit, "&compacted=0"))
		if string(a) != string(z) {
			t.Fatalf("limit %d: compacted=0 differs from no option", limit)
		}
	}
}
