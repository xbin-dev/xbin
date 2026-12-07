package broker

// importrows.go — the broker's part of a person's agent's reads of
// imported tiles (D291; the server's delegateimports.go): GET
// /delegate/updates' imports rows and GET /delegate/tile's import. Each is
// the person's own GET /imports item, in short: what a tile's write
// audience reads (its updates' state) only for a tile the person may
// write, and the source and the version to its readers — never more than
// the listing gives the person by hand. The write audience's part names the
// import's sign-in and what the last check says of sign-ins (D296) by
// metadata alone: a secret never leaves internal/gitauth.

import (
	"slices"
	"sort"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/server"
)

// importUnreachableAfter is how many checks in a row must fail before a
// row says the repository can't be reached: the alert's rule (spec §4.6).
const importUnreachableAfter = 3

// ImportUpdateRows answers the imported tiles person may write whose updates
// need someone (server.ImportUpdatesSource), of those keep lets through —
// asked only of a row that is shown, since keep counts and taints.
func (b *Broker) ImportUpdateRows(person auth.Principal, keep func(tile string) bool) []server.ImportUpdateRow {
	if b.ImportPlane == nil || b.ImportActs == nil {
		return nil
	}
	var out []server.ImportUpdateRow
	for _, it := range b.ImportPlane.Imports() {
		if b.importHidden(it.Tile) {
			continue
		}
		check, manage := b.ImportPlane.ImportCans(person, it.Tile)
		if !check {
			continue // a reader's item says nothing of its updates
		}
		item, _ := b.ImportActs.Item(it.Tile)
		si := importStandingOf(it, item, true)
		row := server.ImportUpdateRow{Tile: it.Tile, Spec: si.Spec, Version: si.Version, Follow: si.Follow, Newer: si.Newer, Held: si.Held,
			Failed: si.Failed, Review: si.Review, Unreachable: item.State.Check.Failures >= importUnreachableAfter, Manages: manage,
			CheckSignIn: si.CheckSignIn}
		// a sign-in to mend needs someone too: nothing reaches the repository until a person does (D296)
		if row.Newer == nil && row.Held == "" && row.Failed == "" && row.Review == "" && !row.Unreachable && row.CheckSignIn == nil {
			continue
		}
		if !keep(it.Tile) {
			continue
		}
		row.SignIn = b.agentSignInOf(it)
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tile < out[j].Tile })
	return out
}

// standingImport is GET /delegate/tile's import of tile for person: nil
// for a tile that isn't imported.
func (b *Broker) standingImport(person auth.Principal, tile string) *server.StandingImport {
	if b.ImportPlane == nil {
		return nil
	}
	it, ok := b.ImportPlane.ImportOf(tile)
	if !ok {
		return nil
	}
	check, _ := b.ImportPlane.ImportCans(person, tile)
	var item imports.Item
	if check && b.ImportActs != nil {
		item, _ = b.ImportActs.Item(tile)
	}
	si := importStandingOf(it, item, check)
	if check {
		si.SignIn = b.agentSignInOf(it)
	}
	return &si
}

// importStandingOf is an import as GET /delegate/tile says it: the source,
// the version, what it follows — and, for the write audience (writer), its
// policy and how its updates stand, from the update checker's item.
func importStandingOf(it deployments.ImportedTile, item imports.Item, writer bool) server.StandingImport {
	im := it.Import
	out := server.StandingImport{Spec: im.Spec, Version: versionOf(im.Current.Version), Follow: server.ImportFollowView{Kind: im.Follow.Kind, Name: im.Follow.Name}}
	if !writer {
		return out
	}
	out.Policy = &server.ImportPolicyView{Mode: im.Policy.Mode, Wait: im.Policy.Wait}
	if e := item.Effective; e.Mode != "" {
		out.Effective = &server.ImportPolicyView{Mode: e.Mode, Wait: e.Wait, Every: e.Every}
	}
	if h := im.Hold; h != nil {
		out.Held = versionOf(gitsrc.Version{Commit: h.Commit})
		if h.Commit == im.Current.Commit {
			out.Held = versionOf(im.Current.Version)
		}
	}
	if n := item.Next; n != nil && im.Follow.Kind != gitsrc.FollowPin {
		out.Newer = &server.ImportNewer{Version: versionOf(gitsrc.Version{Commit: n.Commit, Tag: n.Tag})}
		if !n.InstallsAt.IsZero() {
			out.Newer.InstallsAt = n.InstallsAt.UTC().Format(time.RFC3339)
		}
	}
	st := item.State
	if f := st.Failed; f != nil {
		out.Failed = versionOf(gitsrc.Version{Commit: f.Commit, Tag: f.Tag})
	}
	if r := st.Review; r != nil {
		out.Review = versionOf(gitsrc.Version{Commit: r.Commit, Tag: r.Tag}) + " " + r.Why
	}
	if !st.Check.Last.IsZero() {
		out.Checked = st.Check.Last.UTC().Format(time.RFC3339)
	}
	out.CheckError = st.Check.Error
	out.CheckSignIn = checkSignInOf(st.Check.SignIn)
	return out
}

// agentSignInOf is the sign-in its runs use as a person's agent reads it
// (D296): its kind, scope, host and key type — what the agent needs to say
// how the tile signs in. Never its id or fingerprint (nothing the agent can
// act on), and never a token's user name: that is often a person's login,
// which GET /imports shows only to who may change the tile's import
// settings (the review of 2026-12-07), and an agent's reader may not be
// one. nil: none.
func (b *Broker) agentSignInOf(it deployments.ImportedTile) *server.ImportSignInView {
	if b.ImportSignIns == nil {
		return nil
	}
	sg, ok := b.ImportSignIns.For(gitsrc.Scope{Tile: it.Tile}, it.Import.URL)
	if !ok {
		return nil
	}
	return &server.ImportSignInView{Kind: sg.Kind, Scope: sg.Scope, Host: sg.Host, KeyType: sg.KeyType}
}

// checkSignInOf is a failed check's word on sign-ins as the agent's reads
// give it (state.check.signin, D296): the refused sign-in by its metadata
// alone. nil: it says nothing of them.
func checkSignInOf(s *imports.SignInSaid) *server.ImportCheckSignIn {
	if s == nil || s.Needs == nil && s.Refused == nil && !s.HostKey && !s.Unavailable {
		return nil
	}
	out := &server.ImportCheckSignIn{HostKey: s.HostKey, Unavailable: s.Unavailable}
	if n := s.Needs; n != nil {
		out.Needs = &server.ImportNeedsSignIn{Host: n.Host, Prefix: n.Prefix, Kinds: slices.Clone(n.Kinds)}
	}
	if r := s.Refused; r != nil {
		out.Refused = &server.ImportSignInView{Kind: r.Kind, Scope: r.Scope, Host: r.Host, KeyType: r.KeyType} // no user name: agentSignInOf says why
	}
	return out
}

// versionOf names a version as people read it: its tag, else its 7-digit
// commit (the import's own words: spec §1's "version").
func versionOf(v gitsrc.Version) string {
	if v.Tag != "" {
		return v.Tag
	}
	return shortCommit(v.Commit)
}
