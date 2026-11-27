//go:build !linux

package registry

import "os"

// dirPath off Linux: the path the directory was just opened by (a
// development build; nothing there names an open directory).
func dirPath(_ *os.File, path string) string { return path }
