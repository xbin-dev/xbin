package harness

// index.go — what is latest: xbind's own bounded HTTPS GETs to the npm
// registry (https://registry.npmjs.org/<package>/latest) and GitHub's
// release API (https://api.github.com/repos/<owner>/<repo>/releases/latest),
// each base replaceable for a mirror (XBIN_HARNESS_NPM_REGISTRY,
// XBIN_HARNESS_GITHUB_API). An answer is at most 1 MiB, within 20 s, from
// the base's own host (a redirect elsewhere is refused), and its version
// must match the strict pattern or it is refused: nothing a registry says
// reaches a command line or a path unless it is a plain x.y.z version.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The index's bounds.
const (
	maxAnswer    = 1 << 20
	indexTimeout = 20 * time.Second
)

// Default bases, and the variables that replace them (docs/config.md).
const (
	DefaultNPM    = "https://registry.npmjs.org"
	DefaultGitHub = "https://api.github.com"
	EnvNPM        = "XBIN_HARNESS_NPM_REGISTRY"
	EnvGitHub     = "XBIN_HARNESS_GITHUB_API"
	githubWeb     = "https://github.com" // where a release's assets are downloaded from
)

// Index looks up the latest versions.
type Index struct {
	NPM, GitHub string       // bases ("" = the defaults)
	Client      *http.Client // nil: one with the bounds (tests pass their server's)
}

// IndexFromEnv is the index the environment names: each base its variable,
// or the default. A base that isn't an absolute http(s) URL is an error
// naming the variable.
func IndexFromEnv() (Index, error) {
	ix := Index{NPM: os.Getenv(EnvNPM), GitHub: os.Getenv(EnvGitHub)}
	for _, b := range []struct{ env, val string }{{EnvNPM, ix.NPM}, {EnvGitHub, ix.GitHub}} {
		if b.val == "" {
			continue
		}
		if err := checkBase(b.val); err != nil {
			return Index{}, fmt.Errorf("%s: %v", b.env, err)
		}
	}
	return ix, nil
}

// checkBase accepts an absolute http(s) URL with a host and no query.
func checkBase(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("%q is not an http(s) URL of a registry", s)
	}
	return nil
}

func (ix Index) npm() string    { return strings.TrimRight(firstOf(ix.NPM, DefaultNPM), "/") }
func (ix Index) github() string { return strings.TrimRight(firstOf(ix.GitHub, DefaultGitHub), "/") }

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Found is one package's latest.
type Found struct {
	PkgVer
	// SHA256 is a GitHub asset's digest (64 hex digits) when the API gave
	// one; "" otherwise.
	SHA256 string
}

// latest looks up every package of h: all of them, or the first error.
func (ix Index) latest(ctx context.Context, h Harness) ([]Found, error) {
	out := make([]Found, 0, len(h.Packages))
	for _, p := range h.Packages {
		f, err := ix.latestOf(ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func (ix Index) latestOf(ctx context.Context, p Package) (Found, error) {
	switch p.Source {
	case SourceNPM:
		return ix.npmLatest(ctx, p)
	case SourceGitHub:
		return ix.githubLatest(ctx, p)
	case sourceDir:
		return dirLatest(p)
	}
	return Found{}, fmt.Errorf("%s: no such source %q", p.Name, p.Source)
}

// npmLatest: GET <registry>/<name>/latest → {"version": …}.
func (ix Index) npmLatest(ctx context.Context, p Package) (Found, error) {
	u, err := url.JoinPath(ix.npm(), p.Name, "latest")
	if err != nil {
		return Found{}, err
	}
	var doc struct {
		Version string `json:"version"`
	}
	if err := ix.getJSON(ctx, u, ix.npm(), &doc); err != nil {
		return Found{}, fmt.Errorf("%s: %w", p.Name, err)
	}
	if !ValidVersion(doc.Version) {
		return Found{}, fmt.Errorf("%s: the registry answered version %s, which is not a version xbind installs (x.y.z)", p.Name, quoteShort(doc.Version))
	}
	return Found{PkgVer: PkgVer{Name: p.Name, Version: doc.Version}}, nil
}

// digestRe is a GitHub asset digest.
var digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// githubLatest: GET <api>/repos/<owner>/<repo>/releases/latest → its tag
// (v<version>) and the digest of this machine's asset.
func (ix Index) githubLatest(ctx context.Context, p Package) (Found, error) {
	u, err := url.JoinPath(ix.github(), "repos", p.Name, "releases", "latest")
	if err != nil {
		return Found{}, err
	}
	var doc struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := ix.getJSON(ctx, u, ix.github(), &doc); err != nil {
		return Found{}, fmt.Errorf("%s: %w", p.Name, err)
	}
	v := strings.TrimPrefix(doc.Tag, "v")
	if !ValidVersion(v) {
		return Found{}, fmt.Errorf("%s: the latest release is tagged %s, which is not a version xbind installs (vx.y.z)", p.Name, quoteShort(doc.Tag))
	}
	f := Found{PkgVer: PkgVer{Name: p.Name, Version: v}}
	for _, a := range doc.Assets {
		if a.Name != p.asset {
			continue
		}
		switch {
		case a.Digest == "":
		case digestRe.MatchString(a.Digest):
			f.SHA256 = strings.TrimPrefix(a.Digest, "sha256:")
		default:
			return Found{}, fmt.Errorf("%s: the release's %s has digest %s, not a sha256 xbind can check", p.Name, p.asset, quoteShort(a.Digest))
		}
		return f, nil
	}
	return Found{}, fmt.Errorf("%s: release %s has no %s (this machine's)", p.Name, v, p.asset)
}

// dirLatest is a fixture's latest: the version its directory's file
// "version" holds (tests only — fixture.go).
func dirLatest(p Package) (Found, error) {
	b, err := os.ReadFile(filepath.Join(p.dir, "version"))
	if err != nil {
		return Found{}, fmt.Errorf("%s: %v", p.Name, err)
	}
	v := strings.TrimSpace(string(b))
	if !ValidVersion(v) {
		return Found{}, fmt.Errorf("%s: version %s is not x.y.z", p.Name, quoteShort(v))
	}
	return Found{PkgVer: PkgVer{Name: p.Name, Version: v}}, nil
}

// assetURL is where p's asset at version v is downloaded from: built from
// xbind's strings and a version that matched the pattern, never from what
// the API said a download URL is.
func assetURL(p Package, v string) string {
	return githubWeb + "/" + p.Name + "/releases/download/v" + v + "/" + p.asset
}

// errRedirect refuses a redirect off the base's host.
var errRedirect = errors.New("redirected to another host")

func (ix Index) client(base string) *http.Client {
	c := &http.Client{Timeout: indexTimeout}
	if ix.Client != nil {
		cc := *ix.Client
		c = &cc
		if c.Timeout == 0 || c.Timeout > indexTimeout {
			c.Timeout = indexTimeout
		}
	}
	host := ""
	if u, err := url.Parse(base); err == nil {
		host = u.Host
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != host || len(via) >= 3 {
			return errRedirect
		}
		return nil
	}
	return c
}

// getJSON GETs u (on base's host) and decodes at most maxAnswer bytes of
// a 200 answer into v.
func (ix Index) getJSON(ctx context.Context, u, base string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, indexTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if strings.HasPrefix(u, ix.github()) {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	req.Header.Set("User-Agent", "xbind") // a generic client name: nothing of this workspace
	resp, err := ix.client(base).Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && errors.Is(ue.Err, errRedirect) {
			return fmt.Errorf("%s answered with a redirect to another host: refused", hostOf(u))
		}
		if ctx.Err() != nil {
			return fmt.Errorf("%s did not answer within %s", hostOf(u), indexTimeout)
		}
		return fmt.Errorf("%s: %v", hostOf(u), errWords(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d %s", hostOf(u), resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return fmt.Errorf("%s: reading the answer: %v", hostOf(u), errWords(err))
	}
	if len(b) > maxAnswer {
		return fmt.Errorf("%s answered more than 1 MiB: refused", hostOf(u))
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s answered something that isn't the JSON expected", hostOf(u))
	}
	return nil
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return "the registry"
}

// errWords is err's last part (net/http's chain repeats the URL).
func errWords(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

// quoteShort quotes s for a message, cut at 40 bytes: a registry's words
// are shown, never trusted.
func quoteShort(s string) string { return quoteN(s, 40) }

// quoteN quotes s cut at n bytes.
func quoteN(s string, n int) string {
	if len(s) > n {
		s = s[:n] + "…"
	}
	return fmt.Sprintf("%q", s)
}
