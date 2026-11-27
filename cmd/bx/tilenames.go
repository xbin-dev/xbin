package main

// tilenames.go — bx tile-names: the storage-name table (GET /tile-names,
// POST /tile-names/assign|release; docs/protocol/tiles.md §Tile names),
// and the host-side check bx makes before it reads or writes a store named
// after a path itself (bx logs, bx new).

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/util"
)

func init() { moreCmds["tile-names"] = cmdTileNames }

const tileNamesUsage = `  bx tile-names [--json] [<path>]       storage names: the directories not registered
                                        for theirs, and what owns <path>'s (admin)
  bx tile-names assign [--force] <path>  give <path> its names, and what is stored
                                        under them; --force when a registered tile holds
                                        them (it stops being one)
  bx tile-names release <path>          drop a removed tile's names (the next path
                                        to claim one inherits its vault and data)
`

func cmdTileNames(args []string) error {
	asJSON, force := false, false
	var pos []string
	for _, a := range args {
		switch {
		case a == "--json":
			asJSON = true
		case a == "--force":
			force = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %s\n%s", a, tileNamesUsage)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) > 0 && (pos[0] == "assign" || pos[0] == "release") {
		if len(pos) != 2 {
			return fmt.Errorf("usage: bx tile-names %s <path>", pos[0])
		}
		var out struct {
			Path     string        `json:"path"`
			Moved    string        `json:"moved"`
			Released []string      `json:"released"`
			Refused  []tileNameRow `json:"refused"`
		}
		body := map[string]any{"path": strings.Trim(pos[1], "/")}
		if force {
			body["force"] = true
		}
		if err := apiJSON("POST", "/api/xbin/tile-names/"+pos[0], body, &out); err != nil {
			return err
		}
		if asJSON {
			return printJSON(out)
		}
		switch pos[0] {
		case "assign":
			fmt.Println(out.Moved)
		case "release":
			if len(out.Released) == 0 {
				fmt.Printf("%s owns no names\n", out.Path)
			}
			for _, k := range out.Released {
				fmt.Printf("released %s\n", k)
			}
		}
		printTileNameRefusals(out.Refused)
		return nil
	}
	if len(pos) > 1 {
		return errors.New(tileNamesUsage)
	}
	q := "/api/xbin/tile-names"
	if len(pos) == 1 {
		q += "?path=" + url.QueryEscape(strings.Trim(pos[0], "/"))
	}
	var out struct {
		Refused     []tileNameRow  `json:"refused"`
		Claims      map[string]int `json:"claims"`
		Unexplained []string       `json:"unexplained"`
		Path        *struct {
			Path, CompKey, CompHolder, ScopeKey, ScopeHolder string
			Contest                                          []string
		} `json:"path"`
	}
	if err := apiJSON("GET", q, nil, &out); err != nil {
		return err
	}
	if asJSON {
		return printJSON(out)
	}
	if p := out.Path; p != nil {
		fmt.Printf("%s\n  storage name %s: %s\n  scope data key %s: %s\n", p.Path, p.CompKey, ownerWords(p.CompHolder, p.Path), p.ScopeKey, ownerWords(p.ScopeHolder, p.Path))
		if len(p.Contest) > 0 {
			fmt.Printf("  the storage name is contested by %s: an admin decides (bx tile-names assign <path>)\n", strings.Join(p.Contest, ", "))
		}
	}
	fmt.Printf("%d storage names and %d scope data keys owned, %d contested\n", out.Claims["comp"], out.Claims["scope"], out.Claims["contested"])
	for _, u := range out.Unexplained {
		fmt.Printf("  ? %s: named after no tile xbind knows\n", u)
	}
	printTileNameRefusals(out.Refused)
	return nil
}

type tileNameRow struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func ownerWords(holder, path string) string {
	switch holder {
	case "":
		return "free"
	case path:
		return "owned by it"
	}
	return "owned by " + holder
}

func printTileNameRefusals(rows []tileNameRow) {
	if len(rows) == 0 {
		fmt.Println("every directory is registered under its own names")
		return
	}
	for _, r := range rows {
		fmt.Printf("  ✗ %s\n", r.Message)
	}
}

func printJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

// hostNameHolder is the path data/tile-names.json gives comp's storage
// name to, when that is another path ("", false: comp's, free, or the
// table can't be read here — bx on the host reads it as xbind's user).
func hostNameHolder(ws, comp string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(ws, "data", "tile-names.json"))
	if err != nil {
		return "", false
	}
	var doc struct {
		Comp map[string]string `json:"comp"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return "", false
	}
	h := doc.Comp[util.CompKey(comp)]
	return h, h != "" && h != comp
}
