package harness

// install.go — one release made (D339 step 2): a confined run over the
// current base with internet egress through the relay, the staging
// directory mounted where the release will be in every sandbox
// (/opt/xbin/harness/<id>/<release>), so anything an installer bakes in as
// an absolute path is right where sandboxes see it. npm packages: the
// base's bun, as the image build does (npm install --prefix where the base
// has no working bun), dependency install scripts off; a GitHub release:
// its tarball, its sha256 checked against the API's digest when it gave
// one; a fixture (tests): its directory copied. Bounded: 15 minutes, the
// package managers' caches on disk inside the release and removed by the
// script (a small tmpfs: what a tmpfs holds is RAM), a memory cap where
// xbind's cgroup is delegated (installCap), 256 KiB of output, and 2 GiB
// for the release, measured after. The shell scripts are
// constant: the packages travel as arguments, everything else as
// environment variables.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// MountPoint is where every sandbox sees the store's store/ directory, and
// an install its staging directory (MountPoint/<id>/<release>).
const MountPoint = "/opt/xbin/harness"

// The install's bounds.
const (
	installTimeout = 15 * time.Minute
	installTmpfs   = 64 << 20 // /tmp and the root's scratch: the caches are on disk, in the release (removed after)
	installOutput  = 256 << 10
	maxRelease     = 2 << 30
	// installMem is an install's memory cap where xbind's cgroup is
	// delegated: measured 2026-12-15, the processes of claude's install peak
	// at 267 MiB together (codex 251, gemini 74, opencode 26), and the page
	// cache of what they write is reclaimed at the cap — about 4× the peak.
	installMem  = 1 << 30
	installPids = 1024
)

// Cgroup is xbind's delegated cgroup as an install uses it (the runner's
// *cgroup.Manager): a leaf of its own, the sandbox started straight into it
// (confine.Cmd.Cgroup), with a memory cap and no memory.high (D306: over
// it the kernel throttles and never kills).
type Cgroup interface {
	Prepare(name string, l cgroup.Limits) (*os.File, string, error)
	Kill(name string) error
	Remove(name string)
	OOMKills(name string) int64
}

// npmScript installs "$@" (name@version each) into $XBIN_RELEASE: bun when
// the base has one that runs, else npm. Neither runs a dependency's
// install scripts. The package managers' caches are on disk inside the
// release (the same filesystem: bun links from its cache instead of
// copying) and are removed before the script ends, whatever the install
// answered: an install keeps no gigabyte in a tmpfs, that is RAM.
const npmScript = `set -eu
export PATH="$XBIN_PATH"
cache="$XBIN_RELEASE/.xbin-cache"
export BUN_INSTALL_CACHE_DIR="$cache/bun" npm_config_cache="$cache/npm" TMPDIR="$cache/tmp"
mkdir -p "$TMPDIR"
rc=0
if bun --version >/dev/null 2>&1; then
  bun add -g --ignore-scripts --no-progress "$@" || rc=$?
else
  npm install -g --prefix "$XBIN_RELEASE" --ignore-scripts --no-audit --no-fund --loglevel=error "$@" || rc=$?
fi
rm -rf "$cache"
exit $rc`

// githubScript downloads $XBIN_URL into the release's own cache directory
// (on disk, removed before the script ends), checks it against
// $XBIN_SHA256 when set, and takes $XBIN_BIN from the tarball's top into
// $XBIN_RELEASE/bin. No redirect may leave https.
const githubScript = `set -eu
export PATH="$XBIN_PATH"
cache="$XBIN_RELEASE/.xbin-cache"
mkdir -p "$cache"
rc=0
(
  curl -fsSL --proto '=https' --proto-redir '=https' --max-filesize 1073741824 --retry 2 -o "$cache/asset.tgz" "$XBIN_URL"
  if [ -n "$XBIN_SHA256" ]; then
    got=$(sha256sum "$cache/asset.tgz" | cut -d ' ' -f 1)
    [ "$got" = "$XBIN_SHA256" ] || { echo "the download's sha256 is $got, not the release's $XBIN_SHA256" >&2; exit 1; }
  fi
  mkdir -p "$XBIN_RELEASE/bin"
  tar -xzf "$cache/asset.tgz" -C "$XBIN_RELEASE/bin" -- "$XBIN_BIN"
  chmod 755 "$XBIN_RELEASE/bin/$XBIN_BIN"
) || rc=$?
rm -rf "$cache"
exit $rc`

// dirScript copies a fixture's directory into the release (tests only).
const dirScript = `set -eu
export PATH="$XBIN_PATH"
cp -a "$XBIN_SRC"/. "$XBIN_RELEASE"/`

// inSandbox is where release rel of harness id is in every sandbox.
func inSandbox(id, rel string) string { return MountPoint + "/" + id + "/" + rel }

// The store's paths, from xbind's own strings: the harness directory the
// operator named, a catalog id and a release id that matched its pattern.
func (s *Service) storeDir() string            { return filepath.Join(s.dir, "store") }
func (s *Service) stagingRoot() string         { return filepath.Join(s.dir, "staging") }
func (s *Service) harnessDir(id string) string { return filepath.Join(s.dir, "store", id) }
func (s *Service) releaseDir(id, rel string) string {
	return filepath.Join(s.dir, "store", id, rel)
}
func (s *Service) stagingDir(id, rel string) string {
	return filepath.Join(s.dir, "staging", id+"-"+rel)
}

// job is one install: h at the versions found, as release rel.
type job struct {
	h     Harness
	found []Found
	rel   string
	auto  bool // auto-update started it
}

func (j job) packages() []PkgVer {
	out := make([]PkgVer, len(j.found))
	for i, f := range j.found {
		out[i] = f.PkgVer
	}
	return out
}

// words is the job's packages as a person reads them: name version, …
func (j job) words() string {
	var b []string
	for _, f := range j.found {
		b = append(b, f.Name+" "+f.Version)
	}
	return strings.Join(b, ", ")
}

// installInto fills j's staging directory: one confined run per source
// kind (npm packages together, in one bun transaction).
func (s *Service) installInto(ctx context.Context, j job) error {
	var npm []string
	for i, p := range j.h.Packages {
		f := j.found[i]
		if f.Name != p.Name || !ValidVersion(f.Version) {
			return fmt.Errorf("%s: version %q is not one xbind installs", p.Name, f.Version)
		}
		switch p.Source {
		case SourceNPM:
			npm = append(npm, p.Name+"@"+f.Version)
		case SourceGitHub:
			if err := s.run(ctx, j, []string{"sh", "-c", githubScript, "harness-install"}, nil,
				"XBIN_URL="+assetURL(p, f.Version), "XBIN_SHA256="+f.SHA256, "XBIN_BIN="+p.Bins[0]); err != nil {
				return fmt.Errorf("downloading %s %s: %w", p.Name, f.Version, err)
			}
		case sourceDir: // tests only (fixtureAt): the same run, its directory bound read-only
			binds := []sandbox.Bind{confine.RO(fixtureDir(p))} // bind-ok: a test fixture's own directory (fixtureAt); no release build has one
			if err := s.run(ctx, j, []string{"sh", "-c", dirScript, "harness-install"}, binds, "XBIN_SRC="+fixtureDir(p)); err != nil {
				return fmt.Errorf("copying %s %s: %w", p.Name, f.Version, err)
			}
		default:
			return fmt.Errorf("%s: no such source %q", p.Name, p.Source)
		}
	}
	if len(npm) > 0 {
		env := []string{"BUN_INSTALL=" + inSandbox(j.h.ID, j.rel)}
		if s.index.NPM != "" { // a mirror (XBIN_HARNESS_NPM_REGISTRY): both installers use it
			env = append(env, "BUN_CONFIG_REGISTRY="+s.index.NPM, "npm_config_registry="+s.index.NPM)
		}
		argv := append([]string{"sh", "-c", npmScript, "harness-install"}, npm...)
		if err := s.run(ctx, j, argv, nil, env...); err != nil {
			return fmt.Errorf("installing %s: %w", j.words(), err)
		}
	}
	return nil
}

// run is one confined install step into j's staging directory (binds:
// a fixture's directory, in tests; none otherwise).
func (s *Service) run(ctx context.Context, j job, argv []string, binds []sandbox.Bind, env ...string) error {
	start := time.Now()
	c := confine.Cmd{Argv: argv,
		// bind-ok: the staging directory is xbind's own entry (made by stagingDir's caller under the operator's harness directory); the install writes inside it only
		Dir: inSandbox(j.h.ID, j.rel), DirFrom: s.stagingDir(j.h.ID, j.rel),
		Binds:      binds,
		Env:        append([]string{"XBIN_PATH=" + sandbox.RootfsPATH, "HOME=/tmp", "XBIN_RELEASE=" + inSandbox(j.h.ID, j.rel)}, env...),
		Net:        confine.NetInternet,
		Timeout:    installTimeout,
		MaxOutput:  installOutput,
		Truncate:   true, // the exit status is the answer; what it printed is only shown
		TmpfsBytes: installTmpfs,
	}
	if s.cg != nil {
		dir, leaf, err := s.cg.Prepare("harness-"+j.h.ID+"-"+j.rel, cgroup.Limits{MemMax: installMem, MemHigh: -1, PidsMax: installPids})
		if err != nil {
			return fmt.Errorf("its memory cap: %w", err)
		}
		if dir != nil { // (nil: the cgroup isn't delegated after all — no cap)
			c.Cgroup = dir
			defer func() {
				_ = dir.Close()
				_ = s.cg.Kill(leaf)
				s.cg.Remove(leaf)
			}()
			_, err := s.runner(ctx, c)
			if err != nil && s.cg.OOMKills(leaf) > 0 {
				return fmt.Errorf("it needed more than its %s of memory after %s (the kernel ended it)", sizeWords(installMem), roundDur(time.Since(start)))
			}
			if err != nil {
				return stepError(err, time.Since(start))
			}
			return nil
		}
	}
	_, err := s.runner(ctx, c)
	if err != nil {
		return stepError(err, time.Since(start))
	}
	return nil
}

// fixtureDir is a fixture package's source (tests only).
func fixtureDir(p Package) string { return filepath.Join(p.dir, "release") }

// stepError is a failed install step as a person reads it: how long it
// ran, and the end of what it said.
func stepError(err error, took time.Duration) error {
	var ee *confine.ExitError
	if errors.As(err, &ee) {
		return fmt.Errorf("it exited %d after %s: %s", ee.Code, roundDur(took), tail(ee.Stderr))
	}
	return fmt.Errorf("after %s: %v", roundDur(took), err)
}

// tail is the last lines of a tool's stderr, printable, at most 400 bytes.
func tail(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "it said nothing"
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	s = printable(strings.Join(lines, " / "))
	if len(s) > 400 {
		s = "…" + s[len(s)-400:]
	}
	return s
}

// printable drops control characters (a tool's words are shown, never run).
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// roundDur is d as a person reads it: 42 s, 3 min 12 s.
func roundDur(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
}

// sizeWords is n bytes in GiB or MiB, one decimal.
func sizeWords(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
}
