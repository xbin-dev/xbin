package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// Cards of the mobile screens in the native commands (native_card.go):
// --card and --width, the boxes lint draws a tile's card at, what the probe
// measured as lint lines, and the pack's card entry.

func TestParseNativeArgsCard(t *testing.T) {
	t.Setenv("XBIN_COMPONENT", "")
	for _, w := range []struct {
		cmd   string
		args  []string
		card  string
		width int
	}{
		{"tree", []string{"apps/x", "--card", "2x3"}, "2x3", 0},
		{"tree", []string{"apps/x", "--card=4xauto", "--width", "820"}, "4xauto", 820},
		{"preview", []string{"--native", "apps/x", "--card", "12X8", "--width=1400"}, "12x8", 1400},
		{"preview", []string{"--native", "apps/x", "--card", "4×3", "--dark", "--size", "430x932"}, "4x3", 0},
		{"tree", []string{"apps/x", "--card", "02x1"}, "2x1", 0},
	} {
		a, err := parseNativeArgs(w.cmd, w.args)
		if err != nil || a.card != w.card || a.cardWidth != w.width || a.widget != "" {
			t.Errorf("%s %v: card %q width %d widget %q, err %v; want %q %d", w.cmd, w.args, a.card, a.cardWidth, a.widget, err, w.card, w.width)
		}
	}
	// --size WxH still sets the preview's page beside a card
	if a, err := parseNativeArgs("preview", []string{"--native", "apps/x", "--card", "2x3", "--size", "430x932"}); err != nil || a.width != 430 || a.height != 932 {
		t.Errorf("preview --card --size: %+v %v", a, err)
	}
	for _, b := range []struct {
		cmd  string
		args []string
		want string
	}{
		{"tree", []string{"apps/x", "--card", "2x9"}, "--card wants <span>x<rows>"},
		{"tree", []string{"apps/x", "--card", "13x3"}, "the span is 1–12"},
		{"tree", []string{"apps/x", "--card", "0x3"}, "the span is 1–12"},
		{"tree", []string{"apps/x", "--card", "small"}, "--card wants"},
		{"tree", []string{"apps/x", "--card"}, "needs a value"},
		{"tree", []string{"apps/x", "--card", "2x3", "--widget"}, "pick one"},
		{"preview", []string{"--native", "apps/x", "--size", "wide", "--card", "4x3"}, "pick one"},
		{"tree", []string{"apps/x", "--width", "820"}, "give --card"},
		{"tree", []string{"apps/x", "--card", "2x3", "--width", "200"}, "--width wants"},
		{"tree", []string{"apps/x", "--card", "2x3", "--width", "ipad"}, "--width wants"},
		{"lint", []string{"--native", "--card", "2x3"}, "unknown flag --card"},
		{"lint", []string{"--native", "--width", "820"}, "unknown flag --width"},
	} {
		if _, err := parseNativeArgs(b.cmd, b.args); err == nil || !strings.Contains(err.Error(), b.want) {
			t.Errorf("%s %v: err %v, want %q", b.cmd, b.args, err, b.want)
		}
	}
	cfg, err := (nativeArgs{card: "4xauto", cardWidth: 820}).probeConfig("preview", []string{"apps/x"})
	if err != nil || cfg.Card != "4xauto" || cfg.CardWidth != 820 || cfg.Widget != "" {
		t.Fatalf("probeConfig with a card: %+v %v", cfg, err)
	}
	b, _ := json.Marshal(cfg)
	if !strings.Contains(string(b), `"card":"4xauto","cardWidth":820`) || strings.Contains(string(b), `"cards"`) || strings.Contains(string(b), `"known"`) {
		t.Errorf("the probe's config: %s", b)
	}
	if (nativeArgs{}).screenWidth() != 390 || (nativeArgs{cardWidth: 820}).screenWidth() != 820 {
		t.Error("screenWidth: a phone unless --width")
	}
}

func TestLintCardBoxes(t *testing.T) {
	box := func(span int, rows string) *nativeCardBox {
		return &nativeCardBox{Span: span, Rows: json.RawMessage(rows)}
	}
	spec := func(b *nativeCardBox, min, max *nativeCardBox) *nativeMobile {
		return &nativeMobile{Card: &nativeCardSpec{nativeCardBox: *b, Min: min, Max: max}}
	}
	for _, w := range []struct {
		name string
		m    *nativeMobile
		want string
	}{
		{"no mobile key: the widget's size classes", nil, ""},
		{"a card entry, no size: the default 2x3", &nativeMobile{Screen: "card.js"}, "2x3"},
		{"a size alone", spec(box(2, "3"), nil, nil), "2x3"},
		{"proposed, min, max", spec(box(4, "4"), box(2, "2"), box(6, "8")), "4x4 2x2 6x8"},
		{"auto last, duplicates once", spec(box(4, `"auto"`), box(2, "2"), box(4, `"auto"`)), "2x2 4xauto"},
		{"counter-go's: 4xauto, min 2x2, max 4xauto", spec(box(4, `"auto"`), box(2, "2"), box(4, `"auto"`)), "2x2 4xauto"},
		{"a box /components wouldn't write is skipped", spec(box(14, "3"), box(2, "2"), nil), "2x3 2x2"},
	} {
		got := strings.Join(lintCardBoxes(nativeComp{Path: "apps/x", Mobile: w.m}), " ")
		if got != w.want {
			t.Errorf("%s: %q, want %q", w.name, got, w.want)
		}
	}
	// /components' JSON as xbind writes it (registry.MobileInfo)
	var c nativeComp
	if err := json.Unmarshal([]byte(`{"path":"apps/c","native":{"entry":"native.js"},"mobile":{"screen":"card.js","card":{"span":4,"rows":"auto","min":{"span":2,"rows":2},"max":{"span":4,"rows":"auto"}}}}`), &c); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(lintCardBoxes(c), " "); got != "2x2 4xauto" || c.Mobile.Screen != "card.js" {
		t.Errorf("from /components: %q %+v", got, c.Mobile)
	}
}

func TestCardFindings(t *testing.T) {
	ms := 300.0
	r := &probeResult{Tile: "apps/x", Tree: []byte(`{"v":1,"root":{"k":"r","t":"screen"}}`), FirstTreeMs: &ms,
		Cards: []cardCheck{
			{Box: "2x2", Drawn: true, BoxW: 167, BoxH: 52, ContentW: 167, ContentH: 140},
			{Box: "4x4", Drawn: true, BoxW: 358, BoxH: 156, ContentW: 358, ContentH: 120},
			{Box: "2x3", Drawn: true, BoxW: 167, BoxH: 104, ContentW: 190, ContentH: 60},
			{Box: "4xauto", Drawn: true, BoxW: 358, BoxH: 140, ContentW: 358, ContentH: 140},
			{Box: "2xauto", Drawn: true, BoxW: 358, BoxH: 364, ContentW: 358, ContentH: 420},
			{Box: "4x3", Drawn: true, State: "error", Text: "the backend said 502"},
			{Box: "4x2", Drawn: true, State: "loading"},
		},
		Actions:     []actionCheck{{Target: "card", K: "r.1.0", T: "button", At: "action", Label: "Reset", Error: `call.path "/api/apps/x/sub/n" is not this tile's own API (/api/apps/x/…)`}},
		Diagnostics: []probeMsg{{Level: "warn", Code: "bad-action", Message: "<kv> rows[0].action: web: \"/c/apps/o/\" is not a page of this tile — dropped", Target: "widget"}},
	}
	fs := runtimeFindings(r)
	for _, w := range []struct{ level, where, substr string }{
		{"warn", "card 2x2", "its content is 167 × 140 pt in a 167 × 52 pt box at the default text size: the app clips it"},
		{"ok", "card 4x4", "fits: 358 × 120 pt of content in its 358 × 156 pt box"},
		{"warn", "card 2x3", "190 × 60 pt in a 167 × 104 pt box"},
		{"ok", "card 4xauto", "an auto card grows to it"},
		{"warn", "card 2xauto", "its content is 358 × 420 pt: past the 8 rows an auto card grows to (358 × 364 pt), the app clips it"},
		{"warn", "card 4x3", "ends in its error state: the backend said 502"},
		{"info", "card 4x2", "ends in its loading state"},
		{"error", "r.1.0", `card action refused: <button "Reset"> action: call.path "/api/apps/x/sub/n" is not this tile's own API`},
		{"error", "", "widget bad-action: <kv> rows[0].action"},
	} {
		found := false
		for _, f := range fs {
			if f.Level == w.level && f.Where == w.where && strings.Contains(f.Message, w.substr) {
				found = true
			}
		}
		if !found {
			t.Errorf("no %s [%s] %q in\n%s", w.level, w.where, w.substr, levels(fs))
		}
	}
	if !runtimeFailed(r) {
		t.Error("a refused action fails the run")
	}
	for _, f := range fs {
		if strings.Contains(f.Message, "·") {
			t.Errorf("a middot in %q", f.Message)
		}
	}
	// a tile that draws no card at its boxes: said once
	none := &probeResult{Tile: "apps/x", Tree: r.Tree, FirstTreeMs: &ms, Cards: []cardCheck{{Box: "2x3"}, {Box: "4x3"}}}
	fs = runtimeFindings(none)
	n := 0
	for _, f := range fs {
		if strings.Contains(f.Message, "draws no card") {
			n++
		}
	}
	if n != 1 || runtimeFailed(none) {
		t.Errorf("no card: %d lines, failed %v\n%s", n, runtimeFailed(none), levels(fs))
	}
}

func TestPackFindingsCardEntry(t *testing.T) {
	jsSyntax = func([]byte) (int, string) { return 0, "" }
	defer func() { jsSyntax = nodeSyntax }()
	files := fakeXbind{
		"/c/apps/x/?native=1&preview=1": {200, fakeDoc},
		"/c/apps/x/native.js":           {200, "import { html } from '/vendor/xb-native.js';\nimport './card.js';"},
		"/c/apps/x/card.js":             {200, "import { widget } from '/vendor/xb-native.js';\nimport { words } from './words.js';"},
		"/c/apps/x/words.js":            {200, "export const words = 1;"},
		"/c/apps/x/big.js":              {200, "export const big = 1;"},
		"/vendor/xb-native.js":          {200, "export const html = 1"},
	}
	comp := nativeComp{Path: "apps/x", Native: &struct {
		Entry string `json:"entry"`
	}{"native.js"}, Mobile: &nativeMobile{Screen: "card.js"}}
	pack := func(body string) fakeXbind {
		f := fakeXbind{}
		for k, v := range files {
			f[k] = v
		}
		f["/c/apps/x/?native=pack"] = struct {
			st   int
			body string
		}{200, body}
		return f
	}
	file := `{"h":"x","size":10,"type":"text/javascript"}`

	held := pack(`{"v":1,"entry":"native.js","screen":"card.js","files":{"native.js":` + file + `,"card.js":` + file + `,"words.js":` + file + `},"vendor":{},"size":30}`)
	if fs := staticLint(held.get, comp); has(fs, "error", "") || !has(fs, "ok", "resolve") {
		t.Fatalf("a held card entry:\n%s", levels(fs))
	}
	notScreen := pack(`{"v":1,"entry":"native.js","screen":"","files":{"native.js":` + file + `,"card.js":` + file + `},"vendor":{},"size":20}`)
	if fs := staticLint(notScreen.get, comp); !has(fs, "error", `the card entry is not the pack's screen (it names "")`) {
		t.Fatalf("the pack names no screen:\n%s", levels(fs))
	}
	skipped := pack(`{"v":1,"entry":"native.js","screen":"card.js","files":{"native.js":` + file + `},"vendor":{},"size":10,` +
		`"skipped":[{"path":"card.js","why":"over 2 MiB"},{"path":"words.js","why":"over 2 MiB"},{"path":"big.js","why":"over 2 MiB"}]}`)
	fs := staticLint(skipped.get, comp)
	for _, w := range []struct{ level, where, substr string }{
		{"error", "card.js", "the card entry is not in the pack"},
		{"warn", "words.js", "not in the pack, and the card loads it: over 2 MiB"},
		{"warn", "big.js", "not in the pack: over 2 MiB"},
	} {
		found := false
		for _, f := range fs {
			if f.Level == w.level && f.Where == w.where && strings.Contains(f.Message, w.substr) {
				found = true
			}
		}
		if !found {
			t.Errorf("skipped: no %s [%s] %q in\n%s", w.level, w.where, w.substr, levels(fs))
		}
	}
	for _, f := range fs {
		if (f.Where == "big.js" || f.Where == "card.js") && strings.Contains(f.Message, "the card loads it") {
			t.Errorf("%s: not the card's import: %q", f.Where, f.Message)
		}
	}
	// the pack's findings are about keeping the card: the imports resolve, and the headless run goes ahead
	if !has(fs, "ok", "3 module(s)") || (tileLint{Findings: fs}).blocked() || (tileLint{Findings: fs}).worst() != "error" {
		t.Errorf("a pack's error blocks nothing, and still fails the lint:\n%s", levels(fs))
	}
	// a tile without a card entry: nothing about one
	plain := comp
	plain.Mobile = nil
	if fs := staticLint(notScreen.get, plain); has(fs, "error", "card entry") {
		t.Fatalf("no card entry, no finding:\n%s", levels(fs))
	}
}

func TestReach(t *testing.T) {
	edges := map[string][]string{"/a": {"/b", "/c"}, "/b": {"/d"}, "/d": {"/b"}, "/e": {"/f"}}
	got := reach("/a", edges, func(s string) string { return strings.TrimPrefix(s, "/") })
	if len(got) != 4 || !got["a"] || !got["b"] || !got["c"] || !got["d"] || got["e"] {
		t.Errorf("reach: %v", got)
	}
	if reach("", edges, func(s string) string { return s }) != nil {
		t.Error("no card entry: nil")
	}
}

// A card's link actions (D350's second round) open nothing in the app unless
// the tile holds cap:open-links: lint says so, and says which hosts it leaves for.
func TestLinkFindings(t *testing.T) {
	r := &probeResult{Links: []string{"https://github.com/acme/api/pull/142"}}
	without := linkFindings(r, nativeComp{Path: "apps/gh"})
	if len(without) != 1 || without[0].Level != "warn" || !strings.Contains(without[0].Message, "cap:open-links") {
		t.Fatalf("without the grant: %+v", without)
	}
	with := linkFindings(r, nativeComp{Path: "apps/gh", Sandbox: []string{"allow-popups", "allow-popups-to-escape-sandbox"}})
	if len(with) != 1 || with[0].Level != "ok" || !strings.Contains(with[0].Message, "github.com") {
		t.Fatalf("with the grant: %+v", with)
	}
	if fs := linkFindings(&probeResult{}, nativeComp{}); fs != nil {
		t.Fatalf("no links: %+v", fs)
	}
}
