package broker

// importrows.go — the broker's part of a person's agent's reads of
// imported tiles (D291; the server's delegateimports.go): GET
// /delegate/updates' imports rows and GET /delegate/tile's import. Each is
// the person's own GET /imports item, in short: what a tile's write
// audience reads (its updates' state) only for a tile the person may
// write, and the source and the version to its readers — never more than
// the listing gives the person by hand.

import (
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
			Failed: si.Failed, Review: si.Review, Unreachable: item.State.Check.Failures >= importUnreachableAfter, Manages: manage}
		if row.Newer == nil && row.Held == "" && row.Failed == "" && row.Review == "" && !row.Unreachable {
			continue
		}
		if !keep(it.Tile) {
			continue
		}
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
