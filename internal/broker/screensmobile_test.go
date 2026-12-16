package broker

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// covers D348 — org mobile screens: mode "mobile" is accepted and stored,
// returned in orgMobile and never in org (the list every shell and app
// before D348 draws, so an old client's view has no mobile screen); a web
// screen never becomes a mobile one or back; an icon is one emoji, set by
// an org admin like the name, never a revision.
func TestScreensOrgMobile(t *testing.T) {
	b, st := orgFixture(t) // sales: carol admin, bob member (terminal), alice read
	carol, bob, alice := principalFor(t, st, "carol"), principalFor(t, st, "bob"), principalFor(t, st, "alice")
	put := func(p auth.Principal, body string) (int, map[string]any) {
		t.Helper()
		w := call(t, b.apiScreensOrgPut, p, "PUT", "/screens/org", body, nil)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	type scr struct {
		ID, Name, Mode, Icon string
		Rev                  int
		Tiles                json.RawMessage
	}
	get := func(p auth.Principal) (org, mobile []scr, raw string) {
		t.Helper()
		w := call(t, b.apiScreensGet, p, "GET", "/screens", "", nil)
		var v struct {
			Org       []scr `json:"org"`
			OrgMobile []scr `json:"orgMobile"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.Org, v.OrgMobile, w.Body.String()
	}

	code, web := put(carol, `{"org":"sales","name":"Desk","tiles":[{"path":"apps/email"}]}`)
	if code != 200 {
		t.Fatalf("web screen: %d %v", code, web)
	}
	tiles := `[{"path":"apps/email","x":0,"y":0,"w":576,"h":384,"mobile":{"i":0,"span":4,"rows":3}}]`
	code, mob := put(carol, `{"org":"sales","name":"Ops","icon":"🚦","mode":"mobile","tiles":`+tiles+`}`)
	if code != 200 {
		t.Fatalf("mobile screen: %d %v", code, mob)
	}
	mid, wid := mob["id"].(string), web["id"].(string)

	// an old client reads org: the web screen alone, never the mobile one
	for _, p := range []auth.Principal{carol, bob, alice, {Owner: true}} {
		org, mobile, raw := get(p)
		if len(org) != 1 || org[0].ID != wid || strings.Contains(string(mustJSONBytes(org)), mid) {
			t.Errorf("org as %s holds %v", p.UserID, org)
		}
		if len(mobile) != 1 || mobile[0].ID != mid || mobile[0].Mode != "mobile" || mobile[0].Icon != "🚦" {
			t.Errorf("orgMobile as %s: %v (%s)", p.UserID, mobile, raw)
		}
		if !strings.Contains(string(mobile[0].Tiles), `"mobile":{"i":0,"span":4,"rows":3}`) {
			t.Errorf("the tiles' placement was not kept: %s", mobile[0].Tiles)
		}
	}
	if org, mobile, _ := get(principalFor(t, st, "dave")); len(org)+len(mobile) != 0 {
		t.Errorf("a non-member sees %v %v", org, mobile)
	}

	// the kind is fixed: neither way
	if code, out := put(carol, `{"id":"`+wid+`","org":"sales","mode":"mobile"}`); code != 400 || !strings.Contains(out["error"].(string), "never becomes a mobile screen") {
		t.Errorf("web → mobile: %d %v", code, out)
	}
	if code, _ := put(carol, `{"id":"`+mid+`","org":"sales","mode":"canvas"}`); code != 400 {
		t.Errorf("mobile → canvas: %d", code)
	}
	if code, _ := put(carol, `{"id":"`+wid+`","org":"sales","mode":"tiled"}`); code != 200 {
		t.Errorf("web modes still switch: %d", code)
	}
	if code, out := put(carol, `{"org":"sales","name":"x","mode":"phone","tiles":[]}`); code != 400 || !strings.Contains(out["error"].(string), "mobile") {
		t.Errorf("an unknown mode: %d %v", code, out)
	}

	// the icon: meta, never a revision; an org admin's; one emoji
	_, mobile, _ := get(carol)
	rev := mobile[0].Rev
	if code, _ := put(carol, `{"id":"`+mid+`","org":"sales","icon":"📦"}`); code != 200 {
		t.Fatalf("icon change: %d", code)
	}
	if _, mobile, _ := get(carol); mobile[0].Icon != "📦" || mobile[0].Rev != rev {
		t.Errorf("after the icon change: icon %q rev %d (was %d)", mobile[0].Icon, mobile[0].Rev, rev)
	}
	if code, _ := put(carol, `{"id":"`+wid+`","org":"sales","icon":"🧾"}`); code != 200 {
		t.Errorf("a web screen's icon: %d", code)
	}
	if org, _, _ := get(alice); org[0].Icon != "🧾" {
		t.Errorf("web icon: %q", org[0].Icon)
	}
	for _, bad := range []string{`"Ops"`, `"🚦🚦"`, `"a"`, `" 🚦"`, `5`} {
		if code, _ := put(carol, `{"id":"`+mid+`","org":"sales","icon":`+bad+`}`); code != 400 {
			t.Errorf("icon %s: %d", bad, code)
		}
	}
	if code, out := put(bob, `{"id":"`+mid+`","org":"sales","icon":"🔥"}`); code != 403 || !strings.Contains(out["error"].(string), "icon") {
		t.Errorf("a member changing the icon: %d %v", code, out)
	}
	if code, _ := put(carol, `{"id":"`+mid+`","org":"sales","icon":""}`); code != 200 {
		t.Errorf("clearing the icon: %d", code)
	}
	if _, mobile, _ := get(carol); mobile[0].Icon != "" {
		t.Errorf("icon not cleared: %q", mobile[0].Icon)
	}
}

func mustJSONBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
