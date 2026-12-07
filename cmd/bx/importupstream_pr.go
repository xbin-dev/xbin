package main

// importupstream_pr.go — the addresses `bx import upstream` pushes to and
// the page a person opens a pull request at (D292). Pure functions: no git,
// no network.

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// sourceAddress is the address of the repository an import commit names —
// its Xbin-Import-Source spec and Xbin-Import-Folder — read exactly as xbind
// reads the spec it stored (gitsrc.Parse): a Go-style spec is
// https://<the spec's repository>, an address spec is that address. show is
// the repository as people read it (github.com/acme/tiles).
func sourceAddress(spec, folder string) (addr, show string, err error) {
	c, err := gitsrc.Parse(spec)
	if err != nil {
		return "", "", err
	}
	if folder == "." {
		folder = ""
	}
	for _, sp := range c.Splits {
		if sp.Folder == folder {
			return sp.URL, sp.WithFolder("").Spec, nil
		}
	}
	return "", "", fmt.Errorf("its source %s doesn't end with its folder %s", spec, folder)
}

// checkPushAddress reads the address --to names. A credential never goes in
// an address (it would be printed, and kept in shell history): any user in
// an http(s) address — a token as user name is one — and a password in any
// address is refused. A local path is taken relative to dir. Addresses go
// to git after "--", so a leading "-" could only be a mistake: refused too.
func checkPushAddress(to, dir string) (string, error) {
	switch {
	case to == "":
		return "", fmt.Errorf("--to needs an address: git@github.com:you/repo.git, https://github.com/you/repo, or a path")
	case strings.HasPrefix(to, "-"):
		return "", fmt.Errorf("an address can't start with \"-\": git would read it as an option")
	case strings.IndexFunc(to, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0:
		return "", fmt.Errorf("the address holds a space or a control character: give it again without one")
	}
	if h, _, ok := strings.Cut(to, "::"); ok && !strings.ContainsAny(h, "/:@") {
		return "", fmt.Errorf("%s:: names a git remote helper: give an https, ssh or git address, or a path", h)
	}
	if i := strings.Index(to, "://"); i > 0 {
		u, err := url.Parse(to)
		if err != nil {
			// not url.Parse's error: it quotes the address, credential and all
			return "", fmt.Errorf("the address isn't one git reads: give an https, ssh or git address, or a path")
		}
		_, pw := u.User.Password()
		if pw || u.User != nil && (u.Scheme == "https" || u.Scheme == "http") {
			return "", fmt.Errorf("the address holds a credential: put it in your git's credential helper (or use an ssh address), not in the address")
		}
		return to, nil
	}
	if at := strings.IndexByte(to, '@'); at > 0 && strings.Contains(to[:at], ":") && !strings.Contains(to[:at], "/") {
		// user:password@host:path
		return "", fmt.Errorf("the address holds a credential: put it in your git's credential helper (or use an ssh address), not in the address")
	}
	if _, ok := upSCPHost(to); ok {
		return to, nil
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(dir, to)
	}
	return to, nil
}

// upSCPHost reads an scp-like address, [user@]host:path, as git does: a ":"
// before any "/". host keeps its user part.
func upSCPHost(s string) (string, bool) {
	c := strings.IndexByte(s, ':')
	if c <= 0 || strings.Contains(s[:c], "/") {
		return "", false
	}
	return s[:c], true
}

// upShowAddress is an address as the report prints it: an https address
// without its scheme, every other as given.
func upShowAddress(a string) string {
	return strings.TrimPrefix(a, "https://")
}

// upWebRepo is a repository's place at its host: host lowercased, without user
// or port, and its path without ".git". upParseWebRepo's ok is false for a
// local path, or anything else no web page belongs to.
type upWebRepo struct{ host, path string }

func upParseWebRepo(addr string) (upWebRepo, bool) {
	var host, p string
	if i := strings.Index(addr, "://"); i > 0 {
		u, err := url.Parse(addr)
		if err != nil {
			return upWebRepo{}, false
		}
		switch u.Scheme {
		case "https", "http", "ssh", "git":
		default:
			return upWebRepo{}, false
		}
		host, p = u.Hostname(), u.Path
	} else if h, ok := upSCPHost(addr); ok {
		if at := strings.LastIndexByte(h, '@'); at >= 0 {
			h = h[at+1:]
		}
		host, p = h, addr[strings.IndexByte(addr, ':')+1:]
	} else {
		return upWebRepo{}, false
	}
	p = strings.TrimSuffix(strings.Trim(p, "/"), ".git")
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if host == "" || p == "" {
		return upWebRepo{}, false
	}
	return upWebRepo{host: host, path: p}, true
}

// The host families whose pull-request page bx knows.
const (
	upHostOther = iota
	upHostGitHub
	upHostGitLab
	upHostGitea // Gitea and Forgejo: codeberg.org
)

func upHostFamily(host string) int {
	first, _, _ := strings.Cut(host, ".")
	switch {
	case host == "github.com":
		return upHostGitHub
	case host == "gitlab.com" || strings.Contains(first, "gitlab"):
		return upHostGitLab
	case host == "codeberg.org" || strings.Contains(first, "gitea") || strings.Contains(first, "forgejo"):
		return upHostGitea
	}
	return upHostOther
}

// pullRequestURL is the page to open a pull request (a merge request on
// GitLab) at, for branch pushed to the repository at `to`, asking to merge
// into base (the source repository's default branch; "" when unknown, and
// the host's page then picks its default). source is the repository the
// tile was imported from; when `to` is another repository on the same host
// (a fork) the page is the cross-repository form. ok is false for a host bx
// doesn't know, or a push to another host than the source's: the caller
// then names the branch.
func pullRequestURL(source, to, base, branch string) (string, bool) {
	src, ok1 := upParseWebRepo(source)
	dst, ok2 := upParseWebRepo(to)
	if !ok1 || !ok2 || src.host != dst.host {
		return "", false
	}
	fam := upHostFamily(src.host)
	same := strings.EqualFold(src.path, dst.path)
	owner, repo := upSplitOwner(dst.path)
	srcRepo := src.path[strings.LastIndexByte(src.path, '/')+1:]
	b := upEscapePath(branch)
	switch fam {
	case upHostGitHub:
		head := b
		if !same {
			head = url.PathEscape(owner) + ":" + b
			if !strings.EqualFold(repo, srcRepo) {
				head = url.PathEscape(owner) + ":" + url.PathEscape(repo) + ":" + b
			}
		}
		return "https://" + src.host + "/" + src.path + "/compare/" + upCompareRange(base, head) + "?expand=1", true
	case upHostGitLab:
		u := "https://" + dst.host + "/" + dst.path + "/-/merge_requests/new?merge_request[source_branch]=" + url.QueryEscape(branch)
		if base != "" {
			u += "&merge_request[target_branch]=" + url.QueryEscape(base)
		}
		return u, true
	case upHostGitea:
		head := b
		if !same {
			head = url.PathEscape(owner) + "/" + url.PathEscape(repo) + ":" + b
		}
		return "https://" + src.host + "/" + src.path + "/compare/" + upCompareRange(base, head), true
	}
	return "", false
}

func upCompareRange(base, head string) string {
	if base == "" {
		return head
	}
	return upEscapePath(base) + "..." + head
}

// upSplitOwner is a repository path's owner (everything before its last
// segment: a GitLab group may be nested) and its name.
func upSplitOwner(p string) (owner, repo string) {
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return "", p
	}
	return p[:i], p[i+1:]
}

// upEscapePath escapes a branch name for a URL path, keeping its "/".
func upEscapePath(s string) string {
	parts := strings.Split(s, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
