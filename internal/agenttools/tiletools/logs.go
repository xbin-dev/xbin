package tiletools

// logs.go — tile_logs: a backend's log lines, as GET /api/xbin/logs serves
// them to `bx logs` (internal/obs/logs.go: its last MiB at most), cut to
// what a model can use: the last N lines, from a generation or a time on,
// filtered by a substring or a regexp, newest last, saying when it was cut.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
)

const (
	logsTail      = 1 << 20  // what one call reads of the log: the route's own most
	logsDefault   = 100      // lines, by default
	logsMaxLines  = 1000     // lines, at most
	logsMaxText   = 48 << 10 // the lines' text, at most
	logsLineBytes = 2000     // one line, at most
)

const logsSchema = `{"type":"object","properties":{` +
	`"deployment":{"type":"string","description":"Whose log: a deployment's name (default: the one this session calls)."},` +
	`"lines":{"type":"integer","minimum":1,"maximum":1000,"description":"How many of the last lines (default 100)."},` +
	`"since_generation":{"type":"integer","minimum":1,"description":"Only lines from that generation's start on (tile_status names the current one)."},` +
	`"since":{"type":"string","description":"Only what was logged from a time on: RFC 3339, or a duration ago such as 10m or 90s."},` +
	`"filter":{"type":"string","description":"Only lines holding this text (case does not matter)."},` +
	`"regexp":{"type":"string","description":"Only lines matching this RE2 regular expression (instead of filter)."}` +
	`},"additionalProperties":false}`

func (t *tools) logsTool() agenttools.Tool {
	return agenttools.Tool{
		Name:  "tile_logs",
		Title: "Tile backend logs",
		Description: "A backend's log, newest last: what it printed (stdout and stderr), with xbind's markers where each generation started or " +
			"stopped and where a deploy failed with the compiler's output. The last 100 lines by default; narrow it to a generation, a time, " +
			"or lines holding some text. For any deployment of this tile. Use it when the backend failed, misbehaves, or after a deploy; " +
			"tile_status says whether it runs.",
		Schema:  json.RawMessage(logsSchema),
		Several: &agenttools.Words{Schema: withTile(logsSchema, tileOrFirst)},
		Offered: withAPI,
		Handle:  t.several("tile_logs", t.logs, nil),
	}
}

// logsFacts is tile_logs's structured content.
type logsFacts struct {
	Tile       string `json:"tile"`
	Deployment string `json:"deployment,omitempty"`
	Shown      int    `json:"shown"`   // lines in the text (they are not repeated here)
	Matched    int    `json:"matched"` // lines that passed the filters
	Read       int    `json:"read"`    // lines read
	Cut        bool   `json:"cut"`     // older matching lines are not shown
	ReadAll    bool   `json:"readAll"` // the whole log was read (not only its last MiB)
	Generation int    `json:"generation,omitempty"`
	StartedAt  string `json:"generationStartedAt,omitempty"`
}

type logsArgs struct {
	Deployment      string `json:"deployment"`
	Lines           int    `json:"lines"`
	SinceGeneration int    `json:"since_generation"`
	Since           string `json:"since"`
	Filter          string `json:"filter"`
	Regexp          string `json:"regexp"`
}

func (t *tools) logs(ctx context.Context, s agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
	var a logsArgs
	if err := agenttools.DecodeArgs(args, &a); err != nil {
		return agenttools.Result{}, err
	}
	p, refused := who(s)
	if refused != nil {
		return *refused, nil
	}
	if a.Lines == 0 {
		a.Lines = logsDefault
	}
	if a.Lines < 1 || a.Lines > logsMaxLines {
		return agenttools.Errorf("lines is 1 to %d", logsMaxLines), nil
	}
	var re *regexp.Regexp
	switch {
	case a.Filter != "" && a.Regexp != "":
		return agenttools.Errorf("give filter or regexp, not both"), nil
	case a.Regexp != "":
		var err error
		if re, err = regexp.Compile(a.Regexp); err != nil {
			return agenttools.Errorf("regexp: %v", err), nil
		}
	}
	var since time.Time
	if a.Since != "" {
		var err error
		if since, err = t.sinceArg(a.Since); err != nil {
			return agenttools.Errorf("since: %v", err), nil
		}
	}
	q := url.Values{"component": {s.Tile}, "tail": {strconv.Itoa(logsTail)}}
	if a.Deployment != "" {
		q.Set("deployment", a.Deployment)
	}
	r := t.get(ctx, p, "/api/xbin/logs", q, logsTail+1)
	who := s.Tile
	if dep := r.header.Get("X-XBin-Deployment"); dep != "" {
		who += "+" + dep
	} else if a.Deployment != "" {
		who += "+" + a.Deployment
	}
	if r.status == http.StatusNotFound && strings.Contains(string(r.body), "no logs yet") {
		return result(fmt.Sprintf("%s has no log yet: its backend hasn't started since its log began (a static tile has none; a deployment's backend starts on its first request or deploy). tile_status says how it stands.", who),
			logsFacts{Tile: s.Tile, Deployment: a.Deployment}), nil
	}
	if !r.ok() {
		e := r.err()
		if e.Status == http.StatusNotFound && a.Deployment != "" {
			return agenttools.Errorf("%s (tile_status lists the deployments)", e.Msg), nil
		}
		return agenttools.Errorf("%s", refusalText(e)), nil
	}
	whole := len(r.body) < logsTail
	return t.logsAnswer(who, s.Tile, a, r.body, whole, re, since), nil
}

// sinceArg is a since argument: an RFC 3339 time, or a duration ago.
func (t *tools) sinceArg(v string) (time.Time, error) {
	if ts, err := time.Parse(time.RFC3339, v); err == nil {
		return ts, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return time.Time{}, fmt.Errorf("%q is neither an RFC 3339 time nor a duration such as 10m", v)
	}
	return t.now().Add(-d), nil
}

// logMarker is one of xbind's lines in a backend's log: "--- gen 12 start
// 2026-12-16T10:42:03Z ---", "--- deploy of c:3f2a1c9 failed <time> ---",
// "--- gen 12 stopped: … ---" — the generation it starts, and its time.
var (
	logMarkerRE = regexp.MustCompile(`^--- (.*) ---$`)
	logGenRE    = regexp.MustCompile(`^gen (\d+) start (\S+)$`)
)

type logLine struct {
	text   string
	marker bool
	gen    int       // a generation's start marker: its number
	at     time.Time // a marker's time, when it has one
}

// parseLog splits a log into lines, reading xbind's markers; whole says
// the text starts at the log's start (else its first line may be partial,
// and is dropped).
func parseLog(body []byte, whole bool) []logLine {
	text := strings.ToValidUTF8(string(body), "�")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	raw := strings.Split(text, "\n")
	if !whole && len(raw) > 1 {
		raw = raw[1:]
	}
	out := make([]logLine, 0, len(raw))
	for _, l := range raw {
		l = strings.TrimSuffix(l, "\r")
		ll := logLine{text: l}
		if m := logMarkerRE.FindStringSubmatch(l); m != nil {
			ll.marker = true
			if g := logGenRE.FindStringSubmatch(m[1]); g != nil {
				ll.gen, _ = strconv.Atoi(g[1])
				ll.at, _ = time.Parse(time.RFC3339, g[2])
			} else if f := strings.Fields(m[1]); len(f) > 0 {
				ll.at, _ = time.Parse(time.RFC3339, f[len(f)-1])
			}
		}
		out = append(out, ll)
	}
	return out
}

// logsAnswer cuts the log to what the arguments ask for and words it.
func (t *tools) logsAnswer(who, tile string, a logsArgs, body []byte, whole bool, re *regexp.Regexp, since time.Time) agenttools.Result {
	lines := parseLog(body, whole)
	f := logsFacts{Tile: tile, Deployment: a.Deployment, Read: len(lines), ReadAll: whole}
	// the current generation: the last start marker
	cur := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].gen > 0 {
			cur = i
			break
		}
	}
	if cur >= 0 {
		f.Generation = lines[cur].gen
		if !lines[cur].at.IsZero() {
			f.StartedAt = lines[cur].at.UTC().Format(time.RFC3339)
		}
	}
	var head strings.Builder
	from := 0
	switch {
	case a.SinceGeneration > 0:
		from = -1
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i].gen == a.SinceGeneration {
				from = i
				break
			}
		}
		if from < 0 {
			text := fmt.Sprintf("%s's log holds no start of generation %d", who, a.SinceGeneration)
			if !whole {
				text += " in its last MiB"
			}
			if f.Generation > 0 {
				text += fmt.Sprintf("; the newest is generation %d", f.Generation)
			}
			return result(text+".", f)
		}
	case !since.IsZero():
		from = -1
		for i, l := range lines {
			if l.marker && !l.at.IsZero() && !l.at.Before(since) {
				from = i
				break
			}
		}
		if from < 0 {
			// nothing xbind stamped since then: the current generation, said so
			from = max(cur, 0)
			fmt.Fprintf(&head, "No generation started since %s; these are the lines of the current one", since.Local().Format("15:04:05"))
			if cur >= 0 {
				fmt.Fprintf(&head, " (generation %d, started %s)", f.Generation, lines[cur].at.Local().Format("15:04:05"))
			}
			head.WriteString(". A backend's own lines carry no time.\n")
		}
	}
	var picked []logLine
	for _, l := range lines[from:] {
		if keep(l.text, a.Filter, re) {
			picked = append(picked, l)
		}
	}
	f.Matched = len(picked)
	if len(picked) > a.Lines {
		picked, f.Cut = picked[len(picked)-a.Lines:], true
	}
	// at most logsMaxText of text: the oldest lines go first
	size := 0
	start := len(picked)
	for start > 0 {
		n := len(clip(picked[start-1].text, logsLineBytes)) + 1
		if size+n > logsMaxText {
			f.Cut = true
			break
		}
		size += n
		start--
	}
	picked = picked[start:]
	f.Shown = len(picked)
	// the head: whose log, what was read, what is shown
	var what string
	switch {
	case len(lines) == 0:
		return result(fmt.Sprintf("%s's log is empty.", who), f)
	case a.Filter != "" || re != nil:
		what = fmt.Sprintf("%d of %d matching lines", len(picked), f.Matched)
	default:
		what = fmt.Sprintf("the last %d lines", len(picked))
	}
	fmt.Fprintf(&head, "%s log: %s (of %d read", who, what, len(lines))
	if !whole {
		head.WriteString(", the log's last MiB")
	}
	head.WriteString(")")
	if f.Generation > 0 {
		fmt.Fprintf(&head, "; the newest generation is %d", f.Generation)
		if f.StartedAt != "" {
			if a := t.ago(f.StartedAt); a != "" {
				fmt.Fprintf(&head, ", started %s", a)
			}
		}
	}
	head.WriteString(".\n")
	var b strings.Builder
	b.WriteString(head.String())
	if f.Cut {
		fmt.Fprintf(&b, "[%d older line(s) not shown: ask for more with lines=, or narrow with filter, regexp, since_generation or since]\n", f.Matched-len(picked))
	}
	if len(picked) == 0 {
		b.WriteString("(no line matches)\n")
	}
	for _, l := range picked {
		b.WriteString(clip(l.text, logsLineBytes) + "\n")
	}
	return result(b.String(), f)
}

func keep(line, filter string, re *regexp.Regexp) bool {
	switch {
	case re != nil:
		return re.MatchString(line)
	case filter != "":
		return strings.Contains(strings.ToLower(line), strings.ToLower(filter))
	}
	return true
}
