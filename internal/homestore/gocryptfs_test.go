package homestore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeBin writes an executable shell script and returns its path.
func fakeBin(t *testing.T, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gocryptfs")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// A gocryptfs without -xbin-fuse-fd is refused with the reason; so is none
// at all, and one that cannot be run. Only a binary that lists the flag
// passes.
func TestCheckGocryptfs(t *testing.T) {
	if err := CheckGocryptfs(""); !errors.Is(err, ErrNoGocryptfs) {
		t.Fatalf("no binary: %v", err)
	}
	stock := fakeBin(t, `echo "  -xbin-single-tenant   Single-tenant mount"; echo "  -zerokey"`)
	err := CheckGocryptfs(stock)
	if err == nil {
		t.Fatal("a gocryptfs without -xbin-fuse-fd passed")
	}
	for _, want := range []string{"lacks -xbin-fuse-fd", stock, "mount a filesystem of its own"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not say %q", err, want)
		}
	}
	if err := CheckGocryptfs(filepath.Join(t.TempDir(), "nope")); err == nil || !strings.Contains(err.Error(), "could not be run") {
		t.Fatalf("a missing binary: %v", err)
	}
	if err := CheckGocryptfs(fakeBin(t, `exit 3`)); err == nil {
		t.Fatal("a binary that prints nothing passed")
	}
	patched := fakeBin(t, `echo "      --xbin-fuse-fd    Serve an inherited FUSE fd (xbin patch)"; exit 0`)
	if err := CheckGocryptfs(patched); err != nil {
		t.Fatalf("a patched binary was refused: %v", err)
	}
}

// A gocryptfs that keeps an undo log for SQLite's files is asked to finish it
// when a home ends, and told to keep none unless the operator wants one; one that
// knows nothing of it is neither.
func TestVolumeUndo(t *testing.T) {
	const flags = `echo "      --xbin-fuse-fd    Serve an inherited FUSE fd"`
	for _, c := range []struct {
		script, env      string
		finishes, noUndo bool
	}{
		{flags, "", false, false},
		{flags, "on", false, false},
		{flags + `; echo "      --xbin-no-undo    Keep no undo log"`, "", true, true},
		{flags + `; echo "      --xbin-no-undo    Keep no undo log"`, "off", true, true},
		{flags + `; echo "      --xbin-no-undo    Keep no undo log"`, "on", true, false},
	} {
		t.Setenv("XBIN_VOLUME_UNDO", c.env)
		s, f := newTestStore(t, func(o *Options) { o.Gocryptfs = fakeBin(t, c.script) })
		if err := s.Probe(); err != nil {
			t.Fatal(err)
		}
		if err := s.Create(acct("ada")); err != nil {
			t.Fatal(err)
		}
		l, err := s.Acquire(acct("ada"))
		if err != nil {
			t.Fatal(err)
		}
		l.Release()
		for i, h := range f.all() { // the probe's, and hers
			if v := h.spec.Volume; v.Finishes != c.finishes || v.NoUndo != c.noUndo {
				t.Errorf("%q, XBIN_VOLUME_UNDO=%s: hold %d has %+v", c.script, c.env, i, *v)
			}
		}
		if n := len(f.all()); n != 2 {
			t.Errorf("%d holds were started, want 2", n)
		}
	}
}

// The repo's own build has the mode (skipped where there is no binary).
func TestCheckGocryptfsRealBinary(t *testing.T) {
	bin := os.Getenv("XBIN_GOCRYPTFS")
	if bin == "" {
		t.Skip("XBIN_GOCRYPTFS is not set")
	}
	if err := CheckGocryptfs(bin); err != nil {
		// a helper left from before the patch (bin/ is not rebuilt by `make
		// test`): say so; a run that must not pass by skipping fails
		why := bin + ": " + err.Error() + " — rebuild it: make helpers (or GOCRYPTFS_LOCAL=1 make gocryptfs)"
		if os.Getenv("XBIN_E2E_REQUIRE") == "1" {
			t.Fatal(why)
		}
		t.Skip(why)
	}
}

// The binary is asked for its flags with an environment of its own: not
// xbind's, which may hold the vault's passphrase (auto-unseal).
func TestCheckGocryptfsEnvironment(t *testing.T) {
	t.Setenv("XBIN_VAULT_PASSPHRASE", "PASSPHRASE-SENTINEL")
	t.Setenv("XBIN_TOKEN", "TOKEN-SENTINEL")
	bin := fakeBin(t, `env > "$(dirname "$0")/env.out"; echo "      --xbin-fuse-fd    Serve an inherited FUSE fd"`)
	if err := CheckGocryptfs(bin); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(filepath.Dir(bin), "env.out"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(env), "SENTINEL") || strings.Contains(string(env), "XBIN_") {
		t.Fatalf("gocryptfs was run with xbind's environment:\n%s", env)
	}
}
