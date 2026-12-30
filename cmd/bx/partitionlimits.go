package main

// partitionlimits.go: how `bx partition limits` says what limits how many of
// a tile's people run at once (GET /partitions, POST /partitions/limits): a
// number that somebody set, or the memory there is for them now.

import "fmt"

// limitsLines are l, a tile's limits or the workspace's (who), in words. An
// older xbind has a number in any case and says nothing of memory.
func limitsLines(who string, l map[string]any) []string {
	n := func(k string) int { return int(fnum(l[k])) }
	size := func(k string) string { return humanBytesBx(int64(fnum(l[k]))) }
	_, says := l["byMemory"]
	byMemory, _ := l["byMemory"].(bool)
	var out []string
	switch {
	case byMemory:
		s := fmt.Sprintf("%s: as many people's instances at once as there is memory for, %d as things are now", who, n("maxRunning"))
		if n("atMost") > 0 { // a manager's number that is more than fits now
			s += fmt.Sprintf(", and never more than %d", n("atMost"))
		}
		out = append(out, s)
	case n("maxRunning") > 0:
		out = append(out, fmt.Sprintf("%s: at most %d people's instances at once", who, n("maxRunning")))
	default:
		out = append(out, who+": no cap on people's instances at once")
	}
	if _, ok := l["running"]; says && ok {
		s, takes := fmt.Sprintf("  running now: %d", n("running")), "  their memory: "+size("takesBytes")
		if byMemory {
			takes += " of " + size("budgetBytes")
		} else {
			s += fmt.Sprintf(" (there is memory for %d)", n("fits"))
		}
		out = append(out, s, takes)
	}
	if _, ok := l["eachBytes"]; ok {
		out = append(out, "  one more takes about "+size("eachBytes"))
	}
	if b, ok := l["partitionBytes"]; ok {
		out = append(out, "  data of each person: "+bytesOrNone(fnum(b)))
	}
	return out
}

// capsHitWords are bx doctor's about a tile whose people's instances didn't all
// fit lately (capsHit of GET /partitions).
func capsHitWords(tile, at, kind string, count int) string {
	what := map[string]string{
		"evicted":  "a quiet person's instance was stopped for somebody else's start",
		"refused":  "somebody was turned away",
		"deferred": "a cron job, a bus event or mail had to wait",
		"memory":   "the server was short of memory, and a quiet person's instance was stopped",
	}[kind]
	if what == "" {
		what = kind
	}
	return fmt.Sprintf("%s: there wasn't room for all its people's instances (%d time(s) since xbind started, last %s: %s); see bx partition limits %s", tile, count, at, what, tile)
}
