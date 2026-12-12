package boot

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/tempdemo"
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

// call is this origin's own page fetching path.
func (b *browser) call(method, path string) (int, map[string]any) {
	b.t.Helper()
	req, err := http.NewRequest(method, b.d.base+path, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	res, err := b.http.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	return res.StatusCode, out
}

// open opens the workspace's sign-in link.
func (b *browser) open() {
	b.t.Helper()
	if code, _ := b.call("GET", "/login?token="+b.d.token); code != http.StatusFound {
		b.t.Fatalf("the sign-in link: %d", code)
	}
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
