package server

import (
	"strings"
	"testing"
)

// What a person's agent is told of a backend whose start is tried again: that
// it crashes, where nothing serves; not where the version before it does, and
// only its files can't be mounted for the moment.
func TestBackendWordsOfARetry(t *testing.T) {
	retry := &TileStartRetry{Attempt: 3, Of: 3, At: "2026-12-30T10:00:00Z"}
	fails := TileBackendRow{State: "failed", Error: "it never listened", Retry: retry}
	backendWords(&fails, "enabled")
	if fails.Flag != "retrying" || !strings.HasPrefix(fails.Words, "crashing on start: it never listened") {
		t.Errorf("one that fails: %q %q", fails.Flag, fails.Words)
	}
	waits := TileBackendRow{State: "healthy", Error: "component apps/x is held: …", Retry: retry}
	backendWords(&waits, "enabled")
	if waits.Flag != "" || !strings.HasPrefix(waits.Words, "healthy, ") || !strings.Contains(waits.Words, waits.Error) || !strings.Contains(waits.Words, retry.At) {
		t.Errorf("one that waits for its files: %q %q", waits.Flag, waits.Words)
	}
	down := TileBackendRow{State: "idle", Error: waits.Error, Retry: retry}
	backendWords(&down, "enabled")
	if down.Flag != "" || !strings.HasPrefix(down.Words, "not running, though it is to stay up: component apps/x is held") || !strings.Contains(down.Words, retry.At) {
		t.Errorf("one that is to stay up and waits: %q %q", down.Flag, down.Words)
	}
}
