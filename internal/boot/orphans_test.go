package boot

import (
	"maps"
	"os"
	"slices"
	"syscall"
	"testing"
)

// PID 1 waits for a child that ended only when it was there at two looks in a
// row, a grace apart: until then whoever started it may still come. A child
// that was waited for in between, and another process with its number, aren't
// touched.
func TestReapOrphansLeavesOthersTheirChildren(t *testing.T) {
	looks := []map[int]string{
		{10: "a", 11: "b", 12: "c"}, // 10 is an orphan, 11 has a late waiter, 12 too
		{10: "a", 12: "other"},      // 11 was waited for; 12 was, and its number is another's now
		{12: "other", 13: "d"},      // … which nobody waits for; 13 is new
		{},                          // 13's starter came
		{14: "e"},                   // the second signal
		{14: "e"},
	}
	var reaped []int
	graces := 0
	signals := make(chan os.Signal, 2)
	signals <- syscall.SIGCHLD
	signals <- syscall.SIGCHLD
	close(signals)
	reapOrphans(signals, func() map[int]string {
		if len(looks) == 0 {
			t.Fatal("looked again although nobody was left")
		}
		now := looks[0]
		looks = looks[1:]
		return maps.Clone(now)
	}, func(pid int) { reaped = append(reaped, pid) }, func() { graces++ })
	if want := []int{10, 12, 14}; !slices.Equal(reaped, want) {
		t.Errorf("reaped %v, want %v", reaped, want)
	}
	if graces != 4 || len(looks) != 0 {
		t.Errorf("%d graces, want 4; %d looks left", graces, len(looks))
	}
}
