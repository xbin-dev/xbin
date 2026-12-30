package boot

// refusednext.go: one alert for administrators while tiles' backends use what
// the next release refuses them (runner/refusednext.go, which also says when
// all this goes). `bx doctor` names each tile, from GET /runtime.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/runner"
)

// alertRefusedNext chains the alert after the admins' others (the D166 alert
// sets the first), for their own session and for the shell they drive.
func (st *State) alertRefusedNext() {
	chain := func(prev func() []broker.Alert) func() []broker.Alert {
		return func() (out []broker.Alert) {
			if prev != nil {
				out = prev()
			}
			if tiles := st.Run.RefusedNext(runner.RefusedNextEvery); len(tiles) > 0 {
				out = append(out, broker.Alert{Level: "warn", Kind: "refused-next", Message: refusedNextMessage(tiles)})
			}
			return out
		}
	}
	st.Broker.AdminAlerts, st.Broker.AdminShellAlerts = chain(st.Broker.AdminAlerts), chain(st.Broker.AdminShellAlerts)
}

// refusedNextMessage is one sentence for all of the tiles.
func refusedNextMessage(tiles map[string][]string) string {
	names, uses := slices.Sorted(maps.Keys(tiles)), map[string]bool{}
	for _, of := range tiles {
		for _, what := range of {
			uses[what] = true
		}
	}
	who := names[0] + " uses"
	if more := len(names) - 1; more > 0 {
		who = fmt.Sprintf("%s and %d more use", names[0], more)
	}
	return who + " what a backend may no longer have from the next release on: " + strings.Join(slices.Sorted(maps.Keys(uses)), ", ") +
		". What to do: /docs/changes/2026-12-30-kernel-interfaces.md"
}
