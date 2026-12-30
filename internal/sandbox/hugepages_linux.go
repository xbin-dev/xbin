package sandbox

// hugepages_linux.go: a program without the huge pages it didn't ask for
// (Spec.NoHugePages).
//
// Where the system gives them to everybody (Debian's kernels do, Ubuntu's
// give them to who asks), the first byte a program writes in an empty 2 MB
// takes all 2 MB. A small Go backend then holds 4 to 14 MB more than it
// uses, and there is one for each tile and each person.
//
// The switch is the process's own. The kernel keeps it over an exec and for
// every child, so it is set here, in the init of the one sandbox it is for,
// and not in xbind, whose VMs and terminals would have it too. The program
// can take it back with the same call.

import (
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// hugePagesFile says who gets huge pages: "[always] madvise never".
const hugePagesFile = "/sys/kernel/mm/transparent_hugepage/enabled"

// noHugePages switches them off for this process and what it becomes. It
// reads the host's /sys, so it comes before the init leaves the host's tree.
// A kernel that refuses is no reason not to start.
func noHugePages(debug bool) {
	mode, _ := os.ReadFile(hugePagesFile)
	err := noHugePagesWith(func(flags uintptr) error {
		return unix.Prctl(unix.PR_SET_THP_DISABLE, 1, flags, 0, 0)
	}, string(mode))
	dbg(debug, "huge pages off, system %q (%v)", strings.TrimSpace(string(mode)), err)
}

// noHugePagesWith sets the switch so that a program that asks for huge pages
// (madvise) still gets them. Kernels before 6.18 don't know that form, only
// "none at all". That one takes them from a program that asks as well, so it
// is used only where everybody gets them unasked.
func noHugePagesWith(set func(flags uintptr) error, mode string) error {
	err := set(unix.PR_THP_DISABLE_EXCEPT_ADVISED)
	if err == unix.EINVAL && strings.Contains(mode, "[always]") {
		err = set(0)
	}
	return err
}
