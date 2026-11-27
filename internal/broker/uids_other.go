//go:build !linux

package broker

import "errors"

// chownTree: tier 2 (--scope-uids) runs xbind as root on Linux; elsewhere
// there is no by-descriptor walk here, and nothing is chowned by path.
func chownTree(dir string, uid, gid int) error {
	return errors.New("per-scope uids are Linux only")
}
