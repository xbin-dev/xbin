package host

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// wouldInstall is opencode 1.18.32's own decision (its Npm.install, read
// from the build): a directory it can write to is installed into unless it
// has a node_modules and a lock whose root names every dependency of
// package.json and the one opencode adds. opencode 2.5.1 has no such
// install (TestSeedHoldsForOpencode).
func wouldInstall(t *testing.T, dir string) bool {
	t.Helper()
	if f, err := os.CreateTemp(dir, ".w"); err != nil {
		return false // not writable: skipped
	} else {
		f.Close()
		os.Remove(f.Name())
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err != nil {
		return true
	}
	read := func(name string) map[string]any {
		raw, _ := os.ReadFile(filepath.Join(dir, name))
		var obj map[string]any
		_ = json.Unmarshal(raw, &obj)
		return obj
	}
	want := declared(read("package.json"))
	want[opencodePlugin] = "*"
	pkgs, _ := read("package-lock.json")["packages"].(map[string]any)
	root, _ := pkgs[""].(map[string]any)
	have := declared(root)
	for name := range want {
		if _, ok := have[name]; !ok {
			return true
		}
	}
	return false
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func slurp(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// covers D306 — a config directory in any state opencode's install would
// start from is left in the state it skips, and only the files that had to
// change are written.
func TestSeedOpencodeDir(t *testing.T) {
	const whole = `{
  "name": "mine",
  "lockfileVersion": 3,
  "requires": true,
  "packages": {
    "": {
      "dependencies": {
        "@opencode-ai/plugin": "1.18.32",
        "left-pad": "^1.3.0"
      }
    },
    "node_modules/left-pad": {
      "version": "1.3.0",
      "integrity": "sha512-x"
    }
  }
}
`
	cases := []struct {
		name      string
		files     map[string]string // relative to the directory
		changed   bool
		pkgSame   bool   // package.json's bytes are what they were
		lockHas   string // a name the lock's root must list afterwards
		lockSame  bool
		lockKeeps string // text the lock must still hold
	}{
		{name: "a fresh home", changed: true, lockHas: opencodePlugin},
		{name: "after an install that never ended: packages, no package.json, no lock",
			files: map[string]string{"node_modules/zod/package.json": `{"name":"zod"}`, ".gitignore": "node_modules\n"}, changed: true, lockHas: opencodePlugin},
		{name: "an older opencode's install: package.json, another lock format",
			files:   map[string]string{"package.json": `{"dependencies":{"@opencode-ai/plugin":"1.2.3"}}`, "bun.lock": "{}", "node_modules/@opencode-ai/plugin/package.json": "{}"},
			changed: true, pkgSame: true, lockHas: opencodePlugin},
		{name: "the person's own package.json, the plugin not in it",
			files:   map[string]string{"package.json": "{\n\t\"name\": \"mine\",\n\t\"devDependencies\": {\"left-pad\": \"^1.3.0\"}\n}\n"},
			changed: true, pkgSame: true, lockHas: "left-pad"},
		{name: "a real lock that lacks one dependency",
			files: map[string]string{"package.json": `{"dependencies":{"@opencode-ai/plugin":"1.18.32","left-pad":"^1.3.0","yaml":"^2"}}`,
				"package-lock.json": whole, "node_modules/left-pad/index.js": ""},
			changed: true, pkgSame: true, lockHas: "yaml", lockKeeps: `"integrity": "sha512-x"`},
		{name: "a whole install",
			files: map[string]string{"package.json": `{"dependencies":{"@opencode-ai/plugin":"1.18.32","left-pad":"^1.3.0"}}`,
				"package-lock.json": whole, "node_modules/left-pad/index.js": ""},
			changed: false, pkgSame: true, lockSame: true, lockHas: "left-pad"},
		{name: "a package.json that is not JSON",
			files: map[string]string{"package.json": "{ not json"}, changed: true, pkgSame: true, lockHas: opencodePlugin},
		{name: "a lock that is not JSON",
			files: map[string]string{"package-lock.json": "<<<<<<< ours"}, changed: true, lockHas: opencodePlugin},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "opencode")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			for rel, text := range c.files {
				put(t, filepath.Join(dir, rel), text)
			}
			if _, isWhole := c.files["package-lock.json"]; !wouldInstall(t, dir) && !(isWhole && c.lockSame) {
				t.Fatal("the case doesn't start from a state opencode installs from")
			}
			changed, err := seedOpencodeDir(dir)
			if err != nil || changed != c.changed {
				t.Fatalf("seed: changed %v, %v; want changed %v", changed, err, c.changed)
			}
			if wouldInstall(t, dir) {
				t.Fatalf("opencode would still install:\npackage.json: %s\nlock: %s", slurp(t, filepath.Join(dir, "package.json")), slurp(t, filepath.Join(dir, "package-lock.json")))
			}
			if was, ok := c.files["package.json"]; ok && c.pkgSame && slurp(t, filepath.Join(dir, "package.json")) != was {
				t.Errorf("the person's package.json was rewritten: %q", slurp(t, filepath.Join(dir, "package.json")))
			}
			lock := slurp(t, filepath.Join(dir, "package-lock.json"))
			if c.lockSame && lock != c.files["package-lock.json"] {
				t.Errorf("a whole lock was rewritten:\n%s", lock)
			}
			root, _ := decodeObject([]byte(lock))["packages"].(map[string]any)[""].(map[string]any)
			if _, ok := declared(root)[c.lockHas]; !ok {
				t.Errorf("the lock's root doesn't list %s:\n%s", c.lockHas, lock)
			}
			if c.lockKeeps != "" && !strings.Contains(lock, c.lockKeeps) {
				t.Errorf("the lock lost %s:\n%s", c.lockKeeps, lock)
			}
			if c.lockKeeps != "" && !strings.Contains(lock, `"lockfileVersion": 3`) {
				t.Errorf("the lock's version changed:\n%s", lock)
			}
			for rel := range c.files {
				if strings.HasPrefix(rel, "node_modules/") {
					if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
						t.Errorf("an installed package went: %v", err)
					}
				}
			}
			// again: nothing more to do
			if changed, err := seedOpencodeDir(dir); err != nil || changed {
				t.Errorf("a second run: changed %v, %v", changed, err)
			}
			left, _ := filepath.Glob(filepath.Join(dir, ".package*"))
			if len(left) != 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}

// covers D306 — a directory that can't be written is left alone, as
// opencode leaves it, and the session is not stopped by it.
func TestSeedOpencodeUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	notes := seedOpencode([]string{"opencode", "acp"}, []string{"HOME=" + home}, home)
	if len(notes) != 1 || !strings.Contains(notes[0], "could not be kept from starting") {
		t.Fatalf("notes: %q", notes)
	}
	if wouldInstall(t, dir) {
		t.Fatal("opencode installs into a directory it can't write to?")
	}
}

// covers D306 — the directories are opencode's own: the global one (made
// when it isn't there), ~/.opencode, $OPENCODE_CONFIG_DIR, and each
// .opencode from the session's directory up to the repository's root;
// another agent is left alone.
func TestSeedOpencodeDirs(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	repo := filepath.Join(base, "ws", "repo")
	cwd := filepath.Join(repo, "apps", "x")
	extra := filepath.Join(base, "extra")
	for _, d := range []string{filepath.Join(home, ".opencode"), filepath.Join(repo, ".git"), filepath.Join(repo, ".opencode"), filepath.Join(cwd, ".opencode"),
		filepath.Join(base, "ws", ".opencode"), extra, cwd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"HOME=/nowhere", "HOME=" + home, "OPENCODE_CONFIG_DIR=" + extra}
	want := []string{filepath.Join(home, ".config", "opencode"), extra, filepath.Join(home, ".opencode"), filepath.Join(cwd, ".opencode"), filepath.Join(repo, ".opencode")}
	if got := opencodeConfigDirs(env, cwd); !reflect.DeepEqual(got, want) {
		t.Fatalf("directories:\n got %q\nwant %q (above the repository is not opencode's)", got, want)
	}
	if got := opencodeConfigDirs(append(env, "XDG_CONFIG_HOME="+filepath.Join(base, "xdg")), cwd); got[0] != filepath.Join(base, "xdg", "opencode") {
		t.Fatalf("XDG_CONFIG_HOME: %q", got)
	}
	// no repository: up to the filesystem's root, as opencode's worktree is then
	loose := filepath.Join(base, "loose", "a", "b")
	if err := os.MkdirAll(filepath.Join(base, "loose", ".opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := opencodeConfigDirs([]string{"HOME=" + filepath.Join(base, "none")}, loose); len(got) != 2 || got[1] != filepath.Join(base, "loose", ".opencode") {
		t.Fatalf("a directory in no repository: %q", got)
	}

	notes := seedOpencode([]string{"/usr/local/bin/opencode", "acp"}, env, cwd)
	if len(notes) != len(want) {
		t.Fatalf("notes: %q", notes)
	}
	for _, d := range want {
		if wouldInstall(t, d) {
			t.Errorf("%s: opencode would install", d)
		}
	}
	if _, err := os.Stat(filepath.Join(base, "ws", ".opencode", "node_modules")); err == nil {
		t.Error("a directory above the repository was written to")
	}
	if notes := seedOpencode([]string{"/usr/local/bin/opencode", "acp"}, env, cwd); len(notes) != 0 {
		t.Errorf("a second start said %q", notes)
	}
	other := t.TempDir()
	if notes := seedOpencode([]string{"claude-agent-acp"}, []string{"HOME=" + other}, other); len(notes) != 0 {
		t.Errorf("another agent: %q", notes)
	}
	if _, err := os.Stat(filepath.Join(other, ".config")); err == nil {
		t.Error("another agent's home was written to")
	}
}

// TestSeedHoldsForOpencode is the check to run when the pinned opencode
// moves (docker/rootfs.Dockerfile): with XBIN_TEST_OPENCODE naming an
// opencode binary and the public npm registry in reach, a session started
// in a seeded home fetches nothing from the registry and stays small; with
// XBIN_TEST_OPENCODE_UNSEEDED=1 it shows what the seed is for.
func TestSeedHoldsForOpencode(t *testing.T) {
	bin := os.Getenv("XBIN_TEST_OPENCODE")
	if bin == "" {
		t.Skip("XBIN_TEST_OPENCODE names no opencode binary")
	}
	home, proj := t.TempDir(), t.TempDir()
	env := []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TERM=xterm", "BUN_CONFIG_VERBOSE_FETCH=curl"}
	if os.Getenv("XBIN_TEST_OPENCODE_UNSEEDED") == "" {
		if notes := seedOpencode([]string{bin, "acp"}, env, proj); len(notes) != 1 {
			t.Fatalf("seed: %q", notes)
		}
	}
	seeded := opencodeMade(home) // what the seed left: a first start makes nothing past it (D315)
	cmd := exec.Command(bin, "acp")
	cmd.Env, cmd.Dir = env, proj
	errFile, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = errFile
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	fmt.Fprintln(in, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false}}}`)
	fmt.Fprintf(in, `{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":%q,"mcpServers":[]}}`+"\n", proj)
	made := make(chan bool, 1)
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			if strings.Contains(sc.Text(), `"sessionId"`) {
				made <- true
				return
			}
		}
		made <- false
	}()
	select {
	case ok := <-made:
		if !ok {
			t.Fatal("opencode ended before it made a session")
		}
	case <-time.After(60 * time.Second):
		t.Fatal("no session within a minute")
	}
	peak := 0
	for i := 0; i < 40; i++ { // 20 s: the install starts within the first two
		time.Sleep(500 * time.Millisecond)
		if mb := treeRSS(cmd.Process.Pid) / 1024; mb > peak {
			peak = mb
		}
	}
	said, _ := os.ReadFile(errFile.Name())
	fetched := strings.Count(string(said), "registry.npmjs.org")
	pkgs, _ := os.ReadDir(filepath.Join(home, ".config", "opencode", "node_modules"))
	// 2.x installs what a config names into its cache (its npm service,
	// npm's own code: no Bun fetch to log)
	cached, _ := os.ReadDir(filepath.Join(home, ".cache", "opencode", "npm"))
	t.Logf("peak memory %d MiB (its process tree), %d registry requests, %d packages in node_modules, %d in its npm cache", peak, fetched, len(pkgs), len(cached))
	if os.Getenv("XBIN_TEST_OPENCODE_UNSEEDED") != "" {
		return
	}
	if fetched != 0 || len(pkgs) != 0 || len(cached) != 0 {
		t.Errorf("opencode installed into a seeded home: %d registry requests, %d packages, %d in its npm cache", fetched, len(pkgs), len(cached))
	}
	for d := range opencodeMade(home) {
		if !seeded[d] {
			t.Errorf("opencode's first start made %s, which the seed lacks (opencodeDirs): on an encrypted home that is a mkdir that can fail with ECHILD", d)
		}
	}
	if peak > 1024 {
		t.Errorf("opencode grew to %d MiB in a seeded home", peak)
	}
}

// treeRSS is the resident memory of pid and every process under it, in KiB:
// opencode 2.x does its work in a child (`opencode serve --stdio`).
func treeRSS(pid int) int {
	kids := map[int][]int{}
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, s := range stats {
		raw, err := os.ReadFile(s)
		if err != nil {
			continue
		}
		// pid (comm) state ppid …: the comm may hold spaces, the ) ends it
		rest := string(raw)
		if i := strings.LastIndexByte(rest, ')'); i >= 0 {
			rest = rest[i+1:]
		}
		var state string
		var ppid int
		if n, _ := fmt.Sscanf(rest, " %s %d", &state, &ppid); n == 2 {
			var p int
			fmt.Sscanf(filepath.Base(filepath.Dir(s)), "%d", &p)
			kids[ppid] = append(kids[ppid], p)
		}
	}
	total := 0
	for todo := []int{pid}; len(todo) > 0; todo = todo[1:] {
		raw, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", todo[0]))
		for _, line := range strings.Split(string(raw), "\n") {
			var kb int
			if n, _ := fmt.Sscanf(line, "VmRSS: %d kB", &kb); n == 1 {
				total += kb
			}
		}
		todo = append(todo, kids[todo[0]]...)
	}
	return total
}

// opencodeMade is the directories of home that opencode's start may make —
// the XDG base directories, each one's opencode/ and what is directly in
// it, and ~/.opencode — that exist now; its install's node_modules and its
// lock directories (<name>.lock) aside.
func opencodeMade(home string) map[string]bool {
	out := map[string]bool{}
	for _, root := range []string{".cache", ".config", ".local/share", ".local/state", ".opencode"} {
		base := filepath.Join(home, root)
		if st, err := os.Stat(base); err == nil && st.IsDir() {
			out[root] = true
		}
		top := filepath.Join(base, "opencode")
		if root == ".opencode" {
			top = base
		}
		entries, err := os.ReadDir(top)
		if err != nil {
			continue
		}
		rel, _ := filepath.Rel(home, top)
		out[rel] = true
		for _, e := range entries {
			if e.IsDir() && e.Name() != "node_modules" && !strings.HasSuffix(e.Name(), ".lock") {
				out[filepath.Join(rel, e.Name())] = true
			}
		}
	}
	return out
}

// covers D315 — opencode's own directories are made before it starts, one
// at a time, under $XDG_… where it is set, else under $HOME; nothing that
// is there is changed, and what can't be made is said, never fatal.
func TestSeedOpencodeTree(t *testing.T) {
	home := t.TempDir()
	if notes := seedOpencode([]string{"opencode", "acp"}, []string{"HOME=" + home}, home); len(notes) != 1 {
		t.Fatalf("notes: %q (want only the install's)", notes)
	}
	for _, rel := range []string{".cache/opencode/bin", ".config/opencode", ".local/share/opencode/log", ".local/share/opencode/repos", ".local/state/opencode/locks"} {
		st, err := os.Stat(filepath.Join(home, rel))
		if err != nil || !st.IsDir() {
			t.Errorf("%s: %v", rel, err)
		}
	}
	if got := opencodeMade(home); len(got) == 0 || got[".local/state/opencode/locks"] != true {
		t.Errorf("opencodeMade: %v", got)
	}

	xdg := t.TempDir()
	home2 := t.TempDir()
	put(t, filepath.Join(home2, ".cache", "opencode", "bin"), "a file where opencode keeps a directory")
	env := []string{"HOME=" + home2, "XDG_DATA_HOME=" + filepath.Join(xdg, "data"), "XDG_STATE_HOME=relative/is/ignored"}
	notes := seedOpencode([]string{"opencode", "acp"}, env, home2)
	if len(notes) != 2 || !strings.Contains(notes[0], ".cache/opencode/bin: its directory could not be made ahead of it") {
		t.Fatalf("notes: %q", notes)
	}
	if slurp(t, filepath.Join(home2, ".cache", "opencode", "bin")) != "a file where opencode keeps a directory" {
		t.Error("a file in the way was changed")
	}
	for _, p := range []string{filepath.Join(xdg, "data", "opencode", "log"), filepath.Join(xdg, "data", "opencode", "repos"), filepath.Join(home2, ".local", "state", "opencode", "locks")} {
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home2, ".local", "share")); err == nil {
		t.Error("with XDG_DATA_HOME set, ~/.local/share was made")
	}
	if got := opencodeTree([]string{"HOME=relative"}); len(got) != 0 {
		t.Errorf("no absolute home: %q", got)
	}
}
