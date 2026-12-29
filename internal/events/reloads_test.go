package events

import (
	"slices"
	"testing"
)

func names(es []Event) (out []string) {
	for _, e := range es {
		out = append(out, e.Type+" "+e.Component)
	}
	return out
}

// Who comes back with the mark of the last reload it had gets those since,
// each tile's last once, in their order; nothing for a tile that didn't
// reload, nothing at its first time, nothing for another xbind's mark.
func TestMissedReloads(t *testing.T) {
	h := NewHub()
	since := func(filter Filter, mark string) (missed []string, now string) {
		es, now, _, cancel := h.SubscribeSince(filter, mark)
		cancel()
		return names(es), now
	}
	reload := func(tile string) { h.Publish(Event{Type: "reload", Component: tile}) }
	reload("apps/before")
	none, first := since(nil, "")
	if none != nil {
		t.Fatalf("its first time it missed %q", none)
	}
	_, _, ch, cancel := h.SubscribeSince(nil, "")
	reload("apps/a")
	reload("apps/b")
	h.Publish(Event{Type: "build-ok", Component: "apps/b"})
	had := <-ch // apps/a, and then its network is gone
	cancel()
	reload("apps/c")
	reload("apps/a")
	reload("apps/a")
	h.Publish(Event{Type: "reload", Component: "xbin/sealed", Data: 1}) // one person's answer
	h.Publish(Event{Type: "deployments", Component: "apps/d", Data: map[string]string{"op": "reload", "deployment": "dev"}})
	h.Publish(Event{Type: "deployments", Component: "apps/d", Data: map[string]string{"op": "record"}})
	missed, now := since(nil, had.Mark)
	if want := []string{"reload apps/b", "reload apps/c", "reload apps/a", "deployments apps/d"}; !slices.Equal(missed, want) {
		t.Errorf("it missed %q, want %q", missed, want)
	}
	if again, _ := since(nil, now); again != nil {
		t.Errorf("missed %q since just now", again)
	}
	if missed, _ := since(func(e Event) bool { return e.Type != "deployments" }, first); !slices.Equal(missed, []string{"reload apps/b", "reload apps/c", "reload apps/a"}) {
		t.Errorf("one who may not hear of it missed %q", missed)
	}
	other := NewHub()
	other.Publish(Event{Type: "reload", Component: "apps/x"})
	for _, mark := range []string{first, h.reloads.mark(0), "x", ".", h.reloads.hub, h.reloads.hub + ".x"} {
		es, _, _, cancel := other.SubscribeSince(nil, mark)
		cancel()
		if es != nil {
			t.Errorf("mark %q: missed %q", mark, names(es))
		}
	}
}

// Fifty tiles that go live at once leave a page that reads late far behind,
// and it stays; one that reads nothing any more is let go of.
func TestSubscriberMayBeFarBehind(t *testing.T) {
	h := NewHub()
	ch, cancel := h.Subscribe(nil)
	defer cancel()
	for range 50 {
		for _, typ := range []string{"hold", "build-start", "backend-starting", "build-ok", "reload", "hold", "status"} {
			h.Publish(Event{Type: typ, Component: "apps/x"})
		}
	}
	for i := range 350 {
		if _, ok := <-ch; !ok {
			t.Fatalf("let go of after %d events", i)
		}
	}
	for range buffer + 1 {
		h.Publish(Event{Type: "log"})
	}
	n := 0
	for range ch {
		n++
	}
	if n != buffer {
		t.Errorf("it got %d events before it was let go of", n)
	}
}
