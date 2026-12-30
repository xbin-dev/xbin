package broker

// kerneluse.go — who is told which tiles use a kernel interface that the next
// release refuses their backends (internal/kerneluse; docs/isolation.md,
// "Kernel interfaces a backend is about to lose"): GET /kernel-use, which
// `bx doctor` reads, and an alert for the workspace's admins and the tile's
// managers, the people who can change it. One of them says they know, and it
// isn't told again to anybody.

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/kerneluse"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/server"
)

// kernelUse is the store, and why no backend is watched here (nil: they are).
type kernelUse struct {
	*kerneluse.Store
	unwatched func() error
}

// SetKernelUse installs the store and what says why no backend is watched
// (boot, before anything is served). Without it nothing is known.
func (b *Broker) SetKernelUse(store *kerneluse.Store, unwatched func() error) {
	b.kernelUse = kernelUse{store, unwatched}
}

func (b *Broker) registerKernelUse(srv *server.Server) {
	srv.RegisterAPI("GET /kernel-use", b.apiKernelUse)
	srv.RegisterAPI("POST /kernel-use/dismiss", b.apiKernelUseDismiss)
}

// kernelUseFor is what v may know: an admin of every tile, a person of those
// they manage. A tile that was deleted or renamed says nothing any more.
func (b *Broker) kernelUseFor(v limitsViewer, also string) []kerneluse.Use {
	return b.kernelUse.List(func(tile string) bool {
		_, there := b.Reg.Component(tile)
		return there && (v.admin || tile == also || b.mayManageTile(v.p, tile))
	})
}

// kernelUseAlerts are GET /alerts' rows for p.
func (b *Broker) kernelUseAlerts(p auth.Principal) []Alert {
	v := b.limitsViewerOf(p)
	var out []Alert
	for _, u := range b.kernelUseFor(v, "") {
		if u.Dismissed {
			continue
		}
		a := Alert{Level: "warn", Kind: kerneluse.AlertKind, Tile: u.Tile, Message: u.Message()}
		if v.person {
			a.Dismiss = "/kernel-use/dismiss?tile=" + url.QueryEscape(u.Tile) + "&kind=" + string(u.Kind)
		}
		out = append(out, a)
	}
	return out
}

// apiKernelUse — GET /kernel-use: what the caller may know, and a tile's own
// credentials (its terminal's, `bx doctor` in it) of that tile.
func (b *Broker) apiKernelUse(w http.ResponseWriter, r *http.Request) {
	v := b.limitsViewerOf(auth.PrincipalOf(r))
	type row struct {
		kerneluse.Use
		Message string `json:"message"`
	}
	out := struct {
		Watched bool   `json:"watched"`
		Why     string `json:"why,omitempty"`
		Docs    string `json:"docs"`
		Uses    []row  `json:"uses"`
	}{Watched: true, Docs: kerneluse.Docs, Uses: []row{}}
	if f := b.kernelUse.unwatched; f != nil {
		if err := f(); err != nil {
			out.Watched, out.Why = false, err.Error()
		}
	}
	for _, u := range b.kernelUseFor(v, v.self) {
		out.Uses = append(out.Uses, row{u, u.Message()})
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// apiKernelUseDismiss — POST /kernel-use/dismiss?tile=&kind=: somebody who
// may do something about it knows. The alert ends for everyone; GET
// /kernel-use goes on naming the tile.
func (b *Broker) apiKernelUseDismiss(w http.ResponseWriter, r *http.Request) {
	v := b.limitsViewerOf(auth.PrincipalOf(r))
	tile, kind := strings.Trim(r.URL.Query().Get("tile"), "/"), sandbox.SurfaceKind(r.URL.Query().Get("kind"))
	if sealedRefused(w, sealedNone(tile, "its code is the xbin release's")) {
		return
	}
	switch {
	case tile == "" || !kerneluse.Known(kind):
		server.WriteError(w, http.StatusBadRequest, "need ?tile= and ?kind= (io_uring, af_alg or userns)", kerneluse.Docs)
		return
	case !v.person || !v.admin && !b.mayManageTile(v.p, tile):
		server.WriteError(w, http.StatusForbidden, "this is said by a workspace admin or a manager of the tile, in their own session", kerneluse.Docs)
		return
	}
	switch found, err := b.kernelUse.Dismiss(tile, kind); {
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, "not kept: "+err.Error(), kerneluse.Docs)
	case !found:
		server.WriteError(w, http.StatusNotFound, "no backend of "+tile+" was seen to use "+string(kind), kerneluse.Docs)
	default:
		slog.Info("audit", "who", v.p.From(), "method", "POST", "path", "/kernel-use/dismiss", "status", http.StatusNoContent, "tile", tile, "kind", string(kind))
		w.WriteHeader(http.StatusNoContent)
	}
}
