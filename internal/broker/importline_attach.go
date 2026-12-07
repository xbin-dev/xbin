package broker

// importline_attach.go — the two line kinds that switch a tile that exists
// between an ordinary tile and an imported one (D291 for the lines, D292
// for the acts; spec of 2026-12-07 §1a):
//
//	import.attach {tile, source, follow?}   POST /imports/attach {tile, source, follow?}
//	import.detach {tile}                    POST /imports/detach {tile}
//
// Both are a tile manager's, applied as the approver through the route
// people use by hand, as every import line is (importline.go). Attach is
// outside code the agent chose, like an import: it always says so (CODE:,
// a note — it starts ticked, D294), and it is written without dialing — so
// it can't say whether the repository's version is what main runs now (the
// tile window's dry run does; a line has nothing fetched to compare), and
// it doesn't pretend to.
// Applied, it is the route's dry run and then its act, both as the
// approver (the server's changeset_import.go): the act names what the dry
// run fetched (commit, expect, seq), as a protected main requires, so a repository
// that moved in between changes nothing. Detach brings in no code: the
// tile keeps the version it runs.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
)

func (b *Broker) previewImportAttach(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	var a delegation.ImportAttachArgs
	if err := strictArgs(op.Args, &a); err != nil {
		return delegation.ChangePreview{}, err
	}
	a.Tile, a.Source = strings.Trim(strings.TrimSpace(a.Tile), "/"), strings.TrimSpace(a.Source)
	if err := lineNames("tile", a.Tile, "source", a.Source); err != nil {
		return delegation.ChangePreview{}, err
	}
	if a.Tile == "" || a.Source == "" {
		return delegation.ChangePreview{}, errors.New("import.attach names the tile that follows (tile: its path) and the repository (source: github.com/<owner>/<repo>[/<folder>][@<ref>], or its address)")
	}
	if err := checkFollow(a.Follow); err != nil {
		return delegation.ChangePreview{}, err
	}
	if _, ok := plannedTile(planned, a.Tile); ok {
		return delegation.ChangePreview{}, fmt.Errorf("%s is a tile this plan still makes: import it from the repository instead (tile.import)", a.Tile)
	}
	if err := notOnAgent("the code of", a.Tile); err != nil {
		return delegation.ChangePreview{}, err
	}
	pv := delegation.ChangePreview{Line: "Make " + a.Tile + " follow a repository", Tiles: []string{a.Tile},
		Call: delegation.AdminCall{Method: http.MethodPost, Path: "/imports/attach"}}
	src, err := parseImportSource(a.Source)
	if err != nil {
		// the parser's sentence, and nothing of what was typed (importsource.go)
		pv.Line, pv.Blocked = "Make "+a.Tile+" follow a source xbin refuses", err.Error()
		return pv, nil
	}
	follow, own := followOf(src.Ref)
	switch {
	case a.Follow != nil && (follow != nil || own):
		return delegation.ChangePreview{}, errors.New("say what it follows once: an @ref in the source, or follow")
	case a.Follow != nil:
		follow = a.Follow
	}
	if err := checkFollow(follow); err != nil {
		return delegation.ChangePreview{}, err
	}
	if err := lineNames("spec", src.Spec); err != nil {
		return delegation.ChangePreview{}, err
	}
	sent := src.Spec
	if own {
		sent += "@v*"
	}
	body := map[string]any{"tile": a.Tile, "source": sent}
	if follow != nil {
		body["follow"] = follow
	}
	pinned := follow != nil && follow.Kind == gitsrc.FollowPin
	pv.Call.Body = mustJSON(body)
	pv.Pin = delegation.BodyHash(pv.Call.Body)
	if pinned {
		pv.Line = fmt.Sprintf("%s follows %s from now on: main runs that repository's code, pinned to %s", a.Tile, src.Shown, followPinWords(follow.Name))
		pv.Notes = []string{"CODE: it runs that repository's code"}
	} else {
		pv.Line = fmt.Sprintf("%s follows %s from now on: main runs that repository's code, and updates with it", a.Tile, src.Shown)
		pv.Notes = []string{"CODE: it runs that repository's code, and its later versions as they are published"}
	}
	pv.Before, pv.BeforeText = mustJSON(map[string]any{"import": nil}), "runs its own code"
	pv.After = mustJSON(map[string]any{"import": map[string]any{"source": src.Spec, "follow": follow}})
	pv.AfterText = "runs the code of " + src.Shown + ": " + strings.TrimPrefix(followWords(follow, own), "it ")
	pv.Effects = []string{
		"xbin fetches the version it follows from " + src.Host + " when you apply this, as you, and deploys it to " + a.Tile + "'s main: if that deploy doesn't go through, " + a.Tile + " stays exactly as it was",
		"its path, data, secrets, grants, bindings and other deployments stay; its files stay too, as your own to change on an editable deployment",
		"main changes only by an update from the repository from then on: live reload leaves it, and nobody deploys other code to it",
		"what the repository's code asks for that isn't granted yet waits for an approval of its own",
	}
	if pinned {
		pv.Effects = append(pv.Effects, "it never updates by itself: it stays at "+followPinWords(follow.Name)+" until what it follows is changed")
	} else {
		d := b.importDefaults()
		pv.Effects = append(pv.Effects, policyEffect(d.Mode, d.Wait, d.Every)+" (the workspace's default, which its managers can change for it)")
	}
	if src.Probed || src.Asks {
		pv.Effects = append(pv.Effects, probedEffect(src))
	}
	pv.UndoByHand = "an import.detach line, or Stop following in " + a.Tile + "'s window, ends it: main keeps the version it runs then"
	if _, ok := b.importFacts.ImportOf(a.Tile); ok {
		pv.Blocked = delegation.ImportAlreadyFollows
		return pv, nil
	}
	if err := b.importFacts.MayAttachImport(p, a.Tile); err != nil {
		var de *deployments.Error
		pv.Blocked = err.Error()
		pv.Forbidden = errors.As(err, &de) && de.Kind == deployments.KindAuthority
	}
	return pv, nil
}

// followPinWords names a pin in a line: a commit by its 7 digits.
func followPinWords(name string) string {
	if commitRe.MatchString(name) {
		return "commit " + shortCommit(name)
	}
	return name
}

func (b *Broker) previewImportDetach(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	var a delegation.ImportDetachArgs
	if err := strictArgs(op.Args, &a); err != nil {
		return delegation.ChangePreview{}, err
	}
	a.Tile = strings.Trim(strings.TrimSpace(a.Tile), "/")
	if err := lineNames("tile", a.Tile); err != nil {
		return delegation.ChangePreview{}, err
	}
	pv := delegation.ChangePreview{Line: "Make " + a.Tile + " stop following its repository"}
	imp, ok, err := b.importLineTile(p, a.Tile, planned, &pv)
	if err != nil || !ok {
		return pv, err
	}
	rec := imp.Import
	cur, spec := versionWords(rec.Current.Version), specWords(rec)
	pv.Line = fmt.Sprintf("%s stops following %s; it keeps running %s", a.Tile, spec, cur)
	pv.Call = delegation.AdminCall{Method: http.MethodPost, Path: "/imports/detach", Body: mustJSON(map[string]string{"tile": a.Tile})}
	pv.Pin = delegation.BodyHash(pv.Call.Body)
	pv.Before = mustJSON(map[string]any{"follows": rec.Spec, "commit": rec.Current.Commit, "version": cur})
	pv.After = mustJSON(map[string]any{"follows": nil, "commit": rec.Current.Commit, "version": cur})
	pv.BeforeText, pv.AfterText = "follows "+spec+", runs "+cur, "an ordinary tile, runs "+cur
	pv.Effects = []string{"xbin stops checking " + spec + " for it: nothing updates " + a.Tile + " by itself any more, and its main stays on " + cur + ", pinned"}
	if rec.Seeded == nil {
		pv.Effects = append(pv.Effects, "its folder, empty until now, is first filled with "+cur+"'s files as a git repository, so the tile has files of its own (xbin refuses if somebody put files there)")
	}
	pv.Effects = append(pv.Effects, "from then on its code changes as any tile's: Resume live reload on main in its window makes it a plain tile again")
	pv.UndoByHand = "an import.attach line, or Follow a git repository in " + a.Tile + "'s window, makes it follow a repository again"
	b.manages(p, a.Tile, &pv)
	return pv, nil
}
