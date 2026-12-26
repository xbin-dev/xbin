// needs_acts.go — the buttons a "Needs you" notification carries (D428), and
// what makes one safe to press where it is read: on a phone's lock screen, in
// the inbox, without the conversation in view. A press calls the route the
// page calls, as the person who pressed (xbin.UserNotification.Actions), so
// who may do what is that route's to say, as ever.
//
//	an approval     Approve, Deny — only where the notification says all of
//	                what would run (approvalSays, harnessSays) and Approve is
//	                once; else none
//	a question      its choices, when there are at most three short ones; Reply…
//	                where words are an answer
//	stopped early   Go on
//	anything else   none
//
// None is what a kind has until it is given some here: a tap opens the
// conversation, and the app puts Open under every notification. A sign-in and
// a grant (grants.go) are among them on purpose: they are looked at first.
//
// Every button names what it answers — the park, the question, the mark — so
// a press on something settled since is a 409, which xbind words ("already
// decided, or changed since"), and every one asks a phone to be unlocked.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/acp"
)

// Bounds of what a notification may say of a call and still be approved from
// it: what a phone shows whole when the notification is held, far under where
// xbind begins to cut a push's text (docs/protocol/devices.md).
const (
	saysMax    = 240 // characters of all the calls together
	saysCalls  = 3
	choicesMax = 3
	choiceMax  = 24 // characters of a choice's button
	titleMax   = 100
)

// needActs is what a need's buttons are made from.
type needActs struct {
	kind  string // a push's kind (needApproval, needQuestion, …)
	run   int64
	whole bool // an approval: the notification says all of what would run
	pend  pendingState
	asked string // the built-in ask_user's question
	mark  int64  // needUnfinished: the judgement it speaks of (run_verdicts.judged_ms)
}

// actions are a need's buttons; nil: it is opened.
func (n needActs) actions() []xbin.NotificationAction {
	switch n.kind {
	case needApproval:
		if !n.whole || n.pend.Grant != "" {
			return nil
		}
		verdict := func(approve bool) map[string]any { return map[string]any{"approve": approve, "park": n.pend.Park} }
		return []xbin.NotificationAction{
			n.act("approve", "Approve", "check", "approve", verdict(true)),
			n.act("deny", "Deny", "xmark", "approve", verdict(false)),
		}
	case needQuestion:
		if n.pend.Harness != nil {
			return n.formActions(n.pend.Harness.Schema)
		}
		return []xbin.NotificationAction{n.reply("answer", map[string]any{"asked": askedMark(n.asked)})}
	case needUnfinished:
		return []xbin.NotificationAction{n.act("go-on", "Go on", "play", "unfinished/continue", map[string]any{"at": n.mark})}
	}
	return nil
}

func (n needActs) act(id, label, icon, route string, body any) xbin.NotificationAction {
	path := fmt.Sprintf("/runs/%d/%s", n.run, route)
	if globalMode() { // the presser's page is in their own partition; this conversation is the global instance's
		path += "?xbin-partition=global"
	}
	return xbin.NotificationAction{ID: id, Label: label, Icon: icon, Unlock: true, Path: path, Body: body}
}

func (n needActs) reply(route string, body any) xbin.NotificationAction {
	a := n.act("reply", "Reply…", "reply", route, body)
	a.Input = &xbin.NotificationInput{Placeholder: "Your answer", Button: "Send"}
	return a
}

// askedMark names the built-in agent's question in force: POST
// /runs/{id}/answer {asked} answers that one only.
func askedMark(question string) string {
	sum := sha256.Sum256([]byte(question))
	return hex.EncodeToString(sum[:8])
}

// --- a form's question -------------------------------------------------------------

// formQuestion is a coding agent's form as one question a notification can
// answer: a key with its choices, a key that takes words, or both (a choice
// with an "Other" box).
type formQuestion struct {
	key     string
	choices []formChoice
	words   string // the key free words go under ("" none)
}

type formChoice struct {
	label string
	value any
}

// formField is one property of a form's schema, as the page reads it
// (web/chat/ask.js formFields).
type formField struct {
	Type  string          `json:"type"`
	OneOf json.RawMessage `json:"oneOf"`
	AnyOf json.RawMessage `json:"anyOf"`
	Enum  json.RawMessage `json:"enum"`
	Names []string        `json:"enumNames"`
	Meta  struct {
		Custom *struct {
			Question string `json:"questionId"`
		} `json:"_askUserQuestionCustomAnswer"`
	} `json:"_meta"`
}

// oneQuestion reads schema as one question; ok false: it asks several
// things, or one that isn't answered by a choice or by words.
func oneQuestion(schema json.RawMessage) (q formQuestion, ok bool) {
	var s struct {
		Properties map[string]formField `json:"properties"`
	}
	if json.Unmarshal(schema, &s) != nil {
		return q, false
	}
	other := map[string]string{} // question → its "Other" box
	var asks []string
	for k, f := range s.Properties {
		if c := f.Meta.Custom; c != nil && c.Question != "" {
			other[c.Question] = k
			continue
		}
		asks = append(asks, k)
	}
	if len(asks) != 1 || len(other) > 1 {
		return q, false
	}
	q.key = asks[0]
	f := s.Properties[q.key]
	q.words = other[q.key]
	switch {
	case f.Type == "array": // several at once: no one button says them
		return q, q.words != ""
	case len(f.OneOf)+len(f.AnyOf)+len(f.Enum) > 0:
		q.choices = choicesOf(f)
		return q, len(q.choices) > 0 || q.words != ""
	case f.Type == "boolean":
		q.choices = []formChoice{{"Yes", true}, {"No", false}}
		return q, true
	case f.Type == "string" || f.Type == "":
		q.words = q.key
		return q, true
	}
	return q, false // a number: words may be none
}

// choicesOf are a field's choices as buttons — all of them, or none when
// there are more than choicesMax or one's label isn't short and plain.
func choicesOf(f formField) []formChoice {
	list := f.OneOf
	if len(list) == 0 {
		list = f.AnyOf
	}
	var out []formChoice
	if len(list) > 0 {
		var os []struct {
			Const any    `json:"const"`
			Title string `json:"title"`
		}
		if json.Unmarshal(list, &os) != nil {
			return nil
		}
		for _, o := range os {
			if o.Const == nil {
				return nil
			}
			out = append(out, formChoice{orStr(strings.TrimSpace(o.Title), fmt.Sprint(o.Const)), o.Const})
		}
	} else {
		var vs []any
		if json.Unmarshal(f.Enum, &vs) != nil {
			return nil
		}
		for i, v := range vs {
			label := fmt.Sprint(v)
			if i < len(f.Names) {
				label = strings.TrimSpace(f.Names[i])
			}
			out = append(out, formChoice{label, v})
		}
	}
	if len(out) == 0 || len(out) > choicesMax {
		return nil
	}
	seen := map[string]bool{}
	for _, c := range out {
		if c.label == "" || utf8.RuneCountInString(c.label) > choiceMax || !plainWords(c.label) || seen[c.label] {
			return nil
		}
		seen[c.label] = true
	}
	return out
}

// formActions are the buttons of a coding agent's question.
func (n needActs) formActions(schema json.RawMessage) []xbin.NotificationAction {
	q, ok := oneQuestion(schema)
	if !ok {
		return nil
	}
	var out []xbin.NotificationAction
	for i, c := range q.choices {
		out = append(out, n.act(fmt.Sprintf("choice-%d", i+1), c.label, "", "harness/answer",
			map[string]any{"park": n.pend.Park, "action": "accept", "content": map[string]any{q.key: c.value}}))
	}
	if q.words != "" {
		out = append(out, n.reply("harness/answer", map[string]any{"park": n.pend.Park}))
	}
	return out
}

// wordsContent is what words alone answer a coding agent's question with
// (POST /runs/{id}/harness/answer {park, text}); nil: they answer nothing.
func wordsContent(schema json.RawMessage, text string) json.RawMessage {
	q, ok := oneQuestion(schema)
	if !ok || q.words == "" {
		return nil
	}
	out, _ := json.Marshal(map[string]string{q.words: text})
	return out
}

// --- what would run, in words -------------------------------------------------------

// approvalTitle is what an approval is about, in the plain words the app's dock
// gives it (model/waits.js askOf; testdata/approval_words.json holds the two to
// each other): the model's own summary where the call has one, else a word for
// the tool. It is never what is approved: that stands beside it (approvalSays).
func approvalTitle(calls []toolCall) string {
	if len(calls) != 1 {
		return fmt.Sprintf("%d actions", len(calls))
	}
	name, args := calls[0].Function.Name, decodeArgs(calls[0].Function.Arguments)
	if s := titleWords(argStr(args, summaryParam)); s != "" {
		return s
	}
	of := func(verb, what, none string) string { return verb + " " + orStr(titleWords(shortPath(what)), none) }
	switch name {
	case "bash":
		return "Run a command"
	case "xbin_call":
		return of("Call", calledTile(argStr(args, "path")), "a tile")
	case "write", "file_write":
		return of("Write", orStr(argStr(args, "path"), argStr(args, "name")), "a file")
	case "edit":
		return of("Edit", argStr(args, "path"), "a file")
	}
	if srv, tool, ok := strings.Cut(strings.TrimPrefix(name, "mcp:"), ":"); ok && strings.HasPrefix(name, "mcp:") {
		return firstUpper(nameWords(tool)) + " with " + srv
	}
	return firstUpper(nameWords(name))
}

// titleWords is s as a title: one short plain line, no secret's shape in it; "" when it isn't.
func titleWords(s string) string {
	s = strings.TrimSpace(s)
	if !plainWords(s) || redactText(s) != s {
		return ""
	}
	return clip(s, titleMax)
}

func nameWords(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' || r == ' ' }), " ")
}

func firstUpper(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// calledTile is the tile a request goes to: "apps/mail" of /api/apps/mail/send.
func calledTile(path string) string {
	rest, ok := strings.CutPrefix(path, "/api/")
	if !ok {
		return ""
	}
	parts := strings.SplitN(strings.SplitN(rest, "?", 2)[0], "/", 3)
	return strings.Join(parts[:min(2, len(parts))], "/")
}

// shortPath is a path's end: the last two parts of a long or absolute one.
func shortPath(p string) string {
	s := strings.TrimRight(p, "/")
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '/' })
	if strings.HasPrefix(s, "/") || len(parts) > 3 {
		return strings.Join(parts[max(0, len(parts)-2):], "/")
	}
	return s
}

// approvalSays is what the built-in engine's approval would run, all of it: a
// command as it is typed ("$ go test ./..."), a request as method and path
// ("POST /api/apps/mail/send, body {…}"), any other call by its name, each with
// every argument. ok false: it can't be said whole in a
// notification — too long, a value that isn't one plain line, a secret in it —
// and is opened instead.
func approvalSays(ps pendingState) (says string, ok bool) {
	if ps.Kind != "approval" || ps.Harness != nil || ps.Grant != "" || len(ps.ToolCalls) == 0 || len(ps.ToolCalls) > saysCalls {
		return "", false
	}
	var all []string
	for _, c := range ps.ToolCalls {
		line, ok := callSays(c)
		if !ok {
			return "", false
		}
		all = append(all, line)
	}
	says = strings.Join(all, "\n")
	return says, saidWhole(says)
}

// needApprove is an approval that may be given where it is read, beside its
// words (GET /needs items' and GET /card rows' approve): Title what it is
// about, Says all of what would run, Park the one the verdict answers (POST
// /runs/{run}/approve {approve, park}).
type needApprove struct {
	Run   int64  `json:"run"`
	Park  string `json:"park"`
	Title string `json:"title"`
	Says  string `json:"says"`
}

// approveOf is run's approval as one that may be given by its words; nil: it
// is looked at first — the rule a notification's Approve follows.
func approveOf(run int64, ps pendingState) *needApprove {
	title := ""
	says, ok := approvalSays(ps)
	if ps.Kind == "approval" && ps.Harness != nil {
		if says, ok = harnessSays(ps.Harness); ok {
			title = harnessTitle(ps.Harness)
		}
	} else if ok {
		title = approvalTitle(ps.ToolCalls)
	}
	if !ok || ps.Park == "" {
		return nil
	}
	return &needApprove{Run: run, Park: ps.Park, Title: title, Says: says}
}

// callLeads are the calls that read as what they do without their name — a
// command as it is typed, a request as it is sent; the rest of their arguments
// follow by name, as every other call's do. A summary of theirs is the model's
// word about the call (approvalTitle).
var callLeads = map[string]func(args map[string]any) (string, bool){
	"bash": func(args map[string]any) (string, bool) {
		s, ok := args["command"].(string)
		delete(args, "command")
		return "$ " + s, ok && plainWords(s)
	},
	"xbin_call": func(args map[string]any) (string, bool) {
		path, ok := args["path"].(string)
		method := "GET"
		if m, has := args["method"]; has && m != nil && m != "" {
			var isWords bool
			if method, isWords = m.(string); !isWords {
				return "", false
			}
		}
		delete(args, "path")
		delete(args, "method")
		return strings.ToUpper(method) + " " + path, ok && plainWords(path) && plainWords(method)
	},
}

func callSays(c toolCall) (string, bool) {
	name := c.Function.Name
	dec := json.NewDecoder(strings.NewReader(orStr(c.Function.Arguments, "{}")))
	dec.UseNumber()
	args := map[string]any{}
	if dec.Decode(&args) != nil || dec.More() || !plainWords(name) || name == "" {
		return "", false
	}
	// what the model says a call is for is no part of it: the engine takes it
	// off (callArgs) — but for a tool with such an argument of its own, so it is
	// left out for the ones known to have none
	var parts []string
	head := name + ": "
	if lead := callLeads[name]; lead != nil {
		delete(args, summaryParam)
		s, ok := lead(args)
		if !ok {
			return "", false
		}
		head, parts = "", []string{s}
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s, ok := argSays(args[k])
		if !ok || !plainWords(k) {
			return "", false
		}
		if s != "" { // null, or empty words: as if it weren't there, but said to be
			s = " " + s
		}
		parts = append(parts, k+s)
	}
	if len(parts) == 0 {
		return name, true
	}
	return head + strings.Join(parts, ", "), true
}

// argSays is one argument as it is: words of one plain line, a number, yes or
// no, or (an object, a list) its JSON.
func argSays(v any) (string, bool) {
	switch v := v.(type) {
	case nil:
		return "", true
	case string:
		return v, v == "" || plainWords(v)
	case bool, json.Number:
		return fmt.Sprint(v), true
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return "", false
	}
	s := strings.TrimSpace(b.String())
	return s, plainWords(s)
}

// harnessTitle is what a coding agent's permission is about: its title, or what
// it says the command is for, where that isn't the command over again.
func harnessTitle(h *hPark) string {
	var raw struct {
		Description string `json:"description"`
	}
	_ = json.Unmarshal(h.Tool.RawInput, &raw)
	for _, s := range []string{h.Tool.Title, raw.Description} {
		if s = titleWords(s); s != "" && !strings.Contains(s, h.Tool.Command) && !strings.Contains(h.Tool.Command, strings.Trim(s, "`… ")) {
			return s
		}
	}
	return "Run a command"
}

// harnessSays is what a coding agent's permission would run, all of it: a
// command, where it says no more than that, and under it where it runs. ok false: anything else — an edit
// (its change isn't in the words), a plan, a tool of another kind, one that
// says more than its command, or one whose Approve isn't once.
func harnessSays(h *hPark) (says string, ok bool) {
	if h == nil || h.Tool == nil || h.PlanApproval || h.DefaultToNo || h.Tool.Kind != "execute" || h.Tool.Command == "" {
		return "", false
	}
	once := pickOption(h.Options, true)
	for _, o := range h.Options {
		if o.OptionID == once && o.Kind != acp.AllowOnce { // "always" is not what Approve says
			return "", false
		}
	}
	if once == "" {
		return "", false
	}
	var raw map[string]any
	if json.Unmarshal(h.Tool.RawInput, &raw) != nil {
		return "", false
	}
	says = "$ " + h.Tool.Command
	for k, v := range raw {
		switch k {
		case "command", "cmd", "description", "summary", "timeout", "timeout_ms": // the command; what it is said to be for; how long it may take
			continue
		case "cwd", "workdir":
			dir, isWords := v.(string)
			if !isWords || !plainWords(dir) {
				return "", false
			}
			says += "\nin " + dir
			continue
		}
		switch v {
		case nil, false, "":
			continue // not asked for
		}
		return "", false
	}
	return says, plainWords(h.Tool.Command) && saidWhole(says)
}

// saidWhole: s can be shown as it is — short, no line that only looks like
// one of ours, nothing hidden in it, no secret.
func saidWhole(s string) bool {
	if utf8.RuneCountInString(s) > saysMax || redactText(s) != s {
		return false
	}
	for _, line := range strings.Split(s, "\n") { // (approvalSays': a call each; harnessSays': where, under what)
		if !plainWords(line) {
			return false
		}
	}
	return true
}

// plainWords: s is one line that reads as what it is: no line break or other
// control character, none that hides or turns what stands beside it (a
// direction override, a zero-width space), no space but the plain one — a
// person can't tell another from it, a shell can — and no run of them to push
// the rest out of sight.
func plainWords(s string) bool {
	for _, r := range s {
		if r != ' ' && unicode.IsSpace(r) || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co, unicode.Cs) || r == utf8.RuneError {
			return false
		}
	}
	return strings.TrimSpace(s) == s && s != "" && !strings.Contains(s, "    ")
}

// --- Go on ----------------------------------------------------------------------------

// goOnWords is what Go on says to the agent, as the person's own message.
const goOnWords = "Go on from where you stopped."

// handleContinueUnfinished: POST /runs/{id}/unfinished/continue {at?}
// (needParticipant) — a turn that stopped part-way (judge.go) goes on: the
// caller's message, by the same rules as one they type (handleMessage). at,
// the mark's own (`unfinished.at`), says which one is meant: 409 when that
// one is down — a turn has started since, or someone marked it finished.
func handleContinueUnfinished(w http.ResponseWriter, r *http.Request) {
	var body struct {
		At int64 `json:"at"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	run, err := agent.db.getRun(pathID(r))
	if err != nil {
		xbin.WriteError(w, 404, "no such run")
		return
	}
	if v := agent.db.verdictOf(rootOf(run)); !v.shown() || run.Status != statusIdle || body.At != 0 && body.At != v.JudgedMs {
		xbin.WriteError(w, http.StatusConflict, "it no longer waits to go on: a turn started since, or someone marked it finished")
		return
	}
	said, _ := json.Marshal(map[string]string{"text": goOnWords})
	r.Body = io.NopCloser(bytes.NewReader(said))
	handleMessage(w, r)
}
