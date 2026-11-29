// applypatch applies a unified diff (git's or diff -u's) to a tree,
// exactly: every context and removed line of a hunk has to be found as
// written — at the line the hunk names, or else at the nearest line where
// the whole hunk matches — and nothing is ever applied "with fuzz". It
// reads the diff on stdin.
//
//	go run ./hack/applypatch -p1 -d <dir> < some.patch
//
// It exists for hack/build-gocryptfs.sh: the binary that holds people's
// keys is built from pinned sources in a pinned image, and the one thing
// that build still took from outside its pins was the `patch` tool (an
// unpinned `apk add`). This is a few lines of the standard library,
// compiled by the pinned go — on the host and in the image alike.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func main() {
	strip := flag.Int("p", 1, "leading path components to strip from the diff's file names")
	dir := flag.String("d", ".", "the tree to patch")
	flag.Parse()
	if err := apply(os.Stdin, *dir, *strip); err != nil {
		fmt.Fprintln(os.Stderr, "applypatch:", err)
		os.Exit(1)
	}
}

type hunk struct {
	oldStart   int      // 1-based; 0 for a file that is being made
	old, new   []string // the lines it expects, and the lines it leaves
	noNLOld    bool     // "\ No newline at end of file" after the old side's last line
	noNLNew    bool
	header     string
	oldIsEmpty bool
}

type filePatch struct {
	oldName, newName string // as in the ---/+++ lines; "/dev/null" for none
	hunks            []hunk
}

var hunkRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// parse reads the file patches of a diff.
func parse(r io.Reader) ([]filePatch, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	var out []filePatch
	var cur *filePatch
	var h *hunk
	var oldLeft, newLeft int
	last := byte(0) // the kind of the hunk line before a "\ No newline" marker
	name := func(s string) string {
		s = strings.TrimSpace(s)
		if i := strings.IndexByte(s, '\t'); i >= 0 { // (diff -u's timestamp)
			s = s[:i]
		}
		return s
	}
	for sc.Scan() {
		line := sc.Text()
		if h != nil && (oldLeft > 0 || newLeft > 0) {
			if line == "" { // (a context line whose trailing space a mailer ate)
				line = " "
			}
			switch line[0] {
			case ' ':
				h.old, h.new = append(h.old, line[1:]), append(h.new, line[1:])
				oldLeft--
				newLeft--
			case '-':
				h.old = append(h.old, line[1:])
				oldLeft--
			case '+':
				h.new = append(h.new, line[1:])
				newLeft--
			case '\\':
				if last == '-' || last == ' ' {
					h.noNLOld = true
				}
				if last == '+' || last == ' ' {
					h.noNLNew = true
				}
				continue
			default:
				return nil, fmt.Errorf("%s: a hunk line that is neither context, - nor +: %q", h.header, line)
			}
			if oldLeft < 0 || newLeft < 0 {
				return nil, fmt.Errorf("%s: more lines than its header says", h.header)
			}
			last = line[0]
			continue
		}
		switch {
		case strings.HasPrefix(line, `\`): // "\ No newline at end of file", after a hunk's last line
			if h != nil {
				if last == '-' || last == ' ' {
					h.noNLOld = true
				}
				if last == '+' || last == ' ' {
					h.noNLNew = true
				}
			}
		case strings.HasPrefix(line, "--- "):
			out = append(out, filePatch{oldName: name(line[4:])})
			cur, h = &out[len(out)-1], nil
		case strings.HasPrefix(line, "+++ ") && cur != nil && cur.newName == "":
			cur.newName = name(line[4:])
		case strings.HasPrefix(line, "@@ "):
			m := hunkRe.FindStringSubmatch(line)
			if m == nil || cur == nil || cur.newName == "" {
				return nil, fmt.Errorf("a hunk header out of place or malformed: %q", line)
			}
			num := func(s string, def int) int {
				if s == "" {
					return def
				}
				n, _ := strconv.Atoi(s)
				return n
			}
			cur.hunks = append(cur.hunks, hunk{oldStart: num(m[1], 0), header: line})
			h = &cur.hunks[len(cur.hunks)-1]
			oldLeft, newLeft = num(m[2], 1), num(m[4], 1)
			h.oldIsEmpty = oldLeft == 0
			last = 0
		default:
			// (git's own lines — diff --git, index, new file mode — and a mail's
			// prose: nothing of the change itself)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if oldLeft > 0 || newLeft > 0 {
		return nil, errors.New("the diff ends inside a hunk")
	}
	for _, f := range out {
		if f.newName == "" || len(f.hunks) == 0 {
			return nil, fmt.Errorf("the file patch of %q has no +++ line or no hunk", f.oldName)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no file patch in the input")
	}
	return out, nil
}

// target is where a diff's name lands in dir, with strip components off.
func target(dir, name string, strip int) (string, error) {
	parts := strings.Split(filepath.ToSlash(name), "/")
	if len(parts) <= strip {
		return "", fmt.Errorf("%q has no %d components to strip", name, strip)
	}
	rel := filepath.Join(parts[strip:]...)
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%q leaves the tree", name)
	}
	return filepath.Join(dir, rel), nil
}

// apply applies the diff to dir: every file patch, or none that is written
// half (each file is rewritten whole, after all of its hunks matched).
func apply(r io.Reader, dir string, strip int) error {
	patches, err := parse(r)
	if err != nil {
		return err
	}
	for _, fp := range patches {
		if err := applyFile(fp, dir, strip); err != nil {
			return err
		}
	}
	return nil
}

func applyFile(fp filePatch, dir string, strip int) error {
	creates, deletes := fp.oldName == "/dev/null", fp.newName == "/dev/null"
	name := fp.newName
	if deletes {
		name = fp.oldName
	}
	path, err := target(dir, name, strip)
	if err != nil {
		return err
	}
	var lines []string
	endsNL := true
	mode := os.FileMode(0o644)
	if creates {
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%s: the patch makes this file and it is there already", path)
		}
	} else {
		fi, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		mode = fi.Mode().Perm()
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines, endsNL = splitLines(string(b))
	}
	// hunks in order; each found at its line, shifted by what the earlier
	// ones added or removed, or at the nearest exact match
	shift := 0
	for _, h := range fp.hunks {
		at := h.oldStart - 1 + shift
		if h.oldIsEmpty {
			at = h.oldStart + shift // (an insertion AFTER line oldStart; 0: at the top)
		}
		pos, ok := find(lines, h.old, at)
		if !ok {
			return fmt.Errorf("%s: %s does not apply: its lines are not in the file as the patch has them", path, h.header)
		}
		last := pos+len(h.old) == len(lines)
		if last && len(h.old) > 0 && h.noNLOld == endsNL {
			return fmt.Errorf("%s: %s does not apply: the file's last line and the patch disagree on its final newline", path, h.header)
		}
		lines = append(lines[:pos:pos], append(append([]string{}, h.new...), lines[pos+len(h.old):]...)...)
		if last || len(lines) == len(h.new) {
			endsNL = !h.noNLNew
		}
		shift = pos + len(h.new) - (h.oldStart - 1 + len(h.old))
		if h.oldIsEmpty {
			shift = pos + len(h.new) - h.oldStart
		}
	}
	if deletes {
		if len(lines) != 0 {
			return fmt.Errorf("%s: the patch deletes this file and lines are left of it", path)
		}
		return os.Remove(path)
	}
	out := strings.Join(lines, "\n")
	if endsNL && len(lines) > 0 {
		out += "\n"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(out), mode)
}

// splitLines is s as lines, and whether its last line ends with a newline.
func splitLines(s string) ([]string, bool) {
	if s == "" {
		return nil, true
	}
	ends := strings.HasSuffix(s, "\n")
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n"), ends
}

// find is where want occurs in lines, exactly: at at, or else at the
// nearest position on either side.
func find(lines, want []string, at int) (int, bool) {
	match := func(p int) bool {
		if p < 0 || p+len(want) > len(lines) {
			return false
		}
		for i, w := range want {
			if lines[p+i] != w {
				return false
			}
		}
		return true
	}
	for d := 0; d <= len(lines); d++ {
		if match(at - d) {
			return at - d, true
		}
		if d > 0 && match(at+d) {
			return at + d, true
		}
	}
	return 0, false
}
