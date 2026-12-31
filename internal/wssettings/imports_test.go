package wssettings

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// D289 — the imported tiles' defaults: absent is auto, a day's wait (D294),
// daily; a value is read field by field, durations kept in one form; a
// value that can't be read is the fail-safe one (managers told, nothing
// installed by itself) with its own problem, which holds back no switch and
// no write.
func TestImportDefaultsRead(t *testing.T) {
	s, p, _ := newStore(t)
	if got := s.ImportDefaults(); got != (ImportDefaults{Mode: "auto", Wait: "24h", Every: "24h"}) {
		t.Fatalf("no file: %+v", got)
	}
	for doc, want := range map[string]ImportDefaults{
		`{}`:                                  DefaultImports(),
		`{"imports": null}`:                   DefaultImports(),
		`{"imports": {}}`:                     DefaultImports(),
		`{"imports": {"mode": "notify"}}`:     {Mode: "notify", Wait: "24h", Every: "24h"},
		`{"imports": {"wait": "0h"}}`:         {Mode: "auto", Wait: "0s", Every: "24h"},
		`{"imports": {"every": "90m"}}`:       {Mode: "auto", Wait: "24h", Every: "90m"},
		`{"imports": {"wait": "72h0m0s"}}`:    {Mode: "auto", Wait: "72h", Every: "24h"},
		`{"imports": {"wait": "", "x": [1]}}`: DefaultImports(),
		`{"imports": {"mode": "auto", "wait": "720h", "every": "720h"}}`: {Mode: "auto", Wait: "720h", Every: "720h"},
	} {
		put(t, p, doc)
		st, probs := s.Load()
		if st.Imports != want || len(probs) != 0 {
			t.Errorf("%s: %+v %v", doc, st.Imports, probs)
		}
	}
	for doc, why := range map[string]string{
		`{"imports": 5}`:                    "not an object",
		`{"imports": {"mode": "always"}}`:   `mode must be "auto" or "notify"`,
		`{"imports": {"mode": 1}}`:          "imports.mode is 1, not a string",
		`{"imports": {"wait": "-1h"}}`:      "wait must be a duration from 0s to 720h",
		`{"imports": {"wait": "721h"}}`:     "wait must be a duration",
		`{"imports": {"wait": "1d"}}`:       `"1d" isn't`,
		`{"imports": {"every": "59m"}}`:     "every must be a duration from 1h to 720h",
		`{"imports": {"every": "31 days"}}`: "every must be",

		`{"imports": {"mode": "auto"}, "baseAutoUpdate": false, "imports2": 1}`: "",
	} {
		put(t, p, doc)
		st, probs := s.Load()
		if why == "" {
			if len(probs) != 0 || st.Imports != DefaultImports() || st.BaseAutoUpdate {
				t.Errorf("%s: %+v %v", doc, st, probs)
			}
			continue
		}
		err := probs.Of(KeyImports)
		if st.Imports != importsFailSafe() || err == nil || !strings.Contains(err.Error(), why) ||
			!strings.HasPrefix(err.Error(), "data/workspace-settings.json: ") || probs.Of() != nil || s.ImportDefaults().Mode != ImportModeNotify {
			t.Errorf("%s: %+v %v", doc, st.Imports, probs)
		}
		// the switches still read and a write of them goes through,
		// leaving imports' value as it is
		if _, cur, err := s.Apply(Patch{BaseAutoUpdate: ptr(false)}); err != nil || cur.BaseAutoUpdate {
			t.Errorf("%s: a switch's write: %v", doc, err)
		}
		var raw map[string]json.RawMessage
		_ = json.Unmarshal([]byte(read(t, p)), &raw)
		var orig map[string]json.RawMessage
		_ = json.Unmarshal([]byte(doc), &orig)
		if compact(raw[KeyImports]) != compact(orig[KeyImports]) {
			t.Errorf("%s: imports rewritten to %s", doc, raw[KeyImports])
		}
	}
}

func compact(v json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, v) != nil {
		return string(v)
	}
	return b.String()
}

// A write of imports: what it names replaces, a field that can't be read
// goes, the object's other keys and the file's other keys stay; a patch
// with a bad value or none is refused before anything is written.
func TestImportDefaultsApply(t *testing.T) {
	s, p, _ := newStore(t)
	put(t, p, `{"newerKey": 1, "imports": {"wait": "banana", "every": "72h", "later": true}}`)
	old, cur, err := s.Apply(Patch{Imports: &ImportDefaults{Mode: "notify"}})
	if err != nil || old.Imports != importsFailSafe() || cur.Imports != (ImportDefaults{Mode: "notify", Wait: "24h", Every: "72h"}) {
		t.Fatalf("a merge over a bad wait: %+v → %+v, %v", old.Imports, cur.Imports, err)
	}
	k := keys(t, p)
	if k["newerKey"] == nil || compact(k[KeyImports]) != `{"every":"72h","later":true,"mode":"notify"}` {
		t.Fatalf("the file: %s", read(t, p))
	}
	if st, probs := New(p).Load(); st.Imports != cur.Imports || len(probs) != 0 {
		t.Fatalf("read back: %+v %v", st.Imports, probs)
	}
	if _, cur, err := s.Apply(Patch{Imports: &ImportDefaults{Wait: "168h0m0s", Every: "6h"}}); err != nil ||
		cur.Imports != (ImportDefaults{Mode: "notify", Wait: "168h", Every: "6h"}) || compact(keys(t, p)[KeyImports]) != `{"every":"6h","later":true,"mode":"notify","wait":"168h"}` {
		t.Fatalf("wait and every: %+v %v %s", cur.Imports, err, read(t, p))
	}
	before := read(t, p)
	for _, bad := range []ImportDefaults{{}, {Mode: "sometimes"}, {Wait: "-1s"}, {Every: "30m"}, {Every: "1000h"}} {
		pt := Patch{Imports: &bad}
		if pt.Validate() == nil {
			t.Errorf("Validate %+v: nil", bad)
		}
		if bad == (ImportDefaults{}) {
			continue // Apply of an empty merge writes the same value; the server refuses it first
		}
		if _, _, err := s.Apply(pt); err == nil {
			t.Errorf("Apply %+v: nil", bad)
		}
	}
	if read(t, p) != before {
		t.Fatalf("a refused patch wrote: %s", read(t, p))
	}
	if got := (Patch{Imports: &ImportDefaults{Mode: "auto"}, BaseAutoUpdate: ptr(true)}).Keys(); strings.Join(got, ",") != "baseAutoUpdate,imports" {
		t.Fatalf("Keys: %v", got)
	}
	if (Patch{Imports: &ImportDefaults{Wait: "0s"}}).Validate() != nil || (Patch{}).Validate() != nil {
		t.Fatal("Validate refused a good patch")
	}
}

func TestImportDurations(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0s", time.Hour: "1h", 168 * time.Hour: "168h", 90 * time.Minute: "90m", 90 * time.Second: "1m30s"} {
		if got := FormatImportDuration(d); got != want {
			t.Errorf("%v: %q", d, got)
		}
	}
	if d, err := ParseImportWait(" 24h "); err != nil || d != 24*time.Hour {
		t.Fatalf("a spaced wait: %v %v", d, err)
	}
}

// covers D293 — imports.privateHosts: whether imported tiles may be fetched
// from hosts that aren't public. Off unless the file says true; a value
// that isn't a boolean makes the whole key read as the fail-safe (which is
// off); a write sets it and can clear it, and leaves the other fields.
func TestImportPrivateHosts(t *testing.T) {
	s, p, _ := newStore(t)
	if s.ImportDefaults().AllowsPrivateHosts() {
		t.Fatal("private hosts are allowed with no file")
	}
	for body, want := range map[string]bool{
		`{"imports": {"privateHosts": true}}`:                    true,
		`{"imports": {"privateHosts": false, "mode": "notify"}}`: false,
		`{"imports": {"privateHosts": null}}`:                    false,
		`{"imports": {"mode": "auto"}}`:                          false,
	} {
		put(t, p, body)
		st, probs := New(p).Load()
		if st.Imports.AllowsPrivateHosts() != want || len(probs) != 0 {
			t.Errorf("%s: allows %v, problems %v", body, st.Imports.AllowsPrivateHosts(), probs)
		}
	}
	put(t, p, `{"imports": {"privateHosts": "yes", "mode": "auto"}}`)
	if st, probs := New(p).Load(); st.Imports.AllowsPrivateHosts() || st.Imports.Mode != ImportModeNotify || !strings.Contains(probs[KeyImports], "privateHosts") {
		t.Errorf("a value that isn't a boolean: %+v %v", st.Imports, probs)
	}

	put(t, p, `{"imports": {"every": "72h", "later": true}}`)
	s = New(p)
	_, cur, err := s.Apply(Patch{Imports: &ImportDefaults{PrivateHosts: ptr(true)}})
	if err != nil || !cur.Imports.AllowsPrivateHosts() || cur.Imports.Every != "72h" || compact(keys(t, p)[KeyImports]) != `{"every":"72h","later":true,"privateHosts":true}` {
		t.Fatalf("allowing: %+v %v %s", cur.Imports, err, read(t, p))
	}
	if b, _ := json.Marshal(cur.Imports); string(b) != `{"mode":"auto","wait":"24h","every":"72h","privateHosts":true}` {
		t.Errorf("as the API shows it: %s", b)
	}
	_, cur, err = s.Apply(Patch{Imports: &ImportDefaults{PrivateHosts: ptr(false), Mode: "notify"}})
	if err != nil || cur.Imports.AllowsPrivateHosts() || cur.Imports.Mode != "notify" || compact(keys(t, p)[KeyImports]) != `{"every":"72h","later":true,"mode":"notify","privateHosts":false}` {
		t.Fatalf("refusing again: %+v %v %s", cur.Imports, err, read(t, p))
	}
	if b, _ := json.Marshal(cur.Imports); string(b) != `{"mode":"notify","wait":"24h","every":"72h"}` {
		t.Errorf("off, as the API shows it: %s", b)
	}
	if (Patch{Imports: &ImportDefaults{PrivateHosts: ptr(false)}}).Validate() != nil {
		t.Error("a patch that names privateHosts alone was refused")
	}
}
