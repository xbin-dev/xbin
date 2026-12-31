package main

// Bad states are kept as they were: the ciphertext folder and what should
// have been in it. One of them can be judged again, by any program.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type kept struct {
	Task    string `json:"task"`
	How     string `json:"how"`     // how it came about
	Broken  string `json:"broken"`  // what can't be read in it
	Verdict string `json:"verdict"` // what became of it
	Said    string `json:"said,omitempty"`
	Program string `json:"program"`
	Expect  expect `json:"expect"`
	// what the same cut leaves without encryption, where SQLite alone isn't safe
	Plain []map[string][]byte `json:"plain,omitempty"`
}

var notName = regexp.MustCompile(`[^A-Za-z0-9]+`)

// keepState writes a state into a folder of its own below dir.
func keepState(dir string, n int, files []stateFile, k *kept) (string, error) {
	at := filepath.Join(dir, fmt.Sprintf("%03d-%s", n, notName.ReplaceAllString(k.Task, "-")))
	if err := os.MkdirAll(at, 0o755); err != nil {
		return "", err
	}
	if err := put(files, filepath.Join(at, "cipher")); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(k, "", " ")
	if err != nil {
		return "", err
	}
	return at, os.WriteFile(filepath.Join(at, "state.json"), b, 0o644)
}

// readState is the way back.
func readState(at string) (files []stateFile, k *kept, err error) {
	b, err := os.ReadFile(filepath.Join(at, "state.json"))
	if err != nil {
		return nil, nil, err
	}
	k = &kept{}
	if err := json.Unmarshal(b, k); err != nil {
		return nil, nil, err
	}
	cipher := filepath.Join(at, "cipher")
	var times []time.Time
	err = filepath.WalkDir(cipher, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == cipher {
			return err
		}
		rel, _ := filepath.Rel(cipher, p)
		fi, err := e.Info()
		if err != nil {
			return err
		}
		f := stateFile{path: rel, num: int(fi.Sys().(*syscall.Stat_t).Ino), folder: e.IsDir(), mode: uint32(fi.Mode().Perm())}
		if !fi.Mode().IsRegular() && !e.IsDir() {
			return fmt.Errorf("%s: neither a file nor a folder", p)
		}
		if f.xattr, err = xattrsOf(p); err != nil {
			return err
		}
		if fi.Mode().IsRegular() {
			// it may be 0400: only for its owner to read, who we are
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			f.size = int64(len(b))
			for off := 0; off < len(b); off += pageSize {
				f.pages = append(f.pages, newPage(b[off:min(off+pageSize, len(b))]))
			}
		}
		files, times = append(files, f), append(times, fi.ModTime())
		return nil
	})
	oldest := time.Now()
	for i, t := range times {
		if !files[i].folder && t.Before(oldest) {
			oldest = t
		}
	}
	for i, t := range times {
		files[i].later = !files[i].folder && t.Sub(oldest) > muchLater/2
	}
	return files, k, err
}

// judgeAgain judges one kept state in all ways and says all there is to say.
func judgeAgain(o *options, at string) (verdict, error) {
	files, k, err := readState(at)
	if err != nil {
		return verdict{}, err
	}
	dir := filepath.Join(o.dir, "again")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return verdict{}, err
	}
	w := &worker{dir: dir, prog: o.prog, old: o.old, after: true, back: true, compare: o.compare, kind: o.kind}
	w.itsOwn = o.old != nil && strings.HasPrefix(k.Task, goBack.name+",")
	var v verdict
	for range 2 { // the two ways to go on after it was read
		if v, err = w.judge(files, &k.Expect, k.Plain); err != nil {
			return v, err
		}
		if v.kind != right {
			break
		}
	}
	fmt.Printf("%s\n  %s\n  can't be read: %s\n  then: %s\n  now:  %v\n", k.Task, k.How, k.Broken, k.Verdict, v)
	for i, d := range k.Expect.Databases {
		held := "nothing readable"
		if i < len(w.held) && w.held[i] != "" {
			held = w.held[i]
		}
		fmt.Printf("  %s holds %s\n", d.Path, held)
		for n := d.Allow.Lo; n <= d.Allow.Hi; n++ {
			fmt.Printf("    may hold %s, after %q\n", d.Contents[n].Content, d.Contents[n].What)
		}
	}
	if v.said != "" {
		fmt.Printf("  the program said:\n%s\n", indent(v.said))
	}
	return v, nil
}
