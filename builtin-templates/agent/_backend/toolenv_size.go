// toolenv_size.go — how much of a result the model gets in tile mode (D342):
// OpenCode's numbers, 2,000 lines or 50 KiB, whichever comes first, instead
// of AgTT's 16 KiB a result, about 14 KiB a read and 12 KiB a command. A cut
// result's whole text is in a file under the session's state directory, and
// the marker names it and how to read the rest: a command's output is its
// job's spool (local_spool.go), a read's is the file read, anything else is
// saved for it (spillResult). Outside tile mode nothing here applies.
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	tileResultLines = 2000
	tileResultBytes = 50 << 10

	tileReadBudget    = tileResultBytes - 2<<10 // read's numbered lines; its marker fits in the rest
	tileBashHead      = 8 << 10                 // a command's head …
	tileBashTail      = tileResultBytes - tileBashHead - 2<<10
	tileBashHeadLines = 250 // … and its lines; the footer and markers fit under the result's
	tileBashTailLines = tileResultLines - tileBashHeadLines - 50

	tileResultSlack = 8 // lines a tool's own footer and markers may add to its 2,000 (read's "[… offset=2001]")

	spillDir  = "tool-output"
	spillKeep = 256 // cut results kept per session, the newest: its sub-agents' too
)

// readBudgetNow is what one read returns at most.
func readBudgetNow() int {
	if tileMode() {
		return tileReadBudget
	}
	return readBudget
}

// capResultNow bounds a tool result for the transcript (capToolResult);
// ctx is the tool call's (its session's state directory keeps a cut
// result's whole text).
func capResultNow(ctx context.Context, s string) string {
	if tileMode() {
		return spillResult(ctx, s)
	}
	return capTo(s, maxToolResult)
}

// afterLines is where the first n lines of b end (after the n-th newline;
// len(b) when it has fewer).
func afterLines(b []byte, n int) int {
	at := 0
	for i := 0; i < n; i++ {
		k := bytes.IndexByte(b[at:], '\n')
		if k < 0 {
			return len(b)
		}
		at += k + 1
	}
	return at
}

// lastLinesFrom is where the last n lines of b start (0 when it has no more).
func lastLinesFrom(b []byte, n int) int {
	end := len(b)
	if end > 0 && b[end-1] == '\n' {
		end--
	}
	for i := 0; i < n; i++ {
		k := bytes.LastIndexByte(b[:end], '\n')
		if k < 0 {
			return 0
		}
		end = k
	}
	return end + 1
}

// lineCount is how many lines s has (a last one without its newline too).
func lineCount(s string) int {
	n := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

// --- any result ------------------------------------------------------------------

var spillSeq atomic.Int64

// spillResult is s within tileResultLines and tileResultBytes: its start,
// and a marker naming the file the whole of it was saved to.
func spillResult(ctx context.Context, s string) string {
	lines := lineCount(s)
	if lines <= tileResultLines+tileResultSlack && len(s) <= tileResultBytes+tileResultSlack*256 {
		return s
	}
	end := afterLines([]byte(s), tileResultLines)
	if end > tileResultBytes {
		end = tileResultBytes
		if k := strings.LastIndexByte(s[:end], '\n'); k > end/2 {
			end = k + 1 // on a line's end, unless that drops more than half
		}
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
	}
	shown := s[:end]
	n := lineCount(shown)
	cutLine := end < len(s) && !strings.HasSuffix(shown, "\n")
	where := "could not be saved"
	file, err := saveSpill(ctx, s)
	if err == nil {
		next := n + 1
		if cutLine {
			next = n
		}
		where = fmt.Sprintf("is in %s — read it with read {\"path\": %q, \"offset\": %d}, or search it with grep", file, file, next)
	} else {
		where += ": " + err.Error()
	}
	last := ""
	if cutLine {
		last = ", the last one cut"
	}
	return fmt.Sprintf("%s\n[showing lines 1–%d of %d%s (%s of %s); the whole result %s]",
		strings.TrimSuffix(shown, "\n"), n, lines, last, humanBytes(len(shown)), humanBytes(len(s)), where)
}

// saveSpill writes a cut result's whole text to the session's state
// directory, keeping the newest spillKeep there.
func saveSpill(ctx context.Context, s string) (string, error) {
	e, err := localEnvNow()
	if err != nil {
		return "", err
	}
	dir, err := e.stateDir(ctx, spillDir)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("tool-%s-%d.txt", time.Now().UTC().Format("20060102-150405"), spillSeq.Add(1))
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		return "", err
	}
	if ents, err := os.ReadDir(dir); err == nil && len(ents) > spillKeep { // the session's own folder
		names := make([]string, 0, len(ents))
		for _, d := range ents {
			if strings.HasPrefix(d.Name(), "tool-") {
				names = append(names, d.Name())
			}
		}
		sort.Slice(names, func(i, j int) bool { return spillOrder(names[i]) < spillOrder(names[j]) })
		for _, n := range names[:max(0, len(names)-spillKeep)] {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
	return p, nil
}

// spillOrder sorts spill names by when they were made (the time, then the
// sequence number, padded).
func spillOrder(name string) string {
	base := strings.TrimSuffix(strings.TrimPrefix(name, "tool-"), ".txt")
	if i := strings.LastIndexByte(base, '-'); i > 0 {
		if n, err := strconv.Atoi(base[i+1:]); err == nil {
			return fmt.Sprintf("%s-%012d", base[:i], n)
		}
	}
	return base
}

// --- a command's output ----------------------------------------------------------

// tileShape is what a bash result's shaper keeps for tile mode: the line
// cap, and what the marker of a cut says.
type tileShape struct {
	on       bool
	unknown  bool   // bytes went by unread (a skip): which lines were cut isn't known
	newlines int64  // in everything written
	last     byte   // the last byte written
	file     string // the files the whole output is in ("": not known)
	from0    bool   // shaping began at the output's first byte: its lines are the file's
}

func (t *tileShape) count(p []byte) {
	if !t.on || len(p) == 0 {
		return
	}
	t.newlines += int64(bytes.Count(p, []byte{'\n'}))
	t.last = p[len(p)-1]
}

// lines holds head and tail to their line caps when together they have
// more lines than a result may and, once anything is cut, to whole lines
// (what they drop counts as elided).
func (t *tileShape) lines(head, tail []byte, elided int64) ([]byte, []byte, int64) {
	tailAtLine := false // the tail starts at a line's start
	if bytes.Count(head, []byte{'\n'})+bytes.Count(tail, []byte{'\n'}) > tileBashHeadLines+tileBashTailLines {
		if k := afterLines(head, tileBashHeadLines); k < len(head) {
			elided += int64(len(head) - k)
			head = head[:k]
		}
		if k := lastLinesFrom(tail, tileBashTailLines); k > 0 {
			elided += int64(k)
			tail, tailAtLine = tail[k:], true
		}
	}
	if elided == 0 {
		return head, tail, 0
	}
	if k := bytes.LastIndexByte(head, '\n'); k >= 0 && k+1 < len(head) {
		elided += int64(len(head) - k - 1)
		head = head[:k+1]
	}
	if k := bytes.IndexByte(tail, '\n'); !tailAtLine && k >= 0 && k+1 < len(tail) {
		elided += int64(k + 1) // it began inside the cut
		tail = tail[k+1:]
	}
	return head, tail, elided
}

// marker says what was cut, and where the whole output is.
func (t *tileShape) marker(head, tail []byte, elided int64) string {
	size := humanBytes(int(elided))
	if t.file == "" {
		return fmt.Sprintf("\n… %s cut …\n", size)
	}
	if !t.unknown && t.from0 {
		total := t.newlines
		if t.last != '\n' {
			total++
		}
		h := int64(bytes.Count(head, []byte{'\n'}))
		tl := int64(bytes.Count(tail, []byte{'\n'}))
		if len(tail) > 0 && tail[len(tail)-1] != '\n' {
			tl++
		}
		if from, to := h+1, total-tl; to >= from {
			return fmt.Sprintf("\n… lines %d–%d cut (%s); the whole output is in %s — read it with read and offset %d, or grep it …\n",
				from, to, size, t.file, from)
		}
	}
	return fmt.Sprintf("\n… %s cut; the whole output is in %s — grep it, or read it with read and an offset …\n", size, t.file)
}

// spoolName names the files job output eid is in, where the tools keep it
// on this machine ("" at a manager).
func spoolName(env toolEnv, eid string) string {
	if e, ok := env.(*localEnv); ok && eid != "" {
		return e.spoolOf(eid)
	}
	return ""
}
