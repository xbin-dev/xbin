package boot

// notifyacts.go — what a press of a button on a tile's notification needs
// of the registry, the broker and the server (D423, internal/push act.go).

import (
	"context"
	"path"
	"sync/atomic"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/proxy"
	"github.com/xbin-dev/xbin/internal/push"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
)

func (st *State) notifyActs(srv *server.Server) push.Acts {
	return push.Acts{
		Known: func() []string {
			var out []string
			for _, c := range st.Reg.Components() {
				out = append(out, c.Path)
			}
			return out
		},
		TileIs: st.Broker.TileIdentity,
		Off: func(tile string) string {
			if _, ok := st.Reg.Component(tile); !ok {
				return path.Base(tile) + " was deleted"
			}
			switch state := st.Reg.LifecycleState(tile); {
			case registry.IsOffloaded(state):
				return path.Base(tile) + " is offloaded"
			case state != registry.StateEnabled:
				return path.Base(tile) + " is switched off"
			}
			return ""
		},
		Call: func(ctx context.Context, p auth.Principal, tile string, c inbox.ActionCall) push.ActAnswer {
			var backend atomic.Bool // the tile's own backend answered
			status := srv.CallTile(proxy.OnAnswer(ctx, func(int) { backend.Store(true) }), p,
				server.TileCall{Tile: tile, Method: c.Method, Path: c.Path, Body: c.Body, Limit: inbox.ActLimit})
			return push.ActAnswer{Status: status, Tile: backend.Load()}
		},
	}
}
