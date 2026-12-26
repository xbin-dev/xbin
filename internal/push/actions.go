package push

// actions.go — the buttons a tile puts on its notification (POST /notify
// `actions`, D423; docs/protocol/notifications.md §Buttons): checked here,
// as it is sent, by the rules a card's `call` follows (native/spec/tree.md
// §14, util.TileAPIPath): a button reaches the sending tile's own API and
// nothing else. What is stored with the row is the checked call; the row and
// the push carry what the button is called.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// Bounds of a notification's buttons.
const (
	maxActions     = 4
	maxActionLabel = 40      // characters
	maxActionHint  = 60      // characters of an input's placeholder
	maxActionPath  = 1024    // bytes
	maxActionBody  = 4 << 10 // bytes of one call's JSON body
	maxActionCalls = 8 << 10 // …of all of them
	maxActText     = 4000    // characters a person's reply may have
	actionMethods  = "POST, PUT, PATCH or DELETE"
)

var (
	actionIDRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	actionIconRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
)

// notifyAction is one of POST /notify's actions as sent.
type notifyAction struct {
	ID          string             `json:"id"`
	Label       string             `json:"label"`
	Icon        string             `json:"icon"`
	Destructive bool               `json:"destructive"`
	Unlock      bool               `json:"unlock"`
	Input       *inbox.ActionInput `json:"input"`
	Open        *string            `json:"open"`
	Call        *struct {
		Method  string          `json:"method"`
		Path    string          `json:"path"`
		Body    json.RawMessage `json:"body"`
		Confirm json.RawMessage `json:"confirm"`
	} `json:"call"`
}

// parseActions checks the actions tile sent (tiles: the workspace's tile
// paths, for the ones nested under it); msg names what is wrong.
func parseActions(in []notifyAction, tile string, tiles func() []string) (out []inbox.Button, msg string) {
	if len(in) == 0 {
		return nil, ""
	}
	if len(in) > maxActions {
		return nil, fmt.Sprintf("actions: at most %d", maxActions)
	}
	if auth.HoldsDelegation(tile) || util.SealedPath(tile) {
		return nil, "actions: a tile's own notifications have them"
	}
	known, bodies, inputs := tiles(), 0, 0
	for i, a := range in {
		at := fmt.Sprintf("actions[%d]", i)
		b := inbox.Button{Action: inbox.Action{ID: a.ID, Icon: a.Icon, Destructive: a.Destructive, Unlock: a.Unlock}}
		var ok bool
		switch {
		case !actionIDRe.MatchString(a.ID):
			return nil, at + ".id: 1–32 of A–Z a–z 0–9 . _ -"
		case slices.ContainsFunc(out, func(o inbox.Button) bool { return o.ID == a.ID }):
			return nil, fmt.Sprintf("%s.id: %q twice", at, a.ID)
		case a.Icon != "" && !actionIconRe.MatchString(a.Icon):
			return nil, at + ".icon: an icon's name (docs/native.md)"
		case (a.Call == nil) == (a.Open == nil):
			return nil, at + ": needs one of call {method?, path, body?} and open (a link relative to the tile)"
		}
		if b.Label, ok = actionWords(a.Label, maxActionLabel); !ok || b.Label == "" {
			return nil, fmt.Sprintf("%s.label: 1–%d characters of one line, no control or direction characters", at, maxActionLabel)
		}
		if a.Input != nil {
			b.Input = &inbox.ActionInput{}
			var ok2 bool
			b.Input.Placeholder, ok = actionWords(a.Input.Placeholder, maxActionHint)
			b.Input.Button, ok2 = actionWords(a.Input.Button, maxActionLabel)
			if !ok || !ok2 {
				return nil, fmt.Sprintf("%s.input: {placeholder?: at most %d characters, button?: at most %d}, no control or direction characters", at, maxActionHint, maxActionLabel)
			}
			if inputs++; inputs > 1 {
				return nil, at + ".input: one action of a notification takes words"
			}
		}
		if a.Open != nil {
			link, ok := tileLink(strings.TrimSpace(*a.Open))
			switch {
			case !ok:
				return nil, at + ".open: relative to the tile (#fragment, ?query or a path inside it)"
			case a.Destructive || a.Input != nil:
				return nil, at + ": an action that opens has no input and destroys nothing"
			}
			b.Open = "c/" + tile + "/" + link
			out = append(out, b)
			continue
		}
		call, msg := parseCall(a, tile, known)
		if msg != "" {
			return nil, at + ".call" + msg
		}
		if bodies += len(call.Body); bodies > maxActionCalls {
			return nil, fmt.Sprintf("actions: the calls' bodies are over %d KiB together", maxActionCalls>>10)
		}
		b.Call = call
		out = append(out, b)
	}
	return out, ""
}

// parseCall checks one action's call.
func parseCall(a notifyAction, tile string, known []string) (*inbox.ActionCall, string) {
	c := &inbox.ActionCall{Method: strings.ToUpper(a.Call.Method)}
	switch c.Method {
	case "":
		c.Method = "POST"
	case "POST", "PUT", "PATCH", "DELETE":
	default:
		return nil, ".method: " + actionMethods
	}
	var ok bool
	if c.Path, ok = util.TileAPIPath(a.Call.Path, tile, known); !ok || len(c.Path) > maxActionPath {
		return nil, fmt.Sprintf(".path: %s is not this tile's own API (/api/%s/…)", clip(fmt.Sprintf("%q", a.Call.Path), 200), tile)
	}
	if c := a.Call.Confirm; len(c) > 0 && string(c) != "null" {
		return nil, ".confirm: a notification's button doesn't ask first; use destructive, or open the tile"
	}
	if b := bytes.TrimSpace(a.Call.Body); len(b) > 0 && string(b) != "null" {
		var buf bytes.Buffer
		if err := json.Compact(&buf, b); err != nil || buf.Len() > maxActionBody {
			return nil, fmt.Sprintf(".body: JSON, at most %d KiB", maxActionBody>>10)
		}
		c.Body = buf.Bytes()
		if a.Input != nil && c.Body[0] != '{' {
			return nil, ".body: an object, as the action takes words: they go in its text"
		}
	}
	return c, ""
}

// actionWords is s as a button says it: one line of at most n characters,
// trimmed. ok false: a control character, a line break, or an invisible one
// that changes how the rest reads (a direction override, a zero-width space)
// — the joiners emoji and some scripts need stay.
func actionWords(s string, n int) (string, bool) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > n {
		return "", false
	}
	seen := s == ""
	for _, r := range s {
		switch {
		case r == '\u200c' || r == '\u200d':
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co, unicode.Cs):
			return "", false
		case !unicode.IsSpace(r):
			seen = true
		}
	}
	return s, seen
}

// actionsJSON is a row's buttons as the payload carries them.
func actionsJSON(a []inbox.Action) RawJSON {
	if len(a) == 0 {
		return ""
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(a) != nil {
		return ""
	}
	return RawJSON(bytes.TrimSpace(buf.Bytes()))
}

// callBody is what a call sends: its body, with the person's words as its
// text when the action takes them.
func callBody(a inbox.Act, text string) ([]byte, error) {
	if a.Action.Input == nil {
		return a.Call.Body, nil
	}
	m := map[string]json.RawMessage{}
	if len(a.Call.Body) > 0 {
		if err := json.Unmarshal(a.Call.Body, &m); err != nil {
			return nil, err
		}
	}
	t, err := json.Marshal(text)
	if err != nil {
		return nil, err
	}
	m["text"] = t
	return json.Marshal(m)
}
