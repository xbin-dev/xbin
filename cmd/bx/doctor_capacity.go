package main

// doctor_capacity.go: bx doctor's lines on how near the server is to its
// ends (GET /api/xbin/capacity, docs/protocol/runtime.md §The server's
// figures). A figure at 80 % of its limit now is a problem, with what can be
// done about it. One that was there in the last thirty days is a warning that
// doesn't count: it may be long over, and nobody could end it before the
// month does. All the others are one line. Admin credentials only; nothing is
// printed against an xbind without the route.

import (
	"fmt"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/resenc"
)

// serverFigure is one of the route's figures.
type serverFigure struct {
	Now    int64 `json:"now"`
	Days30 struct {
		High int64 `json:"high"`
		At   int64 `json:"at"`
	} `json:"days30"`
	Limit   int64 `json:"limit"`
	CapsHit struct {
		Days30 int64 `json:"days30"`
	} `json:"capsHit"` // people's alone
}

func doctorCapacity(warn, ok func(string, ...any)) {
	var figs struct {
		People, Backends, Volumes, FuseMounts, Requests, Memory serverFigure
	}
	if apiJSON("GET", "/api/xbin/capacity", nil, &figs) != nil {
		return // an xbind without it, or no admin credentials
	}
	count := func(n int64) string { return fmt.Sprint(n) }
	var fine []string
	for _, l := range []struct {
		name   string
		f      serverFigure
		num    func(int64) string
		advice string
	}{
		{"people's instances", figs.People, count, "past it a start is refused or ends somebody's quiet instance; bx partition limits --max-running <n> sets another number, 0 leaves it to the server's memory"},
		{"backends", figs.Backends, count, ""},
		{"encrypted volumes", figs.Volumes, count, ""},
		{"FUSE mounts", figs.FuseMounts, count, mountAdvice(figs.FuseMounts.Limit)},
		{"requests a minute", figs.Requests, count, ""},
		{"backends' memory", figs.Memory, homeSize, "more memory, or fewer and smaller backends at once (bx limits)"},
	} {
		near := func(n int64) bool { return l.f.Limit > 0 && n*100 >= 80*l.f.Limit }
		switch {
		case near(l.f.Now):
			warn("capacity: %s %s: %s", l.name, l.f.words(l.num, true), l.advice)
		case near(l.f.Days30.High):
			fmt.Printf("  ! capacity: %s %s: %s\n", l.name, l.f.words(l.num, true), l.advice)
		default:
			fine = append(fine, l.name+" "+l.f.words(l.num, false))
		}
	}
	if len(fine) > 0 {
		ok("capacity: %s", strings.Join(fine, ", "))
	}
}

// words is a figure in words: now, the most in 30 days where that was more
// (with its time when at), how often there was no room for a person's
// instance, and the limit.
func (f serverFigure) words(num func(int64) string, at bool) string {
	var more []string
	if f.Days30.High > f.Now {
		more = append(more, "most "+num(f.Days30.High))
		if at {
			more[0] += ", " + time.Unix(f.Days30.At, 0).UTC().Format("2006-01-02 15:04 UTC")
		}
	}
	if n := f.CapsHit.Days30; n > 0 {
		more = append(more, fmt.Sprintf("no room %d×", n))
	}
	out := num(f.Now)
	if len(more) > 0 {
		out += " (" + strings.Join(more, "; ") + ")"
	}
	if f.Limit > 0 {
		out += " of " + num(f.Limit)
	}
	return out
}

// mountAdvice is what can be done about a server near its limit of FUSE
// mounts: root's, as the installer does it, where it is lower than that.
func mountAdvice(limit int64) string {
	const at = "at the limit no further tile with files starts"
	if limit < resenc.WantMountMax {
		return fmt.Sprintf("%s; as root, set `mount_max = %d` in /etc/fuse.conf (the system installer does; it is read at every mount)", at, resenc.WantMountMax)
	}
	return at + "; as root, raise mount_max in /etc/fuse.conf (it is read at every mount)"
}
