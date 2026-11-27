package server

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/assetscan"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
)

// tileAssetReport is one tile's entry in GET /tile-assets: the scan plus how
// many of its findings fail under each strict mode.
type tileAssetReport struct {
	assetscan.Report
	Breaking map[string]int `json:"breaking"`
}

// apiTileAssets is the tile asset report (plans/tile-asset-auth.md,
// detection): each sandboxed tile's absolute /c/ references, inject:false
// and escaping symlinks — what strict tile asset gating will refuse — with
// the relative rewrite `bx fix assets` would make. Read-filtered like
// /components; ?component= narrows to one tile (and lists it even when
// clean). Chrome runs unsandboxed on the workspace origin with the cookie,
// so strict gating never touches it and it is not scanned.
func (s *Server) apiTileAssets(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	want := r.URL.Query().Get("component")
	out := []tileAssetReport{}
	found := false
	for _, c := range s.Reg.Components() {
		if want != "" && c.Path != want || want == "" && c.Sealed {
			continue // a sealed component is reported only by name: its files aren't the workspace's to fix
		}
		if !p.CanReadTile(c.Path) && !s.codeGranted(p, c.Path) {
			continue
		}
		found = true
		if !s.sandboxedFrame(c.Path, c) {
			continue
		}
		// the tile's directory reached from the workspace root without a
		// link: a nested tile's sits in its parent's writable tree, and swapped
		// for one it must not report another tile's files to this one's
		// readers. A sealed component's is xbind's own tree, outside the
		// workspace, which no sandbox writes.
		var root *os.Root
		var err error
		if c.Sealed {
			root, err = os.OpenRoot(c.Dir)
		} else {
			root, err = fsutil.OpenRootIn(s.Reg.Root, filepath.FromSlash(c.Path))
		}
		if err != nil {
			continue // vanished, or no longer this tile's own directory
		}
		rep, err := assetscan.ScanRoot(root, c.Path, assetscan.Options{Owner: s.owningComponent})
		root.Close()
		if err != nil {
			continue // vanished mid-scan
		}
		if want == "" && len(rep.Findings) == 0 {
			continue
		}
		out = append(out, tileAssetReport{Report: rep, Breaking: map[string]int{
			TileAssetsTokens: rep.Breaking(TileAssetsTokens), TileAssetsOrigins: rep.Breaking(TileAssetsOrigins),
		}})
	}
	if want != "" && !found {
		apiErr(w, http.StatusNotFound, "no such component")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"mode": s.assetMode(), "tiles": out})
}
