package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// A step with several writing calls asks them all at once: every request
// is out before the person answers any (xbind's clients then draw them as
// one approval), the answers may come in any order, and the verdict waits
// for all of them — the rejected call is refused, the others run.
func TestTileACPPermissionsAskedAtOnce(t *testing.T) {
	tileTest(t)
	did := touchTools(t)
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		if res := r.lastTool(); res != "" {
			return tileReply{Text: "done"}
		}
		return tileReply{Calls: []tileFakeCall{
			fcall("c_x", "touch", map[string]any{"what": "x"}),
			fcall("c_y", "poke", map[string]any{"what": "y"}),
			fcall("c_z", "touch", map[string]any{"what": "z"}),
		}}
	})
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	from := len(h.events())
	if err := h.c.Send(context.Background(), "three"); err != nil {
		t.Fatal(err)
	}
	// all three are asked before any answer
	var pids []string
	at := from
	for len(pids) < 3 {
		ev, i := h.waitEvent(at, 20*time.Second, "three permission requests at once", func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvPermissionRequest })
		var p struct {
			PID string `json:"pid"`
		}
		_ = json.Unmarshal(ev.Data, &p)
		pids = append(pids, p.PID)
		at = i + 1
	}
	// answered out of order: the last first, the middle one rejected
	for _, a := range []struct{ pid, decision string }{{pids[2], acp.AllowOnce}, {pids[1], acp.RejectOnce}, {pids[0], acp.AllowOnce}} {
		res, err := h.perms.Resolve(a.pid, "", a.decision, "user:t")
		if err != nil {
			t.Fatal(err)
		}
		if err := h.c.RespondPermission(res); err != nil {
			t.Fatal(err)
		}
	}
	if stop, _ := h.turnEnd(from); stop != "end_turn" {
		t.Fatalf("stop %q", stop)
	}
	ran := append([]string(nil), *did...)
	slices.Sort(ran) // (a step's calls run together)
	if got := strings.Join(ran, ","); got != "touch x,touch z" {
		t.Fatalf("ran %q: the allowed calls run, the rejected one doesn't", got)
	}
	h.close()
}
