package broker

import (
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
)

// The admins' alert while a directory is pending (fifth review F2/F3): which,
// why, since when, and what it means; none when nothing is.
func TestPendingAlert(t *testing.T) {
	if _, ok := pendingAlert(nil); ok {
		t.Fatal("an alert with nothing pending")
	}
	since := time.Date(2026, 11, 28, 5, 0, 0, 0, time.UTC)
	a, ok := pendingAlert([]registry.Pending{
		{Path: "apps/disk", Why: "it could not be listed (input/output error)", Since: since, Unread: true},
		{Path: "apps/other", Why: "its directory could not be opened (too many open files)", Since: since},
	})
	if !ok || a.Kind != "tile-name" {
		t.Fatalf("%+v", a)
	}
	for _, want := range []string{"apps/disk since 2026-11-28T05:00:00Z: it could not be listed (input/output error)", "apps/other",
		"kept as the last scan read them, or not yet read", "registered then as tiles that were there before"} {
		if !strings.Contains(a.Message, want) {
			t.Errorf("the alert lacks %q: %s", want, a.Message)
		}
	}
	// unread counted over all marks, five listed (sixth review, nit)
	var many []registry.Pending
	for _, d := range []string{"a", "b", "c", "d", "e", "f"} {
		many = append(many, registry.Pending{Path: "apps/" + d, Why: "EIO", Since: since, Unread: d == "f"})
	}
	if a, _ := pendingAlert(many); !strings.Contains(a.Message, "and 1 more") || strings.Contains(a.Message, "apps/f") ||
		!strings.Contains(a.Message, "registered then as tiles that were there before") {
		t.Errorf("six marks, the sixth unread: %s", a.Message)
	}
	// GET /tile-names lists them (none here)
	b, _ := keysFixture(t)
	w := call(t, b.apiTileNames, auth.Principal{Owner: true}, "GET", "/tile-names", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"pending":[]`) {
		t.Errorf("GET /tile-names: %d %s", w.Code, w.Body.String())
	}
}
