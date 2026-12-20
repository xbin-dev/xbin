package confine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stopOnceStarted runs sh -c 'touch <marker>; exec sleep 60' and ends it
// by its context once the marker is there — the tool is running, whatever
// the machine's load — answering the run's error.
func stopOnceStarted(t *testing.T, c Cmd, marker string) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Run(ctx, c)
		done <- err
	}()
	deadline := time.Now().Add(time.Minute)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the run ended before its tool wrote its marker: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the tool never wrote its marker")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	return <-done
}

// A run that runs out of time says how far it got, with when: a direct
// run's tool had started.
func TestTimeoutSaysItsTrailDirect(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "started")
	err := stopOnceStarted(t, Cmd{Argv: []string{"sh", "-c", "touch " + marker + "; exec sleep 60"}, Timeout: time.Hour}, marker)
	if err == nil || !strings.Contains(err.Error(), "timed out after") || !strings.Contains(err.Error(), "(the tool started ") ||
		!strings.Contains(err.Error(), "the tool ended ") || !strings.Contains(err.Error(), "; nothing more in ") {
		t.Fatalf("a direct run stopped while its tool ran: %v", err)
	}
}

// The trail's sentence: each step with when it was reached, once, then
// how long nothing more happened.
func TestTrailWords(t *testing.T) {
	tr := &trail{start: time.Now().Add(-3 * time.Second)}
	if w := tr.words(); !strings.HasPrefix(w, "nothing reached in 3.") {
		t.Errorf("no step: %q", w)
	}
	tr.steps, tr.at = []string{stepLaunched, stepStarted, stepMapped}, []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 500 * time.Millisecond}
	tr.note(stepMapped) // reached already: kept as it was
	w := tr.words()
	if !strings.HasPrefix(w, "the sandbox launched 0.01s, its init started 0.02s, its namespaces set up 0.50s; nothing more in 2.") {
		t.Errorf("three steps: %q", w)
	}
	if _, ok := tr.reached(stepTool); ok {
		t.Error("a step not reached reads as reached")
	}
}
