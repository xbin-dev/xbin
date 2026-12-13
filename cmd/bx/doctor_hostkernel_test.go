package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// covers the host kernel line of bx doctor (docs/isolation.md, "Host
// kernel") — GET /runtime's host.hostKernel rendered in one line: a pending
// reboot is a warning naming what says so and never counts as a problem, no
// reboot pending a check, unknown a note with why; an older xbind (no key)
// or a caller who may not read /runtime gets no line.
func TestDoctorHostKernel(t *testing.T) {
	run := func(status int, runtime string) (line, end string) {
		t.Helper()
		f := newDLFake().on("GET /api/xbin/components", 200, `[]`)
		if runtime != "" {
			f.on("GET /api/xbin/runtime", status, runtime)
		}
		srv := httptest.NewServer(f)
		defer srv.Close()
		out, errOut, code := dlExec(t, t.TempDir(), []string{"XBIN_URL=" + srv.URL, "XBIN_TOKEN=dl-token"}, "doctor")
		lines := strings.Split(strings.TrimSpace(out), "\n")
		for _, l := range lines {
			if strings.Contains(l, "host kernel") {
				if line != "" {
					t.Errorf("two host kernel lines:\n%s", out)
				}
				line = l
			}
		}
		// how the run ends: its last line, its error, its exit status
		return line, fmt.Sprintf("%q, %q, exit %d", lines[len(lines)-1], strings.TrimSpace(errOut), code)
	}
	_, baseline := run(0, "")
	t.Logf("without the host kernel, doctor ends %s", baseline)
	for _, c := range []struct {
		name, runtime string
		status        int
		want          string // "" = no line
	}{
		{"reboot pending", `{"host":{"kernel":"6.8.0-45-generic","hostKernel":{"release":"6.8.0-45-generic","distro":"ubuntu","reboot":"required","reasons":[
			{"kind":"reboot-required","path":"/run/reboot-required","packages":["linux-image-6.8.0-90-generic","libc6"],"kernel":true},
			{"kind":"newer-kernel","path":"/lib/modules/6.8.0-90-generic","release":"6.8.0-90-generic"}]}}}`, 200,
			"  ! host kernel 6.8.0-45-generic: reboot pending: /run/reboot-required exists (linux-image-6.8.0-90-generic, libc6); kernel 6.8.0-90-generic is installed (/lib/modules/6.8.0-90-generic)"},
		{"modules gone", `{"host":{"hostKernel":{"release":"6.12.9-arch1-1","reboot":"required","reasons":[
			{"kind":"modules-gone","path":"/usr/lib/modules/6.12.9-arch1-1"}]}}}`, 200,
			"  ! host kernel 6.12.9-arch1-1: reboot pending: the running kernel's modules directory /usr/lib/modules/6.12.9-arch1-1 is gone (upgraded in place)"},
		{"no reboot pending", `{"host":{"hostKernel":{"release":"7.2.15-arch1-1","reboot":"no"}}}`, 200,
			"  ✓ host kernel 7.2.15-arch1-1: no reboot pending (no newer kernel of its kind installed; updates not yet installed aren't checked)"},
		{"unknown", `{"host":{"hostKernel":{"release":"6.8.0-45-generic","reboot":"unknown","note":"xbind runs in a container (docker): the kernel files here are its image's, not the host's"}}}`, 200,
			"  · host kernel 6.8.0-45-generic: reboot state unknown: xbind runs in a container (docker): the kernel files here are its image's, not the host's"},
		{"an older xbind", `{"host":{"kernel":"6.8.0-45-generic","protections":{"seccomp":true,"landlock":true,"landlockAbi":5}}}`, 200, ""},
		{"not an admin", `admin only`, 403, ""},
	} {
		line, end := run(c.status, c.runtime)
		if line != c.want {
			t.Errorf("%s: the host kernel line\n %q\nwant\n %q", c.name, line, c.want)
		}
		if end != baseline {
			t.Errorf("%s: doctor ends %s, without the host kernel %s: the line changed the problem count", c.name, end, baseline)
		}
	}
}
