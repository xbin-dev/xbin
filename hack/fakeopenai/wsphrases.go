package main

// wsphrases.go — a phrasebook for workspace-agent conversations: a person's
// natural message drives a realistic turn — the tool calls a model would
// make, then an answer a person reads — so the app's UI tests (and anyone
// looking at a screenshot) see a conversation, not a test script or tool
// results addressed to the model. ws.go's "ws:" scripts are untouched: they
// answer first, and the end-to-end tests read their "Done: …" summaries.
//
// A conversation is a workspace agent's when its system prompt is that
// agent's (wsPromptMark: builtin-templates/agent/_backend/ws_prompt.go). The
// phrases, matched on a line of the person's message (case aside, a final
// full stop optional; the agent may put a context line before it):
//
//	Set the note in <tile> to "<text>"   tile_call PUT /note, body the text as a JSON string, why "Update the note"
//	Start a tile agent in <tile> to <goal>   tile_agent_brief {tile, goal, done_when}
//	What tiles do I have?                workspace_map, then one sentence naming them
//	Ask me which <a> or <b>              ask_user {question, kind: choices, choices: [a, b]}; the answer is thanked
//	Let <a> and <b> use <tile>           admin_propose: two grants on <tile> — <a> as reader, <b> as writer — under that title
//	Import <source> [for me]             repo_look {source} when the session offers it (the web read is on), then
//	                                     plan_propose: one tile.import {source} line (D291) — xbind words it, warns it (CODE:) and it starts unticked
//	What needs updating?                 updates, then a sentence naming the imported tiles with a newer version waiting
//	Update it                            plan_propose: one import.update {tile} line for the tile the last updates read named
//
// A harness pass that wants a name, or another order, says it as a script
// instead: "ws: repo_look {"source":"github.com/acme/tiles/calendar"} ;;
// plan_propose {"title":"Import the calendar","changes":[{"kind":"tile.import","args":{"source":"github.com/acme/tiles/calendar","name":"Calendar"},"why":"asked"}]}".
//
// After a phrase's turn, xbin's "[workspace updates — …]" message is
// answered in a sentence too (wsUpdateWords).

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// wsPromptMark starts the workspace agent's system prompt.
const wsPromptMark = "You are the workspace agent of one person"

// wsUpdatesLead heads what xbin and the tile agents report into the
// conversation (the agent's coord_workspace.go wsUpdatesHead).
const wsUpdatesLead = "[workspace updates"

// wsPendingWords stands for a tool result that says a request waits for the
// person ("Pending — request N … waits for your person's decision …"): words
// for the person, not the model's instructions.
const wsPendingWords = "That needs your approval. Nothing has run yet."

// wsPhrase is one phrase: its pattern, the calls it makes (in order, one a
// request) and the answer once every call answered.
type wsPhrase struct {
	asks   bool // its call is the agent's question: the person's next message answers it
	re     *regexp.Regexp
	calls  func(m []string, x wsCtx) []call
	answer func(m []string, results []string) string
}

// wsCtx is what a phrase's calls may look at: the conversation before the
// person's message, and the tools the request offered (nil: not known).
type wsCtx struct {
	before []turn
	tools  []string
}

func (x wsCtx) offers(tool string) bool {
	for _, t := range x.tools {
		if t == tool {
			return true
		}
	}
	return false
}

var wsPhrases = []wsPhrase{
	{
		re: regexp.MustCompile(`(?i)^set the note in (.+?) to ["“](.*)["”]\.?$`),
		calls: func(m []string, _ wsCtx) []call {
			body, _ := json.Marshal(m[2])
			return []call{{Name: "tile_call", Args: map[string]any{"tile": m[1], "method": "PUT", "path": "/note", "body": string(body), "why": "Update the note"}}}
		},
		answer: func(m []string, r []string) string {
			switch {
			case wsPending(r[0]):
				return fmt.Sprintf("I’ve asked to set the note in %s to “%s”. It’s waiting for your approval — nothing has changed yet.", m[1], m[2])
			case wsFailed(r[0]):
				return fmt.Sprintf("I couldn’t set the note in %s: xbin didn’t take the call.", m[1])
			}
			return fmt.Sprintf("I’ve set the note in %s to “%s”.", m[1], m[2])
		},
	},
	{
		re: regexp.MustCompile(`(?i)^start a tile agent in (.+?) to (.+?)\.?$`),
		calls: func(m []string, _ wsCtx) []call {
			return []call{{Name: "tile_agent_brief", Args: map[string]any{"tile": m[1], "goal": wsSentence(m[2]),
				"done_when": fmt.Sprintf("Anyone who opens %s can see it: %s", m[1], m[2])}}}
		},
		answer: func(m []string, r []string) string {
			if wsFailed(r[0]) {
				return fmt.Sprintf("I couldn’t write a brief for %s agent.", wsPossessive(m[1]))
			}
			return fmt.Sprintf("I’ve written a brief for %s agent. Review it and start it when you’re ready.", wsPossessive(m[1]))
		},
	},
	{
		re:    regexp.MustCompile(`(?i)^what tiles do i have\??$`),
		calls: func([]string, wsCtx) []call { return []call{{Name: "workspace_map", Args: map[string]any{}}} },
		answer: func(_ []string, r []string) string {
			return wsMapWords(r[0])
		},
	},
	{
		re: regexp.MustCompile(`(?i)^let (.+?) and (.+?) use (.+?)\.?$`),
		calls: func(m []string, _ wsCtx) []call {
			return []call{{Name: "admin_propose", Args: map[string]any{"title": fmt.Sprintf("Let %s and %s use %s", m[1], m[2], m[3]), "changes": []map[string]any{
				{"kind": "grant.add", "args": map[string]any{"from": m[1], "target": m[3], "role": "reader"}, "why": fmt.Sprintf("%s shows what is in %s", m[1], m[3])},
				{"kind": "grant.add", "args": map[string]any{"from": m[2], "target": m[3], "role": "writer"}, "why": fmt.Sprintf("%s writes to %s", m[2], m[3])},
			}}}}
		},
		answer: func(m []string, r []string) string {
			if strings.HasPrefix(r[0], "Change set ") {
				return "I’ve proposed two admin changes. Nothing is applied until you review them and choose which to apply."
			}
			return "I can’t propose admin changes for you yet: that is yours to turn on, in the agent’s Preferences."
		},
	},
	{
		re: regexp.MustCompile(`(?i)^import (\S+?)(?: for me)?\.?$`),
		calls: func(m []string, x wsCtx) []call {
			propose := call{Name: "plan_propose", Args: map[string]any{"title": "Import " + m[1], "changes": []map[string]any{
				{"kind": "tile.import", "args": map[string]any{"source": m[1]}, "why": "You asked to import it"},
			}}}
			if x.offers("repo_look") { // a look first, through the web read, when the session may read the web
				return []call{{Name: "repo_look", Args: map[string]any{"source": m[1], "why": "To see what the repository holds before proposing it"}}, propose}
			}
			return []call{propose}
		},
		answer: func(m []string, r []string) string {
			if strings.HasPrefix(r[len(r)-1], "Change set ") {
				return fmt.Sprintf("I’ve proposed importing %s as a plan of one line. It starts unticked: xbin fetches the repository only when you tick it and apply it.", m[1])
			}
			return fmt.Sprintf("I couldn’t propose importing %s: xbin didn’t take the plan.", m[1])
		},
	},
	{
		re:    regexp.MustCompile(`(?i)^what needs updating\??$`),
		calls: func([]string, wsCtx) []call { return []call{{Name: "updates", Args: map[string]any{}}} },
		answer: func(_ []string, r []string) string {
			return wsUpdatesWords(r[0])
		},
	},
	{
		re: regexp.MustCompile(`(?i)^update it\.?$`),
		calls: func(_ []string, x wsCtx) []call {
			tile := wsUpdateTile(x.before)
			if tile == "" {
				return nil
			}
			return []call{{Name: "plan_propose", Args: map[string]any{"title": "Update " + tile, "changes": []map[string]any{
				{"kind": "import.update", "args": map[string]any{"tile": tile}, "why": "You asked to update it"},
			}}}}
		},
		answer: func(_ []string, r []string) string {
			switch {
			case len(r) == 0:
				return "Which tile? Ask me what needs updating first, and I’ll name the ones with a newer version."
			case strings.HasPrefix(r[0], "Change set "):
				return "I’ve proposed the update as a plan of one line. Apply it on the review and xbin installs the new version; the tile stays as it is if that doesn’t go through."
			}
			return "I couldn’t propose the update: xbin didn’t take the plan."
		},
	},
	{
		asks: true,
		re:   regexp.MustCompile(`(?i)^ask me which (.+?) or (.+?)\??$`),
		calls: func(m []string, _ wsCtx) []call {
			return []call{{Name: "ask_user", Args: map[string]any{"question": fmt.Sprintf("Which do you mean: %s or %s?", m[1], m[2]),
				"kind": "choices", "choices": []string{wsSentence(m[1]), wsSentence(m[2])}}}}
		},
		answer: func(_ []string, r []string) string { return "" }, // ask_user ends the turn: the answer is the person's next message
	},
}

// wsMatch finds the phrase a person's message says (its own case kept), on
// any of its lines.
func wsMatch(text string) (*wsPhrase, []string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		for i := range wsPhrases {
			if m := wsPhrases[i].re.FindStringSubmatch(line); m != nil {
				for j := range m {
					m[j] = strings.TrimSpace(m[j])
				}
				return &wsPhrases[i], m
			}
		}
	}
	return nil, nil
}

// wsPerson reports whether t is the person's own message (not xbin's
// updates, not the images a tool showed).
func wsPerson(t turn) bool {
	return t.Role == "user" && !strings.HasPrefix(t.Text, wsUpdatesLead) && !strings.HasPrefix(t.Text, "(images you asked to see")
}

// wsPhrasebook answers a workspace agent's turn from the phrasebook: the
// next call of the phrase the person's last message says, its answer once
// they all answered; xbin's updates after a phrase's turn, and the answer to
// a phrase's question, in a sentence. ok false: not a phrase's.
func wsPhrasebook(conv []turn, system string) (plan, bool) {
	return wsPhrasebookWith(conv, system, nil)
}

// wsPhrasebookWith is wsPhrasebook knowing the tools the request offered.
func wsPhrasebookWith(conv []turn, system string, tools []string) (plan, bool) {
	if !strings.Contains(system, wsPromptMark) {
		return plan{}, false
	}
	at := -1
	for i := len(conv) - 1; i >= 0; i-- {
		if wsPerson(conv[i]) {
			at = i
			break
		}
	}
	if at < 0 {
		return plan{}, false
	}
	text, _ := cutReminder(conv[at].Text)
	ph, m := wsMatch(text)
	if ph == nil {
		return wsAnswered(conv, at)
	}
	var results []string
	for _, t := range conv[at+1:] {
		switch {
		case t.Role == "tool":
			results = append(results, strings.TrimSpace(t.Text))
		case t.Role == "assistant" && strings.TrimSpace(t.Text) != "":
			return wsAfter(conv, at) // answered already: what came after is xbin's
		}
	}
	calls := ph.calls(m, wsCtx{before: conv[:at], tools: tools})
	if len(results) < len(calls) {
		return plan{Fast: true, Calls: []call{calls[len(results)]}}, true
	}
	if a := ph.answer(m, results); a != "" {
		return plan{Fast: true, Text: a}, true
	}
	return plan{}, false
}

// wsAnswered: the person's message at `at` answers the question a phrase had
// the agent ask (the phrase, then the ask_user call's result, then this).
func wsAnswered(conv []turn, at int) (plan, bool) {
	for i := at - 1; i >= 0; i-- {
		if !wsPerson(conv[i]) {
			continue
		}
		text, _ := cutReminder(conv[i].Text)
		if ph, _ := wsMatch(text); ph == nil || !ph.asks {
			return plan{}, false
		}
		answer, _ := cutReminder(conv[at].Text)
		return plan{Fast: true, Text: fmt.Sprintf("Thanks — I’ll go with %s.", strings.TrimSuffix(strings.TrimSpace(answer), "."))}, true
	}
	return plan{}, false
}

// wsAfter answers xbin's updates that came after a phrase's answered turn,
// once each.
func wsAfter(conv []turn, at int) (plan, bool) {
	last := conv[len(conv)-1]
	if last.Role != "user" || !strings.HasPrefix(last.Text, wsUpdatesLead) {
		return plan{}, false
	}
	return plan{Fast: true, Text: wsUpdateWords(last.Text)}, true
}

// wsUpdateWords says an update (a request decided, a tile agent started) in
// a sentence for the person.
func wsUpdateWords(s string) string {
	l := strings.ToLower(s)
	switch {
	case strings.Contains(l, "denied by your person"):
		return "You declined it, so nothing changed."
	case strings.Contains(l, "expired"):
		return "The request expired before it was approved, so nothing changed."
	case strings.Contains(l, "withdrawn"):
		return "That request was withdrawn; nothing ran."
	case strings.Contains(l, "tile agent #") && strings.Contains(l, "started"):
		return "The tile agent has started. I’ll tell you when it has something for you."
	case strings.Contains(l, "answered with an error"):
		return "You approved it, but the tile answered with an error — the change may not have happened."
	case strings.Contains(l, "xbin imported it as"):
		return "It’s imported. Anything it asks for beyond that waits for an approval of its own."
	case strings.Contains(l, "xbin is deploying"):
		return "It’s installing now: main moves to the new version once it is healthy."
	case strings.Contains(l, "follows the repository now"):
		return "It follows the repository now, and its version is being deployed."
	case strings.Contains(l, "stopped following its repository"):
		return "It no longer follows its repository, and keeps the version it runs."
	case strings.Contains(l, "change set") && strings.Contains(l, "applied"):
		return "The admin changes you chose were applied."
	case strings.Contains(l, "change set") && strings.Contains(l, "rejected"):
		return "You rejected the admin changes, so nothing was applied."
	case strings.Contains(l, "it ran:"):
		return "Done — you approved it, and it ran."
	}
	return "Noted. Nothing else needs you right now."
}

// wsMapWords sums up workspace_map's answer in one sentence: how many tiles,
// and their names.
func wsMapWords(r string) string {
	if wsFailed(r) {
		return "I couldn’t read what’s connected just now."
	}
	var names []string
	in := false
	for _, line := range strings.Split(r, "\n") {
		switch {
		case strings.HasPrefix(line, "Tiles ("):
			in = true
		case in && strings.HasPrefix(line, "- "):
			path, title, ok := strings.Cut(strings.TrimPrefix(line, "- "), " — ")
			if !ok {
				title = path
			}
			title, _, _ = strings.Cut(title, " (")
			names = append(names, strings.TrimSpace(title))
		default:
			in = false
		}
	}
	switch n := len(names); {
	case n == 0:
		return "No tiles are connected in this session yet."
	case n == 1:
		return fmt.Sprintf("You have one tile connected in this session: %s.", names[0])
	case n > 5:
		return fmt.Sprintf("You have %d tiles connected in this session, among them %s and %d more.", n, strings.Join(names[:4], ", "), n-4)
	default:
		return fmt.Sprintf("You have %d tiles connected in this session: %s and %s.", n, strings.Join(names[:n-1], ", "), names[n-1])
	}
}

// wsPending: a tool result saying a request waits for the person.
func wsPending(r string) bool { return strings.HasPrefix(strings.TrimSpace(r), "Pending —") }

// wsFailed: a tool result that is an error.
func wsFailed(r string) bool {
	l := strings.ToLower(strings.TrimSpace(r))
	return strings.HasPrefix(l, "error:")
}

// wsSentence: the words with a capital first letter.
func wsSentence(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// wsPossessive: "Note’s", "Orders’".
func wsPossessive(name string) string {
	if strings.HasSuffix(strings.ToLower(name), "s") {
		return name + "’"
	}
	return name + "’s"
}

// wsImportRow is an imported tile's row of the updates read: its path, and
// the newer version waiting.
var wsImportRow = regexp.MustCompile(`^- (\S+) — imported from .*?: (\S+) is newer`)

// wsUpdatesWords sums up the updates read for the person: the imported
// tiles with a newer version waiting.
func wsUpdatesWords(r string) string {
	if wsFailed(r) {
		return "I couldn’t read what needs updating just now."
	}
	var rows []string
	for _, line := range strings.Split(r, "\n") {
		if m := wsImportRow.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			rows = append(rows, fmt.Sprintf("%s (%s is newer)", m[1], m[2]))
		}
	}
	switch len(rows) {
	case 0:
		return "Nothing needs updating right now."
	case 1:
		return fmt.Sprintf("One tile has an update waiting: %s. Say “update it” and I’ll propose it for you to review.", rows[0])
	}
	return fmt.Sprintf("%d tiles have an update waiting: %s.", len(rows), strings.Join(rows, ", "))
}

// wsUpdateLine finds the tile of an import.update line an updates read
// proposed.
var wsUpdateLine = regexp.MustCompile(`propose import\.update \{"tile": ?"([^"]+)"`)

// wsUpdateTile is the tile the latest updates read named an update for ("" none).
func wsUpdateTile(before []turn) string {
	for i := len(before) - 1; i >= 0; i-- {
		if before[i].Role == "tool" {
			if m := wsUpdateLine.FindStringSubmatch(before[i].Text); m != nil {
				return m[1]
			}
		}
	}
	return ""
}
