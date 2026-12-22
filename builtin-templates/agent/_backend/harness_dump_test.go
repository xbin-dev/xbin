package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"strings"
	"time"
)

// harnessDump is what a harness test's wait that timed out says besides
// "timed out" (hwait): the database's runs, coding-agent sessions, inbox and
// last messages, each session this process drives (its client's status,
// state and questions, its pipe), and each of the test's managers' execs —
// the adapter's process as its sandbox has it — with the end of the
// adapter's own stderr log. A whole-backend run on a loaded machine left
// nothing else to read (TestHarnessRouteAnswer, 2026-12-21: an answer
// accepted, then 30 s of nothing), and the states it may have been in —
// the answer never sent, the turn's end never applied, the adapter gone —
// look alike from the test's condition. Bounded: a dump that blocks (a
// lock, the database held) says so, and is itself the evidence. Then the
// process's goroutines (goroutineDump), whatever the dump did.
func harnessDump() string {
	out := make(chan string, 1)
	go func() { out <- harnessDumpNow() }()
	var s string
	select {
	case s = <-out:
	case <-time.After(3 * time.Second):
		s = "(the state dump blocked for 3 s: the database, an engine or client lock, or the managers' lock is held)\n"
	}
	return s + "goroutines, grouped by stack:\n" + goroutineDump(96<<10)
}

// goroutineDump is where every goroutine of the process stands, the ones
// with one stack counted together (at most max bytes): a pass or a consumer
// that waits — on a manager's answer, a lock, a write — is named by its
// frames, which the rows above can't say. Read without any lock of ours, so
// it is there when the state's own dump blocked.
func goroutineDump(max int) string {
	var b bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&b, 1)
	if b.Len() > max {
		return b.String()[:max] + "\n… (cut)"
	}
	return b.String()
}

func harnessDumpNow() string {
	ag := agent
	if ag == nil || ag.db == nil {
		return "(no agent to dump)"
	}
	var b strings.Builder
	clip := func(s string, n int) string {
		if len(s) > n {
			return s[:n] + "…"
		}
		return s
	}
	if rows, err := ag.db.q.Query(`SELECT id, status, outcome, result, pending FROM runs ORDER BY id`); err == nil {
		for rows.Next() {
			var id int64
			var st, oc, res, p string
			if rows.Scan(&id, &st, &oc, &res, &p) == nil {
				fmt.Fprintf(&b, "run %d: %s outcome=%q result=%q pending=%s\n", id, st, oc, clip(res, 200), clip(p, 300))
			}
		}
		rows.Close()
	}
	var ids []int64
	if rows, err := ag.db.q.Query(`SELECT run_id FROM harness_sessions ORDER BY run_id`); err == nil {
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
	}
	for _, id := range ids {
		if hs, _ := ag.db.harnessSession(id); hs != nil {
			fmt.Fprintf(&b, "session of %d: gen %d %s exec=%s prompt=%q rpc=%s turn=%d answers=%q queue=%q held=%q steer=%d error=%q\n",
				id, hs.Gen, hs.State, hs.ExecID, hs.PromptState, hs.PromptRPC, hs.Turn, clip(hs.Answers, 300), clip(hs.Queue, 200),
				clip(hs.Held, 120), hs.SteerRow, hs.Error)
		}
		var s *hsess
		if ag.eng != nil {
			s = ag.eng.harnessOf(id)
		}
		if s == nil {
			fmt.Fprintf(&b, "  driven here: none\n")
			continue
		}
		done := "reading"
		select {
		case <-s.done:
			done = "ended"
		default:
		}
		fmt.Fprintf(&b, "  driven here: gen %d halted=%v consumer %s", s.gen, s.isHalted(), done)
		if s.c != nil {
			st := s.c.State()
			var qs []string
			for _, q := range st.Elicitations {
				qs = append(qs, q.EID+"@"+string(q.RPCID))
			}
			tools, _ := json.Marshal(st.Tools)
			fmt.Fprintf(&b, " client %s turn=%d prompt=%s questions=%v permissions=%d tools=%s", s.c.Status(), st.Turn, st.PromptRPC, qs,
				len(s.perms.List()), clip(string(tools), 200))
		}
		if s.pipe != nil {
			fmt.Fprintf(&b, " pipe=%+v err=%v off=%d", s.pipe.Exit(), s.pipe.Err(), s.pipe.Off())
		}
		b.WriteString("\n")
	}
	for _, r := range ag.db.inboxRows(`ORDER BY id`) {
		body, _ := json.Marshal(r.Body)
		fmt.Fprintf(&b, "inbox %d of %d: %s delivered=%d %s\n", r.ID, r.RunID, r.Kind, r.DeliveredAt, clip(string(body), 200))
	}
	if rows, err := ag.db.q.Query(`SELECT run_id, role, content FROM messages ORDER BY id DESC LIMIT 12`); err == nil {
		var msgs []string
		for rows.Next() {
			var run int64
			var role, c string
			if rows.Scan(&run, &role, &c) == nil {
				msgs = append(msgs, fmt.Sprintf("message of %d: %s %q\n", run, role, clip(c, 160)))
			}
		}
		rows.Close()
		for i := len(msgs) - 1; i >= 0; i-- {
			b.WriteString(msgs[i])
		}
	}
	for _, m := range testManagers {
		var homes []string
		m.mu.Lock()
		for _, box := range m.boxes {
			homes = append(homes, box.Home)
			var eids []string
			for id := range box.execs {
				eids = append(eids, id)
			}
			sort.Strings(eids)
			for _, id := range eids {
				e := box.execs[id]
				code := "-"
				if e.ExitCode != nil {
					code = fmt.Sprint(*e.ExitCode)
				}
				fmt.Fprintf(&b, "exec %s/%s %q: %s exit=%s signal=%q\n", box.ID, e.ID, e.Label, e.State, code, e.Signal)
			}
		}
		m.mu.Unlock()
		for _, h := range homes {
			logs, _ := filepath.Glob(filepath.Join(h, ".cache", "xbin-harness", "*.log"))
			for _, l := range logs {
				raw, _ := os.ReadFile(l)
				fmt.Fprintf(&b, "adapter log %s: %q\n", filepath.Base(l), string(raw[max(0, len(raw)-600):]))
			}
		}
	}
	return b.String()
}
