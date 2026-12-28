package agentjobs

// start.go — THE UNATTENDED START (D346): the one place xbind starts a tile
// agent session with nobody connected. Everything a run is allowed is
// decided here, at the moment it starts:
//
//  1. admit makes the checks, now, in this order — the job is on; its
//     previous run ended; the workspace's switch for scheduled jobs is on;
//     its owner still exists and is enabled; the tile exists and is
//     enabled; the owner may still open a terminal on it (the level a
//     person needs to start a tile agent there); xbin Agent can serve the
//     owner there (a model is connected that they may use). The first that
//     fails is the skip's reason, in words, and no session is started.
//  2. The principal is the owner as a scheduled act —
//     auth.Auth.ScheduledPrincipal: the person's id, account and access
//     snapshot, Via "cron", no component, no workspace agent, no view-as.
//     It never leaves this process (nothing presents it over HTTP), and it
//     is used for exactly two calls: opening the run's session and handing
//     it the job's prompt. Because it is Via "cron" the sign-in rule
//     (internal/term signinPerson) never lets a saved sign-in of the
//     person's into the session — and the open names none besides.
//  3. The session is opened through the same call a person's own POST
//     /term/sessions goes through (term.Manager.OpenAgentWith), which
//     judges it all again as theirs: terminal level, the orgs' harness
//     rules, their session pool, the connector's rules and their quota.
//     It asks for nothing a default session of theirs wouldn't have: no
//     network, API, GPU or VM picker — the tile's defaults for them — the
//     job's deployment (judged as theirs), provider xbin in its hands-off
//     mode, the job's model, no saved sign-in. Its row and history name
//     the job (term.AgentOpen.Job): the door offers such a session no
//     schedule tools, and its pushes are the run's one (run.go).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
)

// The skip reasons' keys: three skips in a row with the same key switch a
// job off (keySwitch never does).
const (
	keyOff     = "off"
	keyRunning = "running"
	keySwitch  = "switch"
	keyOwner   = "owner"
	keyTile    = "tile"
	keyAccess  = "access"
	keyXbin    = "xbin"
)

// admit is the run-time checks for j, under s.mu: the principal the run
// opens its session as, or — the first check that fails — its key and the
// reason in words.
func (s *Service) admit(j *Job) (p auth.Principal, key, why string) {
	switch {
	case j.State != StateOn:
		return p, keyOff, "the job is " + j.State
	case j.Running != nil || s.active[j.ID] != nil:
		started := ""
		if j.Running != nil {
			started = " (started " + j.Running.Start.UTC().Format("2006-01-02 15:04 UTC") + ")"
		}
		return p, keyRunning, "its previous run" + started + " was still going"
	case s.env.On != nil && !s.env.On():
		return p, keySwitch, "scheduled jobs are switched off for this workspace (workspace setting agentJobs)"
	}
	p, ok := s.env.Principal(j.Owner)
	if !ok {
		return auth.Principal{}, keyOwner, "its owner's account (" + j.Owner + ") no longer exists or is disabled"
	}
	if why := s.env.Tile(j.Tile); why != "" {
		return auth.Principal{}, keyTile, why
	}
	if !p.CanTerminalTileVia(j.Tile) {
		return auth.Principal{}, keyAccess, j.Owner + " may no longer open a terminal on " + j.Tile + ", which starting its agent needs"
	}
	if s.env.XbinWhyNot != nil {
		if why := s.env.XbinWhyNot(p, j.Tile); why != "" {
			return auth.Principal{}, keyXbin, why
		}
	}
	return p, "", ""
}

// openFor is the session a run of j opens: everything it asks for, and
// nothing a default session of its owner's on the tile wouldn't have.
func openFor(j *Job) term.AgentOpen {
	a := term.AgentOpen{
		Cwd: j.Tile, Provider: Provider, Mode: HandsOff,
		Deployment: j.Deployment, // judged as the owner's own pick (pickTarget)
		Signin:     term.SigninNone,
		Name:       clip(j.Name, 64),
		Job:        j.ID,
	}
	if j.Model != "" {
		a.Options = map[string]string{"model": j.Model}
	}
	return a
}

// openRun starts the run's session as p and hands it the prompt. It runs
// in the run's goroutine, after admit passed and the run was written down.
// ok false: the session didn't start, and why says why.
func (s *Service) openRun(ctx context.Context, p auth.Principal, j *Job) (session string, why string) {
	info, _, err := s.env.Sessions.OpenAgentWith(p, openFor(j))
	if err != nil {
		return "", "its session couldn't start: " + err.Error()
	}
	// a run's before its prompt goes (IsRun): an agent that answers at once
	// ends its turn, and term publishes that end, before this returns
	s.mu.Lock()
	s.runSes[info.ID] = true
	s.mu.Unlock()
	pctx, cancel := context.WithTimeout(ctx, 5*time.Minute) // the handshake: a sandbox, the agent's start
	defer cancel()
	if _, err := s.env.Sessions.AgentPromptWith(pctx, info.ID, agent.Prompt{Text: s.promptFor(j), From: FromSchedule}); err != nil {
		s.env.Sessions.Kill(info.ID)
		return info.ID, fmt.Sprintf("its session started but took no prompt: %v", err)
	}
	return info.ID, ""
}

// FromSchedule is the run's prompt's From (the transcript's "from"): sent by
// a scheduled job of the person's, not typed by them.
const FromSchedule = "schedule"

// Told is one thing earlier runs of a job told its owner with xbin's
// notify_user (Env.Told).
type Told struct {
	Key, Title string
	At         time.Time
}

// promptFor is promptOf with what the job's earlier runs told its owner: a
// run is a new session, which would not know the key that ends one of them,
// and would tell the same thing again.
func (s *Service) promptFor(j *Job) string {
	if s.env.Told == nil {
		return promptOf(j, "")
	}
	open, quiet := s.env.Told(j.Owner, j.Tile, j.ID)
	return promptOf(j, toldLines(j.Owner, open, quiet, s.clock.Now()))
}

// toldOpen and toldQuiet are how many of each a run is told of.
const toldOpen, toldQuiet = 6, 3

// toldLines says it, in the words the agent template has for its
// automations; "" when there is nothing.
func toldLines(owner string, open, quiet []Told, now time.Time) string {
	lines := ""
	if len(open) > 0 {
		lines += "\nEarlier runs told " + owner + ", and haven't said that it is done: " + toldList(open, toldOpen, true, now) +
			`. notify_user {"key": …, "done": true} ends one that is settled; one that isn't stays as it is, with no need to send it again unless something changed.`
	}
	if len(quiet) > 0 {
		lines += "\nEarlier runs told " + owner + " quietly: " + toldList(quiet, toldQuiet, false, now) +
			". The same thing isn't told twice; a new one, such as the next report, is."
	}
	return lines
}

func toldList(told []Told, most int, more bool, now time.Time) string {
	var parts []string
	for i, x := range told {
		if i == most {
			if more {
				parts = append(parts, fmt.Sprintf("and %d more", len(told)-i))
			}
			break
		}
		parts = append(parts, fmt.Sprintf("%s (%q, %s)", x.Key, clip(strings.Join(strings.Fields(x.Title), " "), 80), agoWords(now.Sub(x.At))))
	}
	return strings.Join(parts, "; ")
}

// agoWords is how long ago, roughly.
func agoWords(d time.Duration) string {
	switch h := int(d / time.Hour); {
	case h < 1:
		return "in the last hour"
	case h < 48:
		return fmt.Sprintf("%d h ago", h)
	default:
		return fmt.Sprintf("%d days ago", h/24)
	}
}

// promptOf is what a run's agent is asked: the job's prompt, then one line
// on who watches and how its person hears of the run (the job's Notify,
// D347), and what earlier runs told them (told: toldLines) — after it, so the
// person's words come first in the transcript.
func promptOf(j *Job, told string) string {
	line := "[Scheduled job “" + j.Name + "”: nobody watches this run. "
	if j.notifyMode() == NotifyAlways {
		line += "When it ends, " + j.Owner + " is told, with the first line of your final answer: make that line the news. " +
			"You don't need xbin's notify_user tool for it."
	} else {
		line += j.Owner + " hears of it only if it goes wrong or you ask them something. When what this job looks for is there, " +
			"tell them with xbin's notify_user tool — and only then. Your final answer is kept with the run either way."
	}
	return j.Prompt + "\n\n" + line + told + "]"
}
