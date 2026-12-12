package boot

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/tempdemo"
	"github.com/xbin-dev/xbin/internal/users"
)

// demoTune boots as a temporary demo: a workspace that signs people in and
// has a vault, with XBIN_TEMP_DEMO on.
func demoTune(c *Config) { c.NoAuth, c.InsecureVault, c.TempDemo = false, false, "on" }

// browser is a browser on d: a cookie jar, and no redirect followed.
type browser struct {
	t    *testing.T
	d    *sealedDaemon
	http *http.Client
}

func newBrowser(t *testing.T, d *sealedDaemon) *browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{t: t, d: d, http: &http.Client{Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// call is this origin's own page fetching path (body: a JSON body, at most one).
func (b *browser) call(method, path string, body ...string) (int, map[string]any) {
	b.t.Helper()
	var rd io.Reader
	if len(body) > 0 {
		rd = strings.NewReader(body[0])
	}
	req, err := http.NewRequest(method, b.d.base+path, rd)
	if err != nil {
		b.t.Fatal(err)
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	res, err := b.http.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

// open opens the workspace's sign-in link.
func (b *browser) open() {
	b.t.Helper()
	if code, _ := b.call("GET", "/login?token="+b.d.token); code != http.StatusFound {
		b.t.Fatalf("the sign-in link: %d", code)
	}
}

// signIn signs in at /login with an account's own password.
func (b *browser) signIn(id, password string) {
	b.t.Helper()
	res, err := b.http.PostForm(b.d.base+"/login", url.Values{"username": {id}, "password": {password}})
	if err != nil {
		b.t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		b.t.Fatalf("sign-in as %s: %d", id, res.StatusCode)
	}
}

// out reports that this browser is signed in as nobody.
func (b *browser) out() bool {
	code, _ := b.call("GET", "/api/xbin/whoami")
	return code == http.StatusUnauthorized
}

func (b *browser) who() string {
	b.t.Helper()
	code, me := b.call("GET", "/api/xbin/whoami")
	if code != http.StatusOK {
		b.t.Fatalf("whoami: %d %v", code, me)
	}
	kind, _ := me["kind"].(string)
	id, _ := me["id"].(string)
	return kind + ":" + id
}

func demoFile(t *testing.T, ws string) (map[string]string, os.FileMode) {
	t.Helper()
	p := filepath.Join(ws, ".xbin", tempdemo.File)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]string
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return doc, fi.Mode().Perm()
}

// A temporary demo, end to end: the vault is open with a passphrase nobody
// chose, the first visit ends as an admin account without a form, the link
// leads back to it from another browser, and a restart needs nobody.
func TestTempDemo(t *testing.T) {
	quiet(t)
	ws := testWS(t)
	d := startSealed(t, ws, nil, demoTune)

	b := newBrowser(t, d)
	b.open()
	if who := b.who(); !strings.HasPrefix(who, "root:") {
		t.Fatalf("before the first run the link's browser is the token's: %s", who)
	}
	if code, fr := b.call("GET", "/api/xbin/first-run"); code != 200 || fr["bootstrap"] != true || fr["demo"] != true {
		t.Fatalf("first-run: %d %v", code, fr)
	}
	// nothing for a sheet to ask about the vault: it is open
	if code, v := b.call("GET", "/api/xbin/vault-status"); code != 200 || v["mode"] != "unsealed" {
		t.Fatalf("the vault: %d %v", code, v)
	}
	if code, out := b.call("POST", "/api/xbin/first-run/demo"); code != 200 {
		t.Fatalf("the demo's first run: %d %v", code, out)
	}
	if who := b.who(); who != "user:admin" {
		t.Fatalf("after it this browser is the demo's account: %s", who)
	}
	doc, mode := demoFile(t, ws)
	if mode != 0o600 || len(doc["vaultPassphrase"]) < 40 || doc["account"] != "admin" {
		t.Fatalf("the demo's state: mode %o, account %q, a passphrase of %d characters", mode, doc["account"], len(doc["vaultPassphrase"]))
	}
	// another browser, the same link: the same account
	b2 := newBrowser(t, d)
	b2.open()
	if who := b2.who(); who != "user:admin" {
		t.Fatalf("the link from another browser: %s", who)
	}

	// a restart: the vault opens by itself, with the same passphrase, and
	// the link still leads to the account
	d.stop()
	d = startSealed(t, ws, nil, demoTune)
	b3 := newBrowser(t, d)
	b3.open()
	if who := b3.who(); who != "user:admin" {
		t.Fatalf("the link after a restart: %s", who)
	}
	if code, v := b3.call("GET", "/api/xbin/vault-status"); code != 200 || v["mode"] != "unsealed" {
		t.Fatalf("the vault after a restart: %d %v", code, v)
	}
	if again, _ := demoFile(t, ws); again["vaultPassphrase"] != doc["vaultPassphrase"] {
		t.Fatal("a restart made another passphrase")
	}
	d.stop()

	// without the knob the same workspace is an ordinary one again: the
	// vault waits for its passphrase, the link is the token's
	d = startSealed(t, ws, nil, func(c *Config) { c.NoAuth, c.InsecureVault = false, false })
	b4 := newBrowser(t, d)
	b4.open()
	if who := b4.who(); strings.HasPrefix(who, "user") {
		t.Fatalf("the knob off: the link signs in as nobody's account: %s", who)
	}
	if code, v := b4.call("GET", "/api/xbin/vault-status"); code != 200 || v["mode"] != "sealed" {
		t.Fatalf("the knob off: the vault waits to be opened: %d %v", code, v)
	}
	if code, fr := b4.call("GET", "/api/xbin/first-run"); code != 200 || fr["demo"] != nil {
		t.Fatalf("the knob off: first-run says nothing of demos: %d %v", code, fr)
	}
}

// The host's passphrase is the host's: with XBIN_VAULT_PASSPHRASE xbind
// makes none of its own.
func TestTempDemoHostPassphrase(t *testing.T) {
	quiet(t)
	ws := testWS(t)
	d := startSealed(t, ws, nil, demoTune, func(c *Config) { c.VaultPassphrase = "the-host's-own" })
	b := newBrowser(t, d)
	b.open()
	if code, v := b.call("GET", "/api/xbin/vault-status"); code != 200 || v["mode"] != "unsealed" {
		t.Fatalf("the vault: %d %v", code, v)
	}
	if code, _ := b.call("POST", "/api/xbin/first-run/demo"); code != 200 {
		t.Fatalf("the demo's first run: %d", code)
	}
	if doc, _ := demoFile(t, ws); doc["vaultPassphrase"] != "" || doc["account"] != "admin" {
		t.Fatalf("the demo's state holds a passphrase of its own beside the host's: %v", doc["account"])
	}
}

// A vault somebody set up before the workspace was a demo stays theirs:
// xbind makes no passphrase, and the vault waits for its own.
func TestTempDemoKeepsAnExistingVault(t *testing.T) {
	quiet(t)
	ws := testWS(t)
	d := startSealed(t, ws, nil, func(c *Config) { c.NoAuth, c.InsecureVault, c.VaultPassphrase = false, false, "chosen-by-a-person" })
	d.stop()
	d = startSealed(t, ws, nil, demoTune)
	b := newBrowser(t, d)
	b.open()
	if code, v := b.call("GET", "/api/xbin/vault-status"); code != 200 || v["mode"] != "sealed" {
		t.Fatalf("the vault: %d %v", code, v)
	}
	if _, err := os.Stat(filepath.Join(ws, ".xbin", tempdemo.File)); err == nil {
		if doc, _ := demoFile(t, ws); doc["vaultPassphrase"] != "" {
			t.Fatal("xbind made a passphrase for a vault that has one")
		}
	}
}

// The knob's values, and where it does nothing.
func TestTempDemoSetting(t *testing.T) {
	for v, want := range map[string]bool{"": false, "off": false, "0": false, "on": true, "1": true} {
		c := &Config{Workspace: t.TempDir(), TempDemo: v}
		if _, err := c.Validate(); err != nil {
			t.Fatalf("XBIN_TEMP_DEMO=%q: %v", v, err)
		}
		if c.tempDemo() != want {
			t.Fatalf("XBIN_TEMP_DEMO=%q: demo %v, want %v", v, c.tempDemo(), want)
		}
	}
	for _, v := range []string{"yes", "true", "24h", "admin"} {
		if _, err := (&Config{Workspace: t.TempDir(), TempDemo: v}).Validate(); err == nil || !strings.Contains(err.Error(), "XBIN_TEMP_DEMO") {
			t.Fatalf("XBIN_TEMP_DEMO=%q: want a refusal naming it, got %v", v, err)
		}
	}
	if (&Config{TempDemo: "on", Dev: true}).tempDemo() || (&Config{TempDemo: "on", NoAuth: true}).tempDemo() {
		t.Fatal("--dev and --no-auth have no first run to shorten")
	}
}

// What the link signed in ends when the link does — and the two switches
// that end the link are not thrown from a browser it signed in, which they
// would sign out under its own hands: the account gets a password, signs
// in with it, and throws them from there.
func TestTempDemoSessionsEndWithTheLink(t *testing.T) {
	quiet(t)
	ws := testWS(t)
	d := startSealed(t, ws, nil, demoTune)
	b := newBrowser(t, d)
	b.open()
	if code, out := b.call("POST", "/api/xbin/first-run/demo"); code != 200 {
		t.Fatalf("the demo's first run: %d %v", code, out)
	}
	// from the link's own session: neither switch
	if code, v := b.call("GET", "/api/xbin/auth-settings"); code != 200 || v["canDisable"] != false {
		t.Fatalf("auth-settings from a link session: %d %v", code, v)
	}
	if code, out := b.call("PATCH", "/api/xbin/auth-settings", `{"tokenLoginDisabled":true}`); code != http.StatusConflict {
		t.Fatalf("turning token sign-in off from a link session: %d %v", code, out)
	}
	if code, out := b.call("POST", "/api/xbin/auth-rotate-token"); code != http.StatusConflict {
		t.Fatalf("rotating from a link session: %d %v", code, out)
	}
	if who := b.who(); who != "user:admin" {
		t.Fatalf("a refusal signed the browser out: %s", who)
	}
	// the account gives itself a password (the admin console's "set password…") and signs in with it
	const pass = "a-password-of-its-own"
	if code, out := b.call("PATCH", "/api/xbin/users/admin", `{"password":"`+pass+`"}`); code != 200 {
		t.Fatalf("setting the demo account's password: %d %v", code, out)
	}
	own := newBrowser(t, d)
	own.signIn("admin", pass)
	if who := own.who(); who != "user:admin" {
		t.Fatalf("signed in with the password: %s", who)
	}
	leaked := newBrowser(t, d) // somebody else who got hold of the link
	leaked.open()
	if who := leaked.who(); who != "user:admin" {
		t.Fatalf("the link in another browser: %s", who)
	}

	// rotate: the old link is dead, and so is every browser it signed in
	code, out := own.call("POST", "/api/xbin/auth-rotate-token")
	fresh, _ := out["token"].(string)
	if code != 200 || fresh == "" {
		t.Fatalf("rotating from the account's own session: %d", code)
	}
	if !b.out() || !leaked.out() {
		t.Fatal("a browser the old link signed in is still the demo's admin after the token was rotated")
	}
	if who := own.who(); who != "user:admin" {
		t.Fatalf("the account's own session ended with the token: %s", who)
	}
	if code, _ := leaked.call("GET", "/login?token="+d.token); code != http.StatusForbidden {
		t.Fatalf("the old link: %d", code)
	}
	// the new link signs in as the same account
	d.token = fresh
	again := newBrowser(t, d)
	again.open()
	if who := again.who(); who != "user:admin" {
		t.Fatalf("the new link: %s", who)
	}

	// token sign-in off: the link is refused and what it signed in is out, at once
	if code, v := own.call("GET", "/api/xbin/auth-settings"); code != 200 || v["canDisable"] != true {
		t.Fatalf("auth-settings from the account's own session: %d %v", code, v)
	}
	if code, out := own.call("PATCH", "/api/xbin/auth-settings", `{"tokenLoginDisabled":true}`); code != 200 {
		t.Fatalf("turning token sign-in off from the account's own session: %d %v", code, out)
	}
	if !again.out() {
		t.Fatal("a browser the link signed in is still the demo's admin with token sign-in off")
	}
	if code, _ := again.call("GET", "/login?token="+fresh); code != http.StatusForbidden {
		t.Fatalf("the link with token sign-in off: %d", code)
	}
	if who := own.who(); who != "user:admin" {
		t.Fatalf("the account's own session: %s", who)
	}
}

// A workspace people already use is not the demo's to set up: with
// accounts that people made and no vault yet, xbind makes no passphrase —
// their vault is never created under a key kept beside its data.
func TestTempDemoLeavesAPeoplesVaultAlone(t *testing.T) {
	quiet(t)
	ws := testWS(t)
	prod := func(c *Config) { c.NoAuth, c.InsecureVault = false, false }
	d := startSealed(t, ws, nil, prod)
	if _, err := d.st.Users.Upsert(users.User{ID: "alice", Role: users.RoleAdmin}, "alice-own-password"); err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t, d)
	b.open()
	if code, v := b.call("GET", "/api/xbin/vault-status"); code != 200 || v["mode"] != "unconfigured" {
		t.Fatalf("before: a people's workspace with no vault yet: %d %v", code, v)
	}
	d.stop()

	d = startSealed(t, ws, nil, demoTune) // the knob set on it: a shared env file, a mistake
	b = newBrowser(t, d)
	b.open()
	if code, v := b.call("GET", "/api/xbin/vault-status"); code != 200 || v["mode"] != "unconfigured" {
		t.Fatalf("with the knob: the vault is still theirs to set up: %d %v", code, v)
	}
	if _, err := os.Stat(filepath.Join(ws, ".xbin", tempdemo.File)); err == nil {
		if doc, _ := demoFile(t, ws); doc["vaultPassphrase"] != "" {
			t.Fatal("xbind made a passphrase for a workspace people use")
		}
	}
	if who := b.who(); strings.HasPrefix(who, "user") {
		t.Fatalf("the link signed in as a person: %s", who)
	}
	if code, fr := b.call("GET", "/api/xbin/first-run"); code != 200 || fr["bootstrap"] != false {
		t.Fatalf("no sheet in a workspace with accounts: %d %v", code, fr)
	}
}
