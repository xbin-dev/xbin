package broker

// prsagent.go — code PRs as a person's workspace agent reads them (D431):
// it lists a tile's PRs and reads one's text, thread and series wherever its
// person can read the tile, and never files, comments on or decides one
// (server/delegateclass.go, neverCode). GET /code/prs, /code/pr and
// /code/pr/series name the tile in ?target=, which the delegation gate
// judges like any other tile a request is about; what is left to do here:
//
//   - a PR names who filed it and who wrote in its thread. One of those may
//     be a tile this conversation can't see — its person can't read it, it is
//     outside the conversation's scope, its org keeps the agent out: it is
//     "another tile", as a bound provider is in GET /delegate/tile. A tile
//     that is named taints the conversation with its orgs, as any row does;
//   - the open PRs a tile's standing lists, and the count on the map's rows.

import (
	"os"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// prStandingMax is how many open PRs a tile's standing names; the count says
// how many there are.
const prStandingMax = 20

// prComments counts a PR's comments (a state change with words is one too).
func prComments(m *prMeta) int {
	n := 0
	for _, e := range m.Events {
		if e.Body != "" {
			n++
		}
	}
	return n
}

// prBriefRow is a PR without its text and thread (GET /code/prs?brief=1).
type prBriefRow struct {
	prMeta
	Comments int `json:"comments"`
}

func prBrief(m *prMeta) prBriefRow {
	row := prBriefRow{prMeta: *m, Comments: prComments(m)}
	row.Message, row.Events = "", nil
	return row
}

// prForAgent is m as p reads it: as it is — or, for a person's agent, with
// every tile it can't see said as "another tile".
func (b *Broker) prForAgent(p auth.Principal, m *prMeta) *prMeta {
	if p.Agent == "" {
		return m
	}
	out := *m
	seen := map[string]string{}
	name := func(tile string) string {
		if tile == m.Target {
			return tile
		}
		if said, ok := seen[tile]; ok {
			return said
		}
		said := tile
		if _, ok := b.Reg.Component(tile); !ok || !p.CanReadTile(tile) || b.agentHides(p, tile) {
			said = server.AnotherTile
		}
		seen[tile] = said
		return said
	}
	if out.From.Component != "" {
		out.From.Component = name(out.From.Component)
	}
	out.Events = make([]prEvent, len(m.Events))
	for i, e := range m.Events {
		e.Who = prWhoSeen(e.Who, name)
		out.Events[i] = e
	}
	return &out
}

// prWhoSeen is an event's who (prWho) with its tile as name says it:
// "apps/a (ana)", "apps/a"; "user:ana", "owner", "xbin" and "?" name none.
func prWhoSeen(who string, name func(string) string) string {
	tile, user, _ := strings.Cut(who, " (")
	if !strings.Contains(tile, "/") && (tile == "owner" || tile == "xbin" || tile == "?" || strings.HasPrefix(tile, "user:")) {
		return who
	}
	if said := name(tile); said != tile {
		if user == "" {
			return said
		}
		return said + " (" + user
	}
	return who
}

// standingPRs are tile's open PRs for its standing, newest first, and how
// many there are. The caller hides a filing tile the conversation can't see
// (server standingPRRefs).
func (b *Broker) standingPRs(tile string) ([]server.StandingPR, int) {
	if b.OpenPRs([]string{tile})[tile] == 0 {
		return nil, 0
	}
	var out []server.StandingPR
	open := 0
	for _, m := range b.prList(tile) {
		if m.State != "open" {
			continue
		}
		if open++; open > prStandingMax {
			continue
		}
		out = append(out, server.StandingPR{N: m.Number, Title: m.Title, From: m.From.Component, By: m.From.User, Kind: m.Kind,
			Comments: prComments(m), Created: m.Created.UTC().Format("2006-01-02T15:04:05Z"), Updated: m.Updated.UTC().Format("2006-01-02T15:04:05Z")})
	}
	return out, open
}

// OpenPRs is how many PRs are open on each of tiles that has any
// (server.TileStandingSource). The agent's map asks it for every tile the
// person sees, at nearly every tool call, so counts are kept: one listing of
// data/prs says which tiles have PRs at all, and a tile's metas are read
// when its count isn't known or something was written since (prSave).
func (b *Broker) OpenPRs(tiles []string) map[string]int {
	out := map[string]int{}
	ents, err := os.ReadDir(b.prsRoot())
	if err != nil {
		return out
	}
	have := make(map[string]bool, len(ents))
	for _, e := range ents {
		have[e.Name()] = true
	}
	for _, tile := range tiles {
		if !have[util.CompKey(tile)] {
			b.prOpen.forget(tile) // deleted, or never had one: a tile made here later starts anew
			continue
		}
		n, known, gen := b.prOpen.get(tile)
		if !known {
			for _, m := range b.prList(tile) {
				if m.State == "open" {
					n++
				}
			}
			b.prOpen.put(tile, n, gen)
		}
		if n > 0 {
			out[tile] = n
		}
	}
	return out
}
