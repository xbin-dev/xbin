// ws_tools_files.go — session files as the model uses them (D379; the
// store and its rules: ws_files.go): file_write, file_edit and file_read,
// shaped like the notebook's tools; plan_propose {from} and tile_call
// {body_from}, which use a file by reference — its content never sent
// again; and the plan kept unasked: an inline plan_propose whose arguments
// parse as a plan is saved as plan-<n>.json, and its answer says so in one
// closing sentence. "Change a part, dry-run again" is one small file_edit
// and plan_propose {from, dry_run: true}; proposing it for real costs
// nothing more.
//
// The names are those of the template's own file tools (files.go), whose
// toolset the workspace class doesn't have: a workspace conversation is
// offered these and runs these (coordShadows, coord_tools.go); every other
// conversation the template's.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsSessFilePage is the most of a file one file_read returns.
const wsSessFilePage = 32 << 10

func wsSessFileTools() []coordTool {
	name := strProp("the file's name: lowercase letters, digits, . _ - (plan.json, brief-crm.md)")
	return []coordTool{
		{Spec: toolSpec{Type: "function", Function: funcDef{Name: "file_write",
			Description: "Make or replace a session file: text of this conversation alone — a plan, a brief, a call's body — written once, then used by name instead of being sent again: plan_propose {from} proposes the plan a file holds, tile_call {body_from} sends a file as the body. " +
				"Each plan you send plan_propose inline is kept as one unasked (plan-1.json…). At most 256 KiB a file, 16 files and 1 MiB a conversation: a new file past that replaces the ones unused longest. " +
				"Writing proposes, asks and runs nothing. A file goes after 24 h unused, and one a request was made from once that request is decided.",
			Parameters: obj([]string{"name", "text"}, map[string]any{
				"name": name,
				"text": strProp("the whole file (a plan: {\"title\": …, \"changes\": [{\"kind\", \"args\", \"why\"}…]} as JSON)"),
			})}},
			Run: wsTool(wsFileWriteTool)},
		{Spec: toolSpec{Type: "function", Function: funcDef{Name: "file_edit",
			Description: "Replace an exact piece of a session file's text — old must occur in it exactly once, unless all — instead of writing it again. For a .json file the answer says whether it is still valid JSON, and where it breaks if not. " +
				"Nothing is proposed or run: use the file again by name (plan_propose {from, dry_run: true} describes a changed plan).",
			Parameters: obj([]string{"name", "old", "new"}, map[string]any{
				"name": name,
				"old":  strProp("the exact text to replace, as the file has it"),
				"new":  strProp("its replacement (empty deletes it)"),
				"all":  boolProp("true: replace every occurrence of old"),
			})}},
			Run: wsTool(wsFileEditTool)},
		{Spec: toolSpec{Type: "function", Function: funcDef{Name: "file_read",
			Description: "Read a session file's text by name. With no name: this conversation's files, each with its size, when it was last used and the request it is held for. A read.",
			Parameters: obj(nil, map[string]any{
				"name":   name,
				"offset": intProp("character offset to start from, for a long file"),
			})}},
			Run: wsTool(wsFileReadTool)},
	}
}

// --- the tools -------------------------------------------------------------------------

func wsFileWriteTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	name, err := wsSessFileName(str(c.Args["name"]))
	if err != nil {
		return "", err
	}
	text, ok := c.Args["text"].(string)
	if !ok {
		return "", errors.New("text: the whole file, as a string")
	}
	made, before, gone, err := ag.db.wsPutSessFile(s, name, text)
	if err != nil {
		return "", err
	}
	out := fmt.Sprintf("Wrote %s, a new session file (%s).", name, humanBytes(len(text)))
	if !made {
		out = fmt.Sprintf("Replaced %s (%s; it was %s).", name, humanBytes(len(text)), humanBytes(before))
	}
	if len(gone) > 0 {
		out += fmt.Sprintf(" To make room, %s went (not held, unused longest).", strings.Join(gone, ", "))
	}
	if strings.HasSuffix(name, ".json") {
		if where := wsJSONWhere(text); where != "" {
			out += " It is not valid JSON: " + where + " — mend it with file_edit."
		}
	}
	f, err := ag.db.wsSessFileOf(s, name)
	if err == nil {
		out += ag.wsSessFileHeld(f)
	}
	return out, nil
}

func wsFileEditTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	f, err := ag.db.wsSessFileOf(s, str(c.Args["name"]))
	if err != nil {
		return "", err
	}
	oldS, newS := str(c.Args["old"]), str(c.Args["new"])
	switch {
	case oldS == "":
		return "", errors.New("old: the exact text to replace (to write the whole file again, file_write)")
	case oldS == newS:
		return "", errors.New("old and new are the same: nothing to change")
	}
	all := c.Args["all"] == true
	ed, err := applyEdit(f.Text, oldS, newS, all, f.Name, "file_read")
	if err != nil {
		return "", errors.New(wsEditWords.Replace(err.Error()))
	}
	wasJSON := wsJSONWhere(f.Text) == ""
	if err := ag.db.wsEditSessFile(s, f, ed.Updated); err != nil {
		return "", err
	}
	out := fmt.Sprintf("Changed %s: %s (now %s).", f.Name, wsEditWords.Replace(editWhat(ed, all)), humanBytes(f.Bytes))
	if strings.HasSuffix(f.Name, ".json") {
		switch where := wsJSONWhere(f.Text); {
		case where == "" && wasJSON:
			out += " It is still valid JSON."
		case where == "":
			out += " It is valid JSON now."
		case wasJSON:
			out += " It is no longer valid JSON: " + where + " — mend it with file_edit."
		default:
			out += " It is not valid JSON yet: " + where + "."
		}
	}
	return out + ag.wsSessFileHeld(f), nil
}

// wsEditWords is applyEdit's words (files.go's parameters) in file_edit's.
var wsEditWords = strings.NewReplacer("old_string", "old", "new_string", "new", "set replace_all", "set all: true", "replace_all", "all")

func wsFileReadTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	if strings.TrimSpace(str(c.Args["name"])) == "" {
		return ag.wsSessFileList(s), nil
	}
	f, err := ag.db.wsSessFileOf(s, str(c.Args["name"]))
	if err != nil {
		return "", err
	}
	state := "not held: it goes after 24 h unused"
	if f.Request != 0 {
		state = "held for " + ag.wsHeldFor(s, f.Request) + ", which waits for your person"
	}
	return fmt.Sprintf("%s — %s, %s. Its text:\n%s", f.Name, humanBytes(f.Bytes), state, wsPaged(f.Text, toInt(c.Args["offset"]), wsSessFilePage)), nil
}

// wsSessFileList is file_read with no name: the conversation's files.
func (ag *Agent) wsSessFileList(s *wsSession) string {
	files := ag.db.wsSessFiles(s)
	if len(files) == 0 {
		return "This conversation has no session files: file_write makes one, and each plan you send plan_propose inline is kept as one."
	}
	total := 0
	var b strings.Builder
	fmt.Fprintf(&b, "%d session file(s) of this conversation:\n", len(files))
	for _, f := range files {
		total += f.Bytes
		what := "not held: it goes after 24 h unused"
		if f.Request != 0 {
			what = "held for " + ag.wsHeldFor(s, f.Request) + ", kept while it waits"
		}
		used := "used just now"
		if age := wsSessFileAge(f.Used); age != "now" {
			used = "last used " + age + " ago"
		}
		fmt.Fprintf(&b, "- %s — %s, %s, %s\n", f.Name, humanBytes(f.Bytes), used, what)
	}
	fmt.Fprintf(&b, "Together %s of %d KiB, %d of %d files.", humanBytes(total), wsSessFilesBytes>>10, len(files), wsSessFilesMax)
	return b.String()
}

// wsHeldFor is a request a file is held for, in a few words: "request 3
// (a plan of 2 change(s): Notes)".
func (ag *Agent) wsHeldFor(s *wsSession, id int64) string {
	if r, err := ag.db.wsReq(id); err == nil && r.Run == s.Run {
		return fmt.Sprintf("request %d (%s)", id, clip(wsPlain(r.Title), 100))
	}
	return fmt.Sprintf("request %d", id)
}

// wsSessFileHeld is what a write or an edit of a held file adds: what the
// person reviews doesn't change until it is filed again, and how.
func (ag *Agent) wsSessFileHeld(f *wsSessFile) string {
	if f.Request == 0 {
		return ""
	}
	r, err := ag.db.wsReq(f.Request)
	if err != nil {
		return ""
	}
	again := fmt.Sprintf("plan_propose {from: %q, replaces: %d}", f.Name, f.Request)
	if r.Kind != wsReqChangeSet {
		again = fmt.Sprintf("the tile_call again with body_from %q and replaces: %d", f.Name, f.Request)
	}
	return fmt.Sprintf(" It is held for request %d, which waits for your person: what they review doesn't change until you file it again — %s.", f.Request, again)
}

// --- a file a call uses -----------------------------------------------------------------

// How a call uses its file again.
const (
	wsUsePlan = "plan" // plan_propose {from}
	wsUseBody = "body" // tile_call {body_from}
)

// wsFileUse is the session file a call keeps or uses, and what came of it.
type wsFileUse struct {
	f        *wsSessFile
	use      string
	kept     bool  // this call kept it (the plan was sent inline)
	req      int64 // the request made from it (0: none)
	dead     bool  // xbin can't apply a line of it as it stands
	restored bool  // its request ended during the call, which made none: kept again, not held
}

type wsFileUseKey struct{}

// wsSessFileSeamKey carries a test's seam (func(at string)) into a call:
// "read" once its file is read, before what it holds is checked and used;
// "bind" once a request is made from it and its row added, before the file
// is held for it — where a settle arriving at the wrong moment is forced
// (ws_files_test.go). Never set outside the tests.
type wsSessFileSeamKey struct{}

func wsSessFileSeam(ctx context.Context, at string) {
	if f, _ := ctx.Value(wsSessFileSeamKey{}).(func(string)); f != nil {
		f(at)
	}
}

// wsKeepWarned: keeping a plan as a file failed and was logged (once a process).
var wsKeepWarned atomic.Bool

// wsFileUseIn is the file the call running in ctx keeps or uses (nil none).
func wsFileUseIn(ctx context.Context) *wsFileUse {
	u, _ := ctx.Value(wsFileUseKey{}).(*wsFileUse)
	return u
}

// wsSessFileBlocked marks the call's file as a plan xbin can't apply a line of.
func wsSessFileBlocked(ctx context.Context, blocked bool) {
	if u := wsFileUseIn(ctx); u != nil && u.f != nil && blocked {
		u.dead = true
	}
}

// wsSessFileRequested holds the call's file for the request made from it
// (before that request replaces anything, so a file whose request is
// replaced from itself is kept) and is the sentence the filing ends with
// ("": no file).
func (ag *Agent) wsSessFileRequested(ctx context.Context, s *wsSession, requestID int64) string {
	u := wsFileUseIn(ctx)
	if u == nil || u.f == nil {
		return ""
	}
	wsSessFileSeam(ctx, "bind")
	u.req = requestID
	if !ag.db.wsBindSessFile(s, u.f, requestID) { // (the request was decided that fast: its file went with it)
		u.f = nil
		return ""
	}
	n := u.f.Name
	if u.use == wsUseBody {
		return fmt.Sprintf("Its body is %s, kept while request %d waits: to change the call, file_edit, then the same tile_call with body_from %q and replaces: %d.", n, requestID, n, requestID)
	}
	return fmt.Sprintf("It is request %d; %s is kept while it waits: to change it, file_edit, then plan_propose {from: %q, replaces: %d}.", requestID, n, n, requestID)
}

// wsSessFileStill is u once the call is over. A file the call used and made
// no request from, whose row went meanwhile — the request it was held for
// was decided or withdrawn between the call's read of it and its end (the
// settle deletes the file held for it) — is kept again, not held, as the
// call holds it: the model was using it. (A filing's file is written whole
// by its bind, wsBindSessFile.)
func (d *DB) wsSessFileStill(s *wsSession, u *wsFileUse) *wsFileUse {
	if u.f == nil || u.req != 0 || d.wsOne(`SELECT 1 FROM ws_files WHERE run_id=? AND owner=? AND name=?`, s.Run, s.Owner, u.f.Name) == 1 {
		return u
	}
	if d.wsRestoreSessFile(s, u.f) {
		u.restored = true
	} else {
		u.f = nil
	}
	return u
}

// wsHeldAgain refuses a held file used for a new request that doesn't
// replace the one it is held for: the same plan, or the same call, filed
// twice ("" — it may be used).
func (ag *Agent) wsHeldAgain(s *wsSession, f *wsSessFile, c coordCall) error {
	if f.Request == 0 || c.Args["dry_run"] == true {
		return nil
	}
	rep := strings.TrimSpace(fmt.Sprint(orAny(c.Args["replaces"], "")))
	if old := ag.db.wsFindReq(s.Run, rep); rep != "" && rep != "0" && old != nil && old.ID == f.Request {
		return nil
	}
	if r, err := ag.db.wsReq(f.Request); err == nil && r.Kind != wsReqChangeSet {
		return fmt.Errorf("%s is held for request %d, which waits for your person: a call from it again would ask twice. To change that call, the same tile_call with body_from %q and replaces: %d", f.Name, f.Request, f.Name, f.Request)
	}
	return fmt.Errorf("%s is held for request %d, which waits for your person: proposing it again would file the same plan twice. To change that plan, plan_propose {from: %q, replaces: %d}", f.Name, f.Request, f.Name, f.Request)
}

// --- plan_propose {from}, and the plan kept unasked ---------------------------------------

// wsPlanFileLine is one line of a plan file, as the model wrote it.
type wsPlanFileLine struct {
	Kind string         `json:"kind"`
	Args map[string]any `json:"args"`
	Why  string         `json:"why"`
}

// wsPlanFile is what a plan file holds: plan_propose's title and changes.
type wsPlanFile struct {
	Title   string           `json:"title"`
	Changes []wsPlanFileLine `json:"changes"`
}

// wsPlanOfArgs is a plan_propose call's plan, when its arguments parse as
// a title and one to twenty changes (ok false: they don't, and nothing is
// kept — the tool's own checks answer such a call).
func wsPlanOfArgs(args map[string]any) (wsPlanFile, bool) {
	var p wsPlanFile
	if coordArgs(map[string]any{"title": args["title"], "changes": args["changes"]}, &p) != nil || len(p.Changes) < 1 || len(p.Changes) > 20 {
		return wsPlanFile{}, false
	}
	return p, true
}

// wsPlanFileText is p as a plan file is written: indented JSON in a
// stable layout — the title, then one change after another, each key of
// its args on a line of its own (keys in order, each value compact) — so
// an exact piece is easy to pick out and to get right.
func wsPlanFileText(p wsPlanFile) string {
	var b strings.Builder
	b.WriteString("{\n  \"title\": " + wsCompact(p.Title) + ",\n  \"changes\": [\n")
	for i, l := range p.Changes {
		b.WriteString("    {\n      \"kind\": " + wsCompact(l.Kind) + ",\n      \"args\": {")
		keys := make([]string, 0, len(l.Args))
		for k := range l.Args {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for j, k := range keys {
			b.WriteString("\n        " + wsCompact(k) + ": " + wsCompact(l.Args[k]))
			if j < len(keys)-1 {
				b.WriteString(",")
			}
		}
		if len(keys) > 0 {
			b.WriteString("\n      ")
		}
		b.WriteString("},\n      \"why\": " + wsCompact(l.Why) + "\n    }")
		if i < len(p.Changes)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("  ]\n}\n")
	return b.String()
}

// wsPlanFileOf is the plan f holds, or why it holds none, in words.
func wsPlanFileOf(f *wsSessFile) (wsPlanFile, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(f.Text), &raw); err != nil {
		where := wsJSONWhere(f.Text)
		if where == "" {
			where = "it isn't an object"
		}
		return wsPlanFile{}, fmt.Errorf("%s isn't a plan: %s. A plan file holds {\"title\": …, \"changes\": [{\"kind\", \"args\", \"why\"}…]} as JSON — mend it with file_edit", f.Name, where)
	}
	for k := range raw {
		if k != "title" && k != "changes" {
			return wsPlanFile{}, fmt.Errorf("%s holds %q: a plan file holds only title and changes — dry_run and replaces go in plan_propose's call. Mend it with file_edit", f.Name, clip(k, 40))
		}
	}
	var p wsPlanFile
	if err := json.Unmarshal([]byte(f.Text), &p); err != nil {
		return wsPlanFile{}, fmt.Errorf("%s isn't a plan: title is text and changes a list of {kind, args (an object), why} (%v). Mend it with file_edit", f.Name, err)
	}
	return p, nil
}

// wsPlanFrom is plan_propose with session files: an inline plan is kept as
// one first; {from} proposes the plan a file holds — refused when the file
// is held for a plan that waits and replaces names anything but that.
func wsPlanFrom(f func(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error)) func(context.Context, *Agent, *wsSession, coordCall) (string, error) {
	return func(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
		from := ""
		if v := c.Args["from"]; v != nil {
			from = strings.TrimSpace(fmt.Sprint(v))
		}
		if from == "" {
			u, note := &wsFileUse{use: wsUsePlan}, ""
			if p, ok := wsPlanOfArgs(c.Args); ok {
				// keeping a file never makes a proposal fail: on an error the call goes on without one, unsaid
				if sf, why, err := ag.db.wsKeepPlanFile(s, wsPlanFileText(p)); err != nil {
					if wsKeepWarned.CompareAndSwap(false, true) {
						log.Printf("warn: workspace agent: a plan could not be kept as a session file, so plan_propose goes on without one (logged once): %v", err)
					}
				} else {
					u.f, u.kept, note = sf, sf != nil, why
				}
			} else if c.Args["title"] == nil && c.Args["changes"] == nil {
				return "", errors.New("plan_propose takes from (a session file's name, plan.json) or title and changes")
			}
			out, err := f(context.WithValue(ctx, wsFileUseKey{}, u), ag, s, c)
			return wsPlanFileSaid(ag.db.wsSessFileStill(s, u), note, out, err)
		}
		if c.Args["title"] != nil || c.Args["changes"] != nil {
			return "", fmt.Errorf("with from, leave title and changes out: %s holds them — change it with file_edit first", clip(from, 70))
		}
		sf, err := ag.db.wsSessFileOf(s, from)
		if err != nil {
			return "", err
		}
		wsSessFileSeam(ctx, "read")
		p, err := wsPlanFileOf(sf)
		if err != nil {
			return "", err
		}
		if err := ag.wsHeldAgain(s, sf, c); err != nil {
			return "", err
		}
		args := make(map[string]any, len(c.Args)+1)
		for k, v := range c.Args {
			if k != "from" {
				args[k] = v
			}
		}
		args["title"], args["changes"] = p.Title, p.Changes
		u := &wsFileUse{f: sf, use: wsUsePlan}
		c.Args = args
		out, err := f(context.WithValue(ctx, wsFileUseKey{}, u), ag, s, c)
		return wsPlanFileSaid(ag.db.wsSessFileStill(s, u), "", out, err)
	}
}

// wsPlanFileSaid ends a plan_propose answer with ONE sentence on its file:
// where the model learns it can reuse it. A proposal says it itself
// (wsSessFileRequested), in place of its own last sentence.
func wsPlanFileSaid(u *wsFileUse, note, out string, err error) (string, error) {
	var line string
	switch f := u.f; {
	case f == nil:
		line = note
	case u.req != 0:
	case u.restored:
		line = fmt.Sprintf("%s is kept, no longer that request's: plan_propose {from: %q} files it as a new plan, if it is still wanted.", f.Name, f.Name)
	case err != nil && !wsPlanRefused(err): // xbind's refusal, a halt: nothing to mend
		if u.kept {
			line = fmt.Sprintf("Kept as %s: plan_propose {from: %q} proposes it as it is.", f.Name, f.Name)
		}
	case err != nil || u.dead:
		if u.kept {
			line = fmt.Sprintf("Kept as %s: mend it with file_edit, then plan_propose {from: %q}.", f.Name, f.Name)
		} else {
			line = fmt.Sprintf("%s is unchanged: mend it with file_edit.", f.Name)
		}
	case f.Request != 0:
		line = fmt.Sprintf("%s is request %d's: plan_propose {from: %q, replaces: %d} files this in its place.", f.Name, f.Request, f.Name, f.Request)
	case u.kept:
		line = fmt.Sprintf("Kept as %s: plan_propose {from: %q} proposes exactly this; file_edit changes a part.", f.Name, f.Name)
	default:
		line = fmt.Sprintf("plan_propose {from: %q} proposes exactly this.", f.Name)
	}
	if line != "" && u.kept && u.f != nil && strings.HasPrefix(note, "(") { // the files that made room for it, said beside
		line = strings.TrimSuffix(line, ".") + " " + note
	}
	if line == "" {
		return out, err
	}
	if err != nil {
		return "", &wsWords{msg: wsSentence(wsRefusal(err)) + " " + line, err: err}
	}
	return strings.TrimRight(out, " \n") + " " + line, nil
}

// --- tile_call {body_from} ----------------------------------------------------------------

// wsBodyFrom is tile_call with session files: {body_from} sends a file's
// text as the call's body, exactly as written — refused when the file is
// held for a call that waits and replaces names anything but that. An
// inline body is not kept: a body is usually small.
func wsBodyFrom(f func(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error)) func(context.Context, *Agent, *wsSession, coordCall) (string, error) {
	return func(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
		from := ""
		if v := c.Args["body_from"]; v != nil {
			from = strings.TrimSpace(fmt.Sprint(v))
		}
		if from == "" {
			return f(ctx, ag, s, c)
		}
		if c.Args["body"] != nil {
			return "", fmt.Errorf("with body_from, leave body out: %s's text is the body", clip(from, 70))
		}
		sf, err := ag.db.wsSessFileOf(s, from)
		if err != nil {
			return "", err
		}
		wsSessFileSeam(ctx, "read")
		if where := wsJSONWhere(sf.Text); where != "" {
			return "", fmt.Errorf("body_from: %s is not JSON (%s), and a body is sent exactly as the file has it — mend it with file_edit", sf.Name, where)
		}
		if err := ag.wsHeldAgain(s, sf, c); err != nil {
			return "", err
		}
		args := make(map[string]any, len(c.Args))
		for k, v := range c.Args {
			if k != "body_from" {
				args[k] = v
			}
		}
		args["body"] = sf.Text
		u := &wsFileUse{f: sf, use: wsUseBody}
		c.Args = args
		out, err := f(context.WithValue(ctx, wsFileUseKey{}, u), ag, s, c)
		if u = ag.db.wsSessFileStill(s, u); u.restored {
			line := fmt.Sprintf("%s is kept, no longer that request's: the same tile_call without replaces files it as a new request, if it is still wanted.", sf.Name)
			if err != nil {
				return "", &wsWords{msg: wsSentence(wsRefusal(err)) + " " + line, err: err}
			}
			return strings.TrimRight(out, " \n") + " " + line, nil
		}
		return out, err
	}
}

// --- words ----------------------------------------------------------------------------------

// wsJSONWhere is "" when text is valid JSON, else where it breaks: the
// line and column, why, and that line.
func wsJSONWhere(text string) string {
	if strings.TrimSpace(text) == "" {
		return "it is empty"
	}
	var v any
	err := json.Unmarshal([]byte(text), &v)
	if err == nil {
		return ""
	}
	at, msg := len(text), err.Error()
	var se *json.SyntaxError
	if errors.As(err, &se) {
		at = int(se.Offset)
	}
	at = min(max(at-1, 0), len(text)) // (the offset is past the byte that broke it)
	start := strings.LastIndexByte(text[:at], '\n') + 1
	end := strings.IndexByte(text[start:], '\n')
	if end < 0 {
		end = len(text) - start
	}
	line := 1 + strings.Count(text[:start], "\n")
	col := utf8.RuneCountInString(text[start:at]) + 1
	return fmt.Sprintf("line %d, column %d: %s (the line: %s)", line, col, msg, clip(strings.TrimSpace(text[start:start+end]), 120))
}

// errWsPlanHalted is plan_propose's refusal while the agent is halted: it
// proposes nothing, though it may still dry-run and write its files.
var errWsPlanHalted = errors.New("this agent is halted: nothing is proposed until it is resumed")

// wsPlanRefused: err is plan_propose refusing the plan itself — one of its
// own checks (a line with no why, an unknown kind or template, a tile it
// can't find) — and not xbind refusing the call, the agent halted, or a
// replaces that names no plan of its own (wsReplacing: the plan is fine).
func wsPlanRefused(err error) bool {
	var de *xbin.DelegateError
	var held *wsHeldError
	return !errors.As(err, &de) && !errors.As(err, &held) && !errors.Is(err, errWsPlanHalted) && !errors.Is(err, errWsUnavailable) &&
		!strings.HasPrefix(err.Error(), "replaces: ")
}

// wsSentence is s ended as a sentence.
func wsSentence(s string) string {
	s = strings.TrimRight(s, " \n")
	if strings.HasSuffix(s, ".") {
		return s
	}
	return s + "."
}

// wsCompact is v as compact JSON, as the model wrote it (no HTML escapes).
func wsCompact(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return "?"
	}
	return strings.TrimRight(buf.String(), "\n")
}
