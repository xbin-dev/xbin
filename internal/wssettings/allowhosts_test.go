package wssettings

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// covers D295 — an entry of imports.allowHosts: a host name, a *.wildcard,
// an IP address or a CIDR range, each kept in one form (lower case, ASCII,
// no trailing dot, an address as netip writes it, a range masked, an
// IPv4-mapped address as the IPv4 one); anything else is refused with a
// sentence that says what to write.
func TestParseAllowHost(t *testing.T) {
	for in, want := range map[string]string{
		"git.corp.example":      "git.corp.example",
		" GIT.Corp.Example. ":   "git.corp.example",
		"*.corp.example":        "*.corp.example",
		"*.CORP.example.":       "*.corp.example",
		"localhost":             "localhost",
		"bücher.example":        "xn--bcher-kva.example",
		"10.0.0.5":              "10.0.0.5",
		"::ffff:10.0.0.5":       "10.0.0.5",
		"[fd00::1]":             "fd00::1",
		"FD00::0001":            "fd00::1",
		"10.1.2.3/8":            "10.0.0.0/8",
		"192.168.1.0/24":        "192.168.1.0/24",
		"::ffff:10.0.0.0/104":   "10.0.0.0/8",
		"fd00::/8":              "fd00::/8",
		"[fd00::]/8":            "fd00::/8",
		"127.0.0.1/32":          "127.0.0.1/32",
		"2001:db8::/32":         "2001:db8::/32",
		"*.git.internal":        "*.git.internal",
		"git-1.corp.example":    "git-1.corp.example",
		"xn--bcher-kva.example": "xn--bcher-kva.example",
	} {
		got, err := ParseAllowHost(in)
		if err != nil || got != want {
			t.Errorf("ParseAllowHost(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, says := range map[string]string{
		"":                              "empty",
		"   ":                           "empty",
		"https://git.corp.example/acme": "name the host alone (git.corp.example)",
		"git.corp.example/acme":         "name the host alone (git.corp.example)",
		"git.corp.example:8443":         "a port",
		"[fd00::1]:8443":                "a port",
		"git@git.corp.example":          "name the host alone (git.corp.example)",
		"10.0.0.0/33":                   "isn't a range",
		"10.0.0.0/x":                    "isn't a range",
		"0.0.0.0/0":                     "every address",
		"::/0":                          "every address",
		"::ffff:0:0/96":                 "every address",
		"fe80::1%eth0":                  "network interface",
		"127.1":                         "isn't a host name",
		"0x7f000001":                    "isn't a host name",
		"*":                             "isn't a host name",
		"*.":                            "isn't a host name",
		"a b.example":                   "isn't a host name",
		"git.*.example":                 "isn't a host name",
		"**.example":                    "isn't a host name",
		strings.Repeat("a", 254):        "isn't a host name",
	} {
		got, err := ParseAllowHost(in)
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("ParseAllowHost(%q) = %q, %v; want a refusal that says %q", in, got, err, says)
		}
		if err != nil && strings.Contains(err.Error(), "·") {
			t.Errorf("%q: a middle dot in %q", in, err)
		}
	}
}

func TestCheckAllowHosts(t *testing.T) {
	got, err := CheckAllowHosts([]string{"B.example", "a.example", "b.example.", "10.1.0.0/16", "10.1.9.9/16"})
	if err != nil || !reflect.DeepEqual(got, []string{"b.example", "a.example", "10.1.0.0/16"}) {
		t.Errorf("a list is kept in its order, each entry once: %q %v", got, err)
	}
	if got, err := CheckAllowHosts([]string{}); err != nil || got == nil || len(got) != 0 {
		t.Errorf("an empty list: %#v %v", got, err)
	}
	many := make([]string, MaxAllowHosts+1)
	for i := range many {
		many[i] = fmt.Sprintf("h%d.example", i)
	}
	if _, err := CheckAllowHosts(many); err == nil || !strings.Contains(err.Error(), "at most 64") {
		t.Errorf("65 hosts: %v", err)
	}
	if got, err := CheckAllowHosts(append(many[:MaxAllowHosts:MaxAllowHosts], "h0.example")); err != nil || len(got) != MaxAllowHosts {
		t.Errorf("64 hosts and one again: %d %v", len(got), err)
	}
	if _, err := CheckAllowHosts([]string{"a.example", "https://b.example/x"}); err == nil || !strings.HasPrefix(err.Error(), "imports.allowHosts: ") {
		t.Errorf("a bad entry: %v", err)
	}
}

// covers D295 — imports.allowHosts in the settings file and on the wire:
// read in its one form, absent or empty is none; a value that can't be read
// (not a list, an entry that isn't a host, too many) makes the whole key
// read as the fail-safe — no host allowed, private hosts off, updates told
// rather than installed — with the reason in Problems, as every field of
// imports does. A write replaces the list ([] clears it), keeps the other
// fields and the object's other keys, and drops a list that can't be read
// when it doesn't set one.
func TestImportAllowHosts(t *testing.T) {
	s, p, _ := newStore(t)
	if got := s.ImportDefaults().AllowedHosts(); got != nil {
		t.Fatalf("no file: %q", got)
	}
	for body, want := range map[string][]string{
		`{"imports": {"allowHosts": ["git.corp.example", "10.0.0.0/8"]}}`:  {"git.corp.example", "10.0.0.0/8"},
		`{"imports": {"allowHosts": ["GIT.corp.example.", "10.9.9.9/8"]}}`: {"git.corp.example", "10.0.0.0/8"},
		`{"imports": {"allowHosts": []}}`:                                  nil,
		`{"imports": {"allowHosts": null, "privateHosts": true}}`:          nil,
		`{"imports": {"mode": "notify"}}`:                                  nil,
	} {
		put(t, p, body)
		st, probs := New(p).Load()
		if got := st.Imports.AllowedHosts(); !reflect.DeepEqual(got, want) || len(probs) != 0 {
			t.Errorf("%s: %q, problems %v", body, got, probs)
		}
	}
	for body, why := range map[string]string{
		`{"imports": {"allowHosts": "git.corp.example", "privateHosts": true}}`:                    `imports.allowHosts is "git.corp.example", not a list of hosts`,
		`{"imports": {"allowHosts": [5]}}`:                                                         "imports.allowHosts is [5], not a list of hosts",
		`{"imports": {"allowHosts": ["git.corp.example", "https://x.example/a"], "mode": "auto"}}`: "imports.allowHosts: ",
		`{"imports": {"allowHosts": ["10.0.0.0/0"]}}`:                                              "every address",
	} {
		put(t, p, body)
		st, probs := New(p).Load()
		if st.Imports.AllowedHosts() != nil || st.Imports.AllowsPrivateHosts() || st.Imports.Mode != ImportModeNotify ||
			!strings.Contains(probs[KeyImports], why) || probs.Of() != nil {
			t.Errorf("%s: %+v %q, problems %v", body, st.Imports, st.Imports.AllowedHosts(), probs)
		}
	}
	many := make([]string, MaxAllowHosts+1)
	for i := range many {
		many[i] = fmt.Sprintf("%q", fmt.Sprintf("h%d.example", i))
	}
	put(t, p, `{"imports": {"allowHosts": [`+strings.Join(many, ",")+`]}}`)
	if st, probs := New(p).Load(); st.Imports.AllowedHosts() != nil || !strings.Contains(probs[KeyImports], "at most 64") {
		t.Errorf("65 hosts in the file: %q %v", st.Imports.AllowedHosts(), probs)
	}

	// writes
	put(t, p, `{"imports": {"every": "72h", "later": true, "privateHosts": true}}`)
	s = New(p)
	_, cur, err := s.Apply(Patch{Imports: &ImportDefaults{AllowHosts: &[]string{"Git.Corp.Example", "10.1.2.3/8"}}})
	if err != nil || !reflect.DeepEqual(cur.Imports.AllowedHosts(), []string{"git.corp.example", "10.0.0.0/8"}) ||
		compact(keys(t, p)[KeyImports]) != `{"allowHosts":["git.corp.example","10.0.0.0/8"],"every":"72h","later":true,"privateHosts":true}` {
		t.Fatalf("allowing two: %+v %v %s", cur.Imports, err, read(t, p))
	}
	if b, _ := json.Marshal(cur.Imports); string(b) != `{"mode":"auto","wait":"24h","every":"72h","privateHosts":true,"allowHosts":["git.corp.example","10.0.0.0/8"]}` {
		t.Errorf("as the API shows it: %s", b)
	}
	_, cur, err = s.Apply(Patch{Imports: &ImportDefaults{Mode: "notify"}})
	if err != nil || !reflect.DeepEqual(cur.Imports.AllowedHosts(), []string{"git.corp.example", "10.0.0.0/8"}) {
		t.Errorf("a write of another field drops the list: %+v %v", cur.Imports, err)
	}
	_, cur, err = s.Apply(Patch{Imports: &ImportDefaults{AllowHosts: &[]string{"*.lan.example"}}})
	if err != nil || !reflect.DeepEqual(cur.Imports.AllowedHosts(), []string{"*.lan.example"}) {
		t.Errorf("a list replaces the list: %+v %v", cur.Imports, err)
	}
	_, cur, err = s.Apply(Patch{Imports: &ImportDefaults{AllowHosts: &[]string{}}})
	if err != nil || cur.Imports.AllowedHosts() != nil || compact(keys(t, p)[KeyImports]) != `{"every":"72h","later":true,"mode":"notify","privateHosts":true}` {
		t.Errorf("[] clears it: %+v %v %s", cur.Imports, err, read(t, p))
	}
	if b, _ := json.Marshal(cur.Imports); strings.Contains(string(b), "allowHosts") {
		t.Errorf("an empty list, as the API shows it: %s", b)
	}
	// a list that can't be read goes with a write that doesn't set one, as the other fields do
	put(t, p, `{"imports": {"allowHosts": ["x.example", "ftp://y"], "every": "72h"}}`)
	s = New(p)
	if _, cur, err = s.Apply(Patch{Imports: &ImportDefaults{Mode: "auto"}}); err != nil || cur.Imports.AllowedHosts() != nil ||
		compact(keys(t, p)[KeyImports]) != `{"every":"72h","mode":"auto"}` {
		t.Errorf("a write over a list that can't be read: %+v %v %s", cur.Imports, err, read(t, p))
	}

	// a patch as the wire sends it
	for body, want := range map[string]string{
		`{"imports": {"allowHosts": ["git.corp.example"]}}`:    "",
		`{"imports": {"allowHosts": []}}`:                      "",
		`{"imports": {"allowHosts": null}}`:                    "needs at least one of",
		`{"imports": {"allowHosts": ["git.corp.example:22"]}}`: "a port",
	} {
		var pt Patch
		if err := json.Unmarshal([]byte(body), &pt); err != nil {
			t.Fatal(err)
		}
		err := pt.Validate()
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
	if _, _, err := s.Apply(Patch{Imports: &ImportDefaults{AllowHosts: &[]string{"a.example", "a b"}}}); err == nil {
		t.Error("Apply took a list with an entry that isn't a host")
	}
}
