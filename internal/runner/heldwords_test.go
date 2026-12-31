package runner

import "testing"

// A deployment that isn't the primary and may not run says why, as the primary
// does: "is not enabled" said nothing to who has to reset its data again.
func TestAHeldDeploymentSaysWhy(t *testing.T) {
	r := &Runner{}
	r.Primary = func(string) string { return "main" }
	r.HoldReason = func(string) string { return "is held: the primary's reason" }
	r.HoldReasonDeployment = func(tile, dep string) string { return "is held: reset of " + tile + " for " + dep + " failed" }
	for dep, want := range map[string]string{"main": "component apps/x is held: the primary's reason", "dev": "component apps/x is held: reset of apps/x for dev failed"} {
		if got := r.notRunning("apps/x", dep).Error(); got != want {
			t.Errorf("%s: %q, want %q", dep, got, want)
		}
	}
	r.HoldReasonDeployment = nil
	if got := r.notRunning("apps/x", "dev").Error(); got != "component apps/x is not enabled" {
		t.Errorf("without the hook: %q", got)
	}
}
