// Package agentjobs is scheduled tile-agent jobs (D346): a prompt xbind
// runs as a tile agent turn on a schedule, as a session of the job's owner
// — a person — that nobody opened: provider xbin (xbin Agent, D342) on the
// workspace's LLM connector, never with a saved sign-in, in its hands-off
// mode, with the tile's usual scope for an agent session the owner would
// open there by default.
//
// The parts:
//
//   - job.go      what a job is, its limits, and the checks of what a
//     person or an agent sends;
//   - cadence.go  a cadence (5-field cron, @every, the descriptors) read by
//     the parser xbind's cron broker uses (robfig/cron's ParseStandard),
//     the 15-minute rule, the next due time and the cadence in words;
//   - store.go    the jobs on disk: data/agent-jobs/<id>.json, one small
//     file each, read once at start (one directory listing, never a walk);
//   - service.go  the scheduler: one loop, one timer to the next due job;
//     a run missed while xbind was down runs once at start, spread a
//     little; a job never runs twice for one due time; the workspace-wide
//     cap on runs at once;
//   - start.go    THE UNATTENDED START: the checks made at every run, the
//     principal it opens the session as, and the session it opens — the
//     one place a tile agent session starts with nobody connected;
//   - run.go      a run from its start to its end: the time limit, "needs
//     you", the outcome, the summary, the session closed into history, the
//     owner's one push;
//   - api.go      the routes (docs/protocol/agent-jobs.md);
//   - tools.go    the door's tools (schedule_propose, schedule_list,
//     schedule_remove; docs/agent-tools.md): an agent only proposes.
//
// Enabling, editing and running now are a person's own acts: a route only
// a person's own signed-in session reaches (personOwn, and the server's
// PersonOnly class) — never a tile's credential, a terminal's or an agent
// session's token, view-as, a person's workspace agent or the root token.
package agentjobs

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// Provider is the coding agent a run starts: xbin Agent (D342).
const Provider = acp.XbinAgentID

// HandsOff is the mode a run's session starts in: xbin Agent's "work
// without asking" (its AutoMode; what it opens in in a sandbox by the
// catalog, InSandbox) — named outright, so a run never asks, sandbox or
// not. Nobody is there to approve a step, and the sandbox bounds what it
// reaches (D312).
const HandsOff = "auto"

// A job's states.
const (
	StateProposed = "proposed" // an agent proposed it: it runs nothing until its person enables it
	StateOn       = "on"
	StateOff      = "off"
)

// A run's outcomes. Running and NeedsYou are a run that hasn't ended;
// Skipped is a due time whose checks failed — no session was started.
const (
	OutcomeRunning  = "running"
	OutcomeNeedsYou = "needs-you" // its agent asked the person something and waits
	OutcomeFinished = "finished"
	OutcomeFailed   = "failed"
	OutcomeStopped  = "stopped" // its time limit, or a person, stopped it
	OutcomeSkipped  = "skipped"
)

// What started a run.
const (
	TriggerSchedule = "schedule" // its due time
	TriggerMissed   = "missed"   // a due time that passed while xbind was down
	TriggerNow      = "now"      // a person's Run now
)

// Who made a job.
const (
	ByPerson   = "person"   // the person, in their own session
	ByAgent    = "agent"    // a tile agent session, through the door (schedule_propose)
	ByTerminal = "terminal" // a terminal's token (bx agent jobs add)
)

// When a job's person is told of a run (Job.Notify, D347).
const (
	// NotifyAlways: every run's end — what every job did before D347; a
	// job whose file names none is this.
	NotifyAlways = "always"
	// NotifyFailures: a run that failed or was stopped, one whose agent
	// asked them something (its end too, which replaces that), and what
	// its agent tells them itself with the door's notify_user — when the
	// job's condition is met. A run that finishes quietly tells nobody.
	// The default of a job made from D347 on.
	NotifyFailures = "failures"
)

// The limits (docs/agent-jobs.md).
const (
	MaxPerTile    = 8                // jobs a person has on one tile, whatever their state
	MinEvery      = 15 * time.Minute // the shortest gap between two due times
	DefaultLimit  = 30               // minutes a run may take, by default
	MaxLimit      = 120              // …at most
	MaxRunning    = 4                // runs at once in the workspace, by default
	MaxName       = 80               // bytes
	MaxPrompt     = 16 << 10         // bytes
	MaxSummary    = 4 << 10          // bytes of a run's summary kept
	MaxReason     = 600              // bytes of a reason kept
	keepRuns      = 20               // runs kept on a job, newest first
	skipsToOff    = 3                // skips in a row for the same reason switch a job off
	missedSpread  = 30 * time.Second // a missed run starts within this of xbind's start
	maxDeployment = 64
)

// Job is one scheduled job.
type Job struct {
	ID    string `json:"id"`
	Tile  string `json:"tile"`
	Owner string `json:"owner"` // the person's user id
	Name  string `json:"name"`
	// Cadence is a 5-field cron expression, @every <duration>, or one of
	// @hourly, @daily, @weekly, @monthly, @yearly; read in Timezone ("":
	// the zone xbind runs in).
	Cadence  string `json:"cadence"`
	Timezone string `json:"timezone,omitempty"`
	Prompt   string `json:"prompt"`
	// Model is the model the run's session starts on ("": the connector's
	// default for coding agents).
	Model string `json:"model,omitempty"`
	// Deployment is the deployment of the tile the run's session is bound
	// to ("": the one a session of the owner's opens on by default).
	Deployment string `json:"deployment,omitempty"`
	Limit      int    `json:"limitMinutes"` // a run's time limit, minutes
	// Notify is when the person is told of a run: NotifyAlways or
	// NotifyFailures ("" in a file from before D347: always — notifyMode).
	Notify     string    `json:"notify,omitempty"`
	State      string    `json:"state"`
	By         string    `json:"by"`                   // ByPerson, ByAgent, ByTerminal
	ProposedIn string    `json:"proposedIn,omitempty"` // the session an agent proposed it in
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	// Enabled is when it was last switched on: due times count from then.
	Enabled time.Time `json:"enabled,omitzero"`
	// Covered is the instant every due time up to which has been taken —
	// run or skipped. It is written before a run's session is opened, so
	// a restart never runs the same due time again.
	Covered time.Time `json:"covered,omitzero"`
	// Running is the run under way (nil: none).
	Running *Run `json:"running,omitempty"`
	// Runs are its last runs and skips, newest first.
	Runs []Run `json:"runs"`
	// Skips is how many due times in a row were skipped for the reason
	// SkipKey names; OffWhy, why xbind switched it off (three of them).
	Skips   int    `json:"skips,omitempty"`
	SkipKey string `json:"skipKey,omitempty"`
	OffWhy  string `json:"offWhy,omitempty"`
}

// Run is one run of a job, or one skipped due time.
type Run struct {
	ID      string    `json:"id"`
	Trigger string    `json:"trigger"`
	Due     time.Time `json:"due,omitzero"` // the due time it is for (zero: Run now)
	Start   time.Time `json:"start"`
	End     time.Time `json:"end,omitzero"`
	Outcome string    `json:"outcome"`
	Reason  string    `json:"reason,omitempty"`  // why it failed, stopped or was skipped, in words
	Summary string    `json:"summary,omitempty"` // the agent's last answer, capped
	Session string    `json:"session,omitempty"` // its session: live while it runs, then in history (same id)
	// NeedsYou: its agent asked the person and waited at some point.
	NeedsYou bool `json:"needsYou,omitempty"`
}

// clone is a deep copy of j (its runs and the running one).
func (j *Job) clone() *Job {
	c := *j
	c.Runs = append([]Run(nil), j.Runs...)
	if j.Running != nil {
		r := *j.Running
		c.Running = &r
	}
	return &c
}

// addRun puts r first in j's runs, keeping keepRuns.
func (j *Job) addRun(r Run) {
	j.Runs = append([]Run{r}, j.Runs...)
	if len(j.Runs) > keepRuns {
		j.Runs = j.Runs[:keepRuns]
	}
}

// Spec is what a person (or an agent's proposal) sends for a job.
type Spec struct {
	Name       string `json:"name"`
	Cadence    string `json:"cadence"`
	Timezone   string `json:"timezone"`
	Prompt     string `json:"prompt"`
	Model      string `json:"model"`
	Deployment string `json:"deployment"`
	Limit      int    `json:"limitMinutes"`
	Notify     string `json:"notify"` // NotifyAlways | NotifyFailures ("": a new job's default, failures)
}

// Edit is a change of a job: each present field replaces its value.
type Edit struct {
	Name       *string `json:"name"`
	Cadence    *string `json:"cadence"`
	Timezone   *string `json:"timezone"`
	Prompt     *string `json:"prompt"`
	Model      *string `json:"model"`
	Deployment *string `json:"deployment"`
	Limit      *int    `json:"limitMinutes"`
	Notify     *string `json:"notify"`
}

// errBad is a refusal of what was sent (400), in a sentence.
type errBad struct{ msg string }

func (e *errBad) Error() string { return e.msg }

func bad(format string, a ...any) error { return &errBad{msg: fmt.Sprintf(format, a...)} }

// IsBad reports a refusal of what was sent (the routes' 400).
func IsBad(err error) bool {
	var b *errBad
	return errors.As(err, &b)
}

var (
	deploymentRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	modelRE      = regexp.MustCompile(`^[\x21-\x7e]{1,200}$`)
)

// check validates s (after trimming) against the limits, with min the
// shortest gap a cadence may have; the default time limit fills in.
func (s *Spec) check(min time.Duration, loc *time.Location) error {
	s.Name, s.Cadence, s.Timezone = strings.TrimSpace(s.Name), strings.TrimSpace(s.Cadence), strings.TrimSpace(s.Timezone)
	s.Model, s.Deployment = strings.TrimSpace(s.Model), strings.TrimSpace(s.Deployment)
	s.Prompt = strings.TrimSpace(s.Prompt)
	switch {
	case s.Name == "":
		return bad("a job needs a name")
	case len(s.Name) > MaxName || strings.ContainsAny(s.Name, "\n\r\t"):
		return bad("a job's name is one line of at most %d bytes", MaxName)
	case !utf8.ValidString(s.Name) || !utf8.ValidString(s.Prompt):
		return bad("a job's name and prompt are UTF-8 text")
	case s.Prompt == "":
		return bad("a job needs a prompt: what its agent is asked at each run")
	case len(s.Prompt) > MaxPrompt:
		return bad("a job's prompt is at most %d KiB", MaxPrompt>>10)
	case s.Model != "" && !modelRE.MatchString(s.Model):
		return bad("model %q is no model id", clip(s.Model, 60))
	case s.Deployment != "" && (len(s.Deployment) > maxDeployment || !deploymentRE.MatchString(s.Deployment)):
		return bad("deployment %q is no deployment name (lowercase letters, digits and dashes)", clip(s.Deployment, 60))
	case s.Notify != "" && s.Notify != NotifyAlways && s.Notify != NotifyFailures:
		return bad("notify is always (every run's end) or failures (failures, and when its agent tells you), not %q", clip(s.Notify, 30))
	}
	if s.Limit == 0 {
		s.Limit = DefaultLimit
	}
	if s.Limit < 1 || s.Limit > MaxLimit {
		return bad("a run's time limit is 1 to %d minutes", MaxLimit)
	}
	_, err := ParseCadence(s.Cadence, s.Timezone, loc, min)
	return err
}

// apply sets e's present fields on s.
func (e Edit) apply(s *Spec) {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&s.Name, e.Name)
	set(&s.Cadence, e.Cadence)
	set(&s.Timezone, e.Timezone)
	set(&s.Prompt, e.Prompt)
	set(&s.Model, e.Model)
	set(&s.Deployment, e.Deployment)
	set(&s.Notify, e.Notify)
	if e.Limit != nil {
		s.Limit = *e.Limit
	}
}

// specOf is j's spec.
func specOf(j *Job) Spec {
	return Spec{Name: j.Name, Cadence: j.Cadence, Timezone: j.Timezone, Prompt: j.Prompt, Model: j.Model, Deployment: j.Deployment, Limit: j.Limit,
		Notify: j.Notify}
}

// setSpec puts s on j.
func setSpec(j *Job, s Spec) {
	j.Name, j.Cadence, j.Timezone, j.Prompt, j.Model, j.Deployment, j.Limit = s.Name, s.Cadence, s.Timezone, s.Prompt, s.Model, s.Deployment, s.Limit
	j.Notify = s.Notify
}

// notifyMode is when j's person is told of a run: its setting, or — a job
// from before D347, which names none — every run's end, as then.
func (j *Job) notifyMode() string {
	if j.Notify == "" {
		return NotifyAlways
	}
	return j.Notify
}

// clip is s at most n bytes, cut at a rune, with … when cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// firstLines is the first n lines of s (the proposal card's preview).
func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = append(lines[:n], "…")
	}
	return strings.Join(lines, "\n")
}
