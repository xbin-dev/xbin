package backup

import (
	"errors"
	"os"
	"path"
	"sort"
)

// Walk visits what lies beneath the open folder top, in name order: each
// folder, then what is in it, and each regular file, open for reading.
// skip(rel) drops an entry, a folder with all that is in it (nil: none).
//
// What it meets was typically written by a sandbox, and xbind reads it, so
// nothing is followed: each folder is listed and each entry opened by the
// descriptor of the folder it is in, with O_NOFOLLOW. A symlink, even one
// swapped in for a file or a folder that was listed already, is passed over,
// and so are sockets, FIFOs and devices.
func Walk(top *os.File, skip func(rel string) bool, visit func(rel string, f *os.File, isDir bool) error) error {
	return walker{skip: skip, visit: visit}.walk(top, "")
}

type walker struct {
	skip  func(rel string) bool
	visit func(rel string, f *os.File, isDir bool) error
	// failed is asked about a folder that can't be listed or opened, or a file
	// that can't be opened: nil goes on without it (nil itself: the error ends
	// the walk).
	failed func(rel string, isDir bool, err error) error
}

func (w walker) walk(dir *os.File, rel string) error {
	ents, err := dir.ReadDir(-1)
	if err != nil {
		if err = w.asked(rel, true, err); err != nil {
			return err
		}
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	for _, e := range ents {
		r, t := path.Join(rel, e.Name()), e.Type()
		if w.skip != nil && w.skip(r) || !t.IsDir() && !t.IsRegular() {
			continue
		}
		f, err := openNoFollow(dir, e.Name(), t.IsDir())
		if errors.Is(err, errGone) {
			continue // swapped (for a link, a file, nothing) since the listing
		}
		if err != nil {
			if err = w.asked(r, t.IsDir(), err); err != nil {
				return err
			}
			continue
		}
		err = w.visit(r, f, t.IsDir())
		if err == nil && t.IsDir() {
			err = w.walk(f, r)
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (w walker) asked(rel string, isDir bool, err error) error {
	if w.failed == nil {
		return err
	}
	return w.failed(rel, isDir, err)
}

// errGone marks an entry that is no longer what the listing said: a symlink,
// something else, or nothing at all. The walk passes it over.
var errGone = errors.New("entry changed since the listing")
