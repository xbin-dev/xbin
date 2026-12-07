package broker

// importsource.go — the source a tile.import line names, read with no
// network (D291): its canonical form, what was typed after '@', and the
// name a new tile takes from it by default.
//
// STAND-IN. The source's reading is internal/gitsrc's (gitsrc.Parse, spec
// of 2026-12-07 §2.1), built in parallel; until it is merged this file
// reads the same forms and refuses what §2.1 refuses, conservatively. The
// integrator points parseImportSource at a wrapper of gitsrc.Parse and
// keeps importSourceBase (notes-E.md). Nothing here dials: a line is
// written from the text alone.

import (
	"errors"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// importSource is a source as an import line reads it.
type importSource struct {
	// Spec is the canonical form people read and type again: the Go-style
	// path for an https address (github.com/acme/tiles/calendar, .git
	// dropped), else the address as typed — without the '@ref'.
	Spec string
	// Ref is what followed '@' ("" none): a branch, a tag, a commit, or
	// "latest" (version tags).
	Ref string
}

// parseImportSource reads a source (the file comment). The integrator
// swaps in gitsrc.Parse here.
var parseImportSource = standInImportSource

// knownForge are the hosts whose browser addresses name a ref and a
// folder (§2.1); on all but gitlab.com (whose groups nest) the repository
// is a path's first two segments.
var knownForge = map[string]bool{"github.com": true, "codeberg.org": true, "bitbucket.org": true, "gitlab.com": true}

func standInImportSource(text string) (importSource, error) {
	s := strings.TrimSpace(text)
	lower := strings.ToLower(s)
	switch {
	case s == "":
		return importSource{}, errors.New("name a repository: github.com/<owner>/<repo>[/<folder>][@<ref>], or its https://, ssh:// or git@ address")
	case strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0:
		return importSource{}, errors.New("the source holds a control character")
	case strings.HasPrefix(s, "-"):
		return importSource{}, errors.New("a source can't start with '-'")
	case strings.HasPrefix(lower, "file:"):
		return importSource{}, errors.New("a file:// address is refused: a tile is imported from a repository on the network")
	case strings.Contains(s, "::"):
		return importSource{}, errors.New("a transport named with '::' (ext::, fd::) is refused: name the repository by its address")
	case strings.HasPrefix(s, "/"), strings.HasPrefix(s, "."), strings.HasPrefix(s, "~"), strings.HasPrefix(s, `\`):
		return importSource{}, errors.New("a local path is refused: a tile is imported from a repository on the network")
	}
	if i := strings.Index(s, "://"); i > 0 {
		return addressSource(s, lower[:i])
	}
	if at, colon, slash := strings.Index(s, "@"), strings.Index(s, ":"), strings.Index(s, "/"); colon > 0 && (slash < 0 || colon < slash) && at >= 0 && at < colon {
		// git@host:owner/repo.git[//folder][@ref] — scp-like
		body, ref := cutRef(s, colon+1)
		if err := checkFolders(body[colon+1:]); err != nil {
			return importSource{}, err
		}
		return importSource{Spec: body, Ref: ref}, nil
	}
	// host/owner/repo[/folder…][@ref] — Go-style
	host, rest, ok := strings.Cut(s, "/")
	if !ok || !strings.Contains(host, ".") || strings.ContainsAny(host, ":@") {
		return importSource{}, errors.New("not a repository address: name it as github.com/<owner>/<repo>, or by its https://, ssh:// or git@ address")
	}
	body, ref := cutRef(rest, 0)
	if strings.Contains(body, "//") {
		return importSource{}, errors.New("the source's path has an empty segment (a folder is split off with '//' only in an address)")
	}
	if strings.Count(strings.Trim(body, "/"), "/") < 1 {
		return importSource{}, errors.New("a repository is named host/owner/repo: " + s + " names no repository")
	}
	if err := checkFolders(body); err != nil {
		return importSource{}, err
	}
	return importSource{Spec: strings.ToLower(host) + "/" + strings.TrimSuffix(strings.TrimSuffix(body, "/"), ".git"), Ref: ref}, nil
}

// addressSource reads an address with a scheme.
func addressSource(s, scheme string) (importSource, error) {
	switch scheme {
	case "https", "http", "ssh", "git":
	default:
		return importSource{}, errors.New("an address is https://, http://, ssh:// or git:// (or git@host:owner/repo.git)")
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Opaque != "" {
		return importSource{}, errors.New("not a repository address: " + s)
	}
	if _, has := u.User.Password(); has {
		return importSource{}, errors.New("the address holds a password: put the credential in the host's git configuration, not in the address")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return importSource{}, errors.New("a repository's address has no query or fragment")
	}
	host := strings.ToLower(u.Host)
	p := strings.TrimPrefix(u.Path, "/")
	body, ref := cutRef(p, 0)
	if (scheme == "https" || scheme == "http") && knownForge[host] && u.User == nil {
		if spec, r, ok, err := forgeBrowser(host, body); ok || err != nil {
			if err == nil && ref != "" && r != "" {
				err = errors.New("the address names its ref twice: once in its path, once after '@'")
			}
			return importSource{Spec: spec, Ref: r + ref}, err
		}
	}
	if strings.Count(strings.Trim(strings.Split(body, "//")[0], "/"), "/") < 1 {
		return importSource{}, errors.New("a repository's address names an owner and a repository: " + s)
	}
	if err := checkFolders(body); err != nil {
		return importSource{}, err
	}
	if scheme == "https" && u.User == nil && u.Port() == "" && !strings.Contains(body, "//") {
		return importSource{Spec: host + "/" + strings.TrimSuffix(strings.TrimSuffix(body, "/"), ".git"), Ref: ref}, nil
	}
	user := ""
	if u.User != nil {
		user = u.User.Username() + "@"
	}
	return importSource{Spec: scheme + "://" + user + host + "/" + strings.TrimSuffix(body, "/"), Ref: ref}, nil
}

// forgeBrowser reads a known host's browser address — github.com/o/r/tree/
// <ref>/<folder>, …/blob/<ref>/<folder>/xbin.json, gitlab.com/g/r/-/tree/
// <ref>/<folder>, codeberg.org/o/r/src/branch/<ref>/<folder> — as the
// Go-style spec and the ref. ok false: it isn't one (a plain repository
// address). A branch name holding '/' is the real reading's to settle
// against the repository's refs; this one takes the first segment.
func forgeBrowser(host, p string) (spec, ref string, ok bool, err error) {
	segs := strings.Split(strings.Trim(p, "/"), "/")
	if len(segs) < 4 {
		return "", "", false, nil
	}
	repo, rest := segs[:2], segs[2:]
	if i := slices.Index(segs, "-"); host == "gitlab.com" && i >= 2 {
		repo, rest = segs[:i], segs[i+1:] // gitlab's groups nest: the repository is what comes before /-/
	}
	if host == "codeberg.org" && len(rest) >= 3 && rest[0] == "src" {
		rest = rest[1:] // src/branch/<ref>, src/tag/<ref>, src/commit/<ref>
	}
	if len(rest) < 2 {
		return "", "", false, nil
	}
	blob := false
	switch rest[0] {
	case "tree", "branch", "tag", "commit":
	case "blob":
		blob = true
	default:
		return "", "", false, nil
	}
	ref, folder := rest[1], rest[2:]
	if blob && len(folder) > 0 {
		folder = folder[:len(folder)-1] // …/blob/main/calendar/xbin.json: its folder
	}
	body := strings.Join(append(append([]string{}, repo...), folder...), "/")
	if err := checkFolders(body); err != nil {
		return "", "", true, err
	}
	return host + "/" + strings.TrimSuffix(body, ".git"), ref, true, nil
}

// cutRef splits a trailing '@ref' off s: the last '@' at or after from.
func cutRef(s string, from int) (body, ref string) {
	if i := strings.LastIndex(s, "@"); i >= from && i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// checkFolders refuses a path with an empty, "." or ".." segment, or a
// folder named .git (one "//" separates repository from folder in an
// address, and is no empty segment).
func checkFolders(p string) error {
	p = strings.TrimPrefix(p, "/")
	if strings.HasSuffix(p, "//") {
		return errors.New("the folder after '//' is empty")
	}
	repo, folder, split := strings.Cut(strings.TrimSuffix(p, "/"), "//")
	segs := strings.Split(repo, "/")
	if split {
		if folder == "" {
			return errors.New("the folder after '//' is empty")
		}
		segs = append(segs, strings.Split(folder, "/")...)
	}
	for _, seg := range segs {
		switch {
		case seg == "":
			return errors.New("the source's path has an empty segment")
		case seg == "." || seg == "..":
			return errors.New("the source's path has a '.' or '..' segment")
		case strings.EqualFold(seg, ".git"):
			return errors.New("the folder can't be .git")
		}
	}
	return nil
}

// importSourceBase is the name a new tile takes from its source by default:
// the last segment of its spec, .git dropped ("calendar" for
// github.com/acme/tiles/calendar).
func importSourceBase(spec string) string {
	spec = strings.TrimSuffix(strings.TrimRight(spec, "/"), ".git")
	if i := strings.LastIndexAny(spec, "/:"); i >= 0 {
		spec = spec[i+1:]
	}
	return path.Base(strings.TrimSuffix(spec, ".git"))
}

var (
	versionTagRe = regexp.MustCompile(`^v?[0-9]+(\.[0-9]+){0,2}$`)
	commitRe     = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
	slugRun      = regexp.MustCompile(`[^a-z0-9]+`)
)

// importSlug is a bare name as a path segment: lower case, any run of
// other characters one '-'.
func importSlug(name string) string {
	return strings.Trim(slugRun.ReplaceAllString(strings.ToLower(name), "-"), "-")
}
