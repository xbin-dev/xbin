package acptest

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"strings"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// workday is a conversation that weighs what a day's work with a coding
// agent does (D416): n units, each a few sentences, a source file read
// (8–16 KB, in content and again in rawOutput), a command's output and an
// edit's diff; every fourth looks at a screenshot of a large screen (1–2 MB
// of PNG, in Claude Code's shape), every twelfth is a sub-agent's, with a
// dozen calls of its own. What a page of such a log costs on a slow link is
// measured on it.
func (f *fake) workday(n int, cwd string, cancel chan struct{}) {
	r := rand.New(rand.NewSource(int64(n)))
	for i := 1; i <= n && !cancelled(cancel); i++ {
		if i%5 == 1 {
			f.update(map[string]any{"sessionUpdate": acp.UpThoughtChunk, "content": acp.ContentBlock{Type: "text", Text: prose(r, 5)}})
		}
		f.update(map[string]any{"sessionUpdate": acp.UpAgentChunk, "messageId": fmt.Sprintf("wd-%d", i), "content": acp.ContentBlock{Type: "text",
			Text: fmt.Sprintf("**Step %d.** %s\n\n- %s\n- %s\n", i, prose(r, 3), prose(r, 1), prose(r, 1))}})
		id := fmt.Sprintf("wd%d", i)
		if i%12 == 0 {
			f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": "look over the change", "kind": "think", "status": "in_progress",
				"rawInput": map[string]string{"description": "look over the change", "prompt": prose(r, 6)},
				"_meta":    map[string]any{"claudeCode": map[string]any{"toolName": "Task", "subagent": true}}})
			for k := range 12 {
				f.sourceRead(fmt.Sprintf("%s-%d", id, k), cwd, r, id)
			}
			f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": "completed",
				"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: prose(r, 8)}}}})
			continue
		}
		f.sourceRead(id+"-read", cwd, r, "")
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id + "-run", "title": "go test ./...", "kind": "execute", "status": "in_progress",
			"rawInput": map[string]string{"command": "go test ./..."}, "_meta": map[string]any{"terminal_info": map[string]any{"terminal_id": id}}})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id + "-run",
			"_meta": map[string]any{"terminal_output_delta": map[string]any{"terminal_id": id, "data": source(r, 80)}}})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id + "-run", "status": "completed",
			"_meta": map[string]any{"terminal_exit": map[string]any{"terminal_id": id, "exit_code": 0}}})
		before := source(r, 40)
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id + "-edit", "title": fmt.Sprintf("Edit board%d.go", i), "kind": "edit", "status": "in_progress",
			"content": []map[string]any{{"type": "diff", "path": fmt.Sprintf("board%d.go", i), "oldText": before, "newText": strings.Replace(before, "return", "return // "+prose(r, 1)+"\n\t", 2)}}})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id + "-edit", "status": "completed"})
		if i%4 == 0 {
			name := fmt.Sprintf("shots/step-%d.png", i)
			f.claudeRead(id+"-shot", inCwd(cwd, name), name, largeShot(int64(i)), "")
		}
	}
	f.say(fmt.Sprintf("workday: %d steps", n))
}

// sourceRead is a Read of a text file as Claude Code's adapter answers it.
func (f *fake) sourceRead(id, cwd string, r *rand.Rand, parent string) {
	cc := map[string]any{"toolName": "Read"}
	if parent != "" {
		cc["parentToolUseId"] = parent
	}
	name, text := fmt.Sprintf("internal/%s.go", strings.ReplaceAll(id, "-", "_")), source(r, 200+r.Intn(200))
	f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": "Read " + name, "kind": "read", "status": "in_progress",
		"locations": []map[string]any{{"path": inCwd(cwd, name)}}, "rawInput": map[string]string{"file_path": inCwd(cwd, name)}, "_meta": map[string]any{"claudeCode": cc}})
	f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": "completed", "_meta": map[string]any{"claudeCode": cc}, "rawOutput": text,
		"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: "```go\n" + text + "```"}}}})
}

var words = strings.Fields(`the board card task lane column move drop order version page view window reader row height state
store event session cursor batch retry limit cache key value token user name title list panel button label field draft send
answer request frame socket stream index table query filter group owner share archive restore change patch commit branch test`)

func word(r *rand.Rand) string { return words[r.Intn(len(words))] }

func prose(r *rand.Rand, sentences int) string {
	var b strings.Builder
	for s := range sentences {
		if s > 0 {
			b.WriteByte(' ')
		}
		for w := range 8 + r.Intn(9) {
			x := word(r)
			if w == 0 {
				x = strings.ToUpper(x[:1]) + x[1:]
			} else {
				b.WriteByte(' ')
			}
			b.WriteString(x)
		}
		b.WriteByte('.')
	}
	return b.String()
}

func source(r *rand.Rand, lines int) string {
	var b strings.Builder
	for l := range lines {
		switch a, c := word(r), word(r); l % 6 {
		case 0:
			fmt.Fprintf(&b, "\nfunc %s%d(%s int) int {\n", a, l, c)
		case 5:
			fmt.Fprintf(&b, "\treturn %s\n}\n", c)
		default:
			fmt.Fprintf(&b, "\t%s := %s[%d] // %s %s\n", a, c, r.Intn(900), word(r), word(r))
		}
	}
	return b.String()
}

// largeShot is a screenshot of a 2880×1800 screen: panes, lines of text, and
// one photograph, which is most of its weight; a different one a seed.
func largeShot(seed int64) []byte {
	r := rand.New(rand.NewSource(seed))
	m := image.NewNRGBA(image.Rect(0, 0, 2880, 1800))
	fill := func(x, y, w, h int, c color.NRGBA) {
		for py := y; py < min(y+h, 1800); py++ {
			for px := x; px < min(x+w, 2880); px++ {
				m.SetNRGBA(px, py, c)
			}
		}
	}
	fill(0, 0, 2880, 1800, color.NRGBA{16, 17, 24, 255})
	for p := range 3 {
		x := 40 + p*940
		fill(x, 90, 900, 1660, color.NRGBA{38, 40, 50, 255})
		for y := 130; y < 1700; y += 34 {
			for at := x + 24; at < x+780; {
				w := 20 + r.Intn(90)
				fill(at, y, w, 14, color.NRGBA{170, 174, 190, 255})
				at += w + 12
			}
		}
	}
	for y := range 900 { // the photograph: a slope with grain
		for x := range 1240 {
			g := uint8(r.Intn(14))
			m.SetNRGBA(800+x, 450+y, color.NRGBA{uint8(60+x/8) + g, uint8(80+y/8) + g/2, uint8(140-x/14) + g, 255})
		}
	}
	var b bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, m)
	return b.Bytes()
}
