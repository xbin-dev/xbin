package broker

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// covers D295 — a source refused for its host answers 502 unreachable with
// the sentence and a word of its own: marker "private-host" (this server
// or its network, not allowed) or "insecure" (http:// to a host that isn't
// allowed), and the host as an admin allows it. Nothing is dialed. Once an
// admin lists the host, the same look-up, the import and the acts go
// through — over http too, since the host is allowed; when the host is
// taken off the list again an act on the tile is refused with the marker.
func TestImportsHostRefusalsCarryAMarker(t *testing.T) {
	x := newE2E(t)
	x.src.PrivateHosts = nil // nothing allowed: the test's repository is this server itself
	var allow []string
	x.src.AllowHosts = func() []string { return allow }

	code, out := x.do(x.b.apiImportsResolve, "mallory", "GET", "/imports/resolve?source="+x.source("calendar"), "")
	if code != 502 || out["refusal"] != "unreachable" || out["marker"] != "private-host" || out["host"] != "127.0.0.1" ||
		!strings.Contains(fmt.Sprint(out["error"]), "a workspace admin can allow imports from 127.0.0.1 (the workspace setting imports.allowHosts)") {
		t.Fatalf("a private host: %d %v", code, out)
	}
	if code, out := x.do(x.b.apiImportsCreate, "mallory", "POST", "/imports", `{"source":"`+x.source("calendar")+`","path":"apps/cal"}`); code != 502 || out["marker"] != "private-host" {
		t.Errorf("an import from a private host: %d %v", code, out)
	}
	// http:// to a public host: refused for the transport, before any dial
	code, out = x.do(x.b.apiImportsResolve, "mallory", "GET", "/imports/resolve?source=http://93.184.216.34/acme/tiles.git", "")
	if code != 502 || out["marker"] != "insecure" || out["host"] != "93.184.216.34" ||
		!strings.Contains(fmt.Sprint(out["error"]), "Use https://93.184.216.34/acme/tiles") {
		t.Errorf("http to a public host: %d %v", code, out)
	}
	if n := len(x.git.Requests()); n != 0 {
		t.Fatalf("%d requests reached the repository's host", n)
	}

	// the admin allows it: over http, the host's own network
	allow = []string{"127.0.0.1"}
	if code, out := x.do(x.b.apiImportsResolve, "mallory", "GET", "/imports/resolve?source="+x.source("calendar"), ""); code != 200 || out["marker"] != nil {
		t.Fatalf("allowed: %d %v", code, out)
	}
	x.importAs("mallory", "calendar", "apps/cal", "")

	// taken off the list: an act on the tile is refused with the marker
	allow = nil
	code, out = x.act("mallory", "update", `{"tile":"apps/cal"}`)
	if code != 502 || out["refusal"] != "unreachable" || out["marker"] != "private-host" || out["host"] != "127.0.0.1" {
		t.Errorf("an act after the host was taken off the list: %d %v", code, out)
	}
}

// covers D295 point 4 — the older routes follow the host rule before they
// dial or make anything: GET /git/remote-info and POST /git/import refuse a
// host that is this server itself unless an admin allowed it, with the
// imports' sentence and marker; allowed, they work as before, over http
// too (they keep the schemes they took).
func TestOlderGitRoutesFollowTheHostRule(t *testing.T) {
	x := newE2E(t)
	x.src.PrivateHosts = nil
	var allow []string
	x.src.AllowHosts = func() []string { return allow }
	site := x.git.Repo(t, "acme/site")
	site.Commit(t, map[string]string{"index.html": "<h1>site</h1>\n"}, gittest.Msg("First"))
	url := site.URL

	code, out := x.do(x.b.apiGitRemoteInfo, "admin", "GET", "/git/remote-info?url="+url, "")
	if code != 502 || out["marker"] != "private-host" || out["host"] != "127.0.0.1" || !strings.Contains(fmt.Sprint(out["error"]), "imports.allowHosts") {
		t.Errorf("remote-info of this server: %d %v", code, out)
	}
	code, out = x.do(x.b.apiGitImport, "admin", "POST", "/git/import", `{"url":"`+url+`","path":"apps/site"}`)
	if code != 502 || out["marker"] != "private-host" {
		t.Errorf("a clone from this server: %d %v", code, out)
	}
	if _, err := os.Lstat(filepath.Join(x.b.Reg.Root, "apps", "site")); !os.IsNotExist(err) {
		t.Errorf("the refused clone made its path: %v", err)
	}
	if n := len(x.git.Requests()); n != 0 {
		t.Fatalf("%d requests reached the repository's host", n)
	}

	allow = []string{"127.0.0.1"}
	if code, out := x.do(x.b.apiGitRemoteInfo, "admin", "GET", "/git/remote-info?url="+url, ""); code != 200 || out["defaultBranch"] == nil {
		t.Errorf("remote-info, allowed: %d %v", code, out)
	}
	if code, out := x.do(x.b.apiGitImport, "admin", "POST", "/git/import", `{"url":"`+url+`","path":"apps/site"}`); code != 200 || out["path"] != "apps/site" {
		t.Errorf("a clone, allowed: %d %v", code, out)
	}
}

// covers the review of 2026-12-07, finding 1 (c) — the older routes read
// the host their rule judges with gitsrc.ReadHost, the imports' own reader:
// an address it can't read (a stray "%", a host that ends in a number but
// isn't an address written in full, more than one "@") is a 400 with its
// sentence, before anything is dialed or made — the address dialed is the
// one judged. What they took before stays: a credential in an https
// address, http and git:// schemes, ports.
func TestOlderGitRoutesRefuseWhatTheyCantRead(t *testing.T) {
	x := newE2E(t)
	x.src.PrivateHosts = nil
	x.src.AllowHosts = func() []string { return nil }
	site := x.git.Repo(t, "acme/site")
	site.Commit(t, map[string]string{"index.html": "<h1>site</h1>\n"}, gittest.Msg("First"))
	port := site.URL[strings.LastIndex(site.URL, ":")+1:]
	port = port[:strings.IndexByte(port, '/')]
	for _, u := range []string{
		site.URL + "%zz",
		"http://127.0.0.1:" + port + "/acme%zz/site.git",
		"http://127.1:" + port + "/acme/site.git",
		"http://2130706433:" + port + "/acme/site.git",
		"git://0x7f000001/acme/site.git",
		"a@b@127.0.0.1:acme/site.git",
		"ssh://git@127.0.0.1/%zz",
	} {
		code, out := x.do(x.b.apiGitRemoteInfo, "admin", "GET", "/git/remote-info?url="+url.QueryEscape(u), "")
		if code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "xbind can't read the host") && !strings.Contains(fmt.Sprint(out["error"]), "write the address in full") {
			t.Errorf("remote-info of %q: %d %v", u, code, out)
		}
		body, _ := json.Marshal(map[string]string{"url": u, "path": "apps/site"})
		code, out = x.do(x.b.apiGitImport, "admin", "POST", "/git/import", string(body))
		if code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "xbind can't read the host") && !strings.Contains(fmt.Sprint(out["error"]), "write the address in full") {
			t.Errorf("a clone of %q: %d %v", u, code, out)
		}
	}
	if _, err := os.Lstat(filepath.Join(x.b.Reg.Root, "apps", "site")); !os.IsNotExist(err) {
		t.Errorf("a refused clone made its path: %v", err)
	}
	if n := len(x.git.Requests()); n != 0 {
		t.Fatalf("%d requests reached the repository's host", n)
	}
	// what they took before is read as before: a credential in an https
	// address is no reason to refuse (the host rule answers for the host)
	code, out := x.do(x.b.apiGitRemoteInfo, "admin", "GET", "/git/remote-info?url="+url.QueryEscape("https://user:tok@git.example.invalid:8443/acme/site.git"), "")
	if code == 400 {
		t.Errorf("a credential in an https address: %d %v", code, out)
	}
}
