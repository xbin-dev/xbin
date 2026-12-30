package main

// doctor_capacity.go: bx doctor's lines on how near the server is to its
// ends (GET /api/xbin/capacity, docs/protocol/runtime.md §The server's
// figures): a problem for each figure that is, or in the last thirty days
// was, at 80 % of its limit, with what can be done about it, and one line
// for all the others. xbind says which are near. Admin credentials only;
// nothing is printed against an xbind without the route.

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
	Limit      int64 `json:"limit"`
	Near       bool  `json:"near"`
	TurnedAway struct {
		Days30 int64 `json:"days30"`
	} `json:"turnedAway"` // people's alone
}

func doctorCapacity(warn, ok func(string, ...any)) {
	var figs struct {
		People, Backends, Volumes, FuseMounts, Requests, Memory serverFigure
	}
	if apiJSON("GET", "/api/xbin/capacity", nil, &figs) != nil {
		return // an xbind without it, or no admin credentials
	}
	var fine []string
	for _, f := range []struct {
		name   string
		f      serverFigure
		advice string
	}{
		{"people at once", figs.People, "past it a start is refused, or ends somebody's quiet instance: more memory raises it, bx partition limits --max-running <n> sets another"},
		{"backends", figs.Backends, ""},
		{"encrypted volumes", figs.Volumes, ""},
		{"FUSE mounts", figs.FuseMounts, mountAdvice(figs.FuseMounts.Limit)},
		{"requests a minute", figs.Requests, ""},
		{"backends' memory", figs.Memory, "more memory, or fewer and smaller backends at once (bx limits)"},
	} {
		num := func(n int64) string { return fmt.Sprint(n) }
		if strings.HasSuffix(f.name, "memory") {
			num = homeSize
		}
		if !f.f.Near {
			fine = append(fine, f.name+" "+figureWords(f.f, num, false))
			continue
		}
		away := ""
		if n := f.f.TurnedAway.Days30; n > 0 {
			away = fmt.Sprintf(", and %d starts found no place in 30 days", n)
		}
		warn("capacity: %s %s%s — %s", f.name, figureWords(f.f, num, true), away, f.advice)
	}
	if len(fine) > 0 {
		ok("capacity: %s", strings.Join(fine, ", "))
	}
}

// figureWords is a figure in words: now, the most in 30 days where that was
// more (with its time when at), and the limit.
func figureWords(f serverFigure, num func(int64) string, at bool) string {
	out := num(f.Now)
	if f.Days30.High > f.Now {
		out += " (most " + num(f.Days30.High)
		if at {
			out += ", " + time.Unix(f.Days30.At, 0).UTC().Format("2006-01-02 15:04 UTC")
		}
		out += ")"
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
		return fmt.Sprintf("%s: as root, set `mount_max = %d` in /etc/fuse.conf (the system installer does; it is read at every mount)", at, resenc.WantMountMax)
	}
	return at + ": as root, raise mount_max in /etc/fuse.conf (it is read at every mount)"
}
