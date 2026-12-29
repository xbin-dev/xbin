package runner

import (
	"slices"
	"testing"

	"github.com/xbin-dev/xbin/internal/events"
)

// What is asked to go out before a tile's failure does so right before the
// next one of that deployment, once.
func TestBeforeError(t *testing.T) {
	hub := events.NewHub()
	ch, cancel := hub.Subscribe(nil)
	defer cancel()
	r := &Runner{Hub: hub}
	say := func(what string) func() { return func() { hub.Publish(events.Event{Type: what}) } }
	r.BeforeError("apps/a", "main", say("one"))
	r.BeforeError("apps/a", "main", say("two"))
	r.BeforeError("apps/a", "dev", say("dev"))
	r.BeforeError("apps/b", "main", say("b"))
	r.BeforeError("apps/a", "main", say("never"))()
	r.emit("apps/a", "main", "build-start", "")
	r.emit("apps/a", "main", "build-error", "x")
	r.emit("apps/a", "main", "build-error", "x")
	r.emit("apps/a", "dev", "build-error", "x")
	var got []string
	for len(ch) > 0 {
		got = append(got, (<-ch).Type)
	}
	if want := []string{"build-start", "one", "two", "build-error", "build-error", "dev", "deployments"}; !slices.Equal(got, want) {
		t.Errorf("published %q, want %q", got, want)
	}
	if len(r.leads) != 1 {
		t.Errorf("kept %d", len(r.leads))
	}
}
