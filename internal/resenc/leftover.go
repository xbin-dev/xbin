package resenc

// leftover.go: a volume whose making was cut short, by a power cut or by the
// end of xbind. gocryptfs -init writes the volume's key as gocryptfs.conf.tmp,
// syncs it, renames it to gocryptfs.conf, and writes the key of its file names
// last. Ended in between it left a folder in which it makes no volume a second
// time, or a volume in which nothing could be made: the tile was held for good.

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
)

// The files of a volume that are gocryptfs's own, in the ciphertext folder. All
// others there have encrypted names: they are what is in the volume.
const (
	confFile = "gocryptfs.conf"     // its key, wrapped
	confTemp = "gocryptfs.conf.tmp" // the same while it is written
	nameKey  = "gocryptfs.diriv"    // the key of the names in its top folder, 16 bytes
	undoFile = "gocryptfs.xbin-undo"
)

// OwnFile reports whether name, in a volume's ciphertext folder, is one of
// gocryptfs's own files and says nothing of what is in the volume.
func OwnFile(name string) bool {
	return slices.Contains([]string{confFile, confTemp, nameKey, undoFile}, name)
}

// clearUnmade puts right what a gocryptfs -init that was cut short left in a
// volume's ciphertext folder, where nothing else is in it: it removes a
// gocryptfs.conf.tmp, which is in the way of the next -init, and gives a volume
// that has its key and no whole key of the names a new one.
//
// It never takes a key away, for the folder may be one that somebody is just
// bringing back, file by file. Then the first of its files look like the rest
// of a making, and the others are encrypted with them. A volume without its
// gocryptfs.conf is an error for that reason, even if there is nothing in it.
//
// Not whole is also a file of zeros: after a power cut a file can have its
// length and not its bytes.
func clearUnmade(cipher string) error {
	_, err := os.Stat(filepath.Join(cipher, confFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err // it may be there
	}
	keyed := err == nil
	names, err := os.ReadFile(filepath.Join(cipher, nameKey))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if keyed && len(names) >= 16 && bytes.Count(names, []byte{0}) < len(names) {
		return nil // whole
	}
	dir, err := os.Open(cipher)
	if err != nil {
		return err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(8) // more than its own files
	if err != nil && err != io.EOF {
		return err
	}
	for _, e := range entries {
		switch n := e.Name(); {
		case n == confTemp, keyed && (n == confFile || n == nameKey):
		case keyed:
			return nil // gocryptfs knows best what to do about the names
		default:
			return fmt.Errorf("the volume at %s has lost its key, %s, and the folder isn't empty: nothing in it is changed. "+
				"Bring that file back from a copy of the folder. If nothing in the volume is needed any more, move the folder away", cipher, confFile)
		}
	}
	switch {
	case keyed:
		err = newNameKey(dir)
	case len(entries) > 0:
		err = os.Remove(filepath.Join(cipher, confTemp))
	default:
		return nil // there is no volume yet
	}
	if err == nil {
		slog.Warn("resource encryption: the making of a volume was cut short, and is finished now", "cipher", cipher)
	}
	return err
}

// newNameKey writes the key of the names in a volume's top folder, dir, where
// there is no name yet. It is as gocryptfs -init writes it, but for its mode: a
// copy that is just being brought back can still write its own over it.
func newNameKey(dir *os.File) error {
	path := filepath.Join(dir.Name(), nameKey)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err // (what is there never got its bytes)
	}
	key := make([]byte, 16)
	_, _ = rand.Read(key) // (it never fails)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(key)
	_ = f.Sync() // (not every file system can)
	err = errors.Join(err, f.Close())
	_ = dir.Sync()
	return err
}
