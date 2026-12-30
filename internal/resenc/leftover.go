package resenc

// leftover.go: a volume whose making was cut short, by a power cut or by the
// end of xbind. gocryptfs -init writes the volume's key and then the key of its
// file names; ended before both were there, it left a folder that no gocryptfs
// mounts and in which none makes a volume: the tile was held for good.

import (
	"bytes"
	"encoding/json"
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

// clearUnmade removes what is there of a volume that was never whole, so that
// it is made anew: its own files, each by its name, if one of the two keys is
// missing or not whole and nothing else is in the folder. Nothing can have been
// stored in such a volume. With anything else in the folder nothing is touched,
// and without the volume's key that is an error.
//
// Not whole is also a file of zeros: after a power cut a file can have its
// length and not its bytes.
func clearUnmade(cipher string) error {
	conf, err := os.ReadFile(filepath.Join(cipher, confFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err // it is there, and can't be read now
	}
	names, err := os.ReadFile(filepath.Join(cipher, nameKey))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	keyed := json.Valid(conf)
	if keyed && len(names) == 16 && bytes.Count(names, []byte{0}) < 16 {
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
		if e.Name() != confFile && e.Name() != confTemp && e.Name() != nameKey {
			if keyed {
				return nil // gocryptfs knows best what to do about the names
			}
			return fmt.Errorf("the volume at %s has files and lost its key, %s: nothing in it is changed. Bring that file back from a copy of the folder", cipher, confFile)
		}
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(cipher, e.Name())); err != nil {
			return err
		}
	}
	if len(entries) > 0 {
		slog.Warn("resource encryption: a volume whose making was cut short is made again; nothing was ever stored in it", "cipher", cipher)
	}
	return nil
}
