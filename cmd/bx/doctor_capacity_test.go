package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/resenc"
)

// covers bx doctor's lines on the server's figures (GET /capacity): each
// that is near its end is a problem of its own, with the numbers, the time
// and what to do; one that was in the last thirty days is said the same way
// and is none; the others are one line. An older xbind, or a caller who may
// not read them, gets none.
func TestDoctorCapacity(t *testing.T) {
	run := func(status int, body string) (lines []string, problems string) {
		t.Helper()
		f := newDLFake().on("GET /api/xbin/components", 200, `[]`)
		if body != "" {
			f.on("GET /api/xbin/capacity", status, body)
		}
		srv := httptest.NewServer(f)
		defer srv.Close()
		out, errOut, _ := dlExec(t, t.TempDir(), []string{"XBIN_URL=" + srv.URL, "XBIN_TOKEN=dl-token"}, "doctor")
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, "capacity") {
				lines = append(lines, l)
			}
		}
		return lines, strings.TrimSpace(errOut)
	}
	_, none := run(0, "")

	quiet := `{"at":1767110400,"since":1766000000,
		"people":{"now":3,"today":{"high":5,"at":1767100000},"days30":{"high":12,"at":1766700000},"limit":128,"capsHit":{"today":0,"days30":0}},
		"backends":{"now":14,"today":{"high":15,"at":1767100000},"days30":{"high":22,"at":1766700000}},
		"volumes":{"now":40,"today":{"high":40,"at":1767100000},"days30":{"high":44,"at":1766700000}},
		"fuseMounts":{"now":42,"today":{"high":42,"at":1767100000},"days30":{"high":46,"at":1766700000},"limit":20000},
		"requests":{"now":120,"today":{"high":400,"at":1767100000},"days30":{"high":900,"at":1766700000}},
		"memory":{"now":1288490189,"today":{"high":1500000000,"at":1767100000},"days30":{"high":2040109466,"at":1766700000},"limit":8375186227,"inUse":5000000000}}`
	lines, problems := run(200, quiet)
	want := "  ✓ capacity: people's instances 3 (most 12) of 128, backends 14 (most 22), encrypted volumes 40 (most 44), FUSE mounts 42 (most 46) of 20000, requests a minute 120 (most 900), backends' memory 1.2 GiB (most 1.9 GiB) of 7.8 GiB"
	if len(lines) != 1 || lines[0] != want {
		t.Errorf("nothing near:\n got %q\nwant %q", lines, want)
	}
	if problems != none {
		t.Errorf("nothing near ends %q, without the figures %q", problems, none)
	}

	near := `{"at":1767110400,
		"people":{"now":118,"today":{"high":126,"at":1767100000},"days30":{"high":126,"at":1767100000},"limit":128,"capsHit":{"today":3,"days30":17,"at":1767100500}},
		"backends":{"now":14,"today":{"high":15,"at":1767100000},"days30":{"high":22,"at":1766700000}},
		"volumes":{"now":930,"today":{"high":967,"at":1767100000},"days30":{"high":967,"at":1767100000}},
		"fuseMounts":{"now":934,"today":{"high":971,"at":1767100000},"days30":{"high":971,"at":1767100000},"limit":1000},
		"requests":{"now":0,"today":{"high":0},"days30":{"high":0}},
		"memory":{"now":7000000000,"today":{"high":7100000000,"at":1767100000},"days30":{"high":7100000000,"at":1767100000},"limit":8375186227,"inUse":8000000000}}`
	lines, problems = run(200, near)
	if len(lines) != 4 {
		t.Fatalf("three near their ends: %d lines\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i, wants := range [][]string{
		{"  ✗ capacity: people's instances 118 (most 126, 2025-12-30 13:06 UTC; no room 17×) of 128", "bx partition limits"},
		{"  ✗ capacity: FUSE mounts 934 (most 971, 2025-12-30 13:06 UTC) of 1000", "mount_max = 20000", resenc.FuseConf},
		{"  ✗ capacity: backends' memory 6.5 GiB (most 6.6 GiB, 2025-12-30 13:06 UTC) of 7.8 GiB"},
		{"  ✓ capacity: backends 14 (most 22), encrypted volumes 930 (most 967), requests a minute 0"},
	} {
		for _, w := range wants {
			if !strings.Contains(lines[i], w) {
				t.Errorf("line %d lacks %q:\n%s", i, w, lines[i])
			}
		}
	}
	if problems == none {
		t.Errorf("three near their ends count as no problem: %q", problems)
	}

	// five days ago: said, but nothing is wrong now, nor can anybody do
	// anything that ends it before the month does
	past := strings.NewReplacer(`"high":46,"at":1766700000},"limit":20000`, `"high":810,"at":1766700000},"limit":1000`,
		`"capsHit":{"today":0,"days30":0}`, `"capsHit":{"today":0,"days30":5,"at":1766700000}`).Replace(quiet)
	lines, problems = run(200, past)
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "  ! capacity: FUSE mounts 42 (most 810, 2025-12-25 22:00 UTC) of 1000: ") || !strings.Contains(lines[0], "mount_max = 20000") ||
		!strings.HasPrefix(lines[1], "  ✓ capacity: people's instances 3 (most 12; no room 5×) of 128, backends 14") {
		t.Errorf("near its end five days ago:\n%s", strings.Join(lines, "\n"))
	}
	if problems != none {
		t.Errorf("near its end five days ago ends %q, without the figures %q", problems, none)
	}

	for _, c := range []struct {
		who    string
		status int
	}{{"an older xbind", 404}, {"not an admin", 403}} {
		if lines, end := run(c.status, "no"); len(lines) != 0 || end != none {
			t.Errorf("%s: %q, ends %q, want nothing and %q", c.who, lines, end, none)
		}
	}
}
