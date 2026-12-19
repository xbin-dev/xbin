package sandbox

// holdsteps_linux.go — how far a hold's init got. As it starts, the init
// reports each step on its socket: a fixed name, one small message each,
// never a path, a key or anything read from the volume. xbind keeps them
// (StartHoldWith), and a start that is not answered within holdWait says
// where it stopped and what it was waiting on, with when each step was
// reached — so a start that hangs names the step to look at. A request
// to a running hold is taken with one message the same way ("took"): one
// that is not answered says whether the init took it at all.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// holdStepPrefix marks a step message; an answer starts with its id.
const holdStepPrefix = "s "

// The steps of a hold's start, in order (a stack's: an overlay hold of
// its own reports "started" and then answers).
const (
	holdStepStarted   = "started"   // the init runs
	holdStepRoot      = "root"      // its own root, /proc, the overlays' directory
	holdStepFuse      = "fuse"      // the volume's FUSE mount, made on its /dev/fuse
	holdStepPivot     = "pivot"     // it left the host's tree
	holdStepGocryptfs = "gocryptfs" // gocryptfs started on the mount
	holdStepVolume    = "volume"    // gocryptfs serves the volume
	holdStepOverlay   = "overlay"   // one of the spec's overlays is mounted
	holdStepTook      = "took"      // a running hold took request <id>
)

var holdStepOrder = []string{holdStepStarted, holdStepRoot, holdStepFuse, holdStepPivot, holdStepGocryptfs, holdStepVolume, holdStepOverlay}

// holdStepWords is what each step is called in an error a person may read.
var holdStepWords = map[string]string{
	holdStepStarted:   "its init runs",
	holdStepRoot:      "its own root is made",
	holdStepFuse:      "the volume's FUSE mount is made",
	holdStepPivot:     "it has left the host's tree",
	holdStepGocryptfs: "gocryptfs is started",
	holdStepVolume:    "gocryptfs serves the volume",
	holdStepOverlay:   "an overlay is mounted",
}

// testHoldStall, in tests: the init stops right after reporting this step
// (Spec.Stall), until it is killed — a start that hangs there. Once xbind
// has that step it waits testHoldStallWait more and no longer: the start
// up to the step keeps the whole of holdWait, so the test waits on the
// step being reached and never on a budget a busy machine may miss.
var (
	testHoldStall     string
	testHoldStallWait = 200 * time.Millisecond
)

// holdStep reports step name to xbind: one message on the hold's socket.
func holdStep(s *Spec, name string) {
	_ = unix.Sendmsg(s.HoldFD, []byte(holdStepPrefix+name), nil, nil, 0)
	if s.Stall != "" && s.Stall == name {
		for {
			time.Sleep(time.Hour) // (a sleeping timer: the runtime sees no deadlock)
		}
	}
}

// holdStepOf is the step a message reports ("" ok false: an answer).
func holdStepOf(msg string) (string, bool) {
	return strings.CutPrefix(msg, holdStepPrefix)
}

// holdTrail is the steps a start reported, with when.
type holdTrail struct {
	start time.Time
	ns    time.Duration // the namespaces' setup (mapThenWait), before the init could report
	steps []string
	at    []time.Duration
	n     int // overlays mounted
}

func (t *holdTrail) note(step string) {
	if _, known := holdStepWords[step]; !known {
		return // only the fixed names are ever said
	}
	if step == holdStepOverlay {
		t.n++
	}
	t.steps = append(t.steps, step)
	t.at = append(t.at, time.Since(t.start))
}

func secs(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', 2, 64) + "s" }

// next is the step after the last one reported, in words (stack: the hold
// of a volume; a hold of one overlay reports "started" and then answers).
func (t *holdTrail) next(overlays int, stack bool) string {
	if len(t.steps) == 0 {
		return "its init to run"
	}
	last := t.steps[len(t.steps)-1]
	switch {
	case !stack:
		return "its overlay to be mounted"
	case last == holdStepOverlay && t.n < overlays, last == holdStepVolume && overlays > 0:
		return "overlay " + strconv.Itoa(t.n+1) + " of " + strconv.Itoa(overlays) + " to be mounted"
	case last == holdStepOverlay, last == holdStepVolume:
		return "its answer"
	}
	for i, s := range holdStepOrder {
		if s == last && i+1 < len(holdStepOrder) {
			return holdStepWords[holdStepOrder[i+1]]
		}
	}
	return "its answer"
}

// words says where a start that was not answered within waited stopped:
// "its start stopped at ‹step› after ‹t›, waiting on ‹next› for ‹t›
// (‹step› ‹t›, …)" — every time since the start.
func (t *holdTrail) words(overlays int, stack bool) string {
	total := time.Since(t.start)
	if len(t.steps) == 0 {
		return fmt.Sprintf("its init reported no step in %s (its namespaces were set up in %s)", secs(total), secs(t.ns))
	}
	last := len(t.steps) - 1
	done := make([]string, 0, len(t.steps))
	for i, s := range t.steps {
		done = append(done, holdStepWords[s]+" "+secs(t.at[i]))
	}
	return fmt.Sprintf("its start stopped at %q after %s, waiting on %q for %s (namespaces %s, %s)",
		holdStepWords[t.steps[last]], secs(t.at[last]), t.next(overlays, stack), secs(total-t.at[last]), secs(t.ns), strings.Join(done, ", "))
}
