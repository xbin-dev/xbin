package push

import (
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// covers D396 — push off while a phone is registered is one alert for the
// workspace's admins, in words with no number and no name (a person's
// dismissal holds while they stay the same): none while nothing is
// registered, none once push is on, back when it is turned off (the
// registrations stay), gone with the last registration, and never where the
// environment sets the relay.
func TestPushOffAdminAlert(t *testing.T) {
	r := adminRig(t)
	one := func(when string) AdminAlert {
		t.Helper()
		a := r.s.AdminAlerts()
		if len(a) != 1 || a[0].Kind != AlertOff || a[0].Level != "warn" {
			t.Fatalf("%s: %+v, want one %s warning", when, a, AlertOff)
		}
		return a[0]
	}
	none := func(s *Service, when string) {
		t.Helper()
		if a := s.AdminAlerts(); len(a) != 0 {
			t.Fatalf("%s: %+v, want none", when, a)
		}
	}
	none(r.s, "off, nothing registered")
	r.register(alice, "phone", "handle-phone")
	a := one("off, a phone registered")
	if a.Message != "Phone notifications are off for this workspace, so the phones registered here get none. Turn them on at /xbin/devices, under Phone notifications." {
		t.Errorf("its words: %q", a.Message)
	}
	if strings.ContainsAny(a.Message, "0123456789") || strings.Contains(a.Message, "alice") {
		t.Errorf("its words carry a number or a name: %q", a.Message)
	}
	r.register(bob, "tablet", "handle-tablet")
	if b := one("off, two phones"); b.Message != a.Message {
		t.Errorf("a second phone changed the words (a dismissal would not hold): %q", b.Message)
	}
	if code, out, _ := r.call(owner, "PUT", "/push/config", map[string]any{"relay": r.relay.srv.URL}); code != 200 || out["enabled"] != true {
		t.Fatalf("turn on: %d %v", code, out)
	}
	none(r.s, "on")
	if code, _, _ := r.call(owner, "DELETE", "/push/config", nil); code != 204 {
		t.Fatalf("turn off: %d", code)
	}
	one("turned off, the registrations kept")
	for p, dev := range map[*auth.Principal]string{&alice: "phone", &bob: "tablet"} {
		if code, _, _ := r.call(*p, "DELETE", "/devices/push/"+dev, nil); code != 204 {
			t.Fatalf("unregister %s: %d", dev, code)
		}
	}
	none(r.s, "off, the last registration gone")

	// the environment sets the relay: push is on there, and nothing turns it off
	e := newRig(t, nil)
	e.register(alice, "phone", "handle-phone")
	none(e.s, "the environment's relay")
}
