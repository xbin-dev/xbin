// trace_recipe.go — a model request's body as a recipe (D354, the trace
// protocol's docs/protocol/trace.md): the body each wire sends is BUILT
// here by appending, in order, literal bytes (the JSON around the parts:
// the envelope, a message's keys, the commas) and parts (a section of the
// system prompt, a message's text, a tool's definition, an image), so the
// bytes sent are the recipe's concatenation by construction — never
// encoded a second time to be recorded. What each wire appends is what
// encoding/json wrote for the same request before (the golden test
// trace_recipe_golden_test.go holds every case of the wire corpus to it,
// byte for byte).
//
// A part's bytes are what was sent: the inside of a JSON string as it went
// (enc "str": its text is them unescaped), a JSON value (enc "json"), or
// an image's data URL (enc "b64"). The trace store (trace_store.go) hashes
// and keeps them off the call's path.
package main

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/sdk/llm"
)

// traceProv is where a part came from (the protocol's Prov: one shape, a
// kind and the fields that kind carries).
type traceProv struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	File   string `json:"file,omitempty"`
	Line   int    `json:"line,omitempty"`
	ID     string `json:"id,omitempty"`
	Sha256 string `json:"sha256,omitempty"`
	Cut    bool   `json:"cut,omitempty"`
	Origin string `json:"origin,omitempty"`
}

// traceSec is a section of a message's text, by byte offsets into it: the
// system message's base prompt, task block, rule, date, … as assembled.
type traceSec struct {
	kind       string
	src        *traceProv
	start, end int
}

// msgTrace is what the trace knows of one message of a request, set where
// the message is assembled and never sent (wireMsg.trace): the kind of its
// text and where it came from, its sections, and the reminder appended to
// it (withReminder) — and the live block before that (withTail).
type msgTrace struct {
	kind string
	src  *traceProv
	secs []traceSec
	// plain > 0: the text's first plain bytes are the message as stored,
	// the rest the reminder (a part of its own, so a long tool result
	// followed by the reminder is never kept twice).
	plain int
	// live > 0: after the plain bytes, the next live bytes are the live
	// block (live_prompt.go: a part of kind sys.coord), the rest the reminder.
	live int
	// remPart: a parts array whose last text part is the reminder.
	remPart bool
	// livePart: a parts array whose text part before the reminder's (the
	// last one, with no reminder) is the live block.
	livePart bool
}

// withPlain is mt for a message whose first n bytes are the message and the
// rest the reminder (a copy: a trace may be shared between requests).
func (mt *msgTrace) withPlain(role string, n int) *msgTrace {
	c := mt.copyFor(role)
	c.plain = n
	return c
}

// withTail is mt for a message whose first n bytes are the message, the
// next live bytes the live block and the rest the reminder (a copy).
func (mt *msgTrace) withTail(role string, n, live int) *msgTrace {
	c := mt.withPlain(role, n)
	c.live = live
	return c
}

// withRemPart is mt for a parts array whose last text part is the reminder.
func (mt *msgTrace) withRemPart(role string) *msgTrace {
	c := mt.copyFor(role)
	c.remPart = true
	return c
}

// withTailParts is mt for a parts array that ends with the live block's
// text part (live), then the reminder's (rem).
func (mt *msgTrace) withTailParts(role string, live, rem bool) *msgTrace {
	c := mt.copyFor(role)
	c.livePart, c.remPart = live, rem
	return c
}

func (mt *msgTrace) copyFor(role string) *msgTrace {
	if mt == nil {
		k, s := kindOf(role, nil)
		return &msgTrace{kind: k, src: s}
	}
	c := *mt
	return &c
}

// tracePartInfo is what a recipe entry that is a part says of it.
type tracePartInfo struct {
	kind, enc string
	src       *traceProv
}

// traceEnt is one recipe entry: bytes [off, off+n) of the body, a part
// (info) or a literal.
type traceEnt struct {
	off, n int
	isPart bool
	info   tracePartInfo
}

// traceBody is a request's body and its recipe.
type traceBody struct {
	b    []byte
	ents []traceEnt
}

// recipeB builds a body and its recipe together.
type recipeB struct{ traceBody }

func (r *recipeB) addLit(off int) {
	if off == len(r.b) {
		return
	}
	if k := len(r.ents) - 1; k >= 0 && !r.ents[k].isPart && r.ents[k].off+r.ents[k].n == off {
		r.ents[k].n = len(r.b) - r.ents[k].off
		return
	}
	r.ents = append(r.ents, traceEnt{off: off, n: len(r.b) - off})
}

func (r *recipeB) lit(s string) {
	off := len(r.b)
	r.b = append(r.b, s...)
	r.addLit(off)
}

func (r *recipeB) litB(p []byte) {
	off := len(r.b)
	r.b = append(r.b, p...)
	r.addLit(off)
}

// part appends p as one part (nothing for no bytes).
func (r *recipeB) part(p []byte, kind, enc string, src *traceProv) {
	if len(p) == 0 {
		return
	}
	off := len(r.b)
	r.b = append(r.b, p...)
	r.mark(off, kind, enc, src)
}

// mark makes the bytes appended since off one part.
func (r *recipeB) mark(off int, kind, enc string, src *traceProv) {
	if off == len(r.b) {
		return
	}
	r.ents = append(r.ents, traceEnt{off: off, n: len(r.b) - off, isPart: true, info: tracePartInfo{kind: kind, enc: enc, src: src}})
}

// str appends s's text escaped (the inside of a JSON string) as one part.
func (r *recipeB) str(s, kind string, src *traceProv) {
	off := len(r.b)
	r.b = appendJSONInner(r.b, s)
	r.mark(off, kind, "str", src)
}

// litQ appends v as a JSON string, a literal.
func (r *recipeB) litQ(v string) {
	off := len(r.b)
	r.b = appendJSONString(r.b, v)
	r.addLit(off)
}

// jsonQ is v as encoding/json writes it (HTML escaping on, as json.Marshal).
func jsonQ(v string) []byte { return appendJSONString(nil, v) }

// jsonInner is s as the inside of a JSON string, escaped as json.Marshal
// escapes it.
func jsonInner(s string) []byte { return appendJSONInner(nil, s) }

// strField appends `"<s>"`: s's text as parts — by the message's sections
// when it has them, its plain text and the reminder when one was appended,
// else whole. Each piece is escaped on its own, which writes the same bytes
// as escaping s whole only where every piece is valid UTF-8 (a cut inside
// a character, or invalid bytes, would be escaped differently): otherwise
// s is one part.
func (r *recipeB) strField(s string, mt *msgTrace, kind string, src *traceProv) {
	r.lit(`"`)
	if mt == nil || len(mt.secs) == 0 && mt.live <= 0 && (mt.plain <= 0 || mt.plain >= len(s)) {
		r.str(s, kind, src) // whole: the common case, no pieces to cut
	} else {
		for _, p := range textPieces(s, mt, kind, src) {
			r.str(s[p.start:p.end], p.kind, p.src)
		}
	}
	r.lit(`"`)
}

// textPieces cuts s into its sections (gaps between them are s's own kind),
// or into the plain message, the live block and the reminder; one piece
// when it can't.
func textPieces(s string, mt *msgTrace, kind string, src *traceProv) []traceSec {
	whole := []traceSec{{kind: kind, src: src, start: 0, end: len(s)}}
	if mt == nil {
		return whole
	}
	var out []traceSec
	switch {
	case len(mt.secs) == 0 && mt.live > 0 && mt.plain >= 0 && mt.plain+mt.live <= len(s):
		if mt.plain > 0 {
			out = append(out, traceSec{kind: kind, src: src, start: 0, end: mt.plain})
		}
		out = append(out, traceSec{kind: "sys.coord", src: liveProv(), start: mt.plain, end: mt.plain + mt.live})
		if end := mt.plain + mt.live; end < len(s) {
			out = append(out, traceSec{kind: "msg.reminder", src: reminderProv(), start: end, end: len(s)})
		}
	case len(mt.secs) > 0:
		at := 0
		for _, sc := range mt.secs {
			if sc.start < at || sc.end < sc.start || sc.end > len(s) {
				return whole
			}
			if sc.start > at {
				out = append(out, traceSec{kind: kind, src: src, start: at, end: sc.start})
			}
			if sc.end > sc.start {
				out = append(out, sc)
			}
			at = sc.end
		}
		if at < len(s) {
			out = append(out, traceSec{kind: kind, src: src, start: at, end: len(s)})
		}
	case mt.plain > 0 && mt.plain < len(s):
		out = []traceSec{{kind: kind, src: src, start: 0, end: mt.plain},
			{kind: "msg.reminder", src: reminderProv(), start: mt.plain, end: len(s)}}
	default:
		return whole
	}
	for _, p := range out {
		if !utf8.ValidString(s[p.start:p.end]) {
			return whole
		}
	}
	return out
}

// kindOf is a message's text kind and source: what its trace says, else
// what its role makes it.
func kindOf(role string, mt *msgTrace) (string, *traceProv) {
	if mt != nil && mt.kind != "" {
		return mt.kind, mt.src
	}
	switch role {
	case "system", "developer":
		return "sys.base", &traceProv{Kind: "unknown"}
	case "user":
		return "msg.user", &traceProv{Kind: "unknown"}
	case "assistant":
		return "msg.assistant", &traceProv{Kind: "unknown"}
	case "tool":
		return "msg.tool", &traceProv{Kind: "unknown"}
	}
	return "unknown", &traceProv{Kind: "unknown"}
}

// contentJSON appends a content that is a JSON value (cj, as json.Marshal
// wrote it): a parts array element by element — a text's string as a
// text part, an image's data URL as an image part — anything else whole.
func (r *recipeB) contentJSON(cj []byte, mt *msgTrace, kind string, src *traceProv) {
	var elems []json.RawMessage
	if len(cj) < 2 || cj[0] != '[' || json.Unmarshal(cj, &elems) != nil || len(elems) == 0 || !rejoins(cj, elems) {
		r.part(cj, kind, "json", src)
		return
	}
	lastText, liveAt := -1, -1 // the reminder's text part, the live block's
	if mt != nil && (mt.remPart || mt.livePart) {
		var texts []int
		for i, e := range elems {
			if _, _, ok := stringAt(e, `"text":"`); ok {
				texts = append(texts, i)
			}
		}
		at := len(texts) - 1
		if mt.remPart && at >= 0 {
			lastText, at = texts[at], at-1
		}
		if mt.livePart && at >= 0 {
			liveAt = texts[at]
		}
	}
	r.lit("[")
	for i, e := range elems {
		if i > 0 {
			r.lit(",")
		}
		if a, b, ok := stringAt(e, `"url":"`); ok && bytes.Contains(e[:a], []byte(`"image_url"`)) {
			r.elem(e, a, b, "attach.image", "b64", &traceProv{Kind: "unknown"})
			continue
		}
		if a, b, ok := stringAt(e, `"image_url":"`); ok {
			r.elem(e, a, b, "attach.image", "b64", &traceProv{Kind: "unknown"})
			continue
		}
		if a, b, ok := stringAt(e, `"text":"`); ok {
			k, s := kind, src
			switch i {
			case lastText:
				k, s = "msg.reminder", reminderProv()
			case liveAt:
				k, s = "sys.coord", liveProv()
			}
			r.elem(e, a, b, k, "str", s)
			continue
		}
		r.part(e, kind, "json", src)
	}
	r.lit("]")
}

func reminderProv() *traceProv { return goProv("reminderText") }

// elem appends element e with its string value [a, b) as a part.
func (r *recipeB) elem(e []byte, a, b int, kind, enc string, src *traceProv) {
	r.litB(e[:a])
	r.part(e[a:b], kind, enc, src)
	r.litB(e[b:])
}

// rejoins: cj is exactly "[" + elems joined by "," + "]" (it is compact).
func rejoins(cj []byte, elems []json.RawMessage) bool {
	n := 1
	for i, e := range elems {
		if i > 0 {
			if n >= len(cj) || cj[n] != ',' {
				return false
			}
			n++
		}
		if !bytes.HasPrefix(cj[n:], e) {
			return false
		}
		n += len(e)
	}
	return n == len(cj)-1 && cj[n] == ']'
}

// stringAt finds key (`"name":"`) in the compact JSON object e and the
// bounds of its string value's inside. A key can only be found where it is
// one: inside a string an unescaped quote cannot occur.
func stringAt(e []byte, key string) (a, b int, ok bool) {
	i := bytes.Index(e, []byte(key))
	if i < 0 {
		return 0, 0, false
	}
	a = i + len(key)
	for j := a; j < len(e); j++ {
		switch e[j] {
		case '\\':
			j++
		case '"':
			return a, j, true
		}
	}
	return 0, 0, false
}

// --- the chat wire ----------------------------------------------------------

// chatTail is what follows the messages and tools in a chat body.
type chatTail struct {
	Stream          bool               `json:"stream,omitempty"`
	StreamOptions   *llm.StreamOptions `json:"stream_options,omitempty"`
	ReasoningEffort string             `json:"reasoning_effort,omitempty"`
}

// buildChat writes b (chatBody's members in their order, as encoding/json
// writes them) and its recipe.
func buildChat(b chatBody, toolSrc []*traceProv) (*traceBody, error) {
	r := newRecipeB(len(b.Messages), len(b.Tools), func(yield func(any)) {
		for i := range b.Messages {
			yield(b.Messages[i].Content)
		}
	})
	r.lit(`{"model":`)
	r.litQ(b.Model)
	r.lit(`,"messages":`)
	if b.Messages == nil {
		r.lit("null")
	} else {
		r.lit("[")
		for i := range b.Messages {
			if i > 0 {
				r.lit(",")
			}
			if err := r.chatMsg(&b.Messages[i]); err != nil {
				return nil, err
			}
		}
		r.lit("]")
	}
	if len(b.Tools) > 0 {
		r.lit(`,"tools":[`)
		for i, t := range b.Tools {
			if i > 0 {
				r.lit(",")
			}
			tj, err := json.Marshal(t)
			if err != nil {
				return nil, err
			}
			r.part(tj, "tool.def", "json", toolProvAt(toolSrc, i, t.Function.Name))
		}
		r.lit("]")
	}
	if err := r.tail(chatTail{Stream: b.Stream, StreamOptions: b.StreamOptions, ReasoningEffort: b.ReasoningEffort}); err != nil {
		return nil, err
	}
	return &r.traceBody, nil
}

// newRecipeB is a builder whose buffer holds the body without growing in
// most requests: its texts' lengths and room for the rest.
func newRecipeB(msgs, tools int, texts func(yield func(any))) *recipeB {
	n := 2048 + 160*msgs + 640*tools
	texts(func(v any) {
		switch c := v.(type) {
		case string:
			n += len(c) + len(c)/16
		case json.RawMessage:
			n += len(c) + len(c)/16
		}
	})
	r := &recipeB{}
	r.b = make([]byte, 0, n)
	r.ents = make([]traceEnt, 0, 8+4*msgs+2*tools)
	return r
}

// appendToolCalls appends calls as encoding/json writes []toolCall (no
// member is left out).
func appendToolCalls(dst []byte, calls []toolCall) []byte {
	dst = append(dst, '[')
	for i, c := range calls {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, `{"id":`...)
		dst = appendJSONString(dst, c.ID)
		dst = append(dst, `,"type":`...)
		dst = appendJSONString(dst, c.Type)
		dst = append(dst, `,"function":{"name":`...)
		dst = appendJSONString(dst, c.Function.Name)
		dst = append(dst, `,"arguments":`...)
		dst = appendJSONString(dst, c.Function.Arguments)
		dst = append(dst, `}}`...)
	}
	return append(dst, ']')
}

// tail closes the object with v's members (an object as json.Marshal
// writes it: "{}" when every member is left out).
func (r *recipeB) tail(v any) error {
	tj, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(tj) > 2 {
		r.lit(",")
		r.litB(tj[1:])
	} else {
		r.lit("}")
	}
	return nil
}

func (r *recipeB) chatMsg(m *chatMsg) error {
	kind, src := kindOf(m.Role, m.trace)
	r.lit(`{"role":`)
	r.litQ(m.Role)
	if m.Content != nil {
		r.lit(`,"content":`)
		if s, ok := m.Content.(string); ok {
			r.strField(s, m.trace, kind, src)
		} else {
			cj, err := json.Marshal(m.Content)
			if err != nil {
				return err
			}
			r.contentJSON(cj, m.trace, kind, src)
		}
	}
	if m.Name != "" {
		r.lit(`,"name":`)
		r.litQ(m.Name)
	}
	if m.ToolCallID != "" {
		r.lit(`,"tool_call_id":`)
		r.litQ(m.ToolCallID)
	}
	if len(m.ToolCalls) > 0 {
		r.lit(`,"tool_calls":`)
		off := len(r.b)
		r.b = appendToolCalls(r.b, m.ToolCalls)
		r.mark(off, "msg.calls", "json", src)
	}
	if len(m.ReasoningDetails) > 0 {
		dj, err := json.Marshal(m.ReasoningDetails)
		if err != nil {
			return err
		}
		r.lit(`,"reasoning_details":`)
		r.part(dj, "reasoning.opaque", "json", src)
	}
	if m.ReasoningContent != "" {
		r.lit(`,"reasoning_content":`)
		r.strField(m.ReasoningContent, nil, "reasoning.text", src)
	}
	if m.Reasoning != "" {
		r.lit(`,"reasoning":`)
		r.strField(m.Reasoning, nil, "reasoning.text", src)
	}
	r.lit("}")
	return nil
}

// toolProvAt is tool i's source: what the request says, else its name's.
func toolProvAt(src []*traceProv, i int, name string) *traceProv {
	if i < len(src) && src[i] != nil {
		return src[i]
	}
	return &traceProv{Kind: "tool", Name: name, Origin: "builtin"}
}

// --- the Responses wire -----------------------------------------------------

// respTail is what follows the input and tools in a Responses body.
type respTail struct {
	Stream    bool           `json:"stream,omitempty"`
	Reasoning *llm.Reasoning `json:"reasoning,omitempty"`
	Store     bool           `json:"store"`
	Include   []string       `json:"include,omitempty"`
}

// respItem is one input item as the Responses encoder made it, with what
// the trace knows of the message it came from.
type respItem struct {
	v    any
	mt   *msgTrace
	role string
}

// buildResponses writes b (llm.ResponsesRequest's members in their order)
// and its recipe; items are b.Input's with their messages' traces, sys the
// trace of the message that became the instructions.
func buildResponses(b llm.ResponsesRequest, items []respItem, sys *msgTrace, toolSrc []*traceProv) (*traceBody, error) {
	r := newRecipeB(len(items), len(b.Tools), func(yield func(any)) {
		yield(b.Instructions)
		for _, it := range items {
			if m, ok := it.v.(llm.InputMessage); ok {
				yield(m.Content)
			} else if o, ok := it.v.(llm.FunctionCallOutput); ok {
				yield(o.Output)
			}
		}
	})
	r.lit(`{"model":`)
	r.litQ(b.Model)
	if b.Instructions != "" {
		kind, src := kindOf("system", sys)
		r.lit(`,"instructions":`)
		r.strField(b.Instructions, sys, kind, src)
	}
	r.lit(`,"input":`)
	if b.Input == nil {
		r.lit("null")
	} else {
		r.lit("[")
		for i, it := range items {
			if i > 0 {
				r.lit(",")
			}
			if err := r.respItem(it); err != nil {
				return nil, err
			}
		}
		r.lit("]")
	}
	if len(b.Tools) > 0 {
		r.lit(`,"tools":[`)
		for i, t := range b.Tools {
			if i > 0 {
				r.lit(",")
			}
			tj, err := json.Marshal(t)
			if err != nil {
				return nil, err
			}
			r.part(tj, "tool.def", "json", toolProvAt(toolSrc, i, t.Name))
		}
		r.lit("]")
	}
	if err := r.tail(respTail{Stream: b.Stream, Reasoning: b.Reasoning, Store: b.Store, Include: b.Include}); err != nil {
		return nil, err
	}
	return &r.traceBody, nil
}

func (r *recipeB) respItem(it respItem) error {
	kind, src := kindOf(it.role, it.mt)
	switch v := it.v.(type) {
	case llm.InputMessage:
		r.lit(`{"role":`)
		r.litQ(v.Role)
		r.lit(`,"content":`)
		if s, ok := v.Content.(string); ok {
			r.strField(s, it.mt, kind, src)
		} else {
			cj, err := json.Marshal(v.Content)
			if err != nil {
				return err
			}
			r.contentJSON(cj, it.mt, kind, src)
		}
		r.lit("}")
	case llm.FunctionCallOutput:
		r.lit(`{"type":`)
		r.litQ(v.Type)
		r.lit(`,"call_id":`)
		r.litQ(v.CallID)
		r.lit(`,"output":`)
		r.strField(v.Output, it.mt, kind, src)
		r.lit("}")
	case llm.FunctionCall:
		fj, err := json.Marshal(v)
		if err != nil {
			return err
		}
		r.part(fj, "msg.calls", "json", src)
	case json.RawMessage: // a reasoning item sent back as it came
		rj, err := json.Marshal(v)
		if err != nil {
			return err
		}
		r.part(rj, "reasoning.opaque", "json", src)
	default:
		vj, err := json.Marshal(v)
		if err != nil {
			return err
		}
		r.part(vj, kind, "json", src)
	}
	return nil
}
