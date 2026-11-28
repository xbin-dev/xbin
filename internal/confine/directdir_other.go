//go:build !linux

package confine

import "os"

// openedDir off Linux: there is no way to change into an open directory
// from os/exec, so the run uses the path the open just checked (a
// development build; xbind's daemon is Linux's).
func openedDir(_ *os.File, dir string) string { return dir }
