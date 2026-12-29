package acp

// Prompts: a turn's text and its attachments, as ACP content blocks.
//
// Every attachment is first dropped where the agent runs
// (ClientOptions.Drop; xbind's in-sandbox host writes it under the
// sandbox's private /tmp), so the agent can read it with its own tools,
// copy it into its tree, attach it to a commit. Without a Drop a prompt
// with attachments is refused (ErrUnsupportedContent). Then, by what the
// agent advertised (promptCapabilities):
//
//   - an inline image (png, jpeg, gif, webp) → an image block the model sees,
//     plus a resource_link naming the dropped file; an agent without the
//     image capability is refused (ErrUnsupportedContent) rather than
//     sent something it would drop. Inline only up to MaxImageBytes
//     each and ClientOptions.InlineBudget (MaxInlineImagesBytes) per prompt
//     (the model APIs' own limits, and every later turn carries them): past
//     that an image is a link only, a file the agent opens with its tools;
//   - a small text file (≤ MaxInlineText) → an embedded resource (the
//     model reads it with the prompt; its uri is the dropped file) when the
//     agent takes embedded context;
//   - anything else → a resource_link to the dropped file (every agent takes
//     one: the baseline). No blob resources: claude-agent-acp ignores them.
//
// A text-only prompt is exactly the one text block it always was.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"
)

// attachTimeout bounds one file's hand-off (ClientOptions.Drop).
const attachTimeout = 30 * time.Second

// Send starts a turn with text only.
func (c *Client) Send(ctx context.Context, text string) error {
	return c.Prompt(ctx, Prompt{Text: text})
}

// Prompt starts a turn. One at a time: the slot is taken before the files
// move (preparing), so a second prompt is refused at once instead of
// pushing its files too, and Cancel can abort the hand-off (ErrCancelled —
// no turn starts).
func (c *Client) Prompt(ctx context.Context, p Prompt) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrEnded
	}
	if c.busy || c.preparing {
		c.mu.Unlock()
		return ErrBusy
	}
	caps := c.promptCaps
	if err := c.refuseFiles(p, caps); err != nil {
		c.mu.Unlock()
		return err
	}
	pctx, cancel := context.WithCancelCause(ctx)
	c.preparing, c.prepCancel = true, cancel
	c.mu.Unlock()
	blocks, infos, err := c.promptBlocks(pctx, p, caps)
	c.mu.Lock()
	c.preparing, c.prepCancel = false, nil
	cancelled := errors.Is(context.Cause(pctx), ErrCancelled)
	cancel(nil)
	switch {
	case cancelled:
		c.mu.Unlock()
		return ErrCancelled
	case err != nil:
		c.mu.Unlock()
		return err
	case c.closed:
		c.mu.Unlock()
		return ErrEnded
	}
	c.busy = true
	c.turn++
	turn := c.turn
	c.tools, c.toolKinds = map[string]string{}, nil
	c.usage = nil
	sid := c.sessionID
	id := c.conn.newID() // known before the frame leaves: State names it from here on
	c.promptRPC = id
	out := make(chan struct{})
	c.promptOut = out
	c.mu.Unlock()
	echo := echoOf(p)
	if len(infos) > 0 { // the transcript names them; the bytes are not logged
		echo["attachments"] = infos
	}
	c.emitW(&Wire{RPCID: id}, NewEvent(EvMessageDelta, echo))
	c.setStatus(StatusRunning, "")
	go func() {
		// an answer ends the turn on the read loop (promptAnswered), in the
		// stream's order; here only a prompt that never got one
		if resp, err := c.conn.callIDThen(context.Background(), id, MSessionPrompt, PromptParams{SessionID: sid, Prompt: blocks}, func() { close(out) }); resp == nil {
			c.endTurn(turn, id, nil, err)
		}
	}()
	return nil
}

// promptLeft waits until the running prompt's frame has gone to the agent.
// The session says running before it leaves (the frame is sent on its own
// goroutine), so a steer or a cancel made the moment a client sees that
// would otherwise reach the agent before the turn it is meant for — a
// steer answered promptRequired, a cancel that cancels nothing.
func (c *Client) promptLeft(ctx context.Context) error {
	c.mu.Lock()
	out := c.promptOut
	c.mu.Unlock()
	if out == nil {
		return nil
	}
	select {
	case <-out:
		return nil
	case <-c.done:
		return ErrEnded
	case <-ctx.Done():
		return ctx.Err()
	}
}

// promptAnswered is a session/prompt's answer, on the read loop — this
// client's or one it adopted (ClientOptions.Attach): the turn's end comes
// before the events of the frames after it, so an embedder committing
// Wire.Off never passes an answer it has not seen.
func (c *Client) promptAnswered(m *Message) {
	c.mu.Lock()
	turn := c.turn // one prompt at a time: the running turn's
	c.mu.Unlock()
	var err error
	if m.Error != nil {
		err = m.Error
	}
	c.endTurn(turn, m.ID, m, err)
}

// endTurn is a prompt's answer (resp, or the error it came to): the turn's
// end and the status after it. Also the end of a turn an earlier process
// started (ClientOptions.Attach).
func (c *Client) endTurn(turn uint64, id json.RawMessage, resp *Message, err error) {
	w := &Wire{RPCID: id}
	if resp != nil {
		w.Off = resp.off
	}
	c.mu.Lock()
	c.busy = false
	if idKey(c.promptRPC) == idKey(id) {
		c.promptRPC = nil
	}
	usage := c.usage
	c.mu.Unlock()
	var res PromptResult
	if err == nil && len(resp.Result) > 0 && string(resp.Result) != "null" {
		err = json.Unmarshal(resp.Result, &res)
	}
	if err != nil {
		if errors.Is(err, io.ErrClosedPipe) {
			return // the exit status says it
		}
		detail, kind := c.turnError(err) // an auth error marks the session signed out; a used-up plan is said (accountclient.go)
		end := map[string]any{"turn": turn, "stopReason": "error", "error": detail}
		if kind != "" {
			end["errorKind"] = kind
		}
		c.emitW(w, NewEvent(EvTurnEnd, end))
		c.setStatusW(w, StatusError, detail)
		return
	}
	c.setAuthNeededW(w, false)
	end := map[string]any{"turn": turn, "stopReason": res.StopReason}
	if usage != nil {
		end["usage"] = usage
	}
	c.emitW(w, NewEvent(EvTurnEnd, end))
	c.setStatusW(w, StatusIdle, "")
}

// refuseFiles is why a prompt's files cannot go (nil: they can).
func (c *Client) refuseFiles(p Prompt, caps PromptCapabilities) error {
	for _, a := range p.Attachments {
		if c.opts.Drop == nil {
			return fmt.Errorf("%w: %s — this client cannot hand files to the agent", ErrUnsupportedContent, a.Name)
		}
		if InlineImage(a.Mime) && !caps.Image && c.opts.InlineBudget >= 0 {
			return fmt.Errorf("%w: %s — this agent does not take images (it did not advertise promptCapabilities.image)", ErrUnsupportedContent, a.Name)
		}
	}
	return nil
}

// promptBlocks builds the session/prompt content: the text, then each
// attachment (dropped where the agent runs first — see the file comment) — and
// the transcript's entry for each (inline: the model sees it with the
// prompt).
func (c *Client) promptBlocks(ctx context.Context, p Prompt, caps PromptCapabilities) ([]ContentBlock, []AttachmentInfo, error) {
	var blocks []ContentBlock
	if p.Before != "" {
		blocks = append(blocks, ContentBlock{Type: "text", Text: p.Before})
	}
	if p.Text != "" || len(p.Attachments) == 0 {
		blocks = append(blocks, ContentBlock{Type: "text", Text: p.Text})
	}
	var infos []AttachmentInfo
	imageBudget := MaxInlineImagesBytes
	if b := c.opts.InlineBudget; b != 0 {
		imageBudget = b // negative: no image fits
	}
	for _, a := range p.Attachments {
		path, err := c.dropFile(ctx, a)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				err = cause
			}
			return nil, nil, fmt.Errorf("could not hand %s to the agent's sandbox: %w", a.Name, err)
		}
		uri := (&url.URL{Scheme: "file", Path: path}).String()
		link := ContentBlock{Type: "resource_link", URI: uri, Name: a.Name, MimeType: a.Mime, Size: int64(len(a.Data))}
		info := a.Info()
		switch {
		case InlineImage(a.Mime) && len(a.Data) <= MaxImageBytes && len(a.Data) <= imageBudget:
			imageBudget -= len(a.Data)
			info.Inline = true
			blocks = append(blocks, ContentBlock{Type: "image", Data: base64.StdEncoding.EncodeToString(a.Data), MimeType: a.Mime}, link)
		case caps.EmbeddedContext && len(a.Data) <= MaxInlineText && IsText(a.Data):
			info.Inline = true
			blocks = append(blocks, ContentBlock{Type: "resource", Resource: &EmbeddedResource{URI: uri, MimeType: a.Mime, Text: string(a.Data)}})
		default: // a file the agent opens itself — an image too big to go inline among them
			blocks = append(blocks, link)
		}
		infos = append(infos, info)
	}
	return blocks, infos, nil
}

// dropFile hands one attachment to where the agent runs (Drop); the path
// is where the agent finds it.
func (c *Client) dropFile(ctx context.Context, a Attachment) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, attachTimeout)
	defer cancel()
	path, err := c.opts.Drop(ctx, c.conn, a)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", errors.New("no path for the dropped file")
	}
	return path, nil
}
