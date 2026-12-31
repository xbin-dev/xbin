package main

// Two cures that are known to be wrong, to see that the judge condemns them.
// Each stands in for a gocryptfs that has it: a program with the same command
// line that looks for unreadable blocks before the volume is served, makes
// those read as empty that its rule names, and then becomes the real program.
// (A block of zeros in the ciphertext is a hole and reads as zeros.) One that
// keeps an undo log is told to keep none, or it would have put all right before
// the stand-in looks.

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// cureArg makes this program such a stand-in:
//
//	torn wrong-cure any|first <gocryptfs> <its arguments>...
//
// any: every unreadable block of a journal or log. SQLite then takes half a
// transaction for a whole one. first: the first block of a journal, and that
// of a database beside a journal or log whatever its page size, so that small
// pages which share it with the first one are lost.
const cureArg = "wrong-cure"

func wrongCure(args []string) error {
	if len(args) < 3 || (args[0] != "any" && args[0] != "first") {
		return fmt.Errorf("%s any|first <gocryptfs> <arguments>", cureArg)
	}
	rule, bin, args := args[0], args[1], args[2:]
	if n := len(args); slices.Contains(args, "-fg") {
		more, err := emptyUnreadable(rule == "any", bin, args[n-2], args[n-1])
		if err != nil {
			return err
		}
		args = append(more, args...)
	}
	return syscall.Exec(bin, append([]string{bin}, args...), os.Environ())
}

// emptyUnreadable opens the volume cipher beside the folder view, looks what
// can't be read, and closes it again. more is what the program has to be told.
func emptyUnreadable(any bool, bin, cipher, view string) (more []string, err error) {
	dir, err := os.MkdirTemp(filepath.Dir(view), "cure")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	p, err := look(bin, dir, false)
	if err != nil {
		return nil, err
	}
	if p.undo {
		p.more = append(p.more, "-xbin-no-undo")
	}
	return p.more, zeroUnreadable(p, any, dir, cipher)
}

func zeroUnreadable(p *program, any bool, dir, cipher string) error {
	look := filepath.Join(dir, "view")
	if err := os.Mkdir(look, 0o700); err != nil {
		return err
	}
	m, err := p.mount(cipher, look, nil)
	if err != nil {
		return nil // the real program will say it better
	}
	size := func(name string) int64 {
		fi, err := os.Stat(filepath.Join(look, name))
		if err != nil {
			return 0
		}
		return fi.Size()
	}
	empty := map[uint64][]int{} // inode number, which the view shows as it is -> blocks
	err = filepath.WalkDir(look, func(f string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		name, _ := filepath.Rel(look, f)
		var rule func(block int) bool
		db, isJournal := strings.CutSuffix(name, "-journal")
		switch {
		case strings.HasSuffix(name, "-shm"):
			rule = func(int) bool { return true }
		case any && (isJournal || strings.HasSuffix(name, "-wal")):
			rule = func(int) bool { return true }
		case isJournal:
			rule = func(b int) bool { return b == 0 && size(db) > 0 }
		default:
			rule = func(b int) bool { return b == 0 && (size(name+"-journal") > 0 || size(name+"-wal") > 0) }
		}
		h, err := os.Open(f)
		if err != nil {
			return nil
		}
		defer h.Close()
		fi, err := h.Stat()
		if err != nil {
			return err
		}
		b := make([]byte, 1)
		for n := 0; int64(n)*plainBlock < fi.Size(); n++ {
			if _, err := h.ReadAt(b, int64(n)*plainBlock); err != nil && rule(n) {
				ino := fi.Sys().(*syscall.Stat_t).Ino
				empty[ino] = append(empty[ino], n)
			}
		}
		return nil
	})
	if e := m.unmount(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return filepath.WalkDir(cipher, func(f string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		var st syscall.Stat_t
		if err := syscall.Stat(f, &st); err != nil {
			return err
		}
		blocks := empty[st.Ino]
		if len(blocks) == 0 {
			return nil
		}
		if !readableHeader(f) {
			return os.Truncate(f, 0) // nothing of it can be read: it is empty
		}
		h, err := os.OpenFile(f, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		defer h.Close()
		for i := len(blocks) - 1; i >= 0; i-- {
			at := int64(headerSize + blocks[i]*cipherBlock)
			if at+cipherBlock > st.Size { // a short last block can't be a hole: the file ends before it
				err = h.Truncate(at)
			} else {
				_, err = h.WriteAt(make([]byte, cipherBlock), at)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// readableHeader: the 18 bytes in front begin as every file's do.
func readableHeader(f string) bool {
	h, err := os.Open(f)
	if err != nil {
		return false
	}
	defer h.Close()
	b := make([]byte, headerSize)
	_, err = h.ReadAt(b, 0)
	return err == nil && b[0] == 0 && b[1] == 2 && slices.ContainsFunc(b[2:], func(c byte) bool { return c != 0 })
}
