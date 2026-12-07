package gitsrc

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// discover.go — where a repository ends, asked as `go get` asks (D297).
// A path on a host that isn't a known one, typed without ".git" or "//",
// doesn't say where its repository ends and its folder starts. Hosts that
// serve Go modules say it on a page: GET https://<path>?go-get=1 answers
// <meta name="go-import" content="<prefix> git <repository> [<subdir>]">
// — GitLab (whose subgroups make a repository any number of segments deep),
// Gitea, Forgejo, sourcehut, and vanity domains that name a repository on
// another host. xbind reads that page once, before the probes (remote.go),
// by Go's own rules (cmd/go/internal/vcs: parseMetaGoImports,
// matchGoImport, and the second look at a prefix shorter than the path
// asked, which a page of that prefix must confirm).
//
// What xbind takes from the page, and what it doesn't:
//   - the repository must be git, and its address https:// — one xbind's
//     host rule lets it reach (reach): a page that names a host imports may
//     not reach is refused for that, and that is the answer;
//   - anything else that goes wrong — no page, no tag, a tag of another
//     path, a vcs that isn't git, a slow or huge page, a hop of its
//     redirects that isn't https or isn't a host xbind may dial — is no
//     answer: the probes run as before. Discovery is an optimisation and a
//     widening, never a new way to fail;
//   - the request is xbind's own (web.go): every connection judged, its
//     redirects followed by the same rule (at most 5, https only), at most
//     1 MiB read, 10 s, no cookies, no credentials;
//   - the source's spec is the path as typed (a vanity path stays what
//     people read); its URL is the repository the page names, its folder
//     the page's subdirectory and the rest of the path.
//
// Unlike Go: the `mod` entries are ignored (a module proxy isn't a
// repository); a charset other than UTF-8 or ASCII declared in an XML
// prolog ends the reading, as Go's does.

// metaImport is one go-import tag: prefix vcs repository-root [subdir].
type metaImport struct {
	Prefix, VCS, RepoRoot, SubDir string
}

// parseMetaGoImports reads the go-import tags of an HTML page, as Go's own
// parseMetaGoImports does: a lenient XML reading of its tokens, ended by
// the end of <head> or the start of <body>; a <meta> whose name attribute
// (named in any case) is exactly "go-import" and whose content has three or
// four fields. The `mod` entries are dropped (Go's IgnoreMod).
func parseMetaGoImports(r io.Reader) ([]metaImport, error) {
	d := xml.NewDecoder(r)
	d.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "utf-8", "ascii":
			return input, nil
		}
		return nil, errors.New("can't decode an XML document in a charset other than UTF-8") // (the page's word for it is never repeated)
	}
	d.Strict = false
	var all []metaImport
	for {
		t, err := d.RawToken()
		if err != nil {
			if err != io.EOF && len(all) == 0 {
				return nil, err
			}
			break
		}
		if e, ok := t.(xml.StartElement); ok && strings.EqualFold(e.Name.Local, "body") {
			break
		}
		if e, ok := t.(xml.EndElement); ok && strings.EqualFold(e.Name.Local, "head") {
			break
		}
		e, ok := t.(xml.StartElement)
		if !ok || !strings.EqualFold(e.Name.Local, "meta") || attrValue(e.Attr, "name") != "go-import" {
			continue
		}
		if f := strings.Fields(attrValue(e.Attr, "content")); len(f) == 3 || len(f) == 4 {
			mi := metaImport{Prefix: f[0], VCS: f[1], RepoRoot: f[2]}
			if len(f) == 4 {
				mi.SubDir = f[3]
			}
			all = append(all, mi)
		}
	}
	var out []metaImport
	for _, m := range all {
		if m.VCS != "mod" {
			out = append(out, m)
		}
	}
	return out, nil
}

// attrValue is the value of the attribute named name, in any case; "" for none.
func attrValue(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if strings.EqualFold(a.Name.Local, name) {
			return a.Value
		}
	}
	return ""
}

// errNoMatch: the page has tags, none of them for the path asked.
var errNoMatch = errors.New("no go-import tag of the page names the path")

// matchGoImport is the one tag whose prefix is the path or a whole-segment
// prefix of it (Go's matchGoImport): none is errNoMatch, more than one an
// error.
func matchGoImport(imports []metaImport, importPath string) (metaImport, error) {
	match := -1
	for i, im := range imports {
		if !hasPathPrefix(importPath, im.Prefix) {
			continue
		}
		if match >= 0 {
			return metaImport{}, fmt.Errorf("more than one go-import tag names %s", importPath)
		}
		match = i
	}
	if match < 0 {
		return metaImport{}, errNoMatch
	}
	return imports[match], nil
}

// hasPathPrefix: prefix is s, or s's leading whole segments (Go's
// str.HasPathPrefix).
func hasPathPrefix(s, prefix string) bool {
	switch {
	case len(s) == len(prefix):
		return s == prefix
	case prefix == "":
		return true
	case len(s) > len(prefix):
		if prefix[len(prefix)-1] == '/' || s[len(prefix)] == '/' {
			return s[:len(prefix)] == prefix
		}
	}
	return false
}

// discover asks the host of c.discover where its repository ends. ok: the
// page named a repository xbind takes (sp: its address, the folder, the
// path as typed for the spec). An error is a refusal that is the answer —
// the page names a repository on a host imports may not reach; anything
// else is no answer (ok false, nil), and the caller probes.
func (r *Remote) discover(ctx context.Context, c Candidate) (sp Split, ok bool, err error) {
	importPath := c.discover
	if importPath == "" {
		return Split{}, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, r.webTimeout())
	defer cancel()
	page := "https://" + importPath + "?go-get=1"
	imports, err := r.goImports(ctx, page)
	if err != nil {
		return Split{}, false, nil
	}
	mi, err := matchGoImport(imports, importPath)
	if err != nil {
		return Split{}, false, nil
	}
	if mi.Prefix != importPath {
		// A tag for a shorter path, on the page of a longer one: Go doesn't
		// take uni.edu/bob's word for all of uni.edu — the prefix's own page
		// must say the same.
		again, err := r.goImports(ctx, "https://"+mi.Prefix+"?go-get=1")
		if err != nil {
			return Split{}, false, nil
		}
		if mi2, err := matchGoImport(again, importPath); err != nil || mi2 != mi {
			return Split{}, false, nil
		}
	}
	if mi.VCS != "git" || strings.HasPrefix(mi.SubDir, "/") || strings.HasPrefix(mi.SubDir, "-") {
		return Split{}, false, nil
	}
	repo, good := repoRootURL(mi.RepoRoot)
	if !good {
		return Split{}, false, nil
	}
	if _, err := r.reach(ctx, repo); err != nil {
		// a host the page named, not the person: refused as such (named.go),
		// with no one-click allow
		if hostRefused(err) {
			return Split{}, false, namedBy(err, "The page at https://"+importPath+" names its repository at "+repo)
		}
		return Split{}, false, err
	}
	folder := strings.Trim(strings.TrimPrefix(importPath, mi.Prefix), "/")
	if mi.SubDir != "" {
		folder = strings.Trim(strings.TrimRight(mi.SubDir, "/")+"/"+folder, "/")
	}
	f, err := cleanFolder(folder, false)
	if err != nil {
		return Split{}, false, nil
	}
	return Split{URL: repo, Folder: f, Spec: importPath}, true, nil
}

// repoRootURL is a go-import tag's repository as the address git is given:
// an https:// address with a path, no credential, query or fragment, that
// Parse reads as exactly one repository — the URL Parse makes of it.
func repoRootURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", false
	}
	base := strings.TrimRight(raw, "/")
	c, err := Parse(base + "//x")
	if err != nil || len(c.Splits) != 1 || c.Ref != "" || c.TreePath != "" || c.Splits[0].Folder != "x" ||
		!strings.HasPrefix(c.Splits[0].URL, "https://") {
		return "", false
	}
	return c.Splits[0].URL, true
}

// goImports reads the go-import tags of page, following its redirects by
// the rule of every hop (at most maxHops, https only, each connection
// judged), at most webMaxBody bytes of it. A page that answers with an
// error and names no tag is an error, as Go has it.
func (r *Remote) goImports(ctx context.Context, page string) ([]metaImport, error) {
	u, err := url.Parse(page)
	if err != nil {
		return nil, err
	}
	client := r.webClient()
	m := movesOf(ctx)
	for hop := 0; ; hop++ {
		if u.Scheme != "https" || u.User != nil {
			return nil, errors.New("gitsrc: a page's hop that isn't https")
		}
		if err := m.spend(); err != nil {
			return nil, err // the look-up's requests are spent (maxAsks)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "text/html")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if loc := resp.Header.Get("Location"); isRedirect(resp.StatusCode) && loc != "" {
			resp.Body.Close()
			if hop >= maxHops {
				return nil, errors.New("gitsrc: a page that redirects more than 5 times")
			}
			if u, err = u.Parse(loc); err != nil {
				return nil, err
			}
			continue
		}
		imports, err := metaOf(resp.Body)
		resp.Body.Close()
		if len(imports) == 0 && resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("gitsrc: %s answered %d", shownHost(u.Host), resp.StatusCode) // (a far end's address: judged before it is said)
		}
		return imports, err
	}
}

// metaOf reads the tags of a page's body: its first webMaxBody bytes alone.
func metaOf(body io.Reader) ([]metaImport, error) {
	return parseMetaGoImports(io.LimitReader(body, webMaxBody))
}
