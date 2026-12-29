package runner

// stats_several.go — the live use of the sessions on several tiles (D441),
// for the admin console's resources tab. The sampler follows each one like
// any session (its registry id's series, stats.go); its use is none of its
// tiles' alone, so it is in no tile's stats and no tile's history (hist.go)
// but in a list of its own, each session once.

import (
	"time"

	"github.com/xbin-dev/xbin/internal/sbx"
)

// SeveralStats is one session on several tiles: whose, on what, since when,
// the memory its cgroup leaf holds it to (0 = no cap), and its samples as a
// tile's are.
type SeveralStats struct {
	ID      string       `json:"id"`
	Kind    sbx.Kind     `json:"kind"` // terminal | agent
	User    string       `json:"user,omitempty"`
	Label   string       `json:"label,omitempty"` // an agent's provider
	Tiles   []string     `json:"tiles"`           // the first, then the others sorted
	Started time.Time    `json:"started"`
	MemMax  int64        `json:"memMax,omitempty"`
	Cur     StatsPoint   `json:"cur"`
	Series  []StatsPoint `json:"series"`
}

// SeveralStats lists the running sessions on several tiles that have a
// sample, by their first tile, then start. Like StatsSnapshot it keeps the
// sampler running.
func (r *Runner) SeveralStats() []SeveralStats {
	r.statsWanted()
	var out []SeveralStats
	for _, e := range r.Sandboxes.List(sbx.Filter{}) {
		if len(e.Tiles) == 0 {
			continue
		}
		s := SeveralStats{ID: e.ID, Kind: e.Kind, User: e.User, Label: e.Label, Tiles: e.Tiles, Started: e.Started}
		r.stats.mu.Lock()
		s.Series = append(s.Series, r.stats.series[sandboxKey(e.ID)]...)
		r.stats.mu.Unlock()
		if len(s.Series) == 0 {
			continue
		}
		s.Cur, s.MemMax = s.Series[len(s.Series)-1], r.LeafMemMax(e)
		out = append(out, s)
	}
	return out
}

// LeafMemMax is the memory e's cgroup leaf holds it to, in bytes; 0 without
// a leaf or a cap.
func (r *Runner) LeafMemMax(e sbx.Entry) int64 {
	if e.Leaf == "" {
		return 0
	}
	caps, _ := r.LeafCaps(e)
	return caps.MemMax
}
