package boot

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/xbin-dev/xbin"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/term"
)

// homeSkel maps per-user home dotfiles to their embedded template sources
// (the on-disk names carry the dot; go:embed sources can't).
var homeSkel = map[string]string{
	".zshrc":        "home/zshrc",
	".bashrc":       "home/bashrc",
	".bash_profile": "home/bash_profile",
}

// seedHomeSkeleton writes any missing skeleton dotfiles into a per-user home
// (term.Manager.SeedHome). Idempotent: user edits are never overwritten.
//
// A home is written by its person's sessions while this runs (it runs at
// every session start), so a name is never looked at and then written: each
// file is made by one exclusive create inside the home (seedHomeFile). A
// name that is there — a file, a link, whatever it points at — is the
// person's and is left alone.
//
// A home born now — every skeleton file made by this call — also gets the
// directories an encrypted home is born with (term.HomeDirs, D315), each by
// one exclusive mkdir inside the home; a home that had sessions already is
// not given them (its tools made what they use).
func seedHomeSkeleton(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	made := 0
	for dst, src := range homeSkel {
		b, err := fs.ReadFile(xbin.TemplateFS(), src)
		if err != nil {
			continue
		}
		created, err := seedHomeFile(root, dst, b)
		if err != nil {
			return err
		}
		if created {
			made++
		}
	}
	if made == len(homeSkel) {
		for _, d := range term.HomeDirs {
			if err := root.Mkdir(d, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
		}
	}
	return nil
}

// homeSkeletonFiles is the skeleton a fresh home on a tile is seeded with
// (term.HomeHook, D255), and an encrypted home at its birth
// (term.Manager.SeedFiles, D254): the same dotfiles a new home gets, as
// bytes — both are written by a confined run, never by xbind itself.
func homeSkeletonFiles() map[string][]byte {
	out := map[string][]byte{}
	for dst, src := range homeSkel {
		if b, err := fs.ReadFile(xbin.TemplateFS(), src); err == nil {
			out[dst] = b
		}
	}
	return out
}

// seedHomeFile makes name in the home with body, if no such name is there.
// The create is exclusive and never follows a link: with a look first and a
// write after (as this was up to v0.3.85), a session of the home's person
// could put a link under the name between the two, and xbind — on the host,
// with its own rights — wrote the skeleton through it over any file it can
// write (the vault's key file, the accounts). It reports whether this
// call made the file.
func seedHomeFile(home *os.Root, name string, body []byte) (created bool, err error) {
	f, err := home.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, werr := f.Write(body)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return true, werr
}

// pristineHomeFile reports whether a legacy home/ file is byte-identical to the
// template skeleton — the home migration's both-forms check (a home/ recreated
// by an older xbind's backfill is safe to drop; anything else is not).
func pristineHomeFile(rel string, data []byte) bool {
	src, ok := homeSkel[rel]
	if !ok {
		return false
	}
	b, err := fs.ReadFile(xbin.TemplateFS(), src)
	return err == nil && bytes.Equal(b, data)
}

// templateRename maps template names to their real destinations (go:embed
// skips dotfiles, so the template stores them undotted).
var templateRename = map[string]string{
	"gitignore":         ".gitignore",
	"home/zshrc":        "home/.zshrc",
	"home/bashrc":       "home/.bashrc",
	"home/bash_profile": "home/.bash_profile",
}

// seedTemplateFile writes one template file into the workspace if (and only
// if) its destination doesn't exist yet.
func seedTemplateFile(dir, name string) error {
	dst := name
	if r, ok := templateRename[name]; ok {
		dst = r
	}
	out := filepath.Join(dir, filepath.FromSlash(dst))
	if _, err := os.Stat(out); err == nil {
		return nil // never overwrite
	}
	b, err := fs.ReadFile(xbin.TemplateFS(), name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if dst == "xbin.json" {
		// the workspace manifest: whole or not at all, so a stop during
		// `xbind init` leaves none (the next boot seeds it again), never a
		// torn one that no boot gets past (registry wsfile.go, D308)
		return fsutil.WriteFileAtomic(out, b, 0o644)
	}
	return os.WriteFile(out, b, 0o644)
}

// InitWorkspace scaffolds a new workspace from the embedded template and
// (decision D2) makes it a git repo. Never overwrites existing files.
// `xbind init <dir>` and the auto-init of an empty mount both call it.
func InitWorkspace(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tpl := xbin.TemplateFS()
	err := fs.WalkDir(tpl, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return seedTemplateFile(dir, p)
	})
	if err != nil {
		return err
	}
	for _, sub := range []string{".xbin", "data", "home", "apps", "lib"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	// Agents discover builder guidance via either name; keep one source.
	if _, err := os.Lstat(filepath.Join(dir, "CLAUDE.md")); err != nil {
		_ = os.Symlink("AGENTS.md", filepath.Join(dir, "CLAUDE.md"))
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		// bind-ok: dir is the workspace root itself, being made by `xbind init` (the operator's path)
		if _, err := confine.Git(context.Background(), dir, nil, "init", "-q"); err != nil { // D78: every git xbind runs goes through confine
			slog.Warn("git init failed", "err", err)
		}
	}
	// Record scaffold provenance so a future xbind can offer updates to these
	// components without clobbering the user's edits (plans/builtin-updates.md).
	if err := builtins.NewUpdater(dir, nil, xbin.TemplateFS()).RecordScaffoldSeed(); err != nil {
		slog.Warn("record scaffold provenance", "err", err)
	}
	return nil
}

// locateBx returns the directory containing the `bx` CLI so it can be put on
// terminals' PATH. Resolution order: XBIN_BIN override; next to the xbind
// binary (container /opt/xbin/bin, `make build` bin/); dev repo bin/; then
// whatever is already on xbind's PATH.
func locateBx(override string, dev bool) string {
	if override != "" {
		return override
	}
	if exe, err := os.Executable(); err == nil {
		if d := filepath.Dir(exe); isFile(filepath.Join(d, "bx")) {
			return d
		}
	}
	if dev {
		if src := devSourceDir(); src != "" && isFile(filepath.Join(src, "bin", "bx")) {
			return filepath.Join(src, "bin")
		}
	}
	if p, err := exec.LookPath("bx"); err == nil {
		return filepath.Dir(p)
	}
	return ""
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// extractFS materializes an embedded FS to a directory (idempotent overwrite).
func extractFS(src fs.FS, dst string) error {
	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out := filepath.Join(dst, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o644)
	})
}

// devSourceDir finds the repo root when running via `go run ./cmd/xbind`.
func devSourceDir() string {
	if _, err := os.Stat("web/bx-frame.js"); err == nil {
		wd, _ := os.Getwd()
		return wd
	}
	return ""
}

// parseBytes reads a byte count — a plain integer or a K/M/G/T suffix (e.g.
// "2G", "512M") — falling back to def on anything malformed (logged).
func parseBytes(k, v string, def int64) int64 {
	raw := v
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	mult := int64(1)
	switch v[len(v)-1] {
	case 'k', 'K':
		mult, v = 1<<10, v[:len(v)-1]
	case 'm', 'M':
		mult, v = 1<<20, v[:len(v)-1]
	case 'g', 'G':
		mult, v = 1<<30, v[:len(v)-1]
	case 't', 'T':
		mult, v = 1<<40, v[:len(v)-1]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n <= 0 {
		slog.Warn("ignoring malformed byte-size env var", "key", k, "value", raw)
		return def
	}
	return n * mult
}
