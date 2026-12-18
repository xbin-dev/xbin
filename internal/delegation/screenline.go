package delegation

// screenline.go — a plan's three lines that make and arrange screens
// (D362; docs/protocol/delegation.md §Screens). A person's workspace agent
// proposes them; the broker describes each (broker/screenline.go) and the
// server applies an approved one: a line on the person's OWN screen by
// xbind itself, into that person's own layout pref (D363,
// obs/layoutwrite.go) — only for the plan's own person, never asked of an
// admin —, an org's screen or the workspace default through PUT
// /screens/org and PUT /screens/default as the approving person.
//
//	screen.new    {name, for?: "me"|"org:<id>"|"everyone", phone?, mode?, icon?, layout}
//	screen.layout {screen: <ref>, layout}
//	screen.set    {screen: <ref>, name?, icon?, mode?}
//
// A ref names a screen: "me/<id>" (the person's own), "org/<org>/<id>",
// "default" (the workspace's).

import (
	"encoding/json"
	"strings"
)

// The kinds.
const (
	KindScreenNew    = "screen.new"
	KindScreenLayout = "screen.layout"
	KindScreenSet    = "screen.set"
)

// ScreenKind: a line that makes or arranges a screen.
func ScreenKind(kind string) bool {
	return kind == KindScreenNew || kind == KindScreenLayout || kind == KindScreenSet
}

// ScreenNewArgs are screen.new's arguments.
type ScreenNewArgs struct {
	Name   string          `json:"name"`
	For    string          `json:"for,omitempty"`
	Phone  bool            `json:"phone,omitempty"`
	Mode   string          `json:"mode,omitempty"`
	Icon   string          `json:"icon,omitempty"`
	Layout json.RawMessage `json:"layout"`
}

// ScreenLayoutArgs are screen.layout's.
type ScreenLayoutArgs struct {
	Screen string          `json:"screen"`
	Layout json.RawMessage `json:"layout"`
}

// ScreenSetArgs are screen.set's: a field left out is kept; icon "" takes
// the emoji off.
type ScreenSetArgs struct {
	Screen string  `json:"screen"`
	Name   *string `json:"name,omitempty"`
	Icon   *string `json:"icon,omitempty"`
	Mode   string  `json:"mode,omitempty"`
}

// ScreenRef is a parsed ref: Whose "me", "org" or "default".
type ScreenRef struct {
	Whose, Org, ID string
}

// String is the ref as a line names it.
func (r ScreenRef) String() string {
	switch r.Whose {
	case "me":
		return "me/" + r.ID
	case "org":
		return "org/" + r.Org + "/" + r.ID
	}
	return "default"
}

func refPart(v string) bool {
	if v == "" || len(v) > 120 {
		return false
	}
	for _, c := range []byte(v) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("._~:@#+=,-", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// ParseScreenRef reads a ref ("me/<id>", "org/<org>/<id>", "default").
func ParseScreenRef(v string) (ScreenRef, bool) {
	if v == "default" {
		return ScreenRef{Whose: "default"}, true
	}
	if id, ok := strings.CutPrefix(v, "me/"); ok && refPart(id) {
		return ScreenRef{Whose: "me", ID: id}, true
	}
	if rest, ok := strings.CutPrefix(v, "org/"); ok {
		org, id, ok := strings.Cut(rest, "/")
		if ok && refPart(org) && refPart(id) {
			return ScreenRef{Whose: "org", Org: org, ID: id}, true
		}
	}
	return ScreenRef{}, false
}

// ScreenOwn: op is a line on the person's own screens (a new one of
// theirs, or one named me/…) — applied by xbind into the plan's person's
// own layout, and by no one else.
func ScreenOwn(op ChangeOp) bool {
	switch op.Kind {
	case KindScreenNew:
		var a struct {
			For string `json:"for"`
		}
		_ = json.Unmarshal(op.Args, &a)
		return a.For == "" || a.For == "me"
	case KindScreenLayout, KindScreenSet:
		var a struct {
			Screen string `json:"screen"`
		}
		_ = json.Unmarshal(op.Args, &a)
		r, ok := ParseScreenRef(a.Screen)
		return ok && r.Whose == "me"
	}
	return false
}

// ScreenArgsLine is a screen line as its own arguments say it: what a
// line that is refused, or that its agent reads of a set xbind made,
// carries — the ref, never a tile.
func ScreenArgsLine(op ChangeOp) string {
	var a struct {
		Screen string `json:"screen"`
		Phone  bool   `json:"phone"`
	}
	_ = json.Unmarshal(op.Args, &a)
	ref, ok := ParseScreenRef(a.Screen)
	named := ""
	if ok {
		named = " " + ref.String()
	}
	switch op.Kind {
	case KindScreenNew:
		if a.Phone {
			return "Add a phone screen"
		}
		return "Add a screen"
	case KindScreenLayout:
		return "Arrange the screen" + named
	}
	return "Change the screen" + named
}
