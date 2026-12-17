package host

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent/acp"
)

// A credential the CLI's own login takes on stdin (Codex's access token:
// codex login --with-access-token): the host runs that login in the private
// key directory before the agent starts. The token reaches the login on
// stdin alone — not its arguments, not the agent's environment — the file
// it writes lands in the private directory, never the person's own; a
// login that fails is noted, masked, and the agent starts without it.
func TestSigninStdinLogin(t *testing.T) {
	const tok = "at-FAKEfakeFAKEfakeFAKEfake0000"
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// the CLI's login, scripted: what it was given on stdin and in argv
	login := filepath.Join(dir, "login.sh")
	script := "#!/bin/sh\nread -r t\necho \"$*\" > \"" + dir + "/argv\"\n[ \"$t\" = bad ] && { echo \"Error logging in: refused $t\" >&2; exit 1; }\nprintf '{\"auth_mode\":\"personalAccessToken\",\"token\":\"%s\"}\\n' \"$t\" > \"$CODEX_HOME/auth.json\"\n"
	if err := os.WriteFile(login, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	var notes bytes.Buffer
	h := New(nil, &notes, &notes)
	h.reaper = reaper
	defer h.dropKeyHome()
	sp := &acp.SpawnSignin{Env: "CODEX_ACCESS_TOKEN=" + tok, Unset: []string{"CODEX_API_KEY"},
		KeyHome: &acp.SpawnKeyHome{Env: "CODEX_HOME", Dir: "$HOME/.codex", File: "auth.json"}, Login: []string{login, "--with-access-token"}}
	env, got := h.applySignin([]string{"HOME=" + home, "PATH=/usr/bin:/bin", "CODEX_API_KEY=sk-other"}, sp)
	if got != signinSaved {
		t.Fatalf("outcome %q (%s)", got, notes.String())
	}
	private := ""
	for _, kv := range env {
		if strings.Contains(kv, tok) || strings.HasPrefix(kv, "CODEX_API_KEY=") || strings.HasPrefix(kv, "CODEX_ACCESS_TOKEN=") {
			t.Fatalf("the agent's environment holds a credential: %q", kv)
		}
		if v, ok := strings.CutPrefix(kv, "CODEX_HOME="); ok {
			private = v
		}
	}
	if private == "" || strings.HasPrefix(private, home) {
		t.Fatalf("CODEX_HOME: %q", private)
	}
	if b, err := os.ReadFile(filepath.Join(private, "auth.json")); err != nil || !bytes.Contains(b, []byte(tok)) {
		t.Fatalf("the login's file in the private directory: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "auth.json")); err == nil {
		t.Fatal("the login wrote into the person's own directory")
	}
	if b, _ := os.ReadFile(filepath.Join(private, "config.toml")); !bytes.Contains(b, []byte("model")) {
		t.Fatal("the person's own config isn't reachable from the private directory")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "argv")); bytes.Contains(b, []byte(tok)) || !bytes.Contains(b, []byte("--with-access-token")) {
		t.Fatalf("the login's arguments: %q", b)
	}
	h.dropKeyHome()

	// a login that fails: noted, the token masked, no directory, no credential
	notes.Reset()
	sp.Env = "CODEX_ACCESS_TOKEN=bad"
	env, _ = h.applySignin([]string{"HOME=" + home, "PATH=/usr/bin:/bin"}, sp)
	for _, kv := range env {
		if strings.HasPrefix(kv, "CODEX_HOME=") || strings.HasPrefix(kv, "CODEX_ACCESS_TOKEN=") {
			t.Fatalf("a failed login left %q", kv)
		}
	}
	if n := notes.String(); !strings.Contains(n, "own login failed") || strings.Contains(n, "refused bad") || !strings.Contains(n, "[redacted]") {
		t.Fatalf("the note: %q", n)
	}
}
