// Package prebuilt hands the integration tests the helper binaries a local
// run built once for all of them (hack/testshard's local run sets
// XBIN_TEST_PREBUILT to their directory): xbind, bx, xbin-vmagent,
// hack/fakeacp and hack/fakeiroh static (CGO_ENABLED=0), hack/fakeopenai
// with go build's defaults. Without it — a plain `go test`, a CI shard — every test
// builds its own from the tree, as it always did; with it, the same builds
// of the same tree, made once instead of in every test process.
package prebuilt

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Env names the directory.
const Env = "XBIN_TEST_PREBUILT"

// static are the helpers built with CGO_ENABLED=0.
var static = map[string]bool{"xbind": true, "bx": true, "xbin-vmagent": true, "fakeacp": true, "fakeiroh": true}

// Path is the prebuilt binary for pkg ("./cmd/xbind", "./hack/fakeacp": its
// last element names it), "" when the run built none. static must say how
// the caller would have built it: a prebuilt binary of the other kind is
// never handed out.
func Path(pkg string, static bool) string {
	dir := os.Getenv(Env)
	if dir == "" {
		return ""
	}
	name := filepath.Base(strings.TrimSuffix(pkg, "/"))
	if staticOf(name) != static {
		return ""
	}
	p := filepath.Join(dir, name)
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return p
}

func staticOf(name string) bool { return static[name] }

// Build puts pkg's binary at out: a copy of the prebuilt one when the run
// has it, else `go build -o out pkg` in dir with env added (CGO_ENABLED=0
// in env when static). A copy, never a link: a test may hand it to a
// sandbox, which may write it.
func Build(dir, out, pkg string, static bool, env ...string) error {
	if p := Path(pkg, static); p != "" {
		return copyFile(p, out)
	}
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	if static {
		cmd.Env = append(cmd.Env, "CGO_ENABLED=0")
	}
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s: %v\n%s", pkg, err, b)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
