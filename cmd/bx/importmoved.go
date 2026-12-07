package main

// importmoved.go — bx import moved (the review of 2026-12-07): an imported
// tile whose repository moved installs nothing until a tile manager
// follows it there, or — once the old address answers by itself again —
// stays with it. POST /imports/moved.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const importMovedUsage = "bx import moved [<tile>] [--stay] [--dry-run] [--yes] [--json]"

func init() {
	imBoolFlags["--stay"] = true
	importSubUsage["moved"], importFlags["moved"], imSubs["moved"] = importMovedUsage, []string{"--stay", "--yes", "--dry-run", "--json"}, true
	dcUsage["import moved"] = importMovedUsage
}

// imMoved is an item's state.moved: the import's address redirects.
type imMoved struct {
	To    string `json:"to"`  // where it answers now: the spec Follow it there names
	URL   string `json:"url"` // that address
	Since string `json:"since"`
	Again bool   `json:"again"` // the old address answers by itself again
}

// imMovedLines are what bx import status says of a moved import: the
// sentence the Source section says, and the command that acts on it.
func imMovedLines(tile, spec string, m *imMoved) []string {
	if m == nil {
		return nil
	}
	to := upClean(m.To)
	if m.Again {
		since := m.Since
		if t, err := time.Parse(time.RFC3339, m.Since); err == nil {
			since = t.UTC().Format("2 January 2006")
		}
		return []string{fmt.Sprintf("%s redirected to %s since %s and now answers by itself again: someone else may hold that name now. Look at the repository before updates resume.", upClean(spec), to, since),
			fmt.Sprintf("Follow %s: bx import moved %s. Stay with %s: bx import moved %s --stay.", to, tile, upClean(spec), tile)}
	}
	return []string{fmt.Sprintf("The repository moved: %s answers at %s now. Updates wait until you follow it there.", upClean(spec), to),
		"Follow it there: bx import moved " + tile + "."}
}

// importMoved is bx import moved <tile> [--stay]: Follow it there (the
// address the tile's state names), or stay with the old address. It asks
// first, unless --yes.
func importMoved(a imArgs) error {
	tile, err := a.tile(a.pos)
	if err != nil {
		return err
	}
	it, b, err := imGet(tile)
	if err != nil {
		return err
	}
	if err := it.manages("follow its repository where it moved", true); err != nil {
		return err
	}
	tile, info := firstOf(it.Tile, tile), a.info()
	var m *imMoved
	if it.State != nil {
		m = it.State.Moved
	}
	if m == nil {
		fmt.Fprintf(info, "%s's repository hasn't moved: there is nothing to follow. bx import check %s looks again.\n", tile, tile)
		return imUnchanged(a, b)
	}
	stay := a.stay
	for _, l := range imMovedLines(tile, it.Import.Spec, m) {
		fmt.Fprintln(info, "  "+l)
	}
	q := fmt.Sprintf("Follow %s there, to %s?", tile, upClean(m.To))
	body := map[string]any{"tile": tile, "to": m.To}
	if stay {
		q = fmt.Sprintf("Stay with %s for %s, and let its updates resume?", upClean(it.Import.Spec), tile)
		body = map[string]any{"tile": tile, "stay": true}
	}
	if a.dryRun {
		fmt.Fprintln(info, strings.TrimSuffix(q, "?")+".")
		return imDry(a, b)
	}
	if err := imConfirm(a, q); err != nil {
		return err
	}
	b, err = imCall("POST", "/api/xbin/imports/moved", body, "this xbin doesn't follow a repository that moved: update xbind")
	if err != nil {
		return err
	}
	if a.json {
		printRaw(dcOut, b)
	}
	var ans imActAnswer
	if err := decodeAnswer(b, &ans); err != nil {
		return err
	}
	got := ans.item()
	if stay {
		fmt.Fprintf(info, "%s stays with %s: its updates go on.\n", tile, upClean(got.Import.Spec))
	} else {
		fmt.Fprintf(info, "%s follows %s now.\n", tile, upClean(got.Import.Spec))
	}
	if ans.Note != "" {
		fmt.Fprintln(info, imSentence(ans.Note))
	}
	for _, l := range imStateLines(got) {
		fmt.Fprintln(info, "  "+l)
	}
	return nil
}

// imMovedOf is it's state.moved, nil for none.
func imMovedOf(it imItem) *imMoved {
	if it.State == nil {
		return nil
	}
	return it.State.Moved
}

// imMovedOn is the sentence of a create refused because the repository
// names another version than the look showed (409 moved), "" for any
// other answer.
func imMovedOn(err error) string {
	var e *dcError
	if !errors.As(err, &e) || e.json == nil {
		return ""
	}
	var r struct {
		Refusal string `json:"refusal"`
		Error   string `json:"error"`
		Commit  string `json:"commit"`
	}
	if json.Unmarshal(e.json, &r) != nil || r.Refusal != "moved" || r.Commit == "" {
		return ""
	}
	return upClean(r.Error)
}

// imCommitOf is the commit a 409 moved names now.
func imCommitOf(err error) string {
	var e *dcError
	var r struct {
		Commit string `json:"commit"`
	}
	if errors.As(err, &e) && e.json != nil {
		_ = json.Unmarshal(e.json, &r)
	}
	return r.Commit
}
