package nativepack

import (
	"errors"
	"path"
	"sort"
	"strings"
)

// resolver resolves module specifiers the way the tile's runtime document
// does (the HTML spec's import-map resolution, for the URL shapes xbind
// serves): a URL-like specifier (/x, ./x, ../x) against the importing
// module's URL, then the document's import map — its exact keys first, then
// its longest "/"-ended prefix — with URL-like keys and every value
// resolved against the document's base. Only paths come out: xbind serves
// everything a pack can hold under one origin.
type resolver struct {
	base string // the document's base path, "/c/<tile>/" (or "/c/<tile>+<dep>/")
	// own are the URL prefixes that name the tile's own code: the base,
	// and for a deployment's document the bare tile prefix its map remaps
	own   []string
	exact map[string]string
	pref  []mapEntry // longest key first
}

type mapEntry struct{ key, val string }

// errBare: a bare specifier the import map doesn't name — the document
// would fail to load it too.
var errBare = errors.New("a bare specifier the import map doesn't name")

// errExternal: a URL on another origin (or a data:/blob: URL).
var errExternal = errors.New("a URL that is not this workspace's")

func newResolver(base string, own []string, imports map[string]string) *resolver {
	r := &resolver{base: base, own: own, exact: map[string]string{}}
	keys := make([]string, 0, len(imports))
	for k := range imports {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v, ok := r.asURL(imports[k], base)
		if !ok {
			continue // a value that isn't a path of this origin: never used
		}
		nk := k
		if u, isURL := r.asURL(k, base); isURL {
			nk = u
		} else if urlLike(k) || hasScheme(k) {
			continue
		}
		if strings.HasSuffix(nk, "/") {
			if !strings.HasSuffix(v, "/") {
				continue // the spec ignores a prefix key mapped to a non-prefix
			}
			r.pref = append(r.pref, mapEntry{nk, v})
		} else {
			r.exact[nk] = v
		}
	}
	sort.SliceStable(r.pref, func(i, j int) bool { return len(r.pref[i].key) > len(r.pref[j].key) })
	return r
}

func urlLike(s string) bool {
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../")
}

// hasScheme reports a specifier that is an absolute URL ("https:", "data:").
func hasScheme(s string) bool {
	i := strings.IndexByte(s, ':')
	if i <= 0 {
		return false
	}
	for _, c := range s[:i] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// asURL resolves a URL-like s against from (a module or the document's
// base): the path it names, query and fragment dropped. false for a bare
// specifier or a URL with a scheme. "//host/x" is another origin.
func (r *resolver) asURL(s, from string) (string, bool) {
	if !urlLike(s) || strings.HasPrefix(s, "//") {
		return "", false
	}
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	var p string
	if strings.HasPrefix(s, "/") {
		p = s
	} else {
		dir := from
		if !strings.HasSuffix(dir, "/") {
			dir = path.Dir(dir) + "/"
		}
		p = dir + s
	}
	trail := strings.HasSuffix(s, "/")
	p = path.Clean(p)
	if trail && p != "/" {
		p += "/"
	}
	return p, true
}

// resolve answers the path the document would load for spec imported by
// the module at from.
func (r *resolver) resolve(spec, from string) (string, error) {
	if hasScheme(spec) || strings.HasPrefix(spec, "//") {
		return "", errExternal
	}
	norm, isURL := r.asURL(spec, from)
	if !isURL {
		norm = spec
	}
	if v, ok := r.exact[norm]; ok {
		return v, nil
	}
	for _, e := range r.pref {
		if strings.HasPrefix(norm, e.key) {
			u, _ := r.asURL(e.val+norm[len(e.key):], r.base)
			return u, nil
		}
	}
	if isURL {
		return norm, nil
	}
	return "", errBare
}

// tileRel is the tile-relative path p names when it is the tile's own code
// (under the base or another of own), "" otherwise.
func (r *resolver) tileRel(p string) string {
	for _, pre := range r.own {
		if strings.HasPrefix(p, pre) && len(p) > len(pre) {
			return p[len(pre):]
		}
	}
	return ""
}

// vendorName is the /vendor/ file p names, "" otherwise.
func vendorName(p string) string {
	if n, ok := strings.CutPrefix(p, "/vendor/"); ok && n != "" && !strings.HasSuffix(n, "/") {
		return n
	}
	return ""
}
