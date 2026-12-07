package broker

// gitreach.go — which hosts the routes that dial a git host for a person
// reach (D295). The imports' routes ask the source itself (gitsrc net.go:
// a host a workspace admin allowed, else public hosts over encrypted
// transports); the older POST /git/import and GET /git/remote-info ask the
// same host rule before they dial, and keep the schemes they took. A
// refusal of a host carries a word of its own beside the sentence —
// marker "private-host" or "insecure", and the host — so a client tells it
// by that, not by its words.

import (
	"context"
	"errors"
	"net/http"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
)

// gitReacher is the source's host rule as the older routes ask it
// (*gitsrc.Remote's Reach).
type gitReacher interface {
	Reach(ctx context.Context, url string) (confine.Net, error)
}

// gitNet is the network GET /git/remote-info's look and POST /git/import's
// clone take for url, or the refusal of its host: a host that is this
// server or inside its network is refused unless a workspace admin allowed
// it, and under isolation a host that isn't allowed is reached through the
// relay, public addresses alone. An xbind without the imports' source: the
// host's network, as before D295.
func (b *Broker) gitNet(ctx context.Context, url string) (confine.Net, error) {
	if g, ok := b.ImportSource.(gitReacher); ok {
		return g.Reach(ctx, url)
	}
	return confine.NetHost, nil
}

// reachMore is what a route answers beside a refusal of a source for its
// host: the marker and the host; nil for any other error.
func reachMore(err error) map[string]any {
	var h *gitsrc.HostRefusal
	if !errors.As(err, &h) {
		return nil
	}
	return map[string]any{"marker": h.Marker, "host": h.Host}
}

// actReachMore is reachMore for an act's refusal.
func actReachMore(e *imports.ActError) map[string]any {
	if e.Host == nil {
		return nil
	}
	return map[string]any{"marker": e.Host.Marker, "host": e.Host.Host}
}

// gitHostRefused answers an older route's refusal of a host: 502 with the
// source's sentence, the word every unreachable source has, and the marker.
func gitHostRefused(w http.ResponseWriter, err error) {
	importRefusal(w, http.StatusBadGateway, "unreachable", err.Error(), reachMore(err))
}
