package main

// importupstream_trust.go — what `bx import upstream` takes on trust, and
// what it doesn't (D293).
//
// The work tree is shared: every writer of the tile, and every agent run
// in it, can commit there and write its .git. The person who runs this
// command sends commits with their own git credentials. So:
//
//   - What .git/config names is not run. Every git run in the work tree
//     has the file-system monitor and hooks off (upGit.wt), and git status
//     — the one run that reads the files — has the content filters that
//     the repository's own configuration defines switched off
//     (localFilters): either would run as the person. Filters of the
//     person's own configuration (git-lfs) stay.
//   - A commit is an import commit only as xbind makes one: it carries the
//     trailers, has at most one parent, and that parent is an import commit
//     too, down to a commit without parents (upChainOf). A commit that
//     merely carries the trailers — anyone can write one — is one of the
//     commits to send, and the report says so.
//   - History alone can't tell a forged chain from xbind's, so where the
//     commits go is checked against what xbind says the tile follows
//     (upCheckDestination), and always printed before anything is pushed.
//     When the two differ, nothing is dialed and nothing pushed unless the
//     person names the destination: --to, even with --yes. When xbind
//     can't be asked (no daemon in reach, an older one), the import
//     commit's word is taken, as before.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// upSafe goes before every git command run in the work tree: nothing its
// .git/config names as a file-system monitor or a hooks directory runs.
var upSafe = []string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}

// localFilters is the environment that switches off, for one git run, every
// content filter the repository's own configuration defines (.git/config
// and what it includes, config.worktree): git status runs a file's clean
// filter to say whether it changed. They are given as GIT_CONFIG_KEY_n
// pairs, which take any driver name as it is.
func (g *upGit) localFilters(dir string) []string {
	names := map[string]bool{}
	for _, scope := range []string{"--local", "--worktree"} {
		out, err := g.wt(dir, "config", scope, "--includes", "-z", "--name-only", "--get-regexp", `^filter\.`)
		if err != nil {
			continue // none defined (exit 1), or a configuration git can't read: status then fails by itself
		}
		for _, key := range strings.Split(string(out), "\x00") {
			// filter.<name>.<variable>: the name may hold dots
			if i := strings.LastIndexByte(key, '.'); strings.HasPrefix(key, "filter.") && i > len("filter.") {
				names[key[len("filter."):i]] = true
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	n := 0
	for _, e := range g.env { // after the pairs the person's own environment gives
		if v, ok := strings.CutPrefix(e, "GIT_CONFIG_COUNT="); ok {
			n, _ = strconv.Atoi(v)
		}
	}
	var env []string
	for name := range names {
		for _, kv := range [][2]string{{"clean", ""}, {"smudge", ""}, {"process", ""}, {"required", "false"}} {
			env = append(env, "GIT_CONFIG_KEY_"+strconv.Itoa(n)+"=filter."+name+"."+kv[0], "GIT_CONFIG_VALUE_"+strconv.Itoa(n)+"="+kv[1])
			n++
		}
	}
	return append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(n))
}

// upCand is a commit whose message carries the import trailers.
type upCand struct {
	upImport
	parents []string
	named   bool // the trailers name a version: a full commit id, a folder, a source
}

// upChainOf reports whether c is an import commit as xbind makes one: it
// and every commit on its first-parent line carry the trailers and have at
// most one parent, down to one without parents. set holds every commit of
// the history whose message has the trailers.
func upChainOf(c *upCand, set map[string]*upCand) bool {
	for cur := c; ; {
		if cur == nil || !cur.named || len(cur.parents) > 1 {
			return false
		}
		if len(cur.parents) == 0 {
			return true
		}
		cur = set[cur.parents[0]]
	}
}

// upRecord is what xbind says a tile follows (GET /imports?tile=).
type upRecord struct {
	imported  bool   // the tile follows a repository
	spec, url string // its source as stored, and the repository's address
	folder    string
}

// addr is the repository's address, as sourceAddress reads the record.
func (r upRecord) addr() string {
	if r.url != "" {
		return r.url
	}
	a, _, _ := sourceAddress(r.spec, r.folder)
	return a
}

// upAskRecord asks xbind what tile follows. ok is false when it can't be
// asked or its answer isn't one this bx reads: there is then nothing to
// compare with.
func upAskRecord(tile string) (upRecord, bool) {
	b, _, err := dcRequest("GET", "/api/xbin/imports?tile="+url.QueryEscape(tile), nil, 3*time.Second)
	if err != nil {
		return upRecord{}, false
	}
	var ans struct {
		Items *[]imItem `json:"items"`
	}
	if json.Unmarshal(b, &ans) != nil || ans.Items == nil {
		return upRecord{}, false
	}
	for _, it := range *ans.Items {
		if it.Tile == tile {
			return upRecord{imported: true, spec: it.Import.Spec, url: it.Import.URL, folder: it.Import.Folder}, true
		}
	}
	if len(*ans.Items) == 0 {
		return upRecord{}, true // it follows no repository (or none this caller may see)
	}
	return upRecord{}, false
}

// upSameRepo compares two repository addresses as written: scheme and host
// in any case, with or without a final "/" or ".git". Anything else that
// differs — a port, a user, the scheme — is a difference.
func upSameRepo(a, b string) bool {
	norm := func(s string) string {
		s = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git"), "/")
		if i := strings.Index(s, "://"); i > 0 {
			rest := s[i+3:]
			host, path, _ := strings.Cut(rest, "/")
			return strings.ToLower(s[:i+3]+host) + "/" + path
		}
		return s
	}
	return a != "" && norm(a) == norm(b)
}

// upCheckDestination holds the import commit's source against what xbind
// says the tile follows. confirmed is false when xbind says otherwise: the
// source is then nobody's word but a commit's, and the caller dials only
// what the person named. It refuses (exit 3) when they named nothing.
func upCheckDestination(e upstreamEnv, o upstreamArgs, src, srcShow string) (confirmed bool, err error) {
	tile, _, _ := strings.Cut(e.tile, "+") // a deployment's terminal: the tile's record
	if e.record == nil || tile == "" {
		return true, nil
	}
	rec, ok := e.record(tile)
	if !ok || rec.imported && upSameRepo(rec.addr(), src) {
		return true, nil
	}
	if o.toSet {
		return false, nil
	}
	theirs := fmt.Sprintf("--to %s for the one the import commit names", src)
	if !rec.imported {
		return false, upFail(exitRefused, "this work tree's import commit says the tile comes from %s, but xbind says %s follows no repository now. bx doesn't push on a commit's word alone: say where the commits go with --to <address> (%s)",
			upClean(srcShow), tile, theirs)
	}
	return false, upFail(exitRefused, "this work tree's import commit says the tile comes from %s, but xbind says %s follows %s. bx doesn't choose between them: say where the commits go — --to %s for the repository the tile follows, %s",
		upClean(srcShow), tile, upClean(rec.spec), upClean(rec.addr()), theirs)
}

// upPassedOver says which commits carry an import's trailers without being
// import commits: they are among the commits to send.
func upPassedOver(w io.Writer, passed []upCand) {
	for i, c := range passed {
		if i == 3 {
			fmt.Fprintf(w, "Note: %d more commits carry an import's trailers without being import commits.\n", len(passed)-i)
			return
		}
		fmt.Fprintf(w, "Note: %s %s carries an import's trailers (it names %s) but is not an import commit xbind made — its history doesn't lead back through import commits alone. It goes as one of the commits.\n",
			upShort(c.id), upClean(c.subject), upClean(c.source))
	}
}
