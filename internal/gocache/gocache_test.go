package gocache

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The test binary is the cache helper of the go commands that the tests run,
// as bx is in a build: GOCACHEPROG="<it> __go-cache <shared>…".
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "__go-cache" {
		n, err := Serve(os.Stdin, os.Stdout, Caches{Own: os.Getenv("GOCACHE"), Shared: os.Args[2:]})
		if err == nil {
			err = os.WriteFile(os.Getenv("TEST_COUNTS"), fmt.Appendf(nil, "%d %d %d %d", n.Shared, n.Own, n.Miss, n.Put), 0o644)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// goRun runs the go command with its cache at cache; shared, when there are
// any, through the helper.
func goRun(t *testing.T, dir, cache string, shared []string, args ...string) (said string, n Counts) {
	t.Helper()
	counts := filepath.Join(t.TempDir(), "counts")
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOCACHE="+cache, "GOFLAGS=", "GOWORK=off", "CGO_ENABLED=0", "GOPROXY=off", "TEST_COUNTS="+counts, "GOCACHEPROG=")
	if shared != nil {
		self, err := os.Executable()
		if err != nil {
			t.Skip("no path of the test binary:", err)
		}
		cmd.Env = append(cmd.Env, "GOCACHEPROG="+strings.Join(append([]string{self, "__go-cache"}, shared...), " "))
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	if shared != nil {
		b, err := os.ReadFile(counts)
		if err != nil {
			t.Fatalf("the helper didn't end by itself: %v\n%s", err, out)
		}
		if _, err := fmt.Sscan(string(b), &n.Shared, &n.Own, &n.Miss, &n.Put); err != nil {
			t.Fatal(err)
		}
	}
	return string(out), n
}

// The go command itself is the client: a first build takes Go's library from
// a shared cache that a plain go command filled, compiles only what is the
// module's own and leaves the binary that a build without the helper leaves;
// the next finds all of it; and a go command without the helper, as an xbind
// from before it runs, reads what the helper wrote.
func TestWithGo(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go")
	}
	b, err := exec.Command("go", "env", "GOCACHE").Output()
	machine := strings.TrimSpace(string(b))
	if err != nil || machine == "" || machine == "off" {
		t.Skip("no build cache:", err)
	}
	module := func(files map[string]string) (dir string) {
		dir = t.TempDir()
		for name, text := range files {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	const mod = "module x\n\ngo 1.24\n"
	// the shared cache is this machine's, with Go's library in it as a plain
	// go command compiles it
	goRun(t, module(map[string]string{"go.mod": mod, "main.go": "package main\n\nfunc main() {}\n"}), machine, nil, "build", "-o", os.DevNull, ".")
	src := module(map[string]string{
		"go.mod":     mod,
		"main.go":    "package main\n\nimport \"x/lib\"\n\nfunc main() { println(lib.Name) }\n",
		"lib/lib.go": "package lib\n\nconst Name = \"x\"\n",
	})
	own, bin := t.TempDir(), filepath.Join(t.TempDir(), "bin")
	build := func(cache string, shared ...string) ([]byte, int, Counts) {
		t.Helper()
		said, n := goRun(t, src, cache, shared, "build", "-x", "-buildvcs=false", "-o", bin, ".")
		b, err := os.ReadFile(bin)
		if err == nil {
			err = os.Remove(bin)
		}
		if err != nil {
			t.Fatal(err)
		}
		return b, strings.Count(said, "/compile -o "), n
	}
	first, compiled, n := build(own, machine)
	if compiled != 2 || n.Shared == 0 || n.Miss == 0 || n.Put == 0 || n.Own != 0 {
		t.Errorf("the first build compiled %d packages, want the module's 2; %+v", compiled, n)
	}
	if _, compiled, n := build(own, machine); compiled != 0 || n.Own == 0 {
		t.Errorf("the second build compiled %d packages; %+v", compiled, n)
	}
	if plain, compiled, _ := build(machine); !bytes.Equal(plain, first) || compiled != 2 {
		t.Errorf("a build without the shared cache leaves another binary (it compiled %d packages)", compiled)
	}
	if said, _ := goRun(t, src, own, nil, "build", "-x", "./lib"); strings.Contains(said, "/compile -o ") {
		t.Errorf("a go command without the helper doesn't find what the helper wrote:\n%s", said)
	}
}

// client writes requests as the go command does, and reads the answers.
type client struct {
	t   *testing.T
	in  bytes.Buffer
	ids int64
}

func (c *client) ask(command string, action []byte, body *string) int64 {
	c.ids++
	q := map[string]any{"ID": c.ids, "Command": command}
	if action != nil {
		q["ActionID"] = action
	}
	if body != nil {
		sum := sha256.Sum256([]byte(*body))
		q["OutputID"] = sum[:]
		if *body != "" {
			q["BodySize"] = len(*body)
		}
	}
	b, err := json.Marshal(q)
	if err != nil {
		c.t.Fatal(err)
	}
	c.in.Write(append(b, "\n\n"...))
	if body != nil && *body != "" {
		fmt.Fprintf(&c.in, "%q\n", base64.StdEncoding.EncodeToString([]byte(*body)))
	}
	return c.ids
}

func (c *client) run(s *server) map[int64]response {
	c.t.Helper()
	var out bytes.Buffer
	s.out = json.NewEncoder(&out)
	if s.now == nil {
		s.now = time.Now
	}
	if err := s.serve(bufio.NewReader(&c.in)); err != nil {
		c.t.Fatal(err)
	}
	got := map[int64]response{}
	for d := json.NewDecoder(&out); d.More(); {
		var r response
		if err := d.Decode(&r); err != nil {
			c.t.Fatal(err)
		}
		got[r.ID] = r
	}
	if k := got[0].KnownCommands; !slices.Equal(k, []string{"get", "put", "close"}) {
		c.t.Errorf("the first line says it can %q", k)
	}
	return got
}

func action(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

// Bodies of every length modulo base64's, and the empty one, which is sent
// without a line of its own; answers find their request by its ID.
func TestPutThenGet(t *testing.T) {
	own := dir(t.TempDir())
	bodies := []string{"", "a", "ab", "abc", "abcd", strings.Repeat("xyz", 1<<18) + "!"}
	c := &client{t: t}
	puts := map[int64]string{}
	for i, b := range bodies {
		puts[c.ask("put", action(fmt.Sprint(i)), &b)] = b
	}
	bad := c.ask("put", []byte("short"), new(string))
	c.ask("close", nil, nil)
	got := c.run(&server{own: own})
	for id, b := range puts {
		if s, err := os.ReadFile(got[id].DiskPath); err != nil || string(s) != b {
			t.Errorf("a body of %d bytes: %v, %d bytes at %q (%s)", len(b), err, len(s), got[id].DiskPath, got[id].Err)
		}
	}
	if got[bad].Err == "" {
		t.Error("an action that is no hash was taken")
	}
	c = &client{t: t}
	gets := map[int64]string{}
	for i, b := range bodies {
		gets[c.ask("get", action(fmt.Sprint(i)), nil)] = b
	}
	none := c.ask("get", action("none"), nil)
	c.ask("close", nil, nil)
	s := &server{own: own}
	got = c.run(s)
	for id, b := range gets {
		r := got[id]
		if s, err := os.ReadFile(r.DiskPath); err != nil || string(s) != b || r.Miss || r.Size != int64(len(b)) || !bytes.Equal(r.OutputID, action(b)) || r.Time == nil {
			t.Errorf("get of %d bytes: %+v %v", len(b), r, err)
		}
	}
	if !got[none].Miss {
		t.Errorf("get of nothing: %+v", got[none])
	}
	if s.n != (Counts{Own: len(bodies), Miss: 1}) {
		t.Errorf("counts %+v", s.n)
	}
	// from a cache that nobody may write, as a build sees the shared ones
	ro := string(own)
	if err := filepath.WalkDir(ro, func(p string, e os.DirEntry, err error) error {
		if err == nil && e.IsDir() {
			return os.Chmod(p, 0o555)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(ro, func(p string, e os.DirEntry, err error) error {
			if e != nil && e.IsDir() {
				return os.Chmod(p, 0o755)
			}
			return nil
		})
	})
	c = &client{t: t}
	id, more := c.ask("get", action("3"), nil), "more"
	put := c.ask("put", action("more"), &more)
	c.ask("close", nil, nil)
	mine := t.TempDir()
	got = c.run(&server{own: dir(mine), shared: []dir{own}})
	if r := got[id]; r.Miss || !strings.HasPrefix(r.DiskPath, ro) {
		t.Errorf("get from a shared cache: %+v", r)
	}
	if r := got[put]; !strings.HasPrefix(r.DiskPath, mine) {
		t.Errorf("a put went to %q, not to the tile's own cache", r.DiskPath)
	}
}

// Whatever isn't what it says is missing: the go command makes it anew.
func TestDamagedIsMissing(t *testing.T) {
	for name, damage := range map[string]func(t *testing.T, d dir, a, out string){
		"an entry cut short": func(t *testing.T, d dir, a, out string) { cut(t, a, 100) },
		"an empty entry":     func(t *testing.T, d dir, a, out string) { cut(t, a, 0) },
		"another action's":   func(t *testing.T, d dir, a, out string) { copyTo(t, d.name(action("other"), "a"), a) },
		"an output cut short": func(t *testing.T, d dir, a, out string) {
			cut(t, out, 3)
		},
		"no output": func(t *testing.T, d dir, a, out string) {
			if err := os.Remove(out); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			for _, where := range []string{"own", "shared"} {
				d := dir(t.TempDir())
				for _, a := range []string{"this", "other"} {
					if _, err := d.put(action(a), action("body of "+a), []byte("body of "+a), time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				damage(t, d, d.name(action("this"), "a"), d.name(action("body of this"), "d"))
				c := &client{t: t}
				id := c.ask("get", action("this"), nil)
				s := &server{own: d}
				if where == "shared" {
					s = &server{own: dir(t.TempDir()), shared: []dir{d}}
				}
				if r := c.run(s)[id]; !r.Miss { // (no close: a go command that was killed)
					t.Errorf("%s: %+v", where, r)
				}
			}
		})
	}
}

func cut(t *testing.T, p string, n int64) {
	t.Helper()
	if err := os.Truncate(p, n); err != nil {
		t.Fatal(err)
	}
}

func copyTo(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err == nil {
		err = os.WriteFile(to, b, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// The go command leaves the dropping of what isn't used to a helper: what was
// not used for five days goes, looked for once a day. A use keeps it; for a
// tile that has Go's library from before the shared caches one that is answered
// from those does too, so that it finds it when it goes back to an xbind
// without them.
func TestUnusedIsDropped(t *testing.T) {
	now := time.Now()
	own, shared := dir(t.TempDir()), dir(t.TempDir())
	const day = 24 * time.Hour
	put := func(d dir, name string, age time.Duration) {
		t.Helper()
		out, err := d.put(action(name), action("body of "+name), []byte("body of "+name), now)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{out, d.name(action(name), "a")} {
			if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(own, "old", 6*day)
	put(own, "old but used now", 6*day)
	put(own, "old, and the shared one is used now", 6*day)
	put(shared, "old, and the shared one is used now", 60*day)
	put(shared, "old", 60*day)
	put(own, "young", 4*day)
	left := filepath.Join(string(own), "00", newPrefix+"1") // of a build that was killed
	if err := os.MkdirAll(filepath.Dir(left), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(left, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(left, now.Add(-6*day), now.Add(-6*day)); err != nil {
		t.Fatal(err)
	}
	has := func(d dir, name string) bool { _, ok := d.get(action(name)); return ok }
	keep := true
	run := func(at time.Time, gets ...string) {
		t.Helper()
		c := &client{t: t}
		for _, g := range gets {
			c.ask("get", action(g), nil)
		}
		c.ask("close", nil, nil)
		c.run(&server{own: own, shared: []dir{shared}, keep: keep, now: func() time.Time { return at }})
	}
	run(now, "old but used now", "old, and the shared one is used now")
	if has(own, "old") || pathExists(left) {
		t.Error("what wasn't used for six days is still there")
	}
	for _, n := range []string{"old but used now", "old, and the shared one is used now", "young"} {
		if !has(own, n) {
			t.Errorf("%q is gone", n)
		}
	}
	if !has(shared, "old") {
		t.Error("a shared cache was trimmed")
	}
	// within a day nobody looks again; then they do
	put(own, "old", 7*day)
	run(now.Add(23 * time.Hour))
	if !has(own, "old") {
		t.Error("the cache was looked through twice in a day")
	}
	run(now.Add(25 * time.Hour))
	if has(own, "old") {
		t.Error("the cache wasn't looked through after a day")
	}
	keep = false
	put(own, "old, and the shared one is used now", 6*day)
	run(now.Add(50*time.Hour), "old, and the shared one is used now")
	if has(own, "old, and the shared one is used now") {
		t.Error("a tile that was never without shared caches keeps a copy of what they have")
	}
}

func pathExists(p string) bool { _, err := os.Lstat(p); return err == nil }
