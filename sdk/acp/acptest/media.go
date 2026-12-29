package acptest

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"strings"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// media is an agent looking at pictures, one call in each adapter's shape
// ("media"), a session heavy with them ("media big N KB"), or a tool whose
// small answer is JSON ("media json").
func (f *fake) media(text, cwd string) {
	n, kb := 30, 2048
	switch {
	case strings.HasPrefix(text, "media big"):
		fmt.Sscanf(strings.TrimPrefix(text, "media big"), "%d %d", &n, &kb)
		for i := 1; i <= n; i++ {
			name := fmt.Sprintf("shots/big-%d.png", i)
			f.claudeRead(fmt.Sprintf("big-%d", i), inCwd(cwd, name), name, noisePNG(kb<<10, int64(i)), "")
		}
		f.say(fmt.Sprintf("media: %d big pictures", n))
		return
	case strings.HasPrefix(text, "media relative"):
		rel := "design/icon.png"
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "m-relative", "title": "Read " + rel, "kind": "read", "status": "in_progress",
			"locations": []map[string]any{{"path": rel}}, "rawInput": map[string]string{"path": rel}})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "m-relative", "status": "completed",
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: "Showing " + rel}}}})
		f.say("media: a picture by its short path")
		return
	case strings.HasPrefix(text, "media json"):
		f.jsonAnswer()
		f.say("media: an answer in JSON")
		return
	}
	img := func(typ, data string) map[string]any {
		return map[string]any{"type": "content", "content": acp.ContentBlock{Type: "image", Data: data, MimeType: typ}}
	}
	txt := func(s string) map[string]any {
		return map[string]any{"type": "content", "content": acp.ContentBlock{Type: "text", Text: s}}
	}
	read := func(id, title, path string, input map[string]string, content ...map[string]any) {
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": title, "kind": "read", "status": "in_progress",
			"locations": []map[string]any{{"path": path}}, "rawInput": input})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": "completed", "content": content})
	}
	// Claude Code: the picture in content, and again in rawOutput
	f.claudeRead("m-claude", inCwd(cwd, "shots/board-before.png"), "shots/board-before.png", screenPNG(1600, 900, 0), "")
	// OpenCode: a word and the picture in content
	p := inCwd(cwd, "shots/board-after.jpg")
	read("m-opencode", "shots/board-after.jpg", p, map[string]string{"filePath": p}, txt("Image read successfully"), img("image/jpeg", screenJPEG(1280, 800)))
	// Codex: a link to the file, no picture
	p = inCwd(cwd, "design/logo.png")
	read("m-codex", "View Image "+p, p, map[string]string{"path": p},
		map[string]any{"type": "content", "content": acp.ContentBlock{Type: "resource_link", URI: "file://" + p, Name: "logo.png"}})
	// xbin Agent: the call's words alone
	p = inCwd(cwd, "design/icon.png")
	read("m-xbin", "Read design/icon.png", p, map[string]string{"path": "design/icon.png"},
		txt("Showing read-icon.png (image/png, 3 KB) — design/icon.png is a PNG image, 64×64 px, 3 KB; the image follows."))
	// an SVG said to be a PNG: its bytes decide, and it is never drawn
	p = inCwd(cwd, "design/trap.png")
	svg := `<svg xmlns="http://www.w3.org/2000/svg" onload="window.__pwned=1"><script>window.__pwned=1</script></svg>`
	read("m-svg", "Read design/trap.png", p, map[string]string{"file_path": p}, img("image/png", base64.StdEncoding.EncodeToString([]byte(svg))))
	// a sub-agent of Claude's looks at two
	f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": "m-task", "title": "check floats", "kind": "think", "status": "in_progress",
		"rawInput": map[string]string{"description": "check floats", "prompt": "Look at the floating tiles."},
		"_meta":    map[string]any{"claudeCode": map[string]any{"toolName": "Task", "subagent": true}}})
	f.claudeRead("m-sub-1", inCwd(cwd, "shots/float.png"), "shots/float.png", screenPNG(1600, 900, 1), "m-task")
	f.claudeRead("m-sub-2", inCwd(cwd, "shots/minimized.png"), "shots/minimized.png", screenPNG(900, 1400, 2), "m-task")
	f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": "m-task", "status": "completed", "content": []map[string]any{txt("Both float.")}})
	f.say("media: looked at them")
}

// claudeRead is a Read of an image as claude-agent-acp 0.117.1 answers it:
// the picture as an image block, and the tool's own answer — the same
// base64 again — in rawOutput. parent: the Task it runs under ("" none).
func (f *fake) claudeRead(id, path, title string, pic []byte, parent string) {
	data := base64.StdEncoding.EncodeToString(pic)
	cc := map[string]any{"toolName": "Read"}
	if parent != "" {
		cc["parentToolUseId"] = parent
	}
	meta := map[string]any{"claudeCode": cc}
	f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": "Read " + title, "kind": "read", "status": "in_progress",
		"locations": []map[string]any{{"path": path, "line": 1}}, "rawInput": map[string]string{"file_path": path}, "_meta": meta})
	f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": "completed", "_meta": meta,
		"content":   []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "image", Data: data, MimeType: "image/png"}}},
		"rawOutput": []map[string]any{{"type": "image", "source": map[string]string{"type": "base64", "media_type": "image/png", "data": data}}}})
}

// jsonAnswer is three calls of tools: one whose arguments and answer are
// small JSON, one whose answer is long, and a read of a source file.
func (f *fake) jsonAnswer() {
	call := func(id, name, kind string, input map[string]string, answer string) {
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": id, "title": name, "name": name, "kind": kind, "status": "in_progress", "rawInput": input})
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": id, "status": "completed",
			"content": []map[string]any{{"type": "content", "content": acp.ContentBlock{Type: "text", Text: answer}}}})
	}
	call("j-small", "crm_get_account", "other", map[string]string{"account": "brightwell"},
		`{"name":"Brightwell","stage":"renewal","value":48200,"owner":"priya","note":"**Renewal call** on Friday. Ask about seats."}`)
	call("j-long", "crm_list_accounts", "other", map[string]string{"stage": "all"},
		`[`+strings.TrimSuffix(strings.Repeat(`{"name":"Brightwell","stage":"renewal","value":48200},`, 200), ",")+`]`)
	call("j-read", "Read notes.py", "read", map[string]string{"file_path": "notes.py"}, "# a comment, not a heading\n**kwargs\n- 1\n")
}

// screenPNG is a picture of a screen with a few windows, w × h; hue tells
// one from another.
func screenPNG(w, h, hue int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, screen(w, h, hue))
	return b.Bytes()
}

func screenJPEG(w, h int) string {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, screen(w, h, 3), nil)
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func screen(w, h, hue int) image.Image {
	bg := []color.NRGBA{{16, 17, 24, 255}, {20, 34, 40, 255}, {40, 24, 36, 255}, {236, 238, 243, 255}}[hue%4]
	pane := []color.NRGBA{{47, 48, 57, 255}, {46, 70, 78, 255}, {78, 50, 70, 255}, {255, 255, 255, 255}}[hue%4]
	bar := []color.NRGBA{{140, 155, 255, 255}, {61, 214, 245, 255}, {255, 140, 200, 255}, {42, 60, 190, 255}}[hue%4]
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	fill := func(r image.Rectangle, c color.NRGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				m.SetNRGBA(x, y, c)
			}
		}
	}
	fill(m.Rect, bg)
	fill(image.Rect(0, 0, w, h/22), pane)
	for i := range 4 {
		x, y := w/40+(i%2)*w/2, h/14+(i/2)*h*46/100
		r := image.Rect(x, y, x+w*45/100, y+h*42/100)
		fill(r, pane)
		fill(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+h/60), bar)
		for l := range 6 {
			ly := r.Min.Y + h/20 + l*h/18
			fill(image.Rect(r.Min.X+w/60, ly, r.Min.X+w/60+(w*(7+(l*5)%9))/60, ly+h/80), bar)
		}
	}
	return m
}

// noisePNG is a PNG of about size bytes (noise does not compress), a
// different one for each seed.
func noisePNG(size int, seed int64) []byte {
	w := 1000
	h := max(1, size/(w*3))
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(seed))
	_, _ = r.Read(m.Pix)
	for i := 3; i < len(m.Pix); i += 4 {
		m.Pix[i] = 255
	}
	var b bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, m)
	return b.Bytes()
}
