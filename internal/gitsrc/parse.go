package gitsrc

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Candidate is what a person typed, read without the network: the
// repositories it may name — with the folder in each — and the ref.
type Candidate struct {
	Text string // as typed, white space trimmed
	// Ref is the @ref, or the commit a browser address names. "" and
	// "latest": the source's version tags, their prefix detected (with none,
	// "" is the default branch); "<prefix>*": the version tags of that
	// prefix (calendar-v* is read as calendar-*).
	Ref string
	// TreePath is a browser address's "<ref>/<folder>", whose ref may hold
	// "/" (a branch feature/x): Resolve matches it against the repository's
	// refs, longest first. When it is set, Ref is "" and each Split's
	// Folder is "".
	TreePath string
	// Splits are the ways to split the address into a repository and a
	// folder, in the order Resolve probes them (shortest repository first);
	// one when the address says where the repository ends — ".git", "//",
	// a known host, a browser address.
	Splits []Split

	// discover is the path to ask the host about, as `go get` asks
	// (discover.go): host[:port]/path, for an https address of a host that
	// isn't a known one whose path doesn't say where its repository ends.
	// "" for every other.
	discover string
}

// Discovers reports whether a look-up asks the host where the repository
// ends (as go get asks: discover.go) — a host that may name a repository at
// another address, on another host.
func (c Candidate) Discovers() bool { return c.discover != "" }

// Split is one repository/folder reading of a Candidate.
type Split struct {
	URL    string // the address git is given
	Folder string // slash-separated, clean; "" is the repository's root
	Spec   string // the canonical spec of URL and Folder (§2.1), without a ref

	spec func(folder string) string // Spec for another folder (a browser address's)
}

// WithFolder is the split with its folder replaced.
func (s Split) WithFolder(folder string) Split {
	s.Folder = folder
	if s.spec != nil {
		s.Spec = s.spec(folder)
	}
	return s
}

// The bounds of what a person may type.
const (
	maxText   = 2048 // bytes of the whole text
	maxFolder = 1024 // bytes of a folder
	maxDepth  = 64   // a folder's segments
	maxRef    = 255  // bytes of a ref
	maxProbes = 4    // repository/folder splits probed: 2, 3, 4, 5 segments
)

// knownHosts are the hosts whose repositories are always two segments,
// owner/repo, so the rest of a path is the folder.
var knownHosts = map[string]bool{"github.com": true, "codeberg.org": true, "bitbucket.org": true}

// Parse reads text as one of §2.1's forms: a Go-style path
// (host/owner/repo[/folder][@ref]), an address (https://, http://, ssh://,
// git://, user@host:path), or a browser address of GitHub, GitLab,
// Codeberg or Bitbucket. Anything else — a local path, file://, a remote
// helper (ext::, fd::), a credential in the address, a folder that climbs
// out — is refused with a sentence that says what to type instead
// (ErrAddress). It does not touch the network.
func Parse(text string) (Candidate, error) {
	s := strings.TrimSpace(text)
	c := Candidate{Text: s}
	if s == "" {
		return c, addrErr("Type a repository: github.com/owner/repo, an https:// or ssh:// address, or git@host:owner/repo.git.")
	}
	if len(s) > maxText {
		return c, addrErr("The address is longer than " + strconv.Itoa(maxText) + " characters: no repository's is.")
	}
	if !utf8.ValidString(s) {
		return c, addrErr("The address isn't valid text (UTF-8): paste it again.")
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.IsSpace(r) {
			return c, addrErr("The address holds a control character, an invisible character or a space: paste it again without one.")
		}
	}
	if strings.HasPrefix(s, "-") {
		return c, addrErr("An address can't start with \"-\": git would read it as an option.")
	}
	if strayPercent(s) {
		return c, addrErr("The address holds a \"%\" that isn't followed by two hexadecimal digits: write a % as %25, or leave it out.")
	}
	if h, _, ok := strings.Cut(s, "::"); ok && helperName(h) {
		switch strings.ToLower(h) {
		case "ext":
			return c, addrErr("ext:: addresses run a command on this server: only https, http, ssh and git addresses can be imported.")
		case "fd":
			return c, addrErr("fd:: addresses read from a file descriptor: only https, http, ssh and git addresses can be imported.")
		}
		return c, addrErr(h + ":: names a git remote helper: only https, http, ssh and git addresses can be imported.")
	}
	var a *address
	var err error
	if i := strings.Index(s, "://"); i > 0 && schemeName(s[:i]) {
		a, err = parseURL(strings.ToLower(s[:i]), s[i+3:])
	} else if localPath(s) {
		return c, addrErr("\"" + s + "\" is a path on this machine: only a repository on a server can be imported (https://…, ssh://…, git@host:owner/repo.git, or host/owner/repo).")
	} else if scpLike(s) {
		a, err = parseSCP(s)
	} else {
		a, err = parseGoStyle(s)
	}
	if err != nil {
		return c, err
	}
	if c, err = a.candidate(c); err != nil {
		return c, err
	}
	return c, a.readsBack(c)
}

// readsBack holds Parse to what every rule reads (the review of
// 2026-12-07): each address it hands out is read by ReadHost — the one
// reader of a host the rule, the older routes and the sign-ins use — as
// naming the host Parse read. An address that would read otherwise is
// refused, never handed on (FuzzParseReadsBack).
func (a *address) readsBack(c Candidate) error {
	want := a.host
	if strings.HasPrefix(want, "[") {
		want = strings.TrimPrefix(want[:strings.IndexByte(want, ']')], "[")
	} else if h, _, ok := strings.Cut(want, ":"); ok {
		want = h
	}
	for _, sp := range c.Splits {
		h, err := ReadHost(sp.URL)
		if err != nil {
			return err
		}
		if h.Name != strings.ToLower(want) {
			return addrErr("xbind reads two hosts in " + strconv.Quote(clipAddr(c.Text)) + " (" + h.Name + " and " + want + "): write the address plainly.")
		}
	}
	return nil
}

// strayPercent: s holds a "%" that isn't followed by two hexadecimal
// digits — what url.Parse refuses, and what the readers after it read
// each their own way.
func strayPercent(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && (i+2 >= len(s) || !isHex(s[i+1]) || !isHex(s[i+2])) {
			return true
		}
	}
	return false
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

// address is a parsed address before it is split.
type address struct {
	form   string // "go", "url", "scp"
	scheme string // https, http, ssh, git; "" for scp
	user   string // ssh's user; "" for none
	host   string // lowercased; with :port, or [v6]:port
	path   string // the path after the host, without the leading "/" (scp: as written after ":")
	abs    bool   // scp: the path starts with "/"
	ref    string // after @
}

// base is the address of the repository whose path is p.
func (a *address) base(p string) string {
	switch a.form {
	case "scp":
		lead := ""
		if a.abs {
			lead = "/"
		}
		return a.user + "@" + a.host + ":" + lead + p
	case "go":
		return "https://" + a.host + "/" + p
	}
	u := a.scheme + "://"
	if a.user != "" {
		u += a.user + "@"
	}
	return u + a.host + "/" + p
}

// specFunc is how the canonical spec of the repository at path p is
// written for a folder: the Go-style path for an https address, the
// address with "//folder" for every other. On a known host ".git" is
// dropped (the host serves the repository by either name, and the split
// is known); elsewhere the path stays as git was given it, and the split
// keeps its marker — ".git/", or "//" where the path has no ".git" — so the
// spec reads back as exactly this repository and folder, without probing.
// Wherever the shorter form would read as something else — a folder that
// starts like a page of the host (tree/…, -/…), one that holds a ".git"
// of its own, a known host's path that isn't owner/repo — the "//" stays
// (TestSpecReadsBack). web/import-model.js canonicalSource writes the same
// text in a source field (D297; testdata/canonical.json).
func (a *address) specFunc(p string) func(string) string {
	// A host the Go-style form can't carry — a name without a dot and
	// without a port (gitserver, localhost), or a bracketed IPv6 address —
	// keeps its https:// address (the review of 2026-12-07):
	// "gitserver/team/tiles" reads as no host. (gitserver:8443/team/tiles
	// does: parseGoStyle takes a port's word for it.)
	https := (a.form == "go" || a.form == "url" && a.scheme == "https" && a.user == "") && goStyleHost(a.host)
	return func(folder string) string {
		if !https {
			if folder == "" {
				return a.base(p)
			}
			return a.base(p) + "//" + folder
		}
		host := strings.TrimPrefix(a.host, "www.")
		h := a.host
		if knownHosts[host] {
			h = host
			if repo := specRepo(p); ownerRepo(repo) {
				switch {
				case folder == "":
					return host + "/" + repo
				case gitSegment(folder) < 0 && !readsAsPage(host, folder):
					return host + "/" + repo + "/" + folder
				}
				return host + "/" + repo + "//" + folder
			}
		}
		switch {
		case folder == "":
			return h + "/" + p
		case gitSegment(p) == strings.Count(p, "/") && !readsAsPage("", folder) && !browserPath(host, p+"/"+folder):
			// the first segment ending in .git is the repository's last — unless
			// the whole path reads as a page of a known host (github.com/a/b/
			// tree/c.git/cal is a/b's tree: the review of 2026-12-07)
			return h + "/" + p + "/" + folder
		}
		return h + "/" + p + "//" + folder
	}
}

// goStyleHost: a host[:port] the Go-style form host/path carries — its name
// holds a dot, or it has a port, and it isn't a bracketed address
// (parseGoStyle's rule).
func goStyleHost(hostPort string) bool {
	if strings.HasPrefix(hostPort, "[") {
		return false
	}
	name, _, hasPort := strings.Cut(hostPort, ":")
	return strings.Contains(name, ".") || hasPort
}

// specRepo is the repository path a known host's spec names: p without
// ".git", unless that leaves no repository Parse would read (".." of
// "...git"): then p itself.
func specRepo(p string) string {
	repo := strings.TrimSuffix(p, ".git")
	if repo != p && checkRepoPath(repo) != nil {
		return p
	}
	return repo
}

// browserPath: path (after host) is one Parse reads as a browser address
// of the repository it starts with (address.browser's triggers).
func browserPath(host, path string) bool {
	segs := strings.Split(path, "/")
	if i := indexOf(segs, "-"); i > 0 && i+1 < len(segs) {
		return true
	}
	if !knownHosts[host] || len(segs) < 3 {
		return false
	}
	switch host {
	case "github.com":
		return segs[2] == "tree" || segs[2] == "blob" || segs[2] == "commit"
	case "codeberg.org":
		return segs[2] == "src" && len(segs) >= 4 && (segs[3] == "branch" || segs[3] == "tag" || segs[3] == "commit")
	case "bitbucket.org":
		return segs[2] == "src"
	}
	return false
}

// ownerRepo: two segments, neither ending in ".git" — a known host's
// repository as Parse reads it there.
func ownerRepo(p string) bool {
	return strings.Count(p, "/") == 1 && gitSegment(p) < 0
}

// gitSegment is the index of the first segment of p that ends in ".git"
// (and is more than that), -1 for none: where Parse ends a repository.
func gitSegment(p string) int {
	for i, sg := range strings.Split(p, "/") {
		if len(sg) > len(".git") && strings.HasSuffix(sg, ".git") {
			return i
		}
	}
	return -1
}

// readsAsPage: a folder that, written after a repository on host ("" for
// any host that isn't a known one), Parse would read as a page of it — a
// browser address (address.browser).
func readsAsPage(host, folder string) bool {
	segs := strings.Split(folder, "/")
	for i, sg := range segs {
		if sg == "-" && i+1 < len(segs) {
			return true
		}
	}
	switch host {
	case "github.com":
		return segs[0] == "tree" || segs[0] == "blob" || segs[0] == "commit"
	case "codeberg.org":
		return segs[0] == "src" && len(segs) > 1 && (segs[1] == "branch" || segs[1] == "tag" || segs[1] == "commit")
	case "bitbucket.org":
		return segs[0] == "src"
	}
	return false
}

func (a *address) split(repoPath, folder string) Split {
	sp := Split{URL: a.base(repoPath), Folder: folder, spec: a.specFunc(repoPath)}
	sp.Spec = sp.spec(folder)
	return sp
}

// candidate splits the address into its repository and folder: explicitly
// ("//", ".git", a browser address, a known host) or as probes.
func (a *address) candidate(c Candidate) (Candidate, error) {
	p := a.path
	if a.ref != "" {
		r, err := normRef(a.ref)
		if err != nil {
			return c, err
		}
		c.Ref = r
	}
	host := strings.TrimPrefix(a.host, "www.")
	if a.form != "scp" {
		if q := strings.IndexAny(p, "?#"); q >= 0 {
			if !knownHosts[host] && !strings.Contains(p, "/-/") && host != "gitlab.com" {
				return c, addrErr("The address holds a query or a fragment (\"?\" or \"#\"): give the repository's address alone.")
			}
			p = p[:q]
		}
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return c, addrErr("The address names a host but no repository: add owner/repo.")
	}
	// explicit: "//" ends the repository
	if repo, folder, ok := strings.Cut(p, "//"); ok {
		if err := checkRepoPath(repo); err != nil {
			return c, err
		}
		f, err := cleanFolder(folder, false)
		if err != nil {
			return c, err
		}
		c.Splits = []Split{a.split(repo, f)}
		return c, nil
	}
	segs := strings.Split(p, "/")
	// a browser address
	if a.form != "scp" {
		if done, err := a.browser(&c, host, segs); done || err != nil {
			return c, err
		}
	}
	// explicit: the first segment ending in ".git" ends the repository
	for i, sg := range segs {
		if len(sg) > len(".git") && strings.HasSuffix(sg, ".git") {
			repo := strings.Join(segs[:i+1], "/")
			if err := checkRepoPath(repo); err != nil {
				return c, err
			}
			f, err := cleanFolder(strings.Join(segs[i+1:], "/"), false)
			if err != nil {
				return c, err
			}
			c.Splits = []Split{a.split(repo, f)}
			return c, nil
		}
	}
	ks := []int{len(segs)} // one segment: the repository alone
	if !knownHosts[host] && (a.form == "go" || a.form == "url" && a.scheme == "https" && a.user == "") {
		c.discover = a.host + "/" + p // where it ends is the host's to say, as go get asks (discover.go)
	}
	switch {
	case knownHosts[host]:
		if len(segs) < 2 {
			return c, addrErr("Name the repository as " + host + "/owner/repo.")
		}
		ks = []int{2}
	case len(segs) > 1:
		// probes: 2, 3, 4, 5 segments of repository, the rest the folder
		ks = nil
		for k := 2; k <= len(segs) && k < 2+maxProbes; k++ {
			ks = append(ks, k)
		}
	}
	for _, k := range ks {
		repo := strings.Join(segs[:k], "/")
		if err := checkRepoPath(repo); err != nil {
			return c, err
		}
		f, err := cleanFolder(strings.Join(segs[k:], "/"), false)
		if err != nil {
			return c, err
		}
		c.Splits = append(c.Splits, a.split(repo, f))
	}
	return c, nil
}

// browser reads a browser address of a known host: GitHub's
// owner/repo/tree|blob/<ref>/<folder>, GitLab's (any host) <repo>/-/tree|
// blob/<ref>/<folder>, Codeberg's owner/repo/src/branch|tag|commit/<ref>/
// <folder>, Bitbucket's owner/repo/src/<ref>/<folder>. A blob names a
// file: its folder is the one meant. done: it was one.
func (a *address) browser(c *Candidate, host string, segs []string) (done bool, err error) {
	var repo, kind string
	var rest []string
	if i := indexOf(segs, "-"); i > 0 && i+1 < len(segs) {
		repo, kind, rest = strings.Join(segs[:i], "/"), segs[i+1], segs[i+2:]
		if kind != "tree" && kind != "blob" && kind != "commit" {
			return true, addrErr("The address is a page of the repository, not its files: give the repository's address, or a /-/tree/ address of the folder.")
		}
	} else if knownHosts[host] && len(segs) >= 3 {
		repo = segs[0] + "/" + segs[1]
		switch {
		case host == "github.com" && (segs[2] == "tree" || segs[2] == "blob" || segs[2] == "commit"):
			kind, rest = segs[2], segs[3:]
		case host == "codeberg.org" && segs[2] == "src" && len(segs) >= 4:
			switch segs[3] {
			case "branch", "tag":
				kind, rest = "tree", segs[4:]
			case "commit":
				kind, rest = "commit", segs[4:]
			}
		case host == "bitbucket.org" && segs[2] == "src":
			kind, rest = "tree", segs[3:]
		}
		if kind == "" {
			return false, nil
		}
	} else {
		return false, nil
	}
	repo = strings.TrimSuffix(repo, ".git")
	if err := checkRepoPath(repo); err != nil {
		return true, err
	}
	if a.ref != "" {
		return true, addrErr("A browser address names its branch itself: leave out the @" + a.ref + " (or give the repository's address with @" + a.ref + ").")
	}
	if len(rest) == 0 {
		return true, addrErr("The address ends before the branch or commit it names.")
	}
	dec := make([]string, len(rest))
	for i, sg := range rest {
		d, err := url.PathUnescape(sg)
		if err != nil || strings.ContainsAny(d, "/\\") || hasControl(d) {
			return true, addrErr("The address holds an encoded character that can't be in a folder (%2F, %5C, a control character): give the folder plainly.")
		}
		dec[i] = d
	}
	switch kind {
	case "commit":
		if !hexRef(dec[0]) {
			return true, addrErr("\"" + dec[0] + "\" is not a commit id.")
		}
		c.Ref = strings.ToLower(dec[0])
		f, err := cleanFolder(strings.Join(dec[1:], "/"), true)
		if err != nil {
			return true, err
		}
		c.Splits = []Split{a.split(repo, f)}
		return true, nil
	case "blob":
		if len(dec) < 2 {
			return true, addrErr("The address names a file without the branch it is on.")
		}
		dec = dec[:len(dec)-1] // the file: its folder is the one meant
	}
	tp := strings.Join(dec, "/")
	if _, err := cleanFolder(tp, true); err != nil {
		return true, err
	}
	c.TreePath = tp
	c.Splits = []Split{a.split(repo, "")}
	return true, nil
}

// parseURL parses scheme://[user@]host[:port]/path[@ref].
func parseURL(scheme, rest string) (*address, error) {
	switch scheme {
	case "https", "http", "ssh", "git":
	case "file":
		return nil, addrErr("file:// addresses name this server's own files: only a repository on a server can be imported.")
	default:
		return nil, addrErr("Only https, http, ssh and git addresses can be imported, not " + scheme + "://.")
	}
	auth, p, _ := strings.Cut(rest, "/")
	a := &address{form: "url", scheme: scheme}
	if at := strings.LastIndexByte(auth, '@'); at >= 0 {
		user := auth[:at]
		auth = auth[at+1:]
		if strings.Contains(user, ":") || scheme != "ssh" {
			return nil, credentialErr()
		}
		if !userName(user) {
			return nil, addrErr("\"" + user + "\" is not a user name ssh accepts.")
		}
		a.user = user
	}
	host, err := hostPort(auth, true)
	if err != nil {
		return nil, err
	}
	a.host = host
	if a.path, a.ref, err = cutRefOf(p); err != nil {
		return nil, err
	}
	return a, nil
}

// parseSCP parses user@host:path[@ref], ssh's short form.
func parseSCP(s string) (*address, error) {
	at := strings.IndexByte(s, '@')
	user, rest := s[:at], s[at+1:]
	if strings.Contains(user, ":") {
		return nil, credentialErr()
	}
	if !userName(user) {
		return nil, addrErr("\"" + user + "\" is not a user name ssh accepts.")
	}
	var host, p string
	if strings.HasPrefix(rest, "[") {
		end := strings.Index(rest, "]:")
		if end < 0 {
			return nil, addrErr("The address's host isn't one git can reach: write it as git@host:owner/repo.git.")
		}
		host, p = rest[:end+1], rest[end+2:]
	} else {
		host, p, _ = strings.Cut(rest, ":")
	}
	h, err := hostPort(host, true)
	if err != nil {
		return nil, err
	}
	a := &address{form: "scp", user: user, host: h}
	if strings.HasPrefix(p, "/") {
		a.abs = true
		p = strings.TrimLeft(p, "/")
	}
	if a.path, a.ref, err = cutRefOf(p); err != nil {
		return nil, err
	}
	return a, nil
}

// parseGoStyle parses host[:port]/owner/repo[/folder][@ref]: an https
// address.
func parseGoStyle(s string) (*address, error) {
	first, p, _ := strings.Cut(s, "/")
	if strings.Contains(first, "@") {
		return nil, addrErr("A name before \"@\" in host/owner/repo is a credential or an ssh user: write an ssh address as git@host:owner/repo.git, and keep a credential in the host's git configuration, not in the address.")
	}
	host, port, hasPort := strings.Cut(first, ":")
	if hasPort && !digits(port) {
		return nil, addrErr("\"" + s + "\" is not an address git can reach: write it as host/owner/repo, https://host/owner/repo or git@host:owner/repo.git.")
	}
	if !strings.Contains(host, ".") && !hasPort {
		// (never "github.com/<what was typed>": that names an account anyone
		// can register — the review of 2026-12-07)
		return nil, addrErr("\"" + s + "\" doesn't name a host: write it as host/owner/repo (github.com/owner/repo), or as https://" + s + " for a server whose name has no dot.")
	}
	h, err := hostPort(first, false)
	if err != nil {
		return nil, err
	}
	a := &address{form: "go", scheme: "https", host: h}
	if a.path, a.ref, err = cutRefOf(p); err != nil {
		return nil, err
	}
	return a, nil
}

// cutRefOf is cutRef, and the refusal of an "@" that ends the text and
// names nothing (the review of 2026-12-07: "a@b@" would read as the
// repository a at ref b).
func cutRefOf(p string) (string, string, error) {
	path, ref := cutRef(p)
	if ref == "" && len(path) < len(p) {
		return "", "", addrErr("The address ends with \"@\" that names nothing: name a branch, tag or commit after it, or leave it out.")
	}
	return path, ref, nil
}

// cutRef splits path@ref at the last "@" that doesn't start a segment (a
// folder may be named "@scope", as npm's are) — or, for a tag prefix
// (@<prefix>*, which may hold "@" itself: changesets' calendar@v*), at the
// first.
func cutRef(p string) (string, string) {
	if strings.HasSuffix(p, "*") {
		for i := 1; i < len(p); i++ {
			if p[i] == '@' && p[i-1] != '/' {
				return p[:i], p[i+1:]
			}
		}
	}
	for i := len(p) - 1; i > 0; i-- {
		if p[i] == '@' && p[i-1] != '/' {
			if i == len(p)-1 {
				return p[:i], "" // a trailing "@" names nothing
			}
			return p[:i], p[i+1:]
		}
	}
	return p, ""
}

// hostPort checks a host[:port] (or [v6]:port when brackets are allowed),
// lowercasing the name.
func hostPort(s string, v6 bool) (string, error) {
	bad := addrErr("\"" + s + "\" is not a host name git can reach.")
	if s == "" {
		return "", addrErr("The address names no host.")
	}
	host, port := s, ""
	if strings.HasPrefix(s, "[") {
		end := strings.IndexByte(s, ']')
		if !v6 || end < 2 {
			return "", bad
		}
		for _, r := range s[1:end] {
			if !(r == ':' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
				return "", bad
			}
		}
		host = s[:end+1]
		if after := s[end+1:]; after != "" {
			if !strings.HasPrefix(after, ":") || len(after) == 1 {
				return "", bad
			}
			port = after[1:]
		}
	} else {
		if h, p, ok := strings.Cut(s, ":"); ok {
			host, port = h, p
			if port == "" {
				return "", bad
			}
		}
		if host == "" || host[0] == '-' || host[0] == '.' || strings.HasSuffix(host, "-") || len(host) > 253 {
			return "", bad
		}
		for _, r := range host {
			if !(r == '.' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
				return "", bad
			}
		}
		if strings.Contains(host, "..") {
			return "", bad
		}
		if _, err := checkHostName(host); err != nil {
			return "", err // a host that ends in a number but isn't an IPv4 address written in full (host.go)
		}
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || !digits(port) || n < 1 || n > 65535 {
			return "", addrErr("\"" + port + "\" is not a port number.")
		}
		return strings.ToLower(host) + ":" + port, nil
	}
	return strings.ToLower(host), nil
}

// checkRepoPath refuses a repository path git might read as something
// other than a path on the server: an empty segment, "." or ".." (plain or
// %-encoded), an encoded "/" or "\", a backslash.
func checkRepoPath(p string) error {
	if p == "" {
		return addrErr("The address names no repository: add owner/repo.")
	}
	for _, sg := range strings.Split(p, "/") {
		low := strings.ToLower(sg)
		switch {
		case sg == "":
			return addrErr("The repository's path has an empty part (\"//\" where it can't be): write it as owner/repo.")
		case sg == "." || sg == ".." || strings.Contains(low, "%2e") || strings.Contains(low, "%2f") || strings.Contains(low, "%5c") || strings.Contains(sg, "\\"):
			return addrErr("The repository's path holds \".\", \"..\", a backslash or an encoded \".\" or \"/\": give the repository's own address.")
		case strings.HasPrefix(sg, "-"):
			return addrErr("A part of the repository's path can't start with \"-\".")
		case strings.EqualFold(sg, ".git"):
			return addrErr("The repository's path can't hold \".git\" alone: write it as owner/repo.git.")
		}
	}
	return nil
}

// cleanFolder checks a folder and answers it clean ("" for the root). A
// trailing "/" is dropped; everything else that isn't one plain path in
// the repository is refused: "..", ".", ".git", an empty segment (a
// leading "/", "//"), a backslash, a control character, an encoded ".",
// "/" or "\" (decoded: already decoded, from a browser address).
func cleanFolder(f string, decoded bool) (string, error) {
	f = strings.TrimRight(f, "/")
	if f == "" {
		return "", nil
	}
	if len(f) > maxFolder {
		return "", addrErr("The folder is longer than " + strconv.Itoa(maxFolder) + " characters.")
	}
	segs := strings.Split(f, "/")
	if len(segs) > maxDepth {
		return "", addrErr("The folder is more than " + strconv.Itoa(maxDepth) + " folders deep.")
	}
	for _, sg := range segs {
		low := strings.ToLower(sg)
		trimmed := strings.TrimRight(sg, ". ")
		switch {
		case sg == "":
			return "", addrErr("The folder has an empty part (a leading \"/\" or \"//\"): write it as tiles/calendar.")
		case sg == "..":
			return "", addrErr("The folder can't hold \"..\": name a folder inside the repository.")
		case sg == ".":
			return "", addrErr("The folder can't hold \".\": write it as tiles/calendar.")
		case strings.EqualFold(trimmed, ".git") || strings.EqualFold(sg, "git~1"):
			return "", addrErr("The folder can't be or hold \".git\": that is git's own, never a tile's.")
		case strings.Contains(sg, "\\") || hasControl(sg):
			return "", addrErr("The folder holds a backslash or a control character: write it as tiles/calendar.")
		case !decoded && (strings.Contains(low, "%2e") || strings.Contains(low, "%2f") || strings.Contains(low, "%5c")):
			return "", addrErr("The folder holds an encoded \".\", \"/\" or \"\\\" (%2e, %2f, %5c): write the folder plainly.")
		}
	}
	return f, nil
}

// normRef checks a ref a person typed and answers its normal form: a tag
// prefix as "<prefix>*" (prefixRef), anything else as typed (checkRef).
func normRef(r string) (string, error) {
	if p, isPrefix, err := prefixRef(r); isPrefix {
		return p, err
	}
	return r, checkRef(r)
}

// checkRef refuses a ref that isn't a branch or tag name git accepts
// (git-check-ref-format, stricter where it costs nothing), a commit id, or
// "latest".
func checkRef(r string) error {
	if r == "latest" || hexRef(r) {
		return nil
	}
	bad := addrErr("\"" + r + "\" is not a branch, tag or commit name git accepts.")
	switch {
	case r == "":
		return addrErr("Name a branch, a tag or a commit after \"@\".")
	case len(r) > maxRef:
		return addrErr("The branch or tag name is longer than " + strconv.Itoa(maxRef) + " characters.")
	case r == "HEAD":
		return addrErr("Leave out @HEAD: an import follows the repository's default branch when it names none.")
	case strings.HasPrefix(r, "refs/"):
		return addrErr("Name the branch or tag alone (" + strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(r, "refs/"), "heads/"), "tags/") + "), not its refs/ path.")
	case r == "@" || strings.HasPrefix(r, "-") || strings.HasPrefix(r, "/") || strings.HasSuffix(r, "/") || strings.HasSuffix(r, "."),
		strings.Contains(r, "..") || strings.Contains(r, "//") || strings.Contains(r, "@{"),
		strings.ContainsAny(r, " ~^:?*[\\\x7f") || hasControl(r):
		return bad
	}
	for _, sg := range strings.Split(r, "/") {
		if strings.HasPrefix(sg, ".") || strings.HasSuffix(sg, ".lock") {
			return bad
		}
	}
	return nil
}

// hexRef: 7 to 64 hexadecimal digits — a commit id or an abbreviation.
func hexRef(s string) bool {
	if len(s) < 7 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// fullID: a full object id, 40 (SHA-1) or 64 (SHA-256) lowercase hex
// digits. Ids are checked before they reach an argv.
func fullID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// localPath: an absolute or relative path, a home path, a Windows drive.
func localPath(s string) bool {
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, "\\") {
		return true
	}
	return len(s) >= 2 && s[1] == ':' && (s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z') && (len(s) == 2 || s[2] == '\\' || s[2] == '/')
}

// scpLike: user@host:path, the "@" and the ":" before any "/".
func scpLike(s string) bool {
	at := strings.IndexByte(s, '@')
	slash := strings.IndexByte(s, '/')
	if at <= 0 || slash >= 0 && slash < at {
		return false
	}
	colon := strings.IndexByte(s[at:], ':')
	if colon < 0 {
		return false
	}
	colon += at
	if strings.HasPrefix(s[at+1:], "[") { // [v6]:path
		end := strings.Index(s[at:], "]:")
		return end > 0 && (slash < 0 || at+end < slash)
	}
	return slash < 0 || colon < slash
}

func schemeName(s string) bool {
	for i, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.')) {
			return false
		}
	}
	return s != ""
}

// helperName: git's <transport>:: prefix (a remote helper).
func helperName(s string) bool { return schemeName(s) && !strings.ContainsAny(s, "/@") }

func userName(s string) bool {
	if s == "" || s[0] == '-' || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r == '.' || r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return true
		}
	}
	return false
}

func indexOf(xs []string, x string) int {
	for i, s := range xs {
		if s == x {
			return i
		}
	}
	return -1
}
