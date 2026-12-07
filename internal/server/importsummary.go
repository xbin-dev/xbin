package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// importsummary.go — what /components says of an imported tile (D288): a
// tile whose code is a git repository's. The server asks the broker's
// policy, as it does for the primary summary (deployserve.go).

// ImportInfo is the import object of a /components entry: the source's
// spec, the version main runs (its tag, or the commit's first seven
// digits), and — each only when true, and only for the tile's write
// audience — that a newer version is known and that updates are held.
type ImportInfo struct {
	Spec    string `json:"spec"`
	Version string `json:"version"`
	Update  bool   `json:"update,omitempty"`
	Held    bool   `json:"held,omitempty"`
}

// ImportSummaryPolicy is a Policy that knows which tiles are imported; nil
// for every other tile.
type ImportSummaryPolicy interface {
	ImportSummary(tile string) *ImportInfo
}

// importSummary is tile's import entry as p may read it: nil for a tile
// that isn't imported (and on an xbind whose policy knows of none), and for
// a caller who can't read the tile — GET /components/<path> answers any
// signed-in caller, and a private repository's address is the tile's
// readers' to learn. Someone who reads the tile and can't write it gets the
// source and the version alone, as GET /imports and the imports event give
// a reader: how its updates stand is the write audience's.
func (s *Server) importSummary(p auth.Principal, tile string) *ImportInfo {
	ip, ok := s.policy().(ImportSummaryPolicy)
	if !ok || !p.CanReadTile(tile) && !s.codeGranted(p, tile) {
		return nil
	}
	info := ip.ImportSummary(tile)
	if info != nil && !(p.Component == "" && p.CanWriteTile(tile)) {
		c := *info
		c.Update, c.Held = false, false
		info = &c
	}
	return info
}

// ImportCheckJudge is a Policy that judges POST /imports/check: what its
// handler would refuse p for tile, asking the repository nothing (a
// person's agent's dry run of the call; D291).
type ImportCheckJudge interface {
	JudgeImportCheck(p auth.Principal, tile string) error
}

// dryImportCheck judges a person's agent's POST /imports/check without
// making it: the tile is the body's (the gate can't name it from the
// path), so the scope, the orgs' rules and the person's read are asked here
// as the gate asks them of a tile it names, then the handler's own gate.
// What would run is a look: an agent's check never installs.
func dryImportCheck(s *Server, p auth.Principal, _ *http.Request, body []byte, _ *delegation.Call, preview map[string]any) (string, string) {
	var b struct {
		Tile string `json:"tile"`
	}
	if err := json.Unmarshal(body, &b); err != nil || strings.Trim(b.Tile, "/") == "" {
		return "bad-request", "need {tile, install?}: tile is the imported tile's path"
	}
	tile := strings.Trim(b.Tile, "/")
	if s.tileHidden(p, tile) || s.delegateHides(p, tile) {
		return "hidden", noTileFor(p.UserID)
	}
	j, ok := s.policy().(ImportCheckJudge)
	if !ok {
		return "import", "this xbin doesn't import tiles from git repositories"
	}
	if err := j.JudgeImportCheck(p, tile); err != nil {
		return "import", err.Error()
	}
	preview["tile"], preview["install"] = tile, false
	return "", ""
}
