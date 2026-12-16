package deployments

// buildnow.go — who may build a tile now (D344): POST /api/xbin/tile-build,
// `bx build`, the Reload now of a tile held while an agent works. It is
// judged by reload now's row of the authority table (OpReloadNow, ruleCode):
// a person with terminal level on the tile (admins included), or the tile's
// own terminal and agent sessions while their person holds it; onto a
// protected primary only a tile manager in their own session. Nothing of
// the deployments plane's state is created or moved by it, so the zero
// state, the ship-dark switch and an imported tile's lock — which judge the
// record an act changes — don't apply: a build now rebuilds what live
// reload already follows, as a save does.

import (
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// MayBuildNow judges a build now of deployment dep (live reload's target)
// of tile by pr; change is false for reading the tile's hold, which a
// view-as session may. nil: allowed; otherwise an *Error (403 naming who
// can act, 400 for a sealed component).
func (p *Plane) MayBuildNow(pr auth.Principal, tile, dep string, change bool) error {
	return p.mayBuildNow(pr, p.subjectOf(tile, dep), change)
}

// mayBuildNow is MayBuildNow on subject s as the record says it.
func (p *Plane) mayBuildNow(pr auth.Principal, s Subject, change bool) error {
	if util.SealedPath(s.Tile) {
		return errSealed(s.Tile)
	}
	if change && pr.ReadOnly() {
		return &Error{Status: 403, Kind: KindAuthority, Msg: readOnlyMsg}
	}
	a := acts[OpReloadNow]
	a.what = "building " + s.Tile + " now"
	if e := p.authority(pr, a, s); e != nil {
		return e
	}
	return nil
}
