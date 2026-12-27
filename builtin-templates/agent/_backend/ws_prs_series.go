// ws_prs_series.go — a pull request's patch series, read into what a
// research subagent browses (ws_prs.go): its commits, and the files each
// changes with the lines added and removed. A series is git format-patch's
// mbox, or a bare diff; it is somebody else's text, so nothing in it is
// trusted to be well formed: what isn't recognised is kept as text of the
// part it stands in, and no line is dropped.
package main

import (
	"mime"
	"regexp"
	"strconv"
	"strings"
)

// wsPRCommit is one patch of the series ("" subject: a bare diff).
type wsPRCommit struct {
	Subject, Author, Date string
	Body                  string
	Files                 []*wsPRFile
}

// wsPRFile is one file's change in one commit.
type wsPRFile struct {
	Path string // where it is after the change (before it, for one deleted)
	From string // its path before, where that is another (renamed, copied)
	What string // "" changed | new | deleted | renamed | copied | mode
	Bin  bool
	Add  int
	Del  int
	Diff []string // its lines, from "diff --git" on; a binary patch's data left out
}

var (
	wsPRMailRE  = regexp.MustCompile(`^From [0-9a-f]{7,64} `)
	wsPRHunkRE  = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@`)
	wsPRPatchRE = regexp.MustCompile(`^\[PATCH[^\]]*\]\s*`)
	wsPRMailTo  = regexp.MustCompile(`\s*<[^<>]*>\s*$`)
)

// wsParseSeries reads a series. Inside a hunk lines are counted off by its
// header, so a removed "-- " or a context line that looks like the next
// mail never ends a file early.
func wsParseSeries(series string) []*wsPRCommit {
	const (
		inHead = iota
		inBody
		inStat // after "---": the diffstat, format-patch's own
		inDiff
	)
	var out []*wsPRCommit
	var c *wsPRCommit
	var f *wsPRFile
	var body []string
	last := "" // the header a folded line continues
	state, old, now, data := inDiff, 0, 0, false
	commit := func() {
		if c != nil {
			c.Body = strings.TrimSpace(strings.Join(body, "\n"))
		}
		c, f, body, last = &wsPRCommit{}, nil, nil, ""
		out = append(out, c)
	}
	lines := strings.Split(strings.ReplaceAll(series, "\r\n", "\n"), "\n")
	if n := len(lines); lines[n-1] == "" {
		lines = lines[:n-1]
	}
	for _, line := range lines {
		if old > 0 || now > 0 {
			if line == "" || strings.ContainsRune("+- \t\\", rune(line[0])) { // a hunk's own line
				f.Diff = append(f.Diff, line)
				switch {
				case line == "" || line[0] == ' ' || line[0] == '\t':
					old, now = old-1, now-1
				case line[0] == '+':
					now--
					f.Add++
				case line[0] == '-':
					old--
					f.Del++
				}
				continue
			}
			old, now = 0, 0 // its header promised more than there is: what follows is read as what it is
		}
		switch {
		case wsPRMailRE.MatchString(line):
			commit()
			state, data = inHead, false
			continue
		case strings.HasPrefix(line, "diff --git ") && state != inHead:
			if c == nil {
				commit()
			}
			f = &wsPRFile{Diff: []string{line}}
			f.From, f.Path = wsPRGitPaths(line)
			c.Files = append(c.Files, f)
			state, data = inDiff, false
			continue
		}
		switch state {
		case inHead:
			if line == "" {
				state = inBody
				continue
			}
			if last != "" && (line[0] == ' ' || line[0] == '\t') {
				if last == "subject" {
					c.Subject += " " + strings.TrimSpace(line)
				}
				continue
			}
			key, val, _ := strings.Cut(line, ":")
			last, val = strings.ToLower(key), strings.TrimSpace(val)
			switch last {
			case "subject":
				c.Subject = val
			case "from":
				c.Author = val
			case "date":
				c.Date = val
			}
		case inBody:
			if line == "---" {
				state = inStat
				continue
			}
			body = append(body, line)
		case inStat: // git's own summary of what follows: counted from the diffs instead
		case inDiff:
			if f == nil {
				continue // before the first diff of a bare one
			}
			if line == "-- " { // format-patch's signature: the mail's end
				f = nil
				continue
			}
			if m := wsPRHunkRE.FindStringSubmatch(line); m != nil {
				old, now, data = wsPRCount(m[1]), wsPRCount(m[2]), false
			} else if data = data || line == "GIT binary patch"; data {
				if f.Bin = true; line != "GIT binary patch" {
					continue // its data
				}
			} else {
				f.header(line)
			}
			f.Diff = append(f.Diff, line)
		}
	}
	if c != nil {
		c.Body = strings.TrimSpace(strings.Join(body, "\n"))
	}
	for _, c := range out {
		c.Subject, c.Author = wsPRPatchRE.ReplaceAllString(wsPRWords(c.Subject), ""), wsPRMailTo.ReplaceAllString(wsPRWords(c.Author), "")
		for _, f := range c.Files {
			if f.From == f.Path || f.What == "new" || f.What == "deleted" {
				f.From = ""
			}
		}
	}
	return out
}

// header reads one line between a file's "diff --git" and its first hunk.
func (f *wsPRFile) header(line string) {
	is := func(prefix string) (string, bool) { return strings.CutPrefix(line, prefix) }
	path := func(p, side string) string {
		p, _, _ = strings.Cut(p, "\t")
		return strings.TrimPrefix(wsPRUnquote(p), side)
	}
	if p, ok := is("+++ "); ok {
		if p != "/dev/null" {
			f.Path = path(p, "b/")
		}
	} else if p, ok := is("--- "); ok {
		if p != "/dev/null" {
			f.From = path(p, "a/")
		}
	} else if p, ok := is("rename from "); ok {
		f.What, f.From = "renamed", path(p, "")
	} else if p, ok := is("rename to "); ok {
		f.What, f.Path = "renamed", path(p, "")
	} else if p, ok := is("copy from "); ok {
		f.What, f.From = "copied", path(p, "")
	} else if p, ok := is("copy to "); ok {
		f.What, f.Path = "copied", path(p, "")
	} else if _, ok := is("new file mode "); ok {
		f.What = "new"
	} else if _, ok := is("deleted file mode "); ok {
		f.What = "deleted"
	} else if _, ok := is("new mode "); ok && f.What == "" {
		f.What = "mode"
	} else if _, ok := is("Binary files "); ok {
		f.Bin = true
	}
	if f.What == "deleted" && f.From != "" {
		f.Path = f.From
	}
}

// wsPRGitPaths is the two paths of a "diff --git a/x b/y" line — for one
// with no ---/+++ or rename lines to say them (a mode change, an empty
// file, a binary one). The names are the same there, which splits a line
// whose path holds " b/".
func wsPRGitPaths(line string) (from, to string) {
	rest := strings.TrimPrefix(line, "diff --git ")
	if a, b, ok := strings.Cut(rest, `" "`); ok && strings.HasPrefix(rest, `"`) {
		return strings.TrimPrefix(wsPRUnquote(a+`"`), "a/"), strings.TrimPrefix(wsPRUnquote(`"`+b), "b/")
	}
	if n := len(rest); n%2 == 1 && rest[n/2] == ' ' {
		if a, b := strings.TrimPrefix(rest[:n/2], "a/"), strings.TrimPrefix(rest[n/2+1:], "b/"); a == b {
			return a, b
		}
	}
	a, b, _ := strings.Cut(rest, " b/")
	return strings.TrimPrefix(wsPRUnquote(a), "a/"), wsPRUnquote(b)
}

// wsPRUnquote is a path as git writes one with odd characters: "…", C-style.
func wsPRUnquote(p string) string {
	if strings.HasPrefix(p, `"`) {
		if u, err := strconv.Unquote(p); err == nil {
			return u
		}
	}
	return p
}

// wsPRCount is a hunk header's count: 1 when it isn't said.
func wsPRCount(s string) int {
	if s == "" {
		return 1
	}
	n, _ := strconv.Atoi(s)
	return n
}

// wsPRWords is a mail header's text, decoded.
func wsPRWords(s string) string {
	if d, err := new(mime.WordDecoder).DecodeHeader(s); err == nil {
		return d
	}
	return s
}

// wsPRSum is a file over the whole series: every commit that changes it.
type wsPRSum struct {
	Path, What string
	Bin        bool
	Add, Del   int
	Commits    []int // by their place in the series, from 1
}

// wsPRFiles sums the series by file, in the order they first appear.
func wsPRFiles(cs []*wsPRCommit) []*wsPRSum {
	var out []*wsPRSum
	by := map[string]*wsPRSum{}
	for i, c := range cs {
		for _, f := range c.Files {
			s := by[f.Path]
			if s == nil {
				s = &wsPRSum{Path: f.Path, What: f.What}
				if f.From != "" {
					s.What = strings.TrimSpace(f.What + " from " + f.From)
				}
				by[f.Path] = s
				out = append(out, s)
			} else if f.What == "deleted" {
				s.What = "deleted"
			}
			s.Bin = s.Bin || f.Bin
			s.Add, s.Del = s.Add+f.Add, s.Del+f.Del
			if n := len(s.Commits); n == 0 || s.Commits[n-1] != i+1 {
				s.Commits = append(s.Commits, i+1)
			}
		}
	}
	return out
}
