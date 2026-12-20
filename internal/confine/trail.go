package confine

// trail.go — how far a confined run got, with when. A run's steps from
// xbind's side — the sandbox launched, its init started, its namespaces
// set up, the relay up, the init's exec of the tool (sandbox.Spec.
// WatchEntry), the tool's first output — are noted as they happen, and a
// run that runs out of time says where it was (the house's way, as the
// encrypted home's hold says it: sandbox/holdsteps_linux.go), so a timeout
// on a busy machine names the step the time went into.

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

// The steps, in order.
const (
	stepLaunched = "launched" // the sandbox's spec written, its init's command made
	stepStarted  = "started"  // its init started
	stepMapped   = "mapped"   // its namespaces set up (the uid maps written)
	stepRelay    = "relay"    // its relay serves the network it was given
	stepTool     = "tool"     // its init exec'd the tool: the sandbox is up
	stepOutput   = "output"   // the tool's first output
	stepDirect   = "direct"   // (isolation off) the tool started
	stepEnded    = "ended"    // the tool ended (or the init, before it)
)

// stepWords is what each step is called in an error.
var stepWords = map[string]string{
	stepLaunched: "the sandbox launched",
	stepStarted:  "its init started",
	stepMapped:   "its namespaces set up",
	stepRelay:    "its network's relay up",
	stepTool:     "the tool started in it",
	stepOutput:   "the tool's first output",
	stepDirect:   "the tool started",
	stepEnded:    "the tool ended",
}

// trail is one run's steps, with when (since the run began).
type trail struct {
	start time.Time
	mu    sync.Mutex
	steps []string
	at    []time.Duration
}

func newTrail() *trail { return &trail{start: time.Now()} }

// note records step, once: the first time it is reached.
func (t *trail) note(step string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.steps {
		if s == step {
			return
		}
	}
	t.steps = append(t.steps, step)
	t.at = append(t.at, time.Since(t.start))
}

// reached is when step was reached, ok false while it isn't.
func (t *trail) reached(step string) (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, s := range t.steps {
		if s == step {
			return t.at[i], true
		}
	}
	return 0, false
}

func secs(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', 2, 64) + "s" }

// words is the trail in a sentence's tail: "‹step› ‹t›, …; nothing more in
// ‹t›" — every time since the run began, then how long it has been since
// the last step.
func (t *trail) words() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	total := time.Since(t.start)
	if len(t.steps) == 0 {
		return "nothing reached in " + secs(total)
	}
	done := make([]string, 0, len(t.steps))
	for i, s := range t.steps {
		done = append(done, stepWords[s]+" "+secs(t.at[i]))
	}
	return strings.Join(done, ", ") + "; nothing more in " + secs(total-t.at[len(t.at)-1])
}

// firstWrite is w, noting step at its first write.
type firstWrite struct {
	w    interface{ Write([]byte) (int, error) }
	t    *trail
	step string
}

func (f *firstWrite) Write(p []byte) (int, error) {
	if len(p) > 0 {
		f.t.note(f.step)
	}
	return f.w.Write(p)
}
