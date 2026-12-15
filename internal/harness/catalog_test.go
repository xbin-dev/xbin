package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/harness/probe"
)

func TestValidVersion(t *testing.T) {
	for _, v := range []string{"1.2.3", "0.0.0", "2.1.350", "1.2.3-beta.1", "10.20.30-rc1", "1.2.3-0"} {
		if !ValidVersion(v) {
			t.Errorf("%q refused", v)
		}
	}
	for _, v := range []string{"", "1.2", "v1.2.3", "1.2.3 ", " 1.2.3", "1.2.3-", "1.2.3+build", "1.2.3-a b", "1.2.3;rm -rf /",
		"1.2.3\n", "../1.2.3", "1.2.3-$(x)", "1.2.3-" + strings.Repeat("a", 80), "١.٢.٣", "latest"} {
		if ValidVersion(v) {
			t.Errorf("%q accepted", v)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0}, {"1.2.10", "1.2.9", 1}, {"1.10.0", "1.9.9", 1}, {"2.0.0", "10.0.0", -1},
		{"1.2.3-beta", "1.2.3", -1}, {"1.2.3", "1.2.3-rc.1", 1}, {"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1}, {"1.0.0-beta.2", "1.0.0-beta.11", -1}, {"1.0.0-rc.1", "1.0.0-beta.11", 1},
		{"01.2.3", "1.2.3", 0}, {"bad", "1.2.3", 0}, {"1.2.3", "", 0},
	} {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if c.want != 0 {
			if got := compareVersions(c.b, c.a); got != -c.want {
				t.Errorf("compare(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
			}
		}
	}
}

// The base's manifest: valid lines only, bounded, a missing file is
// "unknown" (empty).
func TestReadBuiltin(t *testing.T) {
	root := t.TempDir()
	if got := readBuiltin(root); len(got) != 0 {
		t.Fatalf("no manifest: %v", got)
	}
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "@anthropic-ai/claude-code 2.1.347\n" +
		"@openai/codex   0.160.0\n" +
		"anomalyco/opencode v1.20.0\n" + // not the pattern: refused
		"@google/gemini-cli 0.62.0 extra\n" + // three fields: refused
		"evil $(touch /x)\n" +
		"\n# a comment line\n" +
		"@agentclientprotocol/claude-agent-acp 0.90.1\n"
	if err := os.WriteFile(filepath.Join(root, ManifestPath), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got := readBuiltin(root)
	want := map[string]string{"@anthropic-ai/claude-code": "2.1.347", "@openai/codex": "0.160.0", "@agentclientprotocol/claude-agent-acp": "0.90.1"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	// a huge manifest is read up to its bound, never whole
	big := strings.Repeat("x 1.2.3\n", maxManifest) + "late 9.9.9\n"
	if err := os.WriteFile(filepath.Join(root, ManifestPath), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readBuiltin(root); got["late"] != "" || got["x"] != "1.2.3" {
		t.Fatalf("the bound: %v", got["late"])
	}
}

// The catalog is xbind's: the four harnesses with their packages, each
// program named once, and no source but npm and GitHub in a release build.
func TestCatalog(t *testing.T) {
	cat := Catalog()
	var ids []string
	seen := map[string]bool{}
	for _, h := range cat {
		ids = append(ids, h.ID)
		for _, p := range h.Packages {
			if p.Source != SourceNPM && p.Source != SourceGitHub {
				t.Errorf("%s: %s has source %q", h.ID, p.Name, p.Source)
			}
			for _, b := range p.Bins {
				if seen[b] || b != filepath.Base(b) {
					t.Errorf("program %q", b)
				}
				seen[b] = true
			}
		}
		if h.cli().Name == "" {
			t.Errorf("%s has no CLI", h.ID)
		}
	}
	if strings.Join(ids, " ") != "claude codex gemini opencode" {
		t.Fatalf("catalog: %v", ids)
	}
	oc, _ := lookup(cat, "opencode")
	if u := assetURL(oc.Packages[0], "1.18.32"); !strings.HasPrefix(u, "https://github.com/anomalyco/opencode/releases/download/v1.18.32/opencode-linux-") {
		t.Fatalf("asset URL %s", u)
	}
}

// judge: a program's version may come after a warning; the version is a
// word of some line, never part of a longer one.
func TestJudgeFindsTheVersionLine(t *testing.T) {
	j := job{h: fixtureAt("/x"), found: []Found{{PkgVer: PkgVer{Name: "fakeacp", Version: "0.177.4"}}}}
	out := func(lines ...string) []byte {
		b, _ := json.Marshal(probe.Result{Protocol: 1, Bins: []probe.Bin{{Name: "fakeacp", Said: lines[0], Lines: lines}}})
		return b
	}
	if err := judge(j, "Fake", "fakeacp", out("WARNING: proceeding, even though we could not update PATH", "codex-cli 0.177.4")); err != nil {
		t.Fatalf("a warning first: %v", err)
	}
	if err := judge(j, "Fake", "fakeacp", out("WARNING: x", "codex-cli 0.177.40")); err == nil || !strings.Contains(err.Error(), `said "WARNING: x / codex-cli 0.177.40", not 0.177.4`) {
		t.Fatalf("a longer version: %v", err)
	}
	old, _ := json.Marshal(probe.Result{Protocol: 1, Bins: []probe.Bin{{Name: "fakeacp", Said: "fakeacp 0.177.4"}}}) // a probe without lines
	if err := judge(j, "Fake", "fakeacp", old); err != nil {
		t.Fatalf("said alone: %v", err)
	}
}
