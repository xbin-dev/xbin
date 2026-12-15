// Package harness keeps managed versions of the coding agents the base
// image carries (D339): claude, codex, gemini and opencode — the sdk/acp
// provider ids — installed at runtime into a store xbind binds read-only
// into every sandbox the image's own agents are visible in, each harness's
// active release first on PATH. The image's own binaries stay where they
// are: "built in" is always there to fall back to.
//
// The store (XBIN_HARNESS_DIR, else <workspace>/.xbin/harness):
//
//	state.json             xbind's own (0600, written by atomic rename)
//	store/<id>/<release>/  one install of a harness's packages, made by an
//	                       install sandbox, renamed in by xbind, never changed
//	staging/<id>-<release>/  an install in progress
//
// Everything under store/ and staging/ was written by a sandbox: xbind never
// executes, parses or follows a link in it. It measures and removes it
// through internal/confine only. state.json is never derived from the
// store's content: a release's versions are the ones xbind asked for, and
// then saw the sandboxed check answer, compared as strings. Paths that
// reach a command line are built from xbind's own strings and from versions
// that matched the strict pattern below.
//
// The package is split by concern: catalog (this file: what each harness is
// made of, the version rule, the image's own versions), index (what is
// latest), state (state.json), install, check (the release's own check),
// gc (what goes, and the launchers' holds), service (the whole, its loop
// and the wire's view).
package harness

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Package sources.
const (
	SourceNPM    = "npm"    // an npm package: bun add -g (npm install -g --prefix without a working bun)
	SourceGitHub = "github" // a GitHub release's asset: a tarball with the program at its top
	sourceDir    = "dir"    // tests only: a local directory copied in (fixture.go, the test seam)
)

// Package is one thing a harness installs.
type Package struct {
	Name   string   // the npm name, or owner/repo for a GitHub release
	Source string   // SourceNPM | SourceGitHub (| sourceDir)
	Bins   []string // the programs it puts in the release's bin/
	// CLI marks the package whose version is the harness's as people see
	// it (GET /agent/providers' version): the CLI, not its ACP adapter.
	CLI bool
	// asset is a GitHub release's tarball for this machine (SourceGitHub).
	asset string
	// dir is a fixture's source directory (sourceDir; tests only).
	dir string
}

// Harness is one coding agent's packages, by its sdk/acp provider id.
type Harness struct {
	ID       string
	Packages []Package
}

// openCodeAsset is OpenCode's release tarball for this machine: the
// baseline x64 build (the stock one needs AVX2, docker/rootfs.Dockerfile)
// or arm64.
func openCodeAsset() string {
	if runtime.GOARCH == "arm64" {
		return "opencode-linux-arm64.tar.gz"
	}
	return "opencode-linux-x64-baseline.tar.gz"
}

// catalog is xbind's knowledge of how each harness is installed — never
// the SDK's (sdk/acp knows how each is run, not where it comes from).
var catalog = []Harness{
	{ID: "claude", Packages: []Package{
		{Name: "@agentclientprotocol/claude-agent-acp", Source: SourceNPM, Bins: []string{"claude-agent-acp"}},
		{Name: "@anthropic-ai/claude-code", Source: SourceNPM, Bins: []string{"claude"}, CLI: true},
	}},
	{ID: "codex", Packages: []Package{
		{Name: "@agentclientprotocol/codex-acp", Source: SourceNPM, Bins: []string{"codex-acp"}},
		{Name: "@openai/codex", Source: SourceNPM, Bins: []string{"codex"}, CLI: true},
	}},
	{ID: "gemini", Packages: []Package{
		{Name: "@google/gemini-cli", Source: SourceNPM, Bins: []string{"gemini"}, CLI: true},
	}},
	{ID: "opencode", Packages: []Package{
		{Name: "anomalyco/opencode", Source: SourceGitHub, Bins: []string{"opencode"}, CLI: true, asset: openCodeAsset()},
	}},
}

// Catalog is the harnesses this xbind manages, in display order: the
// built-in catalog, and a fixture's harness in a binary built for the
// tests that need one (fixture.go). A fresh slice; treat entries as
// read-only.
func Catalog() []Harness {
	out := append([]Harness(nil), catalog...)
	if f, ok := fixtureHarness(); ok {
		out = append(out, f)
	}
	return out
}

// lookup finds a harness of cat by id.
func lookup(cat []Harness, id string) (Harness, bool) {
	for _, h := range cat {
		if h.ID == id {
			return h, true
		}
	}
	return Harness{}, false
}

// cli is h's CLI package (its first when none is marked).
func (h Harness) cli() Package {
	for _, p := range h.Packages {
		if p.CLI {
			return p
		}
	}
	return h.Packages[0]
}

// hasGitHub reports a package of h from a GitHub release.
func (h Harness) hasGitHub() bool {
	for _, p := range h.Packages {
		if p.Source == SourceGitHub {
			return true
		}
	}
	return false
}

// bins is every program h's packages put in a release's bin/.
func (h Harness) bins() []string {
	var out []string
	for _, p := range h.Packages {
		out = append(out, p.Bins...)
	}
	return out
}

// PkgVer is a package at a version.
type PkgVer struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// versionRe is the only shape of version that reaches a command line or a
// path: x.y.z with an optional pre-release of letters, digits and dots.
var versionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

// maxVersion bounds a version's length (the pattern alone bounds nothing).
const maxVersion = 64

// ValidVersion reports a version xbind accepts from anywhere: the strict
// pattern, at most 64 bytes.
func ValidVersion(v string) bool { return len(v) <= maxVersion && versionRe.MatchString(v) }

// compareVersions orders two valid versions as semver does: numbers by
// value, a pre-release before its release, pre-release identifiers
// numeric by value and below alphanumeric ones, a shorter list first when
// equal so far. Invalid versions compare equal to everything (0): never a
// reason to install or retire anything.
func compareVersions(a, b string) int {
	if !ValidVersion(a) || !ValidVersion(b) {
		return 0
	}
	ac, apre, _ := strings.Cut(a, "-")
	bc, bpre, _ := strings.Cut(b, "-")
	an, bn := strings.Split(ac, "."), strings.Split(bc, ".")
	for i := 0; i < 3; i++ {
		if c := compareNumeric(an[i], bn[i]); c != 0 {
			return c
		}
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	}
	ai, bi := strings.Split(apre, "."), strings.Split(bpre, ".")
	for i := 0; i < len(ai) && i < len(bi); i++ {
		x, y := ai[i], bi[i]
		xn, yn := isDigits(x), isDigits(y)
		var c int
		switch {
		case xn && yn:
			c = compareNumeric(x, y)
		case xn:
			c = -1
		case yn:
			c = 1
		default:
			c = strings.Compare(x, y)
		}
		if c != 0 {
			return c
		}
	}
	return compareInts(len(ai), len(bi))
}

// compareNumeric orders two digit strings by value, whatever their length.
func compareNumeric(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if c := compareInts(len(a), len(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

func compareInts(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ManifestPath is where a base image says which versions of the harness
// packages it carries (docker/rootfs.Dockerfile writes it from its ARGs):
// one "<package> <version>" line each.
const ManifestPath = "etc/xbin-harness-versions"

// maxManifest bounds the manifest read: a few lines.
const maxManifest = 64 << 10

// readBuiltin is the package versions the base at rootfs carries, by
// package name: the lines of its manifest whose version matches the
// pattern. A base without one (built before it) carries "unknown"
// versions: an empty map — every newer version is an update and nothing
// retires. The manifest is the install's own base image, never a file a
// sandbox wrote.
func readBuiltin(rootfs string) map[string]string {
	out := map[string]string{}
	if rootfs == "" {
		return out
	}
	f, err := os.Open(filepath.Join(rootfs, ManifestPath))
	if err != nil {
		return out
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxManifest))
	if err != nil {
		return out
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && ValidVersion(f[1]) && len(f[0]) <= 214 {
			out[f[0]] = f[1]
		}
	}
	return out
}

// releaseRe is a release's id: r and the unix seconds it was made at.
var releaseRe = regexp.MustCompile(`^r[0-9]{1,19}$`)

// validRelease reports a release id xbind could have made.
func validRelease(id string) bool { return releaseRe.MatchString(id) }

// releaseID is the id of a release made at unix second sec.
func releaseID(sec int64) string { return "r" + strconv.FormatInt(sec, 10) }

// fixtureAt is the test harness "fake" over the fixture directory dir
// (fixture.go in a -tags harnessfixture build; package tests build a
// Service with it): one package, fakeacp, copied from dir/release, its
// latest version the one dir/version holds. No release build reaches it.
func fixtureAt(dir string) Harness {
	return Harness{ID: "fake", Packages: []Package{
		{Name: "fakeacp", Source: sourceDir, Bins: []string{"fakeacp"}, CLI: true, dir: filepath.Clean(dir)},
	}}
}
