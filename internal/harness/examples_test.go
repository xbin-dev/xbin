package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/harness/probe"
)

// TestWriteExamples writes realistic answers of GET /agent/harnesses into
// the directory XBIN_HARNESS_EXAMPLES names — for the people writing the
// settings window — made by the service itself over the real catalog, a
// base that says the image's pins, an index answering the registries'
// latest of 2026-12-15 and a fake sandbox. Skipped without the variable.
func TestWriteExamples(t *testing.T) {
	out := os.Getenv("XBIN_HARNESS_EXAMPLES")
	if out == "" {
		t.Skip("set XBIN_HARNESS_EXAMPLES=<dir> to write the example answers")
	}
	latest := map[string]string{
		"@agentclientprotocol/claude-agent-acp": "0.117.1", "@anthropic-ai/claude-code": "2.1.347",
		"@agentclientprotocol/codex-acp": "2.15.0", "@openai/codex": "0.177.4", "@google/gemini-cli": "0.73.0",
	}
	reg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/anomalyco/opencode/") {
			_, _ = w.Write([]byte(`{"tag_name":"v2.5.1","assets":[{"name":"` + openCodeAsset() + `","digest":"sha256:` + strings.Repeat("3f", 32) + `"}]}`))
			return
		}
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/latest")
		if v, ok := latest[name]; ok {
			_, _ = w.Write([]byte(`{"name":"` + name + `","version":"` + v + `"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer reg.Close()
	rootfs := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootfs, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "@anthropic-ai/claude-code 2.1.280\n@openai/codex 0.156.1\n@agentclientprotocol/claude-agent-acp 0.81.1\n" +
		"@agentclientprotocol/codex-acp 1.13.1\n@google/gemini-cli 0.60.0\nanomalyco/opencode 1.18.32\n"
	if err := os.WriteFile(filepath.Join(rootfs, ManifestPath), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	auto := false
	s := New(Config{Dir: filepath.Join(t.TempDir(), "harness"), Rootfs: rootfs, Bx: "/opt/xbin/bin/bx", Isolated: true, Xbind: "0.3.99",
		Index: Index{NPM: reg.URL, GitHub: reg.URL, Client: reg.Client()}, Now: clock,
		AutoUpdate: func() bool { mu.Lock(); defer mu.Unlock(); return auto },
		Shown:      func(id string) bool { return id != "opencode" }}) // the workspace's bound leaves OpenCode out
	defer s.Close()
	bins := map[string]string{}
	for _, h := range s.cat {
		for _, p := range h.Packages {
			for _, b := range p.Bins {
				bins[b] = p.Name
			}
		}
	}
	block := make(chan struct{})
	var blocking bool
	gemini := ""
	s.runner = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if len(c.Argv) > 1 && c.Argv[1] == "__harness-probe" {
			spec, _ := probe.ParseArgs(c.Argv[2:])
			var r probe.Result
			r.Protocol = 1
			for _, b := range spec.Bins {
				said := latest[bins[b]]
				if b == "gemini" && gemini != "" {
					said = gemini
				}
				r.Bins = append(r.Bins, probe.Bin{Name: b, Said: said})
			}
			o, _ := json.Marshal(r)
			return confine.Result{Stdout: o}, nil
		}
		mu.Lock()
		b := blocking
		mu.Unlock()
		if b {
			<-block
		}
		return confine.Result{}, os.MkdirAll(filepath.Join(c.DirFrom, "bin"), 0o755)
	}
	write := func(name string) {
		t.Helper()
		b, err := json.MarshalIndent(s.View(), "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, name), append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wait := func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); s.View().Busy != ""; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("busy")
			}
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. unavailable: no isolation
	un := New(Config{Dir: filepath.Join(t.TempDir(), "h"), Rootfs: rootfs, Xbind: "0.3.99"})
	b, _ := json.MarshalIndent(un.View(), "", "  ")
	if err := os.WriteFile(filepath.Join(out, "unavailable.json"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	// 2. every coding agent built in, each with an update
	if err := s.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	write("builtin-updates-available.json")
	// 3. one installing
	mu.Lock()
	blocking = true
	mu.Unlock()
	advance(5 * time.Minute)
	if err := s.Update("claude"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); harnessOf(s.View(), "claude").State != "installing"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never installing")
		}
	}
	write("installing.json")
	mu.Lock()
	blocking = false
	mu.Unlock()
	close(block)
	wait()
	// 4. one failed, with its reason (and auto-update switched on)
	gemini = "0.72.0"
	mu.Lock()
	auto = true
	mu.Unlock()
	advance(time.Hour)
	if err := s.Update("gemini"); err != nil {
		t.Fatal(err)
	}
	wait()
	write("failed.json")
	// 5. one managed, with the previous release kept
	latest["@anthropic-ai/claude-code"] = "2.1.350"
	advance(26 * time.Hour)
	if err := s.Update("claude"); err != nil {
		t.Fatal(err)
	}
	wait()
	write("managed-previous-kept.json")
	if h := harnessOf(s.View(), "claude"); h.Active.Source != "managed" || len(h.Releases) != 2 {
		t.Fatalf("claude: %+v", h)
	}

	// 6. after an xbin upgrade: the current image carries every latest
	// version, an older image (still pinned by a sandbox) carries the old
	// pins — every coding agent has an update for the older image; claude
	// has been updated for it (built in for new sessions, the release kept
	// active for the older image)
	up := filepath.Join(t.TempDir(), "rootfs")
	upManifest := "@anthropic-ai/claude-code 2.1.350\n@openai/codex 0.177.4\n@agentclientprotocol/claude-agent-acp 0.117.1\n" +
		"@agentclientprotocol/codex-acp 2.15.0\n@google/gemini-cli 0.73.0\nanomalyco/opencode 2.5.1\n"
	for dir, m := range map[string]string{up: upManifest, up + "-v0.3.97": manifest} {
		if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ManifestPath), []byte(m), 0o644); err != nil {
			t.Fatal(err)
		}
		ver := "v0.3.98"
		if dir != up {
			ver = "v0.3.97"
		}
		if err := os.WriteFile(filepath.Join(dir, "etc", "xbin-base-version"), []byte(ver+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s = New(Config{Dir: filepath.Join(t.TempDir(), "harness"), Rootfs: up, Bx: "/opt/xbin/bin/bx", Isolated: true, Xbind: "0.3.99",
		Index: Index{NPM: reg.URL, GitHub: reg.URL, Client: reg.Client()}, Now: clock,
		AutoUpdate: func() bool { return false }, Shown: func(id string) bool { return id != "opencode" }})
	defer s.Close()
	s.runner = func(ctx context.Context, c confine.Cmd) (confine.Result, error) {
		if len(c.Argv) > 1 && c.Argv[1] == "__harness-probe" {
			spec, _ := probe.ParseArgs(c.Argv[2:])
			r := probe.Result{Protocol: 1}
			for _, b := range spec.Bins {
				r.Bins = append(r.Bins, probe.Bin{Name: b, Said: latest[bins[b]]})
			}
			o, _ := json.Marshal(r)
			return confine.Result{Stdout: o}, nil
		}
		return confine.Result{}, os.MkdirAll(filepath.Join(c.DirFrom, "bin"), 0o755)
	}
	if err := s.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	advance(time.Hour)
	if err := s.Update("claude"); err != nil {
		t.Fatal(err)
	}
	wait()
	write("older-images.json")
	v := s.View()
	if c, g := harnessOf(v, "claude"), harnessOf(v, "gemini"); c.Active.Source != "builtin" || len(c.Releases) != 1 || !c.Releases[0].Active || c.UpdateScope != "" ||
		g.UpdateScope != ScopeOlder || g.OlderImages != 1 || !g.Update {
		t.Fatalf("older images: claude %+v, gemini %+v", c, g)
	}
}

// harnessOf is v's row of id (the zero row for none).
func harnessOf(v View, id string) HarnessView {
	for _, h := range v.Harnesses {
		if h.ID == id {
			return h
		}
	}
	return HarnessView{}
}
