// ws_fold.go — a workspace conversation's requests to its person under a
// summary (compact.go's foldStatus, D329 round three): each request filed
// by the time of the newest folded message, with what came of it as the
// conversation was told (ws_requests.outcome) or, while nothing has, its
// state — from the backend's records, so a summary never leaves a request
// "waiting" that its person decided in the turns kept after it.
package main

import (
	"fmt"
	"strings"
)

func init() {
	foldStatusHooks = append(foldStatusHooks, wsFoldStatus)
}

// wsFoldStatus is the lines for run's requests filed up to uptoCreated
// (unix seconds), the newest foldStatusMax.
func wsFoldStatus(d *DB, run *Run, uptoCreated int64) []string {
	if !wsMode() || run.Origin != originWorkspace || run.ParentID != 0 {
		return nil
	}
	rows, err := d.q.Query(`SELECT id, title, state, outcome FROM ws_requests WHERE run_id=? AND created_ms<=? ORDER BY id DESC LIMIT ?`,
		run.ID, (uptoCreated+1)*1000, foldStatusMax)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id int64
		var title, state, outcome string
		if rows.Scan(&id, &title, &state, &outcome) != nil {
			continue
		}
		out = append(out, fmt.Sprintf("- request %d (%s): %s.", id, wsPlain(flatClip(title, 100)), wsFoldState(state, outcome)))
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 { // oldest first
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// wsFoldState is a request's standing in a line: the newest of what the
// conversation was told of it, else its state in words.
func wsFoldState(state, outcome string) string {
	lines := strings.Split(strings.TrimSpace(outcome), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return strings.TrimRight(wsPlain(flatClip(last, 360)), ".") // (a failed start's cause comes after some 200 characters)
	}
	switch state {
	case "pending", "proposed":
		return "still waits for your person's decision"
	case "denied":
		return "denied by your person"
	case "withdrawn":
		return "withdrawn"
	case "expired":
		return "lapsed: your person didn't decide it in time"
	case "used":
		return "approved and carried out"
	case "failed":
		return "approved, but it didn't go through"
	case "retry":
		return "approved, but it didn't go through; your person can try it again from its card"
	case "approved", "running", "applying", "waiting":
		return "approved; still being carried out"
	}
	return state
}
