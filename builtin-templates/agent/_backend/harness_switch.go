// harness_switch.go — switching the sign-in of an open coding agent's
// conversation (D179's switch; D361 closes what it lacked): the person picks
// another of their saved sign-ins for it, their default, or the sandbox's own
// (PUT /runs/{id}/harness/signin); its adapter at rest stops, and the next
// message starts it again in the same sandbox with that one, resuming the
// same session (session/load: the transcript lives in the sandbox, not with
// the account). Nothing else changes — not the default, not another
// conversation.
//
//   - Who: the conversation's own person, as themself (grantOwner: never a
//     manager, an admin viewing as them, the owner token, cron, another tile
//     or a session's token; the workspace agent is refused before the route,
//     wsagent.go; a preview changes nothing) — checked first, before any
//     check whose answer could name the conversation's agent, its sandbox or
//     a sign-in. No tool, sub-agent or scheduled job sets a pick: a child
//     starts on its person's default (harness_spawn.go).
//   - The gate, unchanged and asked at the switch too: a saved sign-in the
//     start would leave out (credWhy: a sandbox shared or not theirs, one a
//     hosted conversation ever used, one that reaches only the workspace's
//     LLM connector) is refused with the gate's words instead of "switched"
//     — and the summary says why first (savedWhy) so the menu shows them
//     not selectable. The start judges again (credPick).
//   - A turn at work: refused (409, "switch once its turn is over"), as
//     before; a row that raced in waits for the turn's end (harnessSwitch).
//     Parked on its sign-in: the switch is a Retry.
//   - The old credential: the adapter that held it is ended at the switch; a
//     key its CLI kept in a file (codex's auth.json) is removed at the switch
//     too (scrubAtSwitch), and again before the next start (scrubPrevious).
//   - Said: a note in the conversation, and the log line who switched which
//     conversation from what to what — ids and names, never a secret.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// credOnlyConnector: a sandbox with no egress (spawnHarness's onlyConnector).
const credOnlyConnector = "this sandbox reaches nothing but the workspace's LLM connector (its egress is none) — no sign-in of yours could be used there"

// handlePickSignin picks the saved sign-in a coding agent's conversation
// uses — one of the person's for its harness, "default" or "sandbox" (the
// sandbox's own) — and switches to it: an adapter at rest restarts with it
// and resumes the same session (session/load: the transcript lives in the
// sandbox, not with the account); one parked on its sign-in starts again
// as a Retry does. While a turn runs or a question waits: 409. A saved one
// the gate keeps out of this conversation's sandbox: 409 with why (D361).
//
//	PUT /runs/{id}/harness/signin {signin: "<id>" | "default" | "sandbox"} → {harness}
func handlePickSignin(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	c := callerOf(r)
	// the person first (D361): nothing past this names the conversation's
	// coding agent, its sandbox or a sign-in to anyone else
	run, err := agent.db.getRun(id)
	if err != nil {
		xbin.WriteError(w, http.StatusNotFound, "no such run")
		return
	}
	if !grantOwner(c, rootRunOf(run)) || previewCall(r) {
		xbin.WriteError(w, http.StatusForbidden, credNotOwnRun)
		return
	}
	if why := signinsWhy(); why != "" {
		xbin.WriteError(w, http.StatusConflict, why)
		return
	}
	run, cfg, sum, ok := harnessRoute(w, id)
	if !ok {
		return
	}
	var body struct {
		Signin string `json:"signin"`
	}
	if !decodeHarnessBody(w, r, &body) {
		return
	}
	name, _ := sum["name"].(string)
	hs, _ := agent.db.harnessSession(id)
	pick, label := pickDefault, "your default sign-in"
	switch body.Signin {
	case "default", "":
	case "sandbox":
		pick, label = pickSandbox, "the sandbox's own sign-in"
	default:
		s := agent.db.signin(body.Signin)
		if s == nil || s.user != c.user || s.Harness != cfg.Harness.Provider {
			xbin.WriteError(w, http.StatusBadRequest, "signin: one of your saved sign-ins for "+name+", \"default\" or \"sandbox\"")
			return
		}
		if !s.usable(time.Now()) {
			xbin.WriteError(w, http.StatusConflict, fmt.Sprintf("your saved sign-in %s was refused or has expired — sign in again first", s.Name))
			return
		}
		if why := switchGateWhy(r.Context(), run, cfg, hs); why != "" {
			xbin.WriteError(w, http.StatusConflict, fmt.Sprintf("your saved sign-in %s can't go into %s here: %s", s.Name, name, why))
			return
		}
		pick, label = s.ID, s.Name
	}
	p := parsePending(run.Pending)
	if run.Status == statusRunning || (run.Status == statusWaiting && p.Kind != "login") {
		xbin.WriteError(w, http.StatusConflict, name+" is at work — switch once its turn is over")
		return
	}
	from := switchFromWords(agent.db, cfg.Harness, hs)
	if err := agent.eng.fenced(func(t *DB) error {
		cur, err := t.runConfig(id)
		if err != nil || cur.Harness == nil {
			return err
		}
		cur.Harness.Signin = pick
		raw, _ := json.Marshal(cur)
		_, err = t.q.Exec(`UPDATE runs SET config=? WHERE id=?`, string(raw), id)
		return err
	}); err != nil {
		if errors.Is(err, errHandoff) || errors.Is(err, errFenced) {
			writeHeld(w, name)
			return
		}
		xbin.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h := *cfg.Harness
	h.Signin = pick
	logf("run #%d: %s switched its sign-in from %s to %s", id, c.user, from, pickWords(agent.db, &h)) // who, which, from what to what: never a secret (D361)
	why := fmt.Sprintf("switched to %s — %s resumes this conversation with it", label, name)
	kind := inboxHSwitch
	if run.Status == statusWaiting && p.Kind == "login" {
		kind = inboxWake // a Retry with the new pick
	}
	if _, _, err := agent.queue(id, kind, inboxBody{Reason: why}, ""); err != nil {
		xbin.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	run, _ = agent.db.getRun(id)
	xbin.WriteJSON(w, http.StatusOK, map[string]any{"harness": harnessSummaryOf(run)})
}

// pickWords names what pick h makes for the log: "Work (hs…)", "the
// default, Personal (hs…)", "the sandbox's own sign-in".
func pickWords(d *DB, h *HarnessConfig) string {
	s, gone := d.picked(h)
	switch {
	case gone:
		return "a forgotten sign-in (" + h.Signin + ")"
	case s == nil:
		return "the sandbox's own sign-in"
	case h.Signin == pickDefault:
		return fmt.Sprintf("the default, %s (%s)", s.Name, s.ID)
	}
	return fmt.Sprintf("%s (%s)", s.Name, s.ID)
}

// switchFromWords names what the conversation was on: what its adapter
// started with while one runs, else what its pick makes.
func switchFromWords(d *DB, h *HarnessConfig, hs *harnessSession) string {
	if hs == nil || !hsRunning(hs.State) {
		return pickWords(d, h)
	}
	if hs.Cred == "" {
		return "the sandbox's own sign-in"
	}
	if s := d.signin(hs.Cred); s != nil {
		return fmt.Sprintf("%s (%s)", s.Name, s.ID)
	}
	return "a forgotten sign-in (" + hs.Cred + ")"
}

// switchGateWhy is why no saved sign-in may go into run's coding agent, at
// the switch ("" = one may): credWhy over the sandbox as its manager
// describes it now — asked as whoever bound it, as every use asks
// (sandboxUse) — and none where the sandbox reaches only the workspace's
// LLM connector. A manager that doesn't answer: what the agent last knew
// (savedWhyKnown). The start judges again either way (credPick).
func switchGateWhy(ctx context.Context, run *Run, cfg Config, hs *harnessSession) string {
	h := cfg.Harness
	b, _ := cfg.sandboxBinding(h.Ref)
	if why := credRunWhy(run, rootRunOf); why != "" {
		return why
	}
	if provider, id, ok := splitSandboxRef(h.Ref); ok {
		if conn, err := sbxDial(provider, sbxUserOf(binderWho(orStr(b.By, h.By)))); err == nil {
			if box, err := conn.Get(ctx, id); err == nil {
				if box.effectiveEgress() == "none" {
					return credOnlyConnector
				}
				return credWhy(run, h.Ref, box)
			}
		}
	}
	return savedWhyKnown(agent.db, run, h, hs, b)
}

// savedWhyKnown is why no saved sign-in may go into run's coding agent as
// far as the agent knows without asking the sandbox's manager (the summary's
// savedWhy, D361): credWhy's judgement of the conversation, the sandbox
// shared at its last start (hs.Shared), bound with no egress, used by a
// hosted conversation. d is the database the summary reads (a transaction's
// view inside one).
func savedWhyKnown(d *DB, run *Run, h *HarnessConfig, hs *harnessSession, b SandboxBinding) string {
	root := func(r *Run) *Run {
		if r.ParentID == 0 {
			return r
		}
		if x, err := d.getRun(rootOf(r)); err == nil {
			return x
		}
		return r
	}
	if why := credRunWhy(run, root); why != "" {
		return why
	}
	if hs != nil && hs.Shared {
		return credNotOwnBox
	}
	if b.Egress == "none" {
		return credOnlyConnector
	}
	label := b.Name
	if label == "" {
		if _, id, ok := splitSandboxRef(h.Ref); ok {
			label = id
		}
	}
	return credHostedWhy(d, h.Ref, label)
}

// --- a switch ------------------------------------------------------------------------------

// inboxHSwitch restarts a coding agent's adapter at rest with the sign-in
// its conversation picks now (Reason: the note). Older binaries ignore it.
const inboxHSwitch = "hswitch"

// harnessSwitch applies hswitch rows: an adapter at rest is stopped (state
// stopped — the next message starts one with the new pick, resuming the
// session), a key it left in a file removed, with a note; one at work keeps
// the rows until its turn ends (false: not consumed).
func (e *Engine) harnessSwitch(ctx context.Context, run *Run, rows []*InboxRow) bool {
	hs, _ := e.db.harnessSession(run.ID)
	if hs != nil && (hs.PromptState != "" || run.Status == statusRunning ||
		(run.Status == statusWaiting && parsePending(run.Pending).Kind != "login")) {
		return false
	}
	e.consumeRows(rows)
	why := rows[len(rows)-1].Body.Reason
	cfg, cerr := e.db.runConfig(run.ID)
	if hs != nil && hsRunning(hs.State) {
		if s := e.harnessOf(run.ID); s != nil {
			if s.commit(nil, func(t *DB, hs *harnessSession) error {
				hs.State = hsStopped
				e.emitRun(t, s.run)
				return nil
			}) == nil {
				s.stop()
			}
		} else if cerr == nil && cfg.Harness != nil {
			e.dropExec(ctx, run, cfg, hs)
			_ = e.fenced(func(t *DB) error {
				cur, _ := t.harnessSession(run.ID)
				if cur == nil || cur.Gen != hs.Gen {
					return nil
				}
				cur.State = hsStopped
				return t.putHarnessSession(cur)
			})
		}
	}
	if hs != nil && cerr == nil && cfg.Harness != nil {
		e.scrubAtSwitch(ctx, run, cfg, hs)
	}
	if why != "" {
		e.note(run, why)
	}
	e.publishHarness(run.ID)
	return true
}

// scrubAtSwitch removes, at the switch itself, the key the stopped
// generation's CLI kept in a file (codex's auth.json: hs.Scrub, one whose
// removal at the handover failed, else the one it started with) unless the
// new pick is that same sign-in — so the old credential is gone from the
// sandbox now, not at the next message (D361; D179 M2). A failure is left
// to the next start, which doesn't start until it is removed
// (scrubPrevious). A file holding another key stays.
func (e *Engine) scrubAtSwitch(ctx context.Context, run *Run, cfg Config, hs *harnessSession) {
	prov := signinProvider(hs.Provider)
	if prov.AuthFile == "" || orStr(hs.Scrub, hs.Cred) == "" {
		return
	}
	next := ""
	if s, _ := e.db.picked(cfg.Harness); s != nil {
		next = s.ID
	}
	ref := orStr(hs.Ref, cfg.Harness.Ref)
	b, _ := cfg.sandboxBinding(ref)
	provider, id, ok := splitSandboxRef(ref)
	if !ok {
		return
	}
	conn, err := sbxDial(provider, sbxUserOf(binderWho(orStr(b.By, cfg.Harness.By))))
	if err == nil {
		err = e.scrubPrevious(ctx, &sbxUse{Conn: conn, ID: id}, prov, hs, next)
	}
	if err != nil {
		logf("run #%d: removing %s's key left in %s at the switch: %v — removed before its next start", run.ID, prov.Name, prov.AuthFile, err)
		return
	}
	if hs.Scrub != "" {
		_, _ = e.db.q.Exec(`UPDATE harness_sessions SET scrub='' WHERE run_id=? AND scrub=?`, run.ID, hs.Scrub)
	}
}
