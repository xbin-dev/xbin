package sandbox

import (
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

// On a kernel before 6.18, which can only switch them off for good, also for
// a program that asks: done where everybody gets them unasked, left alone
// where only who asks does.
func TestNoHugePagesBeforeLinux618(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		knows bool // the kernel's "except advised"
		want  []uintptr
	}{
		{"[always] madvise never", true, []uintptr{unix.PR_THP_DISABLE_EXCEPT_ADVISED}},
		{"always [madvise] never", true, []uintptr{unix.PR_THP_DISABLE_EXCEPT_ADVISED}},
		{"[always] madvise never", false, []uintptr{unix.PR_THP_DISABLE_EXCEPT_ADVISED, 0}},
		{"always [madvise] never", false, []uintptr{unix.PR_THP_DISABLE_EXCEPT_ADVISED}},
		{"always madvise [never]", false, []uintptr{unix.PR_THP_DISABLE_EXCEPT_ADVISED}},
		{"", false, []uintptr{unix.PR_THP_DISABLE_EXCEPT_ADVISED}},
	} {
		var asked []uintptr
		noHugePagesWith(func(flags uintptr) error {
			asked = append(asked, flags)
			if flags != 0 && !tc.knows {
				return unix.EINVAL
			}
			return nil
		}, tc.mode)
		if !slices.Equal(asked, tc.want) {
			t.Errorf("mode %q, except-advised known %v: asked the kernel with %v, want %v", tc.mode, tc.knows, asked, tc.want)
		}
	}
}
