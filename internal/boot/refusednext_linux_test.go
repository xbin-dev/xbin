package boot

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/broker"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/users"
)

// Tiles whose backends use what the next release refuses them: one alert for
// all of them, to an administrator, in the shell too, and to nobody else; each
// by name in GET /runtime; neither while there is none.
func TestRefusedNextIsToldToAdmins(t *testing.T) {
	d := zsBoot(t, zsWorkspace(t))
	if _, err := d.st.Users.Upsert(users.User{ID: "ana", Role: users.RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	owner, ana := "Bearer "+d.owner, "Cookie: xbin_session="+d.st.Auth.NewSession("ana", "127.0.0.1")
	var read struct {
		Alerts      []struct{ Level, Kind, Tile, Message, Dismiss string }
		RefusedNext map[string][]string
	}
	alerts := func(cred string) (told []string) {
		t.Helper()
		code, b := d.do(t, "GET", "/api/xbin/alerts", cred)
		if err := json.Unmarshal(b, &read); code != 200 || err != nil {
			t.Fatalf("GET /alerts: %d %s", code, b)
		}
		for _, a := range read.Alerts {
			if a.Kind == "refused-next" {
				told = append(told, a.Level+": "+a.Message+a.Tile+a.Dismiss)
			}
		}
		return told
	}
	named := func() string {
		t.Helper()
		read.RefusedNext = nil
		code, b := d.do(t, "GET", "/api/xbin/runtime", owner)
		if err := json.Unmarshal(b, &read); code != 200 || err != nil {
			t.Fatalf("GET /runtime: %d %s", code, b)
		}
		return fmt.Sprint(read.RefusedNext)
	}
	if got, all := alerts(owner), named(); len(got) != 0 || all != "map[]" {
		t.Errorf("nothing runs in a sandbox yet: an admin is told %q, GET /runtime names %s", got, all)
	}

	var params [120]byte // struct io_uring_params
	ring, _, e := unix.Syscall(unix.SYS_IO_URING_SETUP, 8, uintptr(unsafe.Pointer(&params)), 0)
	if e != 0 {
		t.Skipf("no io_uring here: %v", e)
	}
	defer unix.Close(int(ring))
	for _, tile := range []string{"apps/zsnode", "apps/zsbroken"} { // this process for both
		defer d.st.Run.Sandboxes.Add(sbx.Entry{ID: tile, Kind: sbx.Backend, Tile: tile, Mode: sbx.Namespace, PID: os.Getpid()})()
	}
	d.st.Run.RefusedNext(0) // the slow tick's look
	const want = "warn: apps/zsbroken and 1 more use what a backend may no longer have from the next release on: io_uring. What to do: /docs/changes/2026-12-30-kernel-interfaces.md"
	if got := alerts(owner); len(got) != 1 || got[0] != want {
		t.Errorf("an admin is told\n%q, want\n%q", got, want)
	}
	if got := alerts(ana); len(got) != 0 {
		t.Errorf("a person who is no admin is told %q", got)
	}
	if got := d.st.Broker.AdminShellAlerts(); !slices.ContainsFunc(got, func(a broker.Alert) bool { return a.Kind == "refused-next" }) {
		t.Errorf("the shell an admin drives isn't told: %+v", got)
	}
	if got := named(); got != "map[apps/zsbroken:[io_uring] apps/zsnode:[io_uring]]" {
		t.Errorf("GET /runtime names %s", got)
	}
	const one = "apps/x uses what a backend may no longer have from the next release on: io_uring, user namespaces. What to do: /docs/changes/2026-12-30-kernel-interfaces.md"
	if got := refusedNextMessage(map[string][]string{"apps/x": {"io_uring", "user namespaces"}}); got != one {
		t.Errorf("of one tile: %q", got)
	}
}
