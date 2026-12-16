package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/sdk/llm"
)

// The request body is no longer json.Marshal of a struct: buildChat and
// buildResponses (trace_recipe.go, D354) write its members one by one, so
// that the bytes sent are their recipe by construction. A member written by
// hand is a member that can be forgotten: a field added to chatBody,
// chatMsg, wireMsg, toolCall — or, in the SDK's module, to
// llm.ResponsesRequest, llm.InputMessage or llm.FunctionCallOutput — would
// compile, pass every test whose corpus does not set it, and never reach
// the model.
//
// These tests need no corpus: they set EVERY member a JSON encoder would
// write, by reflection, and hold the builders to encoding/json's bytes for
// that value. A new field is set here the day it is declared, and fails
// until the builder writes it.

// fillAll sets every field of v's value that encoding/json would write to
// something non-zero (so no omitempty hides it), through embedded structs,
// pointers, slices and maps. A `json:"-"` field and an unexported one are
// left alone, as the encoder leaves them.
func fillAll(t *testing.T, v reflect.Value, n *int) {
	t.Helper()
	*n++
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		fillAll(t, v.Elem(), n)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if !f.IsExported() && !f.Anonymous {
				continue
			}
			if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name == "-" {
				continue
			}
			if f.Anonymous && f.Type.Kind() == reflect.Struct {
				// an embedded struct (wireMsg in chatMsg): its own members are
				// promoted and settable, though the embedded value of an
				// unexported type is not settable as a whole
				fillAll(t, v.Field(i), n)
				continue
			}
			if !v.Field(i).CanSet() {
				t.Fatalf("%s.%s is written by encoding/json and cannot be set here: teach fillAll", v.Type(), f.Name)
			}
			fillAll(t, v.Field(i), n)
		}
	case reflect.String:
		v.SetString("v" + string(rune('a'+*n%26)) + `"<&>\` + " é")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(*n))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(*n))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(*n) + 0.5)
	case reflect.Interface: // `any`: a message's content, as text
		v.Set(reflect.ValueOf("text " + string(rune('a'+*n%26)) + ` "quoted" <b>`))
	case reflect.Slice:
		if v.Type() == reflect.TypeOf(json.RawMessage(nil)) {
			v.Set(reflect.ValueOf(json.RawMessage(`[{"type":"reasoning.text","text":"kept as it came"}]`)))
			return
		}
		el := reflect.New(v.Type().Elem()).Elem()
		fillAll(t, el, n)
		v.Set(reflect.Append(reflect.MakeSlice(v.Type(), 0, 1), el))
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			t.Fatalf("a map keyed by %s in a request: teach fillAll", v.Type().Key())
		}
		el := reflect.New(v.Type().Elem()).Elem()
		fillAll(t, el, n)
		m := reflect.MakeMap(v.Type())
		m.SetMapIndex(reflect.ValueOf("k").Convert(v.Type().Key()), el)
		v.Set(m)
	default:
		t.Fatalf("a %s in a request body: teach fillAll (and the builder)", v.Kind())
	}
}

func sameBytes(t *testing.T, what string, got, want []byte) {
	t.Helper()
	if bytes.Equal(got, want) {
		return
	}
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	from := max(0, i-60)
	t.Fatalf("%s: the builder's bytes are not encoding/json's — a member the builder does not write (or writes otherwise)?\n"+
		"they part at byte %d\n  builder: …%s\n  json:    …%s\n"+
		"Teach trace_recipe.go the member (and the reads that name parts), and add it to the wire corpus.",
		what, i, got[from:min(len(got), i+120)], want[from:min(len(want), i+120)])
}

// covers D354 — the chat wire: every member of the body, of a message (the
// shared wireMsg and the chat wire's own) and of a tool call.
func TestRecipeWritesEveryMemberChat(t *testing.T) {
	var b chatBody
	n := 0
	fillAll(t, reflect.ValueOf(&b).Elem(), &n)
	if len(b.Messages) != 1 || len(b.Messages[0].ToolCalls) != 1 || len(b.Tools) != 1 {
		t.Fatalf("the filled body: %d messages, %d tools", len(b.Messages), len(b.Tools))
	}
	// a second message whose content is parts (an array), as a multimodal one is
	parts := b.Messages[0]
	parts.Content = json.RawMessage(`[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]`)
	b.Messages = append(b.Messages, parts)
	want, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	tb, err := buildChat(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	sameBytes(t, "chat", tb.b, want)
}

// covers D354 — the Responses wire: every member of the request and of
// each input item the builder writes by hand (the SDK's types: a field
// added there must reach the model too).
func TestRecipeWritesEveryMemberResponses(t *testing.T) {
	var b llm.ResponsesRequest
	n := 0
	fillAll(t, reflect.ValueOf(&b).Elem(), &n)
	var msg llm.InputMessage
	var out llm.FunctionCallOutput
	var call llm.FunctionCall
	for _, v := range []any{&msg, &out, &call} {
		fillAll(t, reflect.ValueOf(v).Elem(), &n)
	}
	partsMsg := msg
	partsMsg.Content = []map[string]any{{"type": "input_text", "text": "look"}}
	raw := json.RawMessage(`{"type":"reasoning","id":"rs_1","encrypted_content":"abc"}`)
	b.Input = []any{msg, partsMsg, call, out, raw}
	items := make([]respItem, len(b.Input))
	for i, v := range b.Input {
		items[i] = respItem{v: v, role: "user"}
	}
	want, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	tb, err := buildResponses(b, items, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	sameBytes(t, "responses", tb.b, want)
}

// The guard itself is not vacuous: a member the builder is not taught is
// caught. (chatBody with one more member, encoded by json and by the
// builder, which cannot know it.)
func TestRecipeMemberGuardCatchesANewMember(t *testing.T) {
	var b chatBody
	n := 0
	fillAll(t, reflect.ValueOf(&b).Elem(), &n)
	with := struct {
		chatBody
		Seed int `json:"seed,omitempty"`
	}{b, 7}
	want, err := json.Marshal(with)
	if err != nil {
		t.Fatal(err)
	}
	tb, err := buildChat(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(tb.b, want) || !bytes.Contains(want, []byte(`"seed":7`)) {
		t.Fatal("a member the builder does not write went unnoticed")
	}
}
