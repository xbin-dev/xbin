package broker

// importline.go — the line kinds of imported tiles (D291; spec of
// 2026-12-07 §7; docs/protocol/delegation.md §Change sets):
//
//	tile.import     {source, name?, owner?, follow?}      POST /imports {source, path, owner, follow?}   a plan's line
//	import.update   {tile, to?}                           POST /imports/update {tile, to, expect}
//	import.settings {tile, mode?, wait?, follow?, hold?}  POST /imports/settings {tile, policy?, follow?, hold?}
//	import.attach   {tile, source, follow?}               POST /imports/attach {tile, source, follow?}   (importline_attach.go)
//	import.detach   {tile}                                POST /imports/detach {tile}                    (importline_attach.go)
//
// Each line is applied as the approving person, through the route people
// use by hand (the server's adminCallOut), with their rights at Apply.
// The rules that shape it:
//
//   - NO DIAL. A line is written from its kind, its arguments and xbind's
//     own records of the tile (ImportFacts): never by asking a repository.
//     xbind reaches a git host only for a person — applying a line they
//     approved. So a tile.import line says the source in its canonical
//     form and what it will follow, never what is at it; an update names a
//     version xbind has seen or ran.
//   - AN IMPORT IS OUTSIDE CODE THE AGENT CHOSE (unlike a template or a
//     builtin's update, xbin's own content): a tile.import line always says
//     so (CODE:), on the line, as a note — it starts ticked like any line,
//     the person's Apply is the import (D294: "preselect, one click is
//     sacred"); a warning would untick it — and it is personal or an
//     admin's by the person's own creation rule, as tile.create. It stands
//     alone in its plan: a later line naming its tile is refused (the
//     server's plan.go) — what the tile is is known only once it is
//     fetched.
//   - UPDATES, SETTINGS, FOLLOWING AND STOPPING ARE A TILE MANAGER'S. A
//     person who manages the tile applies them themselves (a personal
//     line); anyone else reads the line and the refusal (an admin's line:
//     "needs an admin"). Judged again as the approver at Apply, as every
//     line is.
//   - PINNED TO WHAT WAS SHOWN. An update names the exact commit and the
//     commit main runs now (expect): a version newer than the one shown, or
//     a main that moved, makes the line stale at Apply, and the route
//     refuses a call whose expect no longer holds.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/users"
)

// The kinds.
const (
	ChangeTileImport     = delegation.KindTileImport
	ChangeImportUpdate   = delegation.KindImportUpdate
	ChangeImportSettings = delegation.KindImportSettings
	ChangeImportAttach   = delegation.KindImportAttach
	ChangeImportDetach   = delegation.KindImportDetach
)

// ImportFacts is what an import line reads of imported tiles: xbind's own
// records, nothing it would have to ask a repository for. The integrator
// satisfies it from the deployment records (deployments.Plane), the
// checker's state files (internal/imports) and the workspace settings.
type ImportFacts interface {
	// ImportOf is tile's import, from its deployment record (false: it
	// isn't an imported tile).
	ImportOf(tile string) (deployments.ImportedTile, bool)
	// ImportVersions is what xbind has recorded of tile's versions.
	ImportVersions(tile string) ImportVersions
	// ImportDefaults is the workspace's default policy (workspace
	// settings, key imports).
	ImportDefaults() ImportDefaults
	// MayManageImport is nil when p manages tile's import (a tile manager,
	// deployments.Plane.MayManageImport). p is the person's own principal —
	// the one a preview is judged as, or the approver's at Apply.
	MayManageImport(p auth.Principal, tile string) error
	// MayAttachImport is nil when p may make tile — a tile that exists and
	// isn't imported — follow a repository: a tile manager, on a tile that
	// can follow one (deployments.Plane.MayAttachImport).
	MayAttachImport(p auth.Principal, tile string) error
}

// ImportVersions is xbind's record of an imported tile's versions.
type ImportVersions struct {
	Seen   []gitsrc.Version // newer than what it runs, oldest first (the checker's state: seen)
	Ran    []gitsrc.Version // versions it ran before, newest first (its deploy log)
	Review struct {
		Commit, Why string // the version xbind left for a person to install, and why ("asks for another partition mode")
	}
	Failed string // the commit whose install failed last ("" none)
}

// ImportDefaults is the workspace's default update policy: Mode "auto" |
// "notify", Wait and Every Go durations ("" each: the built-in default).
type ImportDefaults struct{ Mode, Wait, Every string }

// SetImportFacts wires import lines to the records of imported tiles
// (boot). Without it, import lines are refused: this xbind imports nothing.
func (b *Broker) SetImportFacts(f ImportFacts) { b.importFacts = f }

const importOff = "this xbin doesn't import tiles from git repositories"

// previewImport describes one of the five kinds (the file comment).
func (b *Broker) previewImport(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	if b.importFacts == nil {
		return delegation.ChangePreview{}, errors.New(importOff)
	}
	switch op.Kind {
	case ChangeTileImport:
		return b.previewTileImport(p, op, planned)
	case ChangeImportUpdate:
		return b.previewImportUpdate(p, op, planned)
	case ChangeImportAttach:
		return b.previewImportAttach(p, op, planned)
	case ChangeImportDetach:
		return b.previewImportDetach(p, op, planned)
	}
	return b.previewImportSettings(p, op, planned)
}

// followWords: what an import follows, said in a line. nil: what the route
// resolves — the repository's version tags when it has any, else its
// default branch (xbind can't know which without dialing). own: the
// repository's own version tags, named as @v* (no prefix detected).
func followWords(f *delegation.ImportFollow, own bool) string {
	switch {
	case f == nil && own:
		return "it follows version tags like v1.2.3"
	case f == nil:
		return "it follows the repository's version tags, or its default branch when it has none"
	case f.Kind == gitsrc.FollowTags && f.Name != "":
		return "it follows version tags like " + f.Name + "v1.2.3"
	case f.Kind == gitsrc.FollowTags:
		return "it follows version tags"
	case f.Kind == gitsrc.FollowPin && commitRe.MatchString(f.Name):
		return "it is pinned to commit " + shortCommit(f.Name) + " and never updates"
	case f.Kind == gitsrc.FollowPin:
		return "it is pinned to " + f.Name + " and never updates"
	}
	return "it follows branch " + f.Name
}

// followOf is what a typed '@ref' makes an import follow, read without
// asking the repository: nil for none (the route resolves it) and for "*"
// (own: the repository's own version tags, which the route reads from the
// text's @v*); version tags for latest and a prefix; a pin for a commit
// and for a version tag; a branch for any other name (the route refuses
// one that is a tag there, rather than pin what the line said it follows).
func followOf(ref string) (f *delegation.ImportFollow, own bool) {
	switch {
	case ref == "":
		return nil, false
	case ref == "*":
		return nil, true
	case ref == "latest":
		return &delegation.ImportFollow{Kind: gitsrc.FollowTags}, false
	case strings.HasSuffix(ref, "*"):
		return &delegation.ImportFollow{Kind: gitsrc.FollowTags, Name: strings.TrimSuffix(ref, "*")}, false
	case commitRe.MatchString(ref), versionTagRe.MatchString(ref), prefixedTagRe.MatchString(ref):
		return &delegation.ImportFollow{Kind: gitsrc.FollowPin, Name: ref}, false
	}
	return &delegation.ImportFollow{Kind: gitsrc.FollowBranch, Name: ref}, false
}

// checkFollow refuses a follow that isn't one.
func checkFollow(f *delegation.ImportFollow) error {
	if f == nil {
		return nil
	}
	if err := lineNames("follow.kind", f.Kind, "follow.name", f.Name); err != nil {
		return err
	}
	switch {
	case f.Kind == gitsrc.FollowTags && strings.Contains(f.Name, "*"):
		return errors.New(`follow {"kind": "tags", "name": …} names the tags' prefix ("calendar-" for calendar-v1.2.0), or nothing for the highest version tag`)
	case (f.Kind == gitsrc.FollowBranch || f.Kind == gitsrc.FollowPin) && f.Name == "":
		return fmt.Errorf(`follow {"kind": %q} names the %s`, f.Kind, map[bool]string{true: "branch", false: "tag or commit"}[f.Kind == gitsrc.FollowBranch])
	case f.Kind != gitsrc.FollowBranch && f.Kind != gitsrc.FollowTags && f.Kind != gitsrc.FollowPin:
		return errors.New(`follow is {"kind": "branch", "name": …}, {"kind": "tags"} or {"kind": "pin", "name": …}`)
	}
	return nil
}

// probedEffect says that where the repository ends is the host's to tell —
// and, where the host is asked as go get asks (Asks), that it may hand the
// repository to another address: the line is applied exact (the review of
// 2026-12-07), so then nothing is made and the person looks at it in the
// create dialog.
func probedEffect(src importSource) string {
	where := strings.SplitN(src.Shown, " (", 2)[0]
	if src.Asks {
		return "xbin asks " + src.Host + " where the repository of " + where + " is when you apply this: " + src.Host +
			" may hand it to another address, and then nothing is made — you import it from Create a new tile, Import from git, where you see where it comes from"
	}
	return "where the repository ends in " + where + " is found when you apply this, by asking " + src.Host + ": the repository at that path, or the folder of a shorter one"
}

// importPath is the new tile's path: name as a path, a bare name under
// apps/, or apps/ and the source's last segment.
func importPath(name, spec string) string {
	switch {
	case strings.Contains(name, "/"):
		return name
	case name != "":
		return "apps/" + importSlug(name)
	}
	if s := importSlug(importSourceBase(spec)); s != "" {
		return "apps/" + s
	}
	return "apps/imported"
}

// importCreateCheck is POST /imports' check of who creates what where —
// /create's (POST /imports takes "who: as POST /create at path"): the
// target, the owner it resolves to, or the refusal. quiet: for a line its
// person's agent reads, nothing of a tile the person can't see.
func (b *Broker) importCreateCheck(p auth.Principal, path, owner string, quiet bool) (string, *refused) {
	if no := sealedRefusal(sealedNone(path, sealedNoCreate)); no != nil {
		return "", no
	}
	ref, msg := b.resolveCreateOwner(p, owner)
	if msg != "" {
		return "", &refused{http.StatusForbidden, msg, "/docs/auth.md"}
	}
	if ok, msg := b.canCreateAt(p, path, ref); !ok {
		if quiet && strings.Contains(msg, "still carries state from a removed tile") {
			msg = "can't create " + path + ": the path still carries state from a removed tile — pick another path, or ask a workspace admin to clear it first"
		}
		return "", &refused{http.StatusForbidden, msg, "/docs/auth.md"}
	}
	if err := b.guardNewComponentTree(path); err != nil {
		msg := err.Error()
		if tc := (*treeConflict)(nil); quiet && errors.As(err, &tc) && !b.attributedCanRead(p, tc.other) {
			msg = "can't create " + path + ": the place is taken — pick another path"
		}
		return "", &refused{http.StatusConflict, msg, ""}
	}
	if msg := b.adoptRefusal(p, path, quiet); msg != "" {
		return "", &refused{http.StatusConflict, msg, "/docs/auth.md"}
	}
	return ref, nil
}

// importDefaults are the workspace's defaults with the built-in ones
// filled in (wssettings.DefaultImports: auto, a day's wait, daily; D294).
func (b *Broker) importDefaults() ImportDefaults {
	d := b.importFacts.ImportDefaults()
	if d.Mode == "" {
		d.Mode = deployments.ImportAuto
	}
	if d.Wait == "" {
		d.Wait = "24h"
	}
	if d.Every == "" {
		d.Every = "24h"
	}
	return d
}

// durWords says a duration as people do: "one day", "3 hours".
func durWords(s string) string {
	d, err := time.ParseDuration(s)
	if err != nil {
		return s
	}
	names := map[int]string{1: "one", 2: "two", 3: "three"}
	count := func(n int, unit string) string {
		if w, ok := names[n]; ok {
			if n == 1 {
				return w + " " + unit
			}
			return w + " " + unit + "s"
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch {
	case d <= 0:
		return "no time"
	case d%(7*24*time.Hour) == 0:
		return count(int(d/(7*24*time.Hour)), "week")
	case d%(24*time.Hour) == 0:
		return count(int(d/(24*time.Hour)), "day")
	case d%time.Hour == 0:
		return count(int(d/time.Hour), "hour")
	}
	return d.String()
}

// importWaitWords: when an update installs, by its wait.
func importWaitWords(wait string) string {
	if d, err := time.ParseDuration(wait); err == nil && d <= 0 {
		return "as soon as it is seen"
	}
	return durWords(wait) + " after it is first seen"
}

// everyWords: how often xbin checks.
func everyWords(every string) string {
	switch w := durWords(every); w {
	case "one day", "one hour", "one week":
		return "every " + strings.TrimPrefix(w, "one ")
	default:
		return "every " + w
	}
}

// policyEffect says what xbin does about updates under mode and wait.
func policyEffect(mode, wait, every string) string {
	if mode == deployments.ImportNotify {
		return "xbin checks it for new versions " + everyWords(every) + " and tells you about each: a person installs it"
	}
	return "xbin checks it for new versions " + everyWords(every) + " and installs each one by itself " + importWaitWords(wait)
}

func (b *Broker) previewTileImport(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	var a delegation.ImportArgs
	if err := strictArgs(op.Args, &a); err != nil {
		return delegation.ChangePreview{}, err
	}
	a.Source, a.Name = strings.TrimSpace(a.Source), strings.Trim(strings.TrimSpace(a.Name), "/")
	if err := lineNames("source", a.Source, "name", a.Name, "owner", a.Owner); err != nil {
		return delegation.ChangePreview{}, err
	}
	if a.Source == "" {
		return delegation.ChangePreview{}, errors.New("tile.import names a source: github.com/<owner>/<repo>[/<folder>][@<ref>], or the repository's address")
	}
	if err := checkFollow(a.Follow); err != nil {
		return delegation.ChangePreview{}, err
	}
	src, err := parseImportSource(a.Source)
	if err != nil {
		// the parser's sentence, and nothing of what was typed (an address
		// may carry a credential)
		return delegation.ChangePreview{Line: "Import a tile from a source xbin refuses", Blocked: err.Error(),
			Before: mustJSON(map[string]any{"tile": nil}), Call: delegation.AdminCall{Method: http.MethodPost, Path: "/imports"}}, nil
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
	target := importPath(a.Name, src.Spec)
	if err := lineNames("spec", src.Spec, "path", target); err != nil {
		return delegation.ChangePreview{}, err
	}
	sent := src.Spec
	if own {
		sent += "@v*" // the repository's own version tags: the route reads them from the text (a follow of tags would detect a prefix)
	}
	self := ""
	if p.UserID != "" {
		self = users.OwnerKindUser + ":" + p.UserID
	}
	owner := a.Owner
	switch {
	case owner == "":
		owner = self // the person's, for an admin too (as tile.create)
	case owner == self, strings.HasPrefix(owner, users.OwnerKindOrg+":"):
	default:
		return delegation.ChangePreview{}, errors.New("a plan makes a tile its person's, or an org's they may create in (owner: \"org:<id>\") — never another person's")
	}
	body := map[string]any{"source": sent, "path": target, "owner": owner}
	if follow != nil {
		body["follow"] = follow
	}
	whose := "yours"
	switch {
	case strings.HasPrefix(owner, users.OwnerKindOrg+":"):
		whose = "owned by the org " + strings.TrimPrefix(owner, users.OwnerKindOrg+":")
	case owner == "":
		whose = "the workspace's"
	}
	pv := delegation.ChangePreview{Call: delegation.AdminCall{Method: http.MethodPost, Path: "/imports", Body: mustJSON(body)},
		Line:   fmt.Sprintf("Import the tile %s from %s — %s", target, src.Shown, followWords(follow, own)),
		Before: mustJSON(map[string]any{"tile": nil}), BeforeText: "nothing at " + target,
		After: mustJSON(map[string]any{"tile": target, "owner": owner, "source": src.Spec, "follow": follow}), AfterText: "a new tile, " + whose,
		UndoByHand: "xbin doesn't delete tiles: deleting " + target + " is yours to do, from its tile menu (Delete…)"}
	pinned := follow != nil && follow.Kind == gitsrc.FollowPin
	if pinned {
		pv.Notes = []string{"CODE: it runs that repository's code"}
	} else {
		pv.Notes = []string{"CODE: it runs that repository's code, and its later versions as they are published"}
	}
	pv.Effects = []string{
		"xbin fetches it from " + src.Host + " when you apply this, as you, and makes nothing if it can't be reached or holds no tile there (an xbin.json or index.html)",
		"what its code asks for — other tiles, resources — waits for an approval of its own, as for any new tile",
		"its code changes only by an update from the repository: nobody edits it here",
	}
	if pinned {
		pv.Effects = append(pv.Effects, "it never updates by itself: it stays at "+follow.Name+" until what it follows is changed")
	} else {
		d := b.importDefaults()
		pv.Effects = append(pv.Effects, policyEffect(d.Mode, d.Wait, d.Every)+" (the workspace's default, which its managers can change for it)")
	}
	if src.Probed || src.Asks {
		pv.Effects = append(pv.Effects, probedEffect(src))
	}
	for _, t := range planned {
		if t.Path == target || strings.HasPrefix(t.Path, target+"/") || strings.HasPrefix(target, t.Path+"/") {
			pv.Blocked = fmt.Sprintf("line %d of this plan already creates %s: a tile is not made inside another, or twice", t.N, t.Path)
			return pv, nil
		}
	}
	// the person's own creation rule first; an admin's right only when that refuses (as tile.create)
	ref, why := b.importCreateCheck(clamped(p), target, owner, true)
	if org, isOrg := strings.CutPrefix(owner, users.OwnerKindOrg+":"); why == nil && isOrg && !b.createsIn(p.UserID, org) {
		why = &refused{http.StatusForbidden, "creating tiles owned by org \"" + org + "\" needs the org's Create permission (or org admin)", "/docs/auth.md"}
	}
	if why != nil {
		if full, whyFull := b.importCreateCheck(p, target, owner, true); whyFull == nil {
			ref, why, pv.Admin = full, nil, true
		} else {
			why = whyFull
		}
	}
	if why != nil {
		pv.Blocked = why.msg
		return pv, nil
	}
	pv.Creates = &delegation.PlannedTile{Path: target, Owner: ref}
	pv.Pin = delegation.BodyHash(pv.Call.Body)
	return pv, nil
}

// versionWords names a version in a line: its tag, else its 7-digit
// commit. A tag is the repository's word: one that is no name xbind may
// write is said by its commit.
func versionWords(v gitsrc.Version) string {
	if v.Tag != "" && lineNames("tag", v.Tag) == nil {
		return v.Tag
	}
	return shortCommit(v.Commit)
}

func shortCommit(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// versionIs: ref (a tag, or 7–40 hex digits of a commit) names v.
func versionIs(v gitsrc.Version, ref string) bool {
	return v.Tag != "" && ref == v.Tag || commitRe.MatchString(ref) && strings.HasPrefix(strings.ToLower(v.Commit), strings.ToLower(ref))
}

// specWords is an import's spec in a line: the record's, when it is a name
// xbind may write.
func specWords(rec deployments.ImportRecord) string {
	if rec.Spec != "" && lineNames("spec", rec.Spec) == nil {
		return rec.Spec
	}
	return "its repository"
}

// importLineTile reads the tile an update or settings line names, and the
// import it has: the preview so far (pv) blocked when it has none.
func (b *Broker) importLineTile(p auth.Principal, tile string, planned []delegation.PlannedTile, pv *delegation.ChangePreview) (deployments.ImportedTile, bool, error) {
	if tile == "" {
		return deployments.ImportedTile{}, false, errors.New("the line names an imported tile (tile: its path; updates lists them)")
	}
	if _, ok := plannedTile(planned, tile); ok {
		return deployments.ImportedTile{}, false, fmt.Errorf("%s is a tile this plan still makes: it is no imported tile", tile)
	}
	if err := notOnAgent("the import of", tile); err != nil {
		return deployments.ImportedTile{}, false, err
	}
	pv.Tiles = []string{tile}
	imp, ok := b.importFacts.ImportOf(tile)
	if !ok {
		pv.Blocked = delegation.ImportNotImported
	}
	return imp, ok, nil
}

// manages blocks pv for a person who doesn't manage the tile's import.
func (b *Broker) manages(p auth.Principal, tile string, pv *delegation.ChangePreview) {
	if err := b.importFacts.MayManageImport(p, tile); err != nil {
		pv.Blocked, pv.Forbidden = err.Error(), true
	}
}

func (b *Broker) previewImportUpdate(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	var a delegation.ImportUpdateArgs
	if err := strictArgs(op.Args, &a); err != nil {
		return delegation.ChangePreview{}, err
	}
	a.Tile, a.To = strings.Trim(strings.TrimSpace(a.Tile), "/"), strings.TrimSpace(a.To)
	if err := lineNames("tile", a.Tile, "to", a.To); err != nil {
		return delegation.ChangePreview{}, err
	}
	pv := delegation.ChangePreview{Line: "Update " + a.Tile}
	imp, ok, err := b.importLineTile(p, a.Tile, planned, &pv)
	if err != nil || !ok {
		return pv, err
	}
	rec := imp.Import
	cur := rec.Current.Version
	vs := b.importFacts.ImportVersions(a.Tile)
	var target gitsrc.Version
	rollback, found := false, false
	switch {
	case a.To == "" && rec.Follow.Kind == gitsrc.FollowPin:
		pv.Blocked = delegation.ImportPinned
	case a.To == "" && len(vs.Seen) == 0:
		pv.Blocked = delegation.ImportNothingNewer
	case a.To == "":
		target, found = vs.Seen[len(vs.Seen)-1], true
	case versionIs(cur, a.To):
		pv.Blocked = delegation.ImportAlreadyThere
	default:
		for _, v := range vs.Seen {
			if versionIs(v, a.To) {
				target, found = v, true
			}
		}
		for _, v := range vs.Ran {
			if !found && versionIs(v, a.To) {
				target, found, rollback = v, true, true
			}
		}
		switch {
		case !found:
			pv.Blocked = delegation.ImportUnknownVersion
		case !rollback && rec.Follow.Kind == gitsrc.FollowPin:
			pv.Blocked, found = delegation.ImportPinned, false
		}
	}
	curW := versionWords(cur)
	pv.Before, pv.BeforeText = mustJSON(map[string]any{"commit": cur.Commit, "version": curW, "held": rec.Hold != nil}), "runs "+curW
	if !found {
		pv.After, pv.AfterText = pv.Before, pv.BeforeText
		b.manages(p, a.Tile, &pv)
		return pv, nil
	}
	w := versionWords(target)
	pv.Call = delegation.AdminCall{Method: http.MethodPost, Path: "/imports/update", Body: mustJSON(map[string]string{"tile": a.Tile, "to": target.Commit, "expect": cur.Commit})}
	pv.After = mustJSON(map[string]any{"commit": target.Commit, "version": w, "held": rollback})
	pv.Pin = delegation.BodyHash(pv.Call.Body)
	spec := specWords(rec)
	if rollback {
		pv.Line, pv.AfterText = fmt.Sprintf("Roll %s back to %s and hold updates there", a.Tile, w), "runs "+w+", updates held"
	} else {
		pv.Line, pv.AfterText = fmt.Sprintf("Update %s to %s", a.Tile, w), "runs "+w
	}
	pv.Effects = []string{fmt.Sprintf("xbin fetches %s from %s, builds it and moves %s's main deployment to it once it is healthy: if anything fails, main stays on %s", w, spec, a.Tile, curW)}
	switch {
	case rollback:
		pv.Effects = append(pv.Effects, "updates stay held at "+w+" until someone resumes them")
	case rec.Hold != nil:
		pv.Effects = append(pv.Effects, "its updates are held at "+shortCommit(rec.Hold.Commit)+" now: this resumes them")
	}
	if vs.Failed != "" && vs.Failed == target.Commit {
		pv.Effects = append(pv.Effects, "xbin's last try to install "+w+" failed: this tries again")
	}
	pv.Effects = append(pv.Effects, "what the new version's code asks for that isn't granted yet waits for an approval of its own")
	if vs.Review.Commit != "" && vs.Review.Commit == target.Commit {
		why := "needs a person's decision"
		if r := strings.TrimSpace(vs.Review.Why); r != "" && len(r) <= 200 && plainASCII(r) {
			why = r
		}
		pv.Warnings = []string{"REVIEW: " + w + " " + why + " — xbin didn't install it by itself for that reason"}
	}
	if !rollback {
		// undone by going back to what it runs now (which holds updates there)
		pv.Inverse = &delegation.ChangeOp{Kind: ChangeImportUpdate, Args: mustJSON(delegation.ImportUpdateArgs{Tile: a.Tile, To: cur.Commit})}
	}
	b.manages(p, a.Tile, &pv)
	return pv, nil
}

// plainASCII: printable ASCII only — a sentence xbind may carry as is.
func plainASCII(s string) bool {
	for _, c := range []byte(s) {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// modeWords says an update mode, as a policy reads ("installs them by
// itself", "tells you about them").
func modeWords(mode string) string {
	if mode == deployments.ImportNotify {
		return "tell you about them"
	}
	return "install them"
}

// followShort: what a follow follows, in a phrase of a settings line.
func followShort(f delegation.ImportFollow) string {
	switch f.Kind {
	case gitsrc.FollowTags:
		if f.Name != "" {
			return "version tags like " + f.Name + "v1.2.3"
		}
		return "version tags"
	case gitsrc.FollowPin:
		return f.Name
	}
	return "branch " + f.Name
}

// importPolicyWords is a settings line's before or after: what it follows,
// how updates install, and whether they are held.
func importPolicyWords(f delegation.ImportFollow, pol deployments.ImportPolicy, held string, d ImportDefaults) string {
	out := "follows " + followShort(f)
	if f.Kind == gitsrc.FollowPin {
		out = "pinned to " + f.Name
	}
	mode, wait := pol.Mode, pol.Wait
	if mode == "" {
		mode = d.Mode
	}
	if wait == "" {
		wait = d.Wait
	}
	if mode == deployments.ImportNotify {
		out += "; tells you about updates"
	} else {
		out += "; installs updates by itself " + importWaitWords(wait)
	}
	if held != "" {
		out += "; held at " + held
	}
	return out
}

func (b *Broker) previewImportSettings(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	var a delegation.ImportSettingsArgs
	if err := strictArgs(op.Args, &a); err != nil {
		return delegation.ChangePreview{}, err
	}
	a.Tile = strings.Trim(strings.TrimSpace(a.Tile), "/")
	mode, wait := "", ""
	if a.Mode != nil {
		mode = *a.Mode
	}
	if a.Wait != nil {
		wait = *a.Wait
	}
	if err := lineNames("tile", a.Tile, "mode", mode, "wait", wait); err != nil {
		return delegation.ChangePreview{}, err
	}
	switch {
	case a.Mode == nil && a.Wait == nil && a.Follow == nil && a.Hold == nil:
		return delegation.ChangePreview{}, errors.New("import.settings changes something: mode, wait, follow or hold")
	case mode != "" && mode != deployments.ImportAuto && mode != deployments.ImportNotify:
		return delegation.ChangePreview{}, errors.New(`mode is "auto" (xbin installs updates), "notify" (it tells the tile's managers) or "" (the workspace's default)`)
	}
	if wait != "" {
		d, err := time.ParseDuration(wait)
		if err != nil || d < 0 || d > 30*24*time.Hour {
			return delegation.ChangePreview{}, errors.New(`wait is a duration from "0s" to "720h" ("24h": a day), or "" for the workspace's default`)
		}
	}
	if err := checkFollow(a.Follow); err != nil {
		return delegation.ChangePreview{}, err
	}
	pv := delegation.ChangePreview{Line: "Change how " + a.Tile + " is updated"}
	imp, ok, err := b.importLineTile(p, a.Tile, planned, &pv)
	if err != nil || !ok {
		return pv, err
	}
	rec, d := imp.Import, b.importDefaults()
	cur := rec.Current.Version
	held := ""
	if rec.Hold != nil {
		held = shortCommit(rec.Hold.Commit)
	}
	follow := delegation.ImportFollow{Kind: rec.Follow.Kind, Name: rec.Follow.Name}
	pol, nextFollow, nextHeld := rec.Policy, follow, held
	var changes []string
	inverse := delegation.ImportSettingsArgs{Tile: a.Tile}
	body := map[string]any{"tile": a.Tile}
	if a.Follow != nil && *a.Follow != follow {
		f := *a.Follow
		switch {
		case f.Kind == gitsrc.FollowPin && follow.Kind != gitsrc.FollowPin:
			changes = append(changes, "pin it to "+f.Name+" instead of following "+followShort(follow))
		case f.Kind == gitsrc.FollowPin:
			changes = append(changes, "pin it to "+f.Name+" instead of "+follow.Name)
		case follow.Kind == gitsrc.FollowPin:
			changes = append(changes, "follow "+followShort(f)+" instead of staying pinned to "+follow.Name)
		default:
			changes = append(changes, "follow "+followShort(f)+" instead of "+followShort(follow))
		}
		if !(f.Kind == gitsrc.FollowPin && versionIs(cur, f.Name)) {
			if f.Kind == gitsrc.FollowPin {
				pv.Notes = append(pv.Notes, "CODE: it runs that repository's code at "+f.Name)
			} else {
				holds := "branch " + f.Name + " holds"
				if f.Kind == gitsrc.FollowTags {
					holds = "the version tags hold"
				}
				pv.Notes = append(pv.Notes, "CODE: it runs what "+holds+" now, and its later versions as they are published")
			}
			pv.Effects = append(pv.Effects, "xbin checks "+specWords(rec)+" at once when you apply this, and installs the version it then follows")
		}
		nextFollow, inverse.Follow, body["follow"] = f, &follow, f
	}
	if a.Mode != nil && mode != rec.Policy.Mode {
		switch mode {
		case deployments.ImportNotify:
			changes = append(changes, "tell me about updates instead of installing them")
		case deployments.ImportAuto:
			changes = append(changes, "install updates instead of only telling me about them")
		default:
			changes = append(changes, "use the workspace's default for installing updates (now: "+modeWords(d.Mode)+")")
		}
		was := rec.Policy.Mode
		pol.Mode, inverse.Mode = mode, &was
	}
	if a.Wait != nil && !sameWait(wait, rec.Policy.Wait) {
		switch dd, _ := time.ParseDuration(wait); {
		case wait == "":
			changes = append(changes, "use the workspace's default wait (now: "+strings.TrimSuffix(importWaitWords(d.Wait), " after it is first seen")+")")
		case dd == 0:
			changes = append(changes, "install updates as soon as they are seen")
		default:
			changes = append(changes, "install updates "+durWords(wait)+" after they are first seen")
		}
		was := rec.Policy.Wait
		pol.Wait, inverse.Wait = wait, &was
	}
	if a.Hold != nil {
		switch {
		case *a.Hold && rec.Hold != nil:
			pv.Blocked = delegation.ImportAlreadyHeld
		case !*a.Hold && rec.Hold == nil:
			pv.Blocked = delegation.ImportNotHeld
		case *a.Hold:
			changes = append(changes, "hold updates")
			nextHeld = versionWords(cur)
			pv.Effects = append(pv.Effects, "updates stop at "+nextHeld+" until someone resumes them")
		default:
			changes = append(changes, "resume updates")
			nextHeld = ""
			pv.Effects = append(pv.Effects, "updates go on as its policy says: a newer version xbin has seen may install at once")
		}
		resume := !*a.Hold
		inverse.Hold, body["hold"] = &resume, *a.Hold
	}
	if a.Mode != nil || a.Wait != nil {
		body["policy"] = map[string]string{"mode": pol.Mode, "wait": pol.Wait} // whole: the field not named stays as shown
	}
	if len(changes) == 0 && pv.Blocked == "" {
		pv.Blocked = delegation.ImportNoChange
	}
	if len(changes) > 0 {
		pv.Line = a.Tile + ": " + strings.Join(changes, "; ")
	}
	if nextFollow.Kind != gitsrc.FollowPin && (a.Mode != nil || a.Wait != nil) {
		pv.Effects = append(pv.Effects, policyEffect(cmpStr(pol.Mode, d.Mode), cmpStr(pol.Wait, d.Wait), d.Every))
	}
	if v := installsNow(rec, follow, nextFollow, pol, held, nextHeld, d, b.importFacts.ImportVersions(a.Tile)); v != "" && pv.Blocked == "" {
		// a code change the agent chose, as an import is: said on the line (D291, the 2026-12-07 review's 8), as a note that leaves it ticked (D294)
		pv.Notes = append(pv.Notes, "CODE: "+v+", the newest version xbin has seen of it, may install as soon as this is applied")
	}
	pv.Before = mustJSON(map[string]any{"follow": follow, "policy": rec.Policy, "held": held})
	pv.After = mustJSON(map[string]any{"follow": nextFollow, "policy": pol, "held": nextHeld})
	pv.BeforeText, pv.AfterText = importPolicyWords(follow, rec.Policy, held, d), importPolicyWords(nextFollow, pol, nextHeld, d)
	pv.Call = delegation.AdminCall{Method: http.MethodPost, Path: "/imports/settings", Body: mustJSON(body)}
	pv.Pin = delegation.BodyHash(pv.Call.Body)
	if pv.Blocked == "" {
		pv.Inverse = &delegation.ChangeOp{Kind: ChangeImportSettings, Args: mustJSON(inverse)}
	}
	b.manages(p, a.Tile, &pv)
	return pv, nil
}

// installsNow is the version a settings change may install at once, from
// xbind's own records ("" none): the newest version seen, when the change
// lets updates install where they didn't — resuming held updates, notify
// becoming auto, a shorter wait — and updates install by themselves after
// it (auto, not held). A change of what it follows is warned on its own.
func installsNow(rec deployments.ImportRecord, follow, next delegation.ImportFollow, pol deployments.ImportPolicy, held, nextHeld string, d ImportDefaults, vs ImportVersions) string {
	if len(vs.Seen) == 0 || next != follow || next.Kind == gitsrc.FollowPin || nextHeld != "" || cmpStr(pol.Mode, d.Mode) != deployments.ImportAuto {
		return ""
	}
	wasAuto := cmpStr(rec.Policy.Mode, d.Mode) == deployments.ImportAuto
	shorter := false
	if was, err := time.ParseDuration(cmpStr(rec.Policy.Wait, d.Wait)); err == nil {
		if now, err := time.ParseDuration(cmpStr(pol.Wait, d.Wait)); err == nil {
			shorter = now < was
		}
	}
	if held == "" && wasAuto && !shorter {
		return ""
	}
	return versionWords(vs.Seen[len(vs.Seen)-1])
}

// sameWait: two waits that are the same duration ("" only equals "").
func sameWait(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	da, ea := time.ParseDuration(a)
	db, eb := time.ParseDuration(b)
	return ea == nil && eb == nil && da == db
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
