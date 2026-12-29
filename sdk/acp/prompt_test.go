package acp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR-pixels")

func echoEnd(f *fakeAgent, text string) { f.end("end_turn") }

// promptBlocks is the last session/prompt's content as generic JSON.
func (f *fakeAgent) promptBlocks() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	_ = json.Unmarshal(f.blocks, &out)
	return out
}

func idle(e Event) bool {
	return e.Type == EvStatus && data(e)["status"] == StatusIdle
}

// What a client puts before the person's words is a block of its own, first,
// and the transcript has the person's words alone.
func TestPromptBefore(t *testing.T) {
	c, f, _, _ := rigWith(t, echoEnd, "", nil)
	defer c.Close()
	collect(t, c, idle)
	if err := c.Prompt(context.Background(), Prompt{Before: "what was said", Text: "go on"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range collect(t, c, func(e Event) bool { return e.Type == EvTurnEnd }) {
		if e.Type == EvMessageDelta && data(e)["role"] == "user" && data(e)["text"] != "go on" {
			t.Errorf("the transcript says %v", data(e))
		}
	}
	if b := f.promptBlocks(); len(b) != 2 || b[0]["text"] != "what was said" || b[1]["text"] != "go on" {
		t.Errorf("the agent got %v", b)
	}
}

// A prompt with files, to an agent that takes images and embedded context:
// every file is handed to the host first; the image goes inline plus a link
// to its file, a small text file is embedded (uri = its file), a binary and
// a big text file are links; the transcript's user message names them all.
func TestPromptAttachments(t *testing.T) {
	c, f, _, _ := rigWith(t, echoEnd, "", func(f *fakeAgent) {
		f.promptCaps = &PromptCapabilities{Image: true, EmbeddedContext: true}
	})
	defer c.Close()
	collect(t, c, idle)
	bigText := bytes.Repeat([]byte("log line\n"), MaxInlineText/9+1)
	atts, err := PrepareAttachments([]Attachment{
		{Name: "shot.png", Data: png},
		{Name: "notes.txt", Mime: "text/plain", Data: []byte("remember the milk\n")},
		{Name: "data.bin", Mime: "application/octet-stream", Data: []byte{0, 1, 2, 0xff}},
		{Name: "big.log", Mime: "text/plain", Data: bigText},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(context.Background(), Prompt{Text: "look", Attachments: atts}); err != nil {
		t.Fatal(err)
	}
	es := collect(t, c, func(e Event) bool { return e.Type == EvTurnEnd })
	var echo map[string]any
	for _, e := range es {
		if e.Type == EvMessageDelta && data(e)["role"] == "user" {
			echo = data(e)
		}
	}
	names := []string{}
	for _, a := range echo["attachments"].([]any) {
		m := a.(map[string]any)
		names = append(names, m["name"].(string)+":"+m["mime"].(string)+":"+strconv.FormatBool(m["inline"] == true))
		if m["size"] == nil || m["data"] != nil {
			t.Fatalf("the transcript keeps sizes, never bytes: %v", m)
		}
	}
	if echo["text"] != "look" || strings.Join(names, " ") != "shot.png:image/png:true notes.txt:text/plain:true data.bin:application/octet-stream:false big.log:text/plain:false" {
		t.Fatalf("the user's message: %v", names)
	}
	f.mu.Lock()
	attached := strings.Join(f.attached, " ")
	f.mu.Unlock()
	if want := "shot.png:23 notes.txt:18 data.bin:4 big.log:" + strconv.Itoa(len(bigText)); attached != want {
		t.Fatalf("dropped %q, want %q", attached, want)
	}
	b := f.promptBlocks()
	kinds := []string{}
	for _, blk := range b {
		kinds = append(kinds, blk["type"].(string))
	}
	if strings.Join(kinds, " ") != "text image resource_link resource resource_link resource_link" {
		t.Fatalf("blocks: %v", kinds)
	}
	if b[0]["text"] != "look" {
		t.Fatalf("text block: %v", b[0])
	}
	if raw, _ := base64.StdEncoding.DecodeString(b[1]["data"].(string)); !bytes.Equal(raw, png) || b[1]["mimeType"] != "image/png" {
		t.Fatalf("image block: %v", b[1])
	}
	if b[2]["uri"] != "file:///tmp/xbin-attachments-1/shot.png" || b[2]["name"] != "shot.png" || b[2]["size"] != float64(len(png)) {
		t.Fatalf("the image's file: %v", b[2])
	}
	res := b[3]["resource"].(map[string]any)
	if res["uri"] != "file:///tmp/xbin-attachments-1/notes.txt" || res["text"] != "remember the milk\n" || res["mimeType"] != "text/plain" {
		t.Fatalf("embedded text: %v", b[3])
	}
	if b[4]["uri"] != "file:///tmp/xbin-attachments-1/data.bin" || b[4]["mimeType"] != "application/octet-stream" {
		t.Fatalf("binary link: %v", b[4])
	}
	if b[5]["name"] != "big.log" || b[5]["resource"] != nil {
		t.Fatalf("a big text file is a link: %v", b[5])
	}

	// a text-only prompt is the one text block it always was
	collect(t, c, idle)
	if err := c.Send(context.Background(), "just text"); err != nil {
		t.Fatal(err)
	}
	collect(t, c, func(e Event) bool { return e.Type == EvTurnEnd })
	f.mu.Lock()
	blocks := string(f.blocks)
	f.mu.Unlock()
	if blocks != `[{"type":"text","text":"just text"}]` {
		t.Fatalf("text-only prompt: %s", blocks)
	}
}

// An agent that advertises neither images nor embedded context: an image
// is refused before anything moves (no file dropped, not busy); a text file
// is a link. A host that cannot take the file fails the prompt, not busy.
func TestPromptAttachmentsDegrade(t *testing.T) {
	c, f, _, _ := rig(t, echoEnd, "")
	defer c.Close()
	collect(t, c, idle)
	img, _ := PrepareAttachments([]Attachment{{Name: "a.png", Data: png}})
	err := c.Prompt(context.Background(), Prompt{Text: "see", Attachments: img})
	if !errors.Is(err, ErrUnsupportedContent) || !strings.Contains(err.Error(), "images") {
		t.Fatalf("an image to a text-only agent: %v", err)
	}
	f.mu.Lock()
	n := len(f.attached)
	f.mu.Unlock()
	if n != 0 {
		t.Fatal("a refused prompt dropped files")
	}
	txt, _ := PrepareAttachments([]Attachment{{Name: "n.txt", Mime: "text/plain", Data: []byte("hi")}})
	if err := c.Prompt(context.Background(), Prompt{Attachments: txt}); err != nil {
		t.Fatalf("the refusal left the session busy: %v", err)
	}
	collect(t, c, func(e Event) bool { return e.Type == EvTurnEnd })
	b := f.promptBlocks()
	if len(b) != 1 || b[0]["type"] != "resource_link" || b[0]["name"] != "n.txt" {
		t.Fatalf("a files-only prompt without embedded context: %v", b)
	}

	collect(t, c, idle)
	f.mu.Lock()
	f.attachErr = true
	f.mu.Unlock()
	if err := c.Prompt(context.Background(), Prompt{Text: "x", Attachments: txt}); err == nil || !strings.Contains(err.Error(), "sandbox") {
		t.Fatalf("no host: %v", err)
	}
	if err := c.Send(context.Background(), "still usable"); err != nil {
		t.Fatalf("a failed hand-off left the session busy: %v", err)
	}
}

// Inline images stay within the model APIs' limits: one over MaxImageBytes
// (5 MiB once base64) and those past MaxInlineImagesBytes in one prompt are
// files only — dropped in the sandbox, a link in the prompt, inline:false in
// the transcript — never an image block the model API would refuse (and
// the agent would carry into every later turn).
func TestPromptInlineImageLimits(t *testing.T) {
	c, f, _, _ := rigWith(t, echoEnd, "", func(f *fakeAgent) {
		f.promptCaps = &PromptCapabilities{Image: true}
	})
	defer c.Close()
	collect(t, c, idle)
	img := func(n int) []byte { return append(append([]byte(nil), png...), bytes.Repeat([]byte{0}, n-len(png))...) }
	atts, err := PrepareAttachments([]Attachment{
		{Name: "huge.png", Data: img(MaxImageBytes + 1)},                     // over the per-image limit
		{Name: "a.png", Data: img(MaxImageBytes)},                            // at it: inline
		{Name: "b.png", Data: img(MaxInlineImagesBytes - MaxImageBytes + 1)}, // past the prompt's budget
		{Name: "c.png", Data: img(MaxInlineImagesBytes - MaxImageBytes)},     // fits what is left
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(context.Background(), Prompt{Text: "see", Attachments: atts}); err != nil {
		t.Fatal(err)
	}
	es := collect(t, c, func(e Event) bool { return e.Type == EvTurnEnd })
	var inline []string
	for _, e := range es {
		if e.Type == EvMessageDelta && data(e)["role"] == "user" {
			for _, a := range data(e)["attachments"].([]any) {
				m := a.(map[string]any)
				inline = append(inline, m["name"].(string)+"="+strconv.FormatBool(m["inline"] == true))
			}
		}
	}
	if strings.Join(inline, " ") != "huge.png=false a.png=true b.png=false c.png=true" {
		t.Fatalf("inline: %v", inline)
	}
	var kinds []string
	for _, blk := range f.promptBlocks() {
		k := blk["type"].(string)
		if k == "image" && len(blk["data"].(string)) > 5<<20 {
			t.Fatalf("an image block of %d base64 bytes", len(blk["data"].(string)))
		}
		if k == "resource_link" {
			k += ":" + blk["name"].(string)
		}
		kinds = append(kinds, k)
	}
	if got := strings.Join(kinds, " "); got != "text resource_link:huge.png image resource_link:a.png resource_link:b.png image resource_link:c.png" {
		t.Fatalf("blocks: %s", got)
	}
	f.mu.Lock()
	n := len(f.attached)
	f.mu.Unlock()
	if n != 4 {
		t.Fatalf("every image is still a file in the sandbox: %d dropped", n)
	}
}

// One prompt at a time from the moment it is taken: while a prompt's files
// are on their way to the host, a second prompt is busy at once (it moves
// no file of its own), and Cancel aborts the hand-off — no turn starts, a
// late answer from the host changes nothing, the session takes the next
// prompt.
func TestPromptSlotDuringHandOff(t *testing.T) {
	gate := make(chan struct{})
	c, f, _, _ := rigWith(t, echoEnd, "", func(f *fakeAgent) { f.attachGate = gate })
	defer c.Close()
	collect(t, c, idle)
	ctx := context.Background()
	atts, _ := PrepareAttachments([]Attachment{{Name: "a.log", Mime: "text/plain", Data: []byte("x")}})
	first := make(chan error, 1)
	go func() { first <- c.Prompt(ctx, Prompt{Text: "one", Attachments: atts}) }()
	attached := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.attached)
	}
	for deadline := time.Now().Add(5 * time.Second); attached() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the hand-off never started")
		}
	}
	if err := c.Prompt(ctx, Prompt{Text: "two", Attachments: atts}); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second prompt during the hand-off: %v", err)
	}
	if err := c.Send(ctx, "three"); !errors.Is(err, ErrBusy) {
		t.Fatalf("a text prompt during the hand-off: %v", err)
	}
	if n := attached(); n != 1 {
		t.Fatalf("the refused prompts moved files: %d", n)
	}
	if err := c.Cancel(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if !errors.Is(err, ErrCancelled) {
			t.Fatalf("the cancelled prompt: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Cancel did not abort the hand-off")
	}
	close(gate) // the host answers late
	if err := c.Send(ctx, "after"); err != nil {
		t.Fatalf("the next prompt: %v", err)
	}
	collect(t, c, func(e Event) bool { return e.Type == EvTurnEnd })
	f.mu.Lock()
	n, blocks := f.nprompts, string(f.blocks)
	f.mu.Unlock()
	if n != 1 || blocks != `[{"type":"text","text":"after"}]` {
		t.Fatalf("turns started: %d, the last %s", n, blocks)
	}
}
