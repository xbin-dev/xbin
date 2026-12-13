package boot

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/xbin-dev/xbin/internal/hostkernel"
)

// covers the host kernel state (docs/isolation.md, "Host kernel") — GET
// /runtime's host and GET /sandboxes' health.isolation carry hostKernel
// beside protections, whose shape is unchanged: the running release (what
// host.kernel says) and a reboot state of required, no or unknown, a
// required one with its reasons, an unknown one with why.
func TestRuntimeHostKernel(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	d := zsBoot(t, zsWorkspace(t))
	owner := "Bearer " + d.owner
	get := func(path string, into any) {
		t.Helper()
		code, body := d.do(t, "GET", path, owner)
		if code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, code, body)
		}
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatalf("GET %s: %v %s", path, err, body)
		}
	}
	type isolation struct {
		Kernel      string                     `json:"kernel"`
		Protections map[string]json.RawMessage `json:"protections"`
		HostKernel  *hostkernel.State          `json:"hostKernel"`
	}
	var rt struct {
		Host isolation `json:"host"`
	}
	get("/api/xbin/runtime", &rt)
	var sb struct {
		Health struct {
			Isolation isolation `json:"isolation"`
		} `json:"health"`
	}
	get("/api/xbin/sandboxes", &sb)
	for _, c := range []struct {
		where string
		iso   isolation
	}{{"GET /runtime host", rt.Host}, {"GET /sandboxes health.isolation", sb.Health.Isolation}} {
		hk := c.iso.HostKernel
		if hk == nil {
			t.Errorf("%s has no hostKernel", c.where)
			continue
		}
		if hk.Release != kernelRelease() {
			t.Errorf("%s: hostKernel.release %q, want the running %q", c.where, hk.Release, kernelRelease())
		}
		switch hk.Reboot {
		case hostkernel.RebootRequired:
			if len(hk.Reasons) == 0 {
				t.Errorf("%s: a reboot required with no reason: %+v", c.where, hk)
			}
		case hostkernel.RebootUnknown:
			if hk.Note == "" {
				t.Errorf("%s: unknown with no note: %+v", c.where, hk)
			}
		case hostkernel.RebootNo:
		default:
			t.Errorf("%s: hostKernel.reboot %q", c.where, hk.Reboot)
		}
		// the kernel's three answers and the operator's two settings (D307)
		for _, k := range []string{"seccomp", "landlock", "landlockAbi", "readGuardRequired", "wideSurface"} {
			if _, ok := c.iso.Protections[k]; !ok || len(c.iso.Protections) != 5 {
				t.Errorf("%s: protections %v, want seccomp, landlock, landlockAbi, readGuardRequired and wideSurface", c.where, c.iso.Protections)
				break
			}
		}
		t.Logf("%s: %+v", c.where, *hk)
	}
	if rt.Host.Kernel != kernelRelease() {
		t.Errorf("host.kernel %q, want %q", rt.Host.Kernel, kernelRelease())
	}
}
