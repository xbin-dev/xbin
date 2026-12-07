package main

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// fakeImports is what the fake xbind knows of imported tiles (D291): the
// item a check answers per imported tile, whether the person manages them,
// whether only an admin may create where an import lands, and the pending
// grants an applied import files. off: an xbind before imported tiles.
type fakeImports struct {
	items       map[string]wsImportItem
	manager     bool
	importAdmin bool
	grants      []map[string]string
	off         bool
}

// ImportCheck is POST /imports/check {tile, install:false}: the item, as
// the test put it there; the gate is the map's.
func (f *fakeXbin) ImportCheck(_ context.Context, sid, tile string, dry bool) (wsImportItem, *wsDry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.note("ImportCheck %s dry=%v", tile, dry)
	if f.imports.off {
		return wsImportItem{}, nil, &xbin.DelegateError{Status: 404, Message: "404 page not found"}
	}
	if _, err := f.tile(sid, tile, !dry); err != nil {
		return wsImportItem{}, nil, err
	}
	it, ok := f.imports.items[tile]
	if !ok {
		return wsImportItem{}, nil, &xbin.DelegateError{Status: 409, Refusal: "not-imported", Message: tile + " is not an imported tile: it has no repository to check"}
	}
	if dry {
		return wsImportItem{}, &wsDry{Allowed: true, Class: "act", SideEffect: true, Tile: tile}, nil
	}
	return it, nil, nil
}

var fakeHex = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// newest is the newest version an import has seen ("" none).
func (it wsImportItem) newest() string {
	if n := len(it.State.Seen); n > 0 {
		s := it.State.Seen[n-1]
		return wsImpVersion(s.Commit, s.Tag)
	}
	return ""
}

// importLine is an import line as xbind gives it to the agent (the
// contract's words): xbind's line on a personal, unblocked line, else the
// line from its arguments only (redaction).
func (f *fakeXbin) importLine(item *xbin.ChangeSetItem, args map[string]any) {
	switch item.Kind {
	case "tile.import":
		src, name := str(args["source"]), str(args["name"])
		follows, warn := "it follows the repository's default branch", "CODE: it runs that repository's code, and its later versions as they are published"
		if _, ref, ok := strings.Cut(src, "@"); ok && !strings.HasPrefix(src, "git@") {
			switch {
			case ref == "latest":
				follows = "it follows the repository's version tags"
			case fakeHex.MatchString(ref):
				follows, warn = "it is pinned to commit "+ref[:7]+" and never updates", "CODE: it runs that repository's code"
			case strings.HasPrefix(ref, "v"):
				follows, warn = "it is pinned to "+ref+" and never updates", "CODE: it runs that repository's code"
			default:
				follows = "it follows branch " + ref
			}
		}
		item.Line, item.Notes = "Import the tile "+name+" from "+src+" — "+follows, []string{warn} // a note: it leaves the line ticked (D294)
		item.Admin = f.imports.importAdmin
		if f.tiles[name] != nil {
			item.Blocked = "xbin can't apply this line as proposed: your person sees why on xbin's review"
		}
		if item.Blocked != "" || item.Admin {
			item.Line, item.Warnings = "Import a tile from "+src, nil
		}
	case "import.update":
		tile, to := str(args["tile"]), str(args["to"])
		it, ok := f.imports.items[tile]
		switch {
		case !ok:
			item.Blocked = "it is not an imported tile"
		case to == "" && it.newest() == "":
			item.Blocked = "there is nothing newer to update to: it runs the newest version xbin has seen — a check for updates may find one"
		}
		item.Line = "Update " + tile + " to " + orStr(to, it.newest())
		item.Admin = !f.imports.manager
		if item.Blocked != "" || item.Admin {
			item.Line = "Update the imported tile " + tile
			if to != "" {
				item.Line += " to " + to
			}
		}
	case "import.settings":
		tile := str(args["tile"])
		var ph []string
		switch str(args["mode"]) {
		case "notify":
			ph = append(ph, "tell me about updates instead of installing them")
		case "auto":
			ph = append(ph, "install updates instead of only telling me about them")
		}
		if w, ok := args["wait"].(string); ok {
			d, _ := wsImpDays(w)
			ph = append(ph, "install updates "+orStr(d, "as soon as they are seen")+map[bool]string{true: " after they are first seen", false: ""}[d != ""])
		}
		if h, ok := args["hold"].(bool); ok {
			ph = append(ph, map[bool]string{true: "hold updates", false: "resume updates"}[h])
		}
		if fl, ok := args["follow"].(map[string]any); ok && fl["kind"] == "tags" {
			ph = append(ph, "follow version tags instead of branch main")
		}
		item.Line = tile + ": " + strings.Join(ph, "; ")
		if _, ok := f.imports.items[tile]; !ok {
			item.Blocked = "it is not an imported tile"
		}
		item.Admin = !f.imports.manager
		if item.Blocked != "" || item.Admin {
			item.Line = "Change how " + tile + " is updated"
		}
	case "import.attach":
		tile, src := str(args["tile"]), str(args["source"])
		item.Line, item.Notes = tile+" follows "+src+" from now on: main runs that repository's code, and updates with it", []string{"CODE: it runs that repository's code, and its later versions as they are published"}
		if _, ok := f.imports.items[tile]; ok {
			item.Blocked = "it follows a repository already: an import.settings line changes what it follows"
		}
		item.Admin = !f.imports.manager
		if item.Blocked != "" || item.Admin {
			item.Line, item.Warnings = "Make "+tile+" follow "+src, nil
		}
	case "import.detach":
		tile := str(args["tile"])
		it, ok := f.imports.items[tile]
		item.Line = tile + " stops following " + it.Import.Spec + "; it keeps running " + wsImpVersion(it.Import.Current.Commit, it.Import.Current.Tag)
		if !ok {
			item.Blocked = "it is not an imported tile"
		}
		item.Admin = !f.imports.manager
		if item.Blocked != "" || item.Admin {
			item.Line = "Make " + tile + " stop following its repository"
		}
	}
}

// importOut is what applying an import line made (the contract's out).
func (f *fakeXbin) importOut(kind string, args map[string]any) json.RawMessage {
	var out map[string]any
	switch kind {
	case "tile.import":
		path := str(args["name"])
		f.addTile(wsTile{Path: path, Title: path, Status: "running", Agent: "full", Level: "terminal"})
		out = map[string]any{"path": path}
		if len(f.imports.grants) > 0 {
			out["pendingGrants"] = f.imports.grants
		}
	case "import.update":
		tile := str(args["tile"])
		out = map[string]any{"tile": tile, "deploy": 12, "version": orStr(str(args["to"]), f.imports.items[tile].newest())}
	case "import.attach":
		out = map[string]any{"tile": str(args["tile"]), "deploy": 7}
	default:
		out = map[string]any{"tile": str(args["tile"])}
	}
	raw, _ := json.Marshal(out)
	return raw
}
