package gitenv

import "syscall"

// noCoreDumps leaves what this process starts without core dumps. One byte,
// not none: a program core_pattern names is run at any limit but exactly 1
// (sandbox.Spec.NoCore). Best effort, and the hard limit stays.
func noCoreDumps() {
	var l syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_CORE, &l) == nil && l.Max >= 1 {
		_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: 1, Max: l.Max})
	}
}
