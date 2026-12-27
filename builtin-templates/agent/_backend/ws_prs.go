// ws_prs.go — the pull requests open to a tile, for the workspace agent
// (D431; docs/workspace-agent.md §What it can reach). The conversation sees
// that a tile has some: how many on its line of the map, which ones in
// tile_status. What one says and changes is read as a tile's code is, by a
// research subagent of that tile: pr_list and pr_read beside its file
// tools, over xbind's own reads (GET /code/prs, /code/pr, /code/pr/series)
// as the person. Nothing here files, comments on or decides one — xbind
// refuses an agent that — and a PR's words are its author's: data.
package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Bounds of one look at a pull request.
const (
	wsPRListMax   = 60       // PRs a listing names
	wsPRFilesMax  = 200      // files an overview names
	wsPRTextChars = 6 << 10  // of its message and thread in an overview (part reads them whole)
	wsPRWhole     = 8 << 10  // a diff up to this is in the overview itself
	wsPRSeriesMax = 5 << 20  // what xbind takes is under this
	wsPRJSONMax   = 16 << 20 // one with its thread
)

// wsPR is a pull request as xbind keeps it.
type wsPR struct {
	Number  int    `json:"number"`
	Target  string `json:"target"`
	Title   string `json:"title"`
	Message string `json:"message"`
	Base    string `json:"base"`
	State   string `json:"state"`
	Kind    string `json:"kind"` // "builtin-update": xbin's own proposal
	From    struct {
		Component string `json:"component"` // the tile it came from ("another tile": one this conversation can't see)
		User      string `json:"user"`
	} `json:"from"`
	Created  time.Time   `json:"created"`
	Updated  time.Time   `json:"updated"`
	Comments int         `json:"comments"` // a listing's: how many
	Events   []wsPREvent `json:"events"`
}

type wsPREvent struct {
	TS    time.Time `json:"ts"`
	Who   string    `json:"who"`
	Type  string    `json:"type"` // comment | state
	Body  string    `json:"body"`
	State string    `json:"state"`
}

// wsTilePR is an open one in a tile's standing (GET /delegate/tile).
type wsTilePR struct {
	N        int    `json:"n"`
	Title    string `json:"title"`
	From     string `json:"from"`
	By       string `json:"by"`
	Kind     string `json:"kind"`
	Comments int    `json:"comments"`
	Updated  string `json:"updated"`
}

// wsPRTime is a moment of a PR's, to the minute.
func wsPRTime(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.UTC().Format("2006-01-02 15:04")
}

// wsPRFrom says where a PR came from.
func wsPRFrom(tile, user, kind string) string {
	from := ""
	switch {
	case tile != "" && user != "":
		from = tile + ", by " + user
	case tile != "" || user != "":
		from = orStr(tile, user)
	default:
		from = "the workspace's owner"
	}
	if kind == "builtin-update" {
		from += " (an update of a builtin, as xbin proposes it)"
	}
	return from
}

// wsStandingPRs is a tile's open pull requests in tile_status: xbin's facts
// outside, and what their authors called them in a frame.
func wsStandingPRs(tile string, prs []wsTilePR, open int) string {
	if open == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Pull requests open to it: %d", open)
	if open > len(prs) {
		fmt.Fprintf(&b, " (the newest %d are named)", len(prs))
	}
	b.WriteString(". Your person sees them under PRs in the tile's window. Research reads what one says and changes (the tile, and its number in the question). A tile agent in the tile acts on one, so its brief says the way: " +
		"to apply #N, `bx code pr fetch N | git am --3way`, check, then `bx code pr close N --merged -m \"…\"`; to turn it down, `bx code pr close N --rejected -m \"why\"`.\n")
	var rows []string
	for _, p := range prs {
		row := fmt.Sprintf("#%d \"%s\" from %s", p.N, clip(wsPlain(p.Title), 140), wsPlain(wsPRFrom(p.From, p.By, p.Kind)))
		if at, err := time.Parse(time.RFC3339, p.Updated); err == nil {
			row += ", last changed " + wsPRTime(at)
		}
		if p.Comments > 0 {
			row += fmt.Sprintf(", %d comment(s)", p.Comments)
		}
		rows = append(rows, row)
	}
	b.WriteString(wsData(tile, "the pull requests open to it, by the titles their authors gave them", strings.Join(rows, "\n")) + "\n")
	return b.String()
}

// --- the research subagent's tools ------------------------------------------------------

func wsPRSpecs() []toolSpec {
	return []toolSpec{
		{Type: "function", Function: funcDef{Name: "pr_list",
			Description: "List the pull requests on this tile — changes to its code proposed from another tile or by a person: number, title, who from, state, when, comments. Open ones unless state says otherwise.",
			Parameters: obj(nil, map[string]any{
				"state": map[string]any{"type": "string", "enum": []string{"open", "merged", "rejected", "withdrawn", "all"}, "description": "which ones (default open)"},
			})}},
		{Type: "function", Function: funcDef{Name: "pr_read",
			Description: "Read one pull request. With its number alone: what it says, its commits, the files it changes with the lines added and removed, its review thread — and the whole diff when that is short. " +
				"With file: that file's diff, at most 400 lines a call (offset reads on). With part: its message, its thread or the whole diff in full, paged the same way. " +
				"The tile's files (read, grep) are as they are now, without the pull request: compare the two to judge it.",
			Parameters: obj([]string{"n"}, map[string]any{
				"n":      intProp("the pull request's number"),
				"file":   strProp("one of the files it changes: its path, as the overview gives it"),
				"part":   map[string]any{"type": "string", "enum": []string{"message", "thread", "diff"}, "description": "read this part whole instead of the overview"},
				"offset": intProp("with file or part: the first line to read (default 1)"),
				"limit":  intProp("with file or part: lines to read (default 400)"),
			})}},
	}
}

// More runs the tools this reader has beside the files' (codeReaderKind.More).
func (r *wsReader) More(ctx context.Context, name string, args map[string]any) (string, error) {
	switch name {
	case "pr_list":
		return r.prList(ctx, args)
	case "pr_read":
		return r.prRead(ctx, args)
	}
	return "", fmt.Errorf("%s isn't a tool of this reader", name)
}

func (r *wsReader) prList(ctx context.Context, args map[string]any) (string, error) {
	state := strings.ToLower(strings.TrimSpace(str(args["state"])))
	switch state {
	case "":
		state = "open"
	case "all", "open", "merged", "rejected", "withdrawn":
	default:
		return "", errors.New("state: open, merged, rejected, withdrawn or all")
	}
	var prs []wsPR
	if err := r.ag.wsWith(ctx, r.s, func(sid string) (err error) {
		prs, err = wsX.PRs(ctx, sid, r.tile, strings.TrimPrefix(state, "all"))
		return
	}); err != nil {
		return "", wsWorded(err)
	}
	if len(prs) == 0 {
		if state == "all" {
			return r.tile + " has had no pull request.", nil
		}
		return fmt.Sprintf("%s has no %s pull request (state all lists every one it had).", r.tile, state), nil
	}
	var rows []string
	for i, p := range prs {
		if i == wsPRListMax {
			break
		}
		row := fmt.Sprintf("#%d %s \"%s\" from %s, filed %s", p.Number, p.State, clip(wsPlain(p.Title), 160), wsPlain(wsPRFrom(p.From.Component, p.From.User, p.Kind)), wsPRTime(p.Created))
		if p.Updated.After(p.Created) {
			row += ", last changed " + wsPRTime(p.Updated)
		}
		if p.Comments > 0 {
			row += fmt.Sprintf(", %d comment(s)", p.Comments)
		}
		rows = append(rows, row)
	}
	out := fmt.Sprintf("Pull requests on %s (%d), newest first; the titles are their authors' words:\n%s", r.tile, len(prs), strings.Join(rows, "\n"))
	if len(prs) > wsPRListMax {
		out += fmt.Sprintf("\n… and %d older", len(prs)-wsPRListMax)
	}
	return out, nil
}

// pr is pull request n with its series read. Its text is asked of xbind at
// every call — which judges the read anew — and its series, which never
// changes, once a run.
func (r *wsReader) pr(ctx context.Context, n int) (wsPR, []*wsPRCommit, error) {
	u := r.use()
	u.Lock()
	if u.files >= wsReadFiles || u.bytes >= wsReadBytes {
		err := r.spent(u)
		u.Unlock()
		return wsPR{}, nil, err
	}
	u.files++
	cs, have := u.prs[n]
	u.Unlock()
	var p wsPR
	if err := r.ag.wsWith(ctx, r.s, func(sid string) (err error) { p, err = wsX.PR(ctx, sid, r.tile, n); return }); err != nil {
		if wsMissing(err) {
			return wsPR{}, nil, fmt.Errorf("%s has no pull request #%d (pr_list lists what there is)", r.tile, n)
		}
		return wsPR{}, nil, wsWorded(err)
	}
	if !have {
		var series string
		if err := r.ag.wsWith(ctx, r.s, func(sid string) (err error) { series, err = wsX.PRSeries(ctx, sid, r.tile, n); return }); err != nil {
			return wsPR{}, nil, wsWorded(err)
		}
		cs = wsParseSeries(series)
		u.Lock()
		if u.prs == nil {
			u.prs = map[int][]*wsPRCommit{}
		}
		u.prs[n] = cs
		u.Unlock()
	}
	return p, cs, nil
}

// spent is the refusal of a subagent that has read its fill (u held).
func (r *wsReader) spent(u *wsUse) error {
	return fmt.Errorf("you have read %d files (%s) of this tile, which is this research's limit: answer now with what you found, and say what you could not read", u.files, humanBytes(u.bytes))
}

func (r *wsReader) prRead(ctx context.Context, args map[string]any) (string, error) {
	n := toInt(args["n"])
	if n <= 0 {
		if n = toInt(strings.TrimPrefix(strings.TrimSpace(str(args["n"])), "#")); n <= 0 {
			return "", errors.New("n: the pull request's number (pr_list lists them)")
		}
	}
	file, part := strings.TrimSpace(str(args["file"])), strings.ToLower(strings.TrimSpace(str(args["part"])))
	p, cs, err := r.pr(ctx, n)
	if err != nil {
		return "", err
	}
	out := ""
	switch {
	case file != "":
		var lines []string
		if file, lines, err = wsPRFileDiff(cs, file); err != nil {
			return "", err
		}
		out = wsPRPage(fmt.Sprintf("#%d, what it changes in %s", n, file), lines, args)
	case part == "message":
		out = wsPRPage(fmt.Sprintf("#%d, its message", n), wsPRLines(orStr(p.Message, "(it has none)")), args)
	case part == "thread":
		out = wsPRPage(fmt.Sprintf("#%d, its review thread", n), wsPRLines(orStr(wsPRThread(p, 0), "(nobody has written in it)")), args)
	case part == "diff":
		out = wsPRPage(fmt.Sprintf("#%d, its whole diff", n), wsPRDiff(cs), args)
	case part != "":
		return "", errors.New("part: message, thread or diff")
	default:
		out = wsPROverview(r.tile, p, cs)
	}
	u := r.use()
	u.Lock()
	u.bytes += len(out)
	u.Unlock()
	return out, nil
}

// wsPROverview is a pull request at a glance, and its diff when that fits.
func wsPROverview(tile string, p wsPR, cs []*wsPRCommit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Pull request #%d on %s: %s. From %s. Filed %s UTC", p.Number, tile, p.State, wsPlain(wsPRFrom(p.From.Component, p.From.User, p.Kind)), wsPRTime(p.Created))
	if p.Updated.After(p.Created) {
		fmt.Fprintf(&b, ", last changed %s", wsPRTime(p.Updated))
	}
	b.WriteString(".\n")
	if p.Base != "" {
		fmt.Fprintf(&b, "Made against the tile's commit %s; its code may have changed since.\n", clip(wsPlain(p.Base), 64))
	}
	msg := strings.TrimSpace(p.Message)
	words := "Title: " + wsPlain(p.Title)
	if msg != "" {
		words += "\n\n" + clip(msg, wsPRTextChars)
	}
	b.WriteString(wsData(tile, fmt.Sprintf("what pull request #%d says of itself", p.Number), words) + "\n")
	if len(msg) > wsPRTextChars {
		b.WriteString("(its message is longer: part message reads it whole)\n")
	}
	if subjects := wsPRSubjects(cs); subjects != "" {
		b.WriteString(subjects)
	}
	files := wsPRFiles(cs)
	add, del := 0, 0
	for _, f := range files {
		add, del = add+f.Add, del+f.Del
	}
	fmt.Fprintf(&b, "Files changed: %d (+%d -%d)\n", len(files), add, del)
	for i, f := range files {
		if i == wsPRFilesMax {
			fmt.Fprintf(&b, "… and %d more\n", len(files)-i)
			break
		}
		fmt.Fprintf(&b, "- %s", clip(wsPlain(f.Path), 240))
		if f.What != "" {
			fmt.Fprintf(&b, " (%s)", clip(wsPlain(f.What), 260))
		}
		if f.Bin {
			b.WriteString(" binary")
		} else {
			fmt.Fprintf(&b, " +%d -%d", f.Add, f.Del)
		}
		if len(cs) > 1 {
			fmt.Fprintf(&b, ", in commit %s", wsPRNums(f.Commits))
		}
		b.WriteString("\n")
	}
	if thread := wsPRThread(p, wsPRTextChars); thread != "" {
		b.WriteString(wsData(tile, fmt.Sprintf("the review thread of pull request #%d", p.Number), thread) + "\n")
	} else {
		b.WriteString("Review thread: nobody has written in it.\n")
	}
	diff := strings.Join(wsPRDiff(cs), "\n")
	if len(diff) > wsPRWhole {
		return b.String() + "The diff is long: read it a file at a time (file), or through (part diff)."
	}
	return b.String() + "The whole diff:\n" + diff
}

// wsPRSubjects is the series' commits, one a line with its message under it
// ("" for a bare diff).
func wsPRSubjects(cs []*wsPRCommit) string {
	var b strings.Builder
	n := 0
	for i, c := range cs {
		if c.Subject == "" && c.Author == "" {
			continue
		}
		if n++; n > 40 {
			fmt.Fprintf(&b, "… and %d more\n", len(cs)-i)
			break
		}
		fmt.Fprintf(&b, "%d. %s (%s)\n", i+1, clip(wsPlain(c.Subject), 200), clip(wsPlain(orStr(c.Author, "no author named")), 80))
		if body := wsPlain(c.Body); body != "" {
			fmt.Fprintf(&b, "   %s\n", clip(body, 400))
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("Commits: %d\n%s", len(cs), b.String())
}

// wsPRThread is what was written and decided about it, oldest first — with
// most, the newest that fit in so many bytes.
func wsPRThread(p wsPR, most int) string {
	var rows []string
	left, cut := most, 0
	for i := len(p.Events) - 1; i >= 0; i-- {
		e := p.Events[i]
		row := fmt.Sprintf("%s %s ", wsPRTime(e.TS), wsPlain(e.Who))
		if e.Type == "state" {
			row += "closed it as " + wsPlain(e.State)
		} else {
			row += "wrote"
		}
		if e.Body != "" {
			body := e.Body
			if most > 0 {
				body = clip(body, max(most/3, 400))
			}
			row += ":\n" + body
		}
		if most > 0 && len(rows) > 0 && len(row) > left {
			cut = i + 1
			break
		}
		left -= len(row)
		rows = append(rows, row)
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	if cut > 0 {
		rows = append([]string{fmt.Sprintf("(%d older: part thread reads it whole)", cut)}, rows...)
	}
	return strings.Join(rows, "\n")
}

// wsPRDiff is the series' diffs in order, each commit's under its subject.
func wsPRDiff(cs []*wsPRCommit) []string {
	var out []string
	for i, c := range cs {
		if len(cs) > 1 {
			out = append(out, fmt.Sprintf("=== commit %d of %d: %s", i+1, len(cs), clip(wsPlain(c.Subject), 200)))
		}
		for _, f := range c.Files {
			out = append(out, f.Diff...)
		}
	}
	return out
}

// wsPRFileDiff is what the series does to one file, by its path or the end
// of it where only one fits.
func wsPRFileDiff(cs []*wsPRCommit, name string) (string, []string, error) {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "./"), "/")
	var fits []string
	path := ""
	for _, f := range wsPRFiles(cs) {
		if f.Path == name {
			path = f.Path
			break
		}
		if strings.HasSuffix(f.Path, "/"+name) || strings.HasPrefix(f.What, "renamed from "+name) {
			fits = append(fits, f.Path)
		}
	}
	switch {
	case path != "":
	case len(fits) == 1:
		path = fits[0]
	case len(fits) > 1:
		return "", nil, fmt.Errorf("it changes several files that end in %s: %s", clip(name, 120), clip(strings.Join(fits, ", "), 600))
	default:
		return "", nil, fmt.Errorf("it doesn't change a file %s (the overview, with its number alone, lists what it changes)", clip(name, 120))
	}
	var out []string
	for i, c := range cs {
		for _, f := range c.Files {
			if f.Path != path {
				continue
			}
			if len(cs) > 1 {
				out = append(out, fmt.Sprintf("=== commit %d of %d: %s", i+1, len(cs), clip(wsPlain(c.Subject), 200)))
			}
			out = append(out, f.Diff...)
		}
	}
	return path, out, nil
}

// wsPRPage is the page of lines that offset and limit ask for.
func wsPRPage(what string, lines []string, args map[string]any) string {
	off := max(toInt(args["offset"]), 1)
	limit := toInt(args["limit"])
	if limit <= 0 || limit > wsReadLines {
		limit = wsReadLines
	}
	if off > len(lines) {
		return fmt.Sprintf("%s: %d lines; offset %d is past the end", what, len(lines), off)
	}
	var b strings.Builder
	last := off - 1
	for i := off - 1; i < min(off-1+limit, len(lines)) && b.Len() < wsReadChars; i++ {
		b.WriteString(clip(lines[i], 2000) + "\n")
		last = i + 1
	}
	head := fmt.Sprintf("%s (lines %d-%d of %d):\n", what, off, last, len(lines))
	if last < len(lines) {
		return head + b.String() + fmt.Sprintf("(%d more lines: offset %d)", len(lines)-last, last+1)
	}
	return head + b.String()
}

func wsPRLines(s string) []string { return strings.Split(strings.TrimRight(s, "\n"), "\n") }

// wsPRNums is a file's commits in words: "1", "1, 3".
func wsPRNums(ns []int) string {
	return wsPRSpaces.ReplaceAllString(strings.Trim(fmt.Sprint(ns), "[]"), ", ")
}

var wsPRSpaces = regexp.MustCompile(` +`)
