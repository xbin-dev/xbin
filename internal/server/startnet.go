package server

// startnet.go — the network of a start as its approval says it
// (preview.session.net and netLabel, a coding agent's in its choices, a
// plan's line, start-defaults): the one its session gets, resolved for all
// of its tiles. A start mostly names none and gets the default there, which
// reads as nothing where it isn't said.

import (
	"encoding/json"
	"slices"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/term"
)

// startNet is what a start on tiles that asks for the network asked and for
// the tile API opens with. Where that can't be said — planned tiles, no
// terminals here — it is what was asked, without a label.
func (s *Server) startNet(p auth.Principal, tile string, others []string, asked string, api bool, planned ...delegation.PlannedTile) term.StartNet {
	if s.Term != nil && tile != "" {
		owners := map[string]string{}
		for _, t := range planned {
			owners[t.Path] = t.Owner
		}
		if sn, ok := s.Term.StartNet(p, tile, others, asked, api, owners); ok {
			return sn
		}
	}
	return term.StartNet{Net: asked, API: api}
}

// continueNet is startNet of live session si, which a follow-up goes to: its
// own — or, where it is given more tiles, what it opens with again on all
// of them.
func (s *Server) continueNet(p auth.Principal, si term.SessionInfo, tile string, others []string) term.StartNet {
	now := term.StartNet{Net: si.Net, Label: si.Label, API: si.API}
	if !slices.ContainsFunc(others, func(t string) bool { return !slices.Contains(si.Tiles, t) }) {
		return now
	}
	return s.startNet(p, tile, others, si.Net, si.API)
}

// netMoved: a plan's start line was shown with another network than it has
// now. One from before a label was said, or of tiles that weren't there yet
// and nothing was known of, isn't judged on it.
func netMoved(was, now []byte) bool {
	a, b := shownNet(was), shownNet(now)
	return a.Label != "" && b.Label != "" && a.Net != b.Net
}

func shownNet(start []byte) (v term.StartNet) {
	var in struct{ Net, NetLabel string }
	_ = json.Unmarshal(start, &in)
	return term.StartNet{Net: in.Net, Label: in.NetLabel}
}

// seenNet is what a sheet says that it showed of the start was: of one that
// an xbind before the label filed, a network that wasn't named is the
// default, which the sheet called so — not one that changed since.
func seenNet(seen *seenBasis, was map[string]any) *seenBasis {
	if _, said := was["netLabel"]; said || seen == nil || seen.Net == nil || *seen.Net != "" {
		return seen
	}
	old := *seen
	old.Net = nil
	return &old
}
