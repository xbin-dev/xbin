package wssettings

// imports.go — the imported tiles' update defaults (D289): the key
// `imports`, {mode, wait, every}. A tile's own policy (import.policy in its
// deployment record) overrides mode and wait; every is the workspace's
// alone. internal/imports applies them, and checks a tile's own values with
// the same rules (CheckImportMode, ParseImportWait). The key also holds
// privateHosts (D293), a boolean: whether imported tiles may be fetched
// from hosts that aren't public (internal/gitsrc net.go). Off unless true.
// And allowHosts (D295), a list: the hosts they may be fetched from
// whatever their addresses, and over http or git:// too (allowhosts.go).
//
// Unlike the switches it is an object. An absent key, or an absent or empty
// field, is the default. A value that can't be read makes the whole key
// read as importsFailSafe — updates are told to tile managers, never
// installed by themselves on a guess — with the reason under KeyImports in
// Problems. A write that sets imports replaces the fields it names, drops
// the fields that can't be read, and keeps the object's other keys (a newer
// xbind's).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// KeyImports is the imported tiles' defaults' key.
const KeyImports = "imports"

// The update modes of an imported tile.
const (
	ImportModeAuto   = "auto"   // a version installs by itself once its wait is over
	ImportModeNotify = "notify" // tile managers are told; a person installs it
)

// The bounds of an import's wait and of the period of its checks.
const (
	MaxImportWait  = 30 * 24 * time.Hour
	MinImportEvery = time.Hour
	MaxImportEvery = 30 * 24 * time.Hour
)

// ImportDefaults is the imported tiles' update policy a tile doesn't set
// itself. On the wire and in the file each field is a string: mode "auto" |
// "notify", wait and every Go durations ("0s", "24h", "168h").
type ImportDefaults struct {
	Mode  string `json:"mode,omitempty"`
	Wait  string `json:"wait,omitempty"`
	Every string `json:"every,omitempty"`
	// PrivateHosts allows imports from hosts that aren't public: this
	// server, its own network. As read it is set only when true (absent is
	// off); in a patch nil leaves it as it is.
	PrivateHosts *bool `json:"privateHosts,omitempty"`
	// AllowHosts are the hosts imports may reach whatever their addresses
	// (allowhosts.go), each in its one form. As read it is set only when
	// the list has entries; in a patch nil leaves the list as it is, and a
	// list — an empty one too — replaces it. (A pointer keeps the struct
	// comparable.)
	AllowHosts *[]string `json:"allowHosts,omitempty"`
}

// AllowsPrivateHosts reports whether imports may be fetched from hosts
// that aren't public.
func (i ImportDefaults) AllowsPrivateHosts() bool { return i.PrivateHosts != nil && *i.PrivateHosts }

// DefaultImports is what an absent key means: installed by themselves a day
// after xbind first saw them, checked daily. The day is the time to notice
// a bad release before it runs here (D294); a tile or the workspace sets
// wait 0s for at once. An import's first install never waits.
func DefaultImports() ImportDefaults {
	return ImportDefaults{Mode: ImportModeAuto, Wait: "24h", Every: "24h"}
}

// importsFailSafe is what a value that can't be read means: nothing
// installs by itself on a guess; managers are told, checks go on.
func importsFailSafe() ImportDefaults {
	return ImportDefaults{Mode: ImportModeNotify, Wait: "0s", Every: "24h"}
}

// CheckImportMode is nil for a mode an import may have.
func CheckImportMode(m string) error {
	if m == ImportModeAuto || m == ImportModeNotify {
		return nil
	}
	return fmt.Errorf("mode must be %q or %q, not %q", ImportModeAuto, ImportModeNotify, clip(m))
}

// ParseImportWait reads a wait: a Go duration from 0s to 720h (30 days).
func ParseImportWait(s string) (time.Duration, error) {
	return parseBounded("wait", s, 0, MaxImportWait, "0s, 24h or 168h")
}

// ParseImportEvery reads the period of checks: a Go duration from 1h to
// 720h (30 days).
func ParseImportEvery(s string) (time.Duration, error) {
	return parseBounded("every", s, MinImportEvery, MaxImportEvery, "6h, 24h or 168h")
}

func parseBounded(name, s string, lo, hi time.Duration, like string) (time.Duration, error) {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil || d < lo || d > hi {
		return 0, fmt.Errorf("%s must be a duration from %s to %s (30 days), like %s; %q isn't",
			name, FormatImportDuration(lo), FormatImportDuration(hi), like, clip(s))
	}
	return d, nil
}

// FormatImportDuration writes d as the file and the wire keep it: whole
// hours as "24h", whole minutes as "90m", "0s" for none.
func FormatImportDuration(d time.Duration) string {
	switch {
	case d == 0:
		return "0s"
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}

// Validate is nil for a patch xbind can apply; else a sentence naming the
// value it refuses.
func (p Patch) Validate() error {
	if p.Imports == nil {
		return nil
	}
	i := *p.Imports
	if i == (ImportDefaults{}) {
		return errors.New("imports needs at least one of mode, wait, every, privateHosts and allowHosts")
	}
	return i.check(true)
}

// check is nil when every field i sets (every field, unless partial) is
// valid.
func (i ImportDefaults) check(partial bool) error {
	if i.Mode != "" || !partial {
		if err := CheckImportMode(i.Mode); err != nil {
			return fmt.Errorf("imports: %w", err)
		}
	}
	if i.Wait != "" || !partial {
		if _, err := ParseImportWait(i.Wait); err != nil {
			return fmt.Errorf("imports: %w", err)
		}
	}
	if i.Every != "" || !partial {
		if _, err := ParseImportEvery(i.Every); err != nil {
			return fmt.Errorf("imports: %w", err)
		}
	}
	if i.AllowHosts != nil {
		if _, err := CheckAllowHosts(*i.AllowHosts); err != nil {
			return err
		}
	}
	return nil
}

// normalize writes i's durations in FormatImportDuration's form (i valid).
func (i ImportDefaults) normalize() ImportDefaults {
	if d, err := ParseImportWait(i.Wait); err == nil {
		i.Wait = FormatImportDuration(d)
	}
	if d, err := ParseImportEvery(i.Every); err == nil {
		i.Every = FormatImportDuration(d)
	}
	if i.AllowHosts != nil {
		if l, err := CheckAllowHosts(*i.AllowHosts); err == nil {
			i.AllowHosts = &l
		}
	}
	return i
}

// ImportDefaults is the imported tiles' defaults as xbind applies them:
// the file's, defaults filled in, importsFailSafe while they can't be read
// (Load's Problems say why).
func (s *Store) ImportDefaults() ImportDefaults {
	st, _ := s.Load()
	return st.Imports
}

// importFields reads the imports object of raw: its keys, or why it isn't
// an object (nil, "" when there is none).
func importFields(v json.RawMessage) (map[string]json.RawMessage, string) {
	v = bytes.TrimSpace(v)
	if len(v) == 0 || string(v) == "null" {
		return nil, ""
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(v, &obj); err != nil || obj == nil {
		return nil, fmt.Sprintf(`imports is %s, not an object like {"mode": "auto", "wait": "0s", "every": "24h"}`, clip(string(v)))
	}
	return obj, ""
}

// importField reads one field: "" when absent, null or empty; ok false
// when it isn't a string or not a valid value.
func importField(obj map[string]json.RawMessage, key string) (val, why string) {
	v, ok := obj[key]
	if !ok || string(bytes.TrimSpace(v)) == "null" {
		return "", ""
	}
	if err := json.Unmarshal(v, &val); err != nil {
		return "", fmt.Sprintf("imports.%s is %s, not a string", key, clip(string(v)))
	}
	if val == "" {
		return "", ""
	}
	var err error
	switch key {
	case "mode":
		err = CheckImportMode(val)
	case "wait":
		_, err = ParseImportWait(val)
	case "every":
		_, err = ParseImportEvery(val)
	}
	if err != nil {
		return "", "imports." + err.Error()
	}
	return val, ""
}

// readImports is the imports defaults raw holds, defaults filled in, and
// why they can't be read ("" when they can; then the value is the
// fail-safe one).
func readImports(raw map[string]json.RawMessage) (ImportDefaults, string) {
	out := DefaultImports()
	obj, why := importFields(raw[KeyImports])
	if why != "" {
		return importsFailSafe(), why
	}
	for _, f := range []struct {
		key string
		dst *string
	}{{"mode", &out.Mode}, {"wait", &out.Wait}, {"every", &out.Every}} {
		v, why := importField(obj, f.key)
		if why != "" {
			return importsFailSafe(), why
		}
		if v != "" {
			*f.dst = v
		}
	}
	if v, ok := obj["privateHosts"]; ok && string(bytes.TrimSpace(v)) != "null" {
		var allow bool
		if err := json.Unmarshal(v, &allow); err != nil {
			return importsFailSafe(), fmt.Sprintf("imports.privateHosts is %s, not true or false", clip(string(v)))
		}
		if allow {
			out.PrivateHosts = &allow
		}
	}
	hosts, why := allowHostsField(obj)
	if why != "" {
		return importsFailSafe(), why
	}
	if len(hosts) > 0 {
		out.AllowHosts = &hosts
	}
	return out.normalize(), ""
}

// allowHostsField reads imports.allowHosts: nil when absent or null; why
// when it isn't a list of hosts xbind can read.
func allowHostsField(obj map[string]json.RawMessage) (hosts []string, why string) {
	v, ok := obj["allowHosts"]
	if !ok || string(bytes.TrimSpace(v)) == "null" {
		return nil, ""
	}
	var list []string
	if err := json.Unmarshal(v, &list); err != nil {
		return nil, fmt.Sprintf("imports.allowHosts is %s, not a list of hosts", clip(string(v)))
	}
	hosts, err := CheckAllowHosts(list)
	if err != nil {
		return nil, err.Error()
	}
	return hosts, ""
}

// mergeImports is cur (the file's imports value) with p's fields set:
// fields p names replaced, fields that can't be read dropped, other keys
// kept. → the value to write, and the defaults it means.
func mergeImports(cur json.RawMessage, p ImportDefaults) (json.RawMessage, ImportDefaults, error) {
	if err := p.check(true); err != nil {
		return nil, ImportDefaults{}, err
	}
	obj, why := importFields(cur)
	if why != "" || obj == nil {
		obj = map[string]json.RawMessage{}
	}
	p = p.normalize()
	for key, v := range map[string]string{"mode": p.Mode, "wait": p.Wait, "every": p.Every} {
		if v != "" {
			obj[key], _ = json.Marshal(v)
		} else if _, why := importField(obj, key); why != "" {
			delete(obj, key)
		}
	}
	if p.PrivateHosts != nil {
		obj["privateHosts"], _ = json.Marshal(*p.PrivateHosts)
	} else if v, ok := obj["privateHosts"]; ok {
		var allow bool
		if json.Unmarshal(v, &allow) != nil && string(bytes.TrimSpace(v)) != "null" {
			delete(obj, "privateHosts") // a value that can't be read goes, as the other fields' do
		}
	}
	switch _, why := allowHostsField(obj); {
	case p.AllowHosts != nil && len(*p.AllowHosts) > 0:
		obj["allowHosts"], _ = json.Marshal(*p.AllowHosts)
	case p.AllowHosts != nil, why != "":
		delete(obj, "allowHosts") // [] clears the list; a list that can't be read goes
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return nil, ImportDefaults{}, err
	}
	imp, why := readImports(map[string]json.RawMessage{KeyImports: b})
	if why != "" { // not reached: every field is valid or gone
		return nil, ImportDefaults{}, errors.New(why)
	}
	return b, imp, nil
}

// clip keeps a value quoted in a message short.
func clip(s string) string {
	if len(s) > 40 {
		return s[:40] + "…"
	}
	return s
}
