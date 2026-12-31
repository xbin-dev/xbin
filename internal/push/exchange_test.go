package push

import (
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// phone is the app's side of the secret (native/ios/App/Push/PushManager.swift
// and its key ring): what it holds, newest first, and what it asks.
type phone struct {
	r       *rig
	p       auth.Principal
	handle  string
	key     *ecdh.PrivateKey
	secrets []Secret
}

func newPhone(r *rig) *phone {
	ph := &phone{r: r, p: auth.Principal{UserID: "alice", Via: "device", DeviceID: "dev-1", Gen: "s.dev"}, handle: "handle-phone"}
	r.register(ph.p, "dev-1", ph.handle)
	ph.key = r.keys[ph.handle]
	return ph
}

// look is the app's GET at every launch; it answers what this phone's
// pushes are sealed with ("": the X25519 key alone).
func (ph *phone) look() string {
	ph.r.t.Helper()
	var ids []string
	for _, s := range ph.secrets {
		ids = append(ids, s.ID)
	}
	return ph.ask("/devices/push?secrets=" + strings.Join(ids, ","))
}

func (ph *phone) ask(path string) string {
	ph.r.t.Helper()
	code, out, _ := ph.r.call(ph.p, "GET", path, nil)
	if code != 200 {
		ph.r.t.Fatalf("GET %s: %d %v", path, code, out)
	}
	for _, d := range out["devices"].([]any) {
		if m := d.(map[string]any); m["deviceId"] == "dev-1" {
			id, _ := m["secretId"].(string)
			return id
		}
	}
	ph.r.t.Fatal("the phone isn't listed")
	return ""
}

func (ph *phone) register(more map[string]any) (int, map[string]any) {
	ph.r.t.Helper()
	body := map[string]any{"deviceId": "dev-1", "handle": ph.handle, "publicKey": b64.EncodeToString(ph.key.PublicKey().Bytes())}
	for k, v := range more {
		body[k] = v
	}
	code, out, _ := ph.r.call(ph.p, "POST", "/devices/push", body)
	return code, out
}

// exchange asks for a new secret and works out the phone's half.
func (ph *phone) exchange() Secret {
	ph.r.t.Helper()
	k, err := hpke.MLKEM768X25519().GenerateKey()
	if err != nil {
		ph.r.t.Fatal(err)
	}
	code, out := ph.register(map[string]any{"exchange": b64.EncodeToString(k.PublicKey().Bytes())})
	enc, _ := out["exchange"].(string)
	if code != 200 || enc == "" {
		ph.r.t.Fatalf("exchange: %d %v", code, out)
	}
	return phoneSide(ph.r.t, k, enc)
}

// opens sends one notification and opens it with what the phone holds: which
// of its secrets opened it ("": none was needed).
func (ph *phone) opens() string {
	ph.r.t.Helper()
	n := len(ph.r.relay.pushes())
	if code, out, _ := ph.r.call(ph.p, "POST", "/push/test", nil); code != 202 {
		ph.r.t.Fatalf("test: %d %v", code, out)
	}
	got := ph.r.relay.waitPushes(n + 1)
	env := got[n].Envelope
	epk, _ := b64.DecodeString(env.EPK)
	nonce, _ := b64.DecodeString(env.N)
	if env.V != 1 || len(epk) != 32 || len(nonce) != 12 { // the relay's own check (relay.go Envelope.valid)
		ph.r.t.Fatalf("an envelope the relay refuses: %+v", env)
	}
	if _, err := Open(ph.key, env); err == nil {
		return ""
	}
	for _, s := range ph.secrets {
		b, _ := b64.DecodeString(s.Key)
		if _, err := Open(ph.key, env, b); err == nil {
			return s.ID
		}
	}
	ph.r.t.Fatal("the phone can't open its notification")
	return ""
}

func TestSecretExchange(t *testing.T) {
	r := newRig(t, nil)
	ph := newPhone(r)
	expect := func(what, id string) {
		t.Helper()
		if got := ph.opens(); got != id {
			t.Fatalf("%s: sealed with %q, want %q", what, got, id)
		}
	}
	expect("a phone that made no exchange", "")

	// The answer never came, or came and wasn't kept: nothing changes.
	ph.exchange()
	expect("an exchange the phone didn't finish", "")

	a := ph.exchange()
	expect("an exchange made, the phone not heard of since", "")
	ph.secrets = []Secret{a}
	if got := ph.look(); got != a.ID {
		t.Fatalf("the phone has the secret: listed %q, want %q", got, a.ID)
	}
	expect("the phone has the secret", a.ID)

	// Registering again (another handle, other kinds) keeps it.
	ph.handle = "handle-second"
	if code, out := ph.register(map[string]any{"kinds": []string{"agent"}}); code != 200 || out["device"].(map[string]any)["secretId"] != a.ID {
		t.Fatalf("registered again: %d %v", code, out)
	}
	expect("registered again", a.ID)

	// Renewed: the former one is used until the phone says it has the new.
	b := ph.exchange()
	expect("renewed, the phone not heard of since", a.ID)
	ph.secrets = []Secret{b, a}
	ph.look()
	expect("renewed", b.ID)

	// It all outlives a restart.
	r.s.Close()
	s, err := New(r.s.o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	r.mux.HandleFunc("GET /again/devices/push", s.APIList)
	if got := ph.ask("/again/devices/push?secrets=" + b.ID); got != b.ID {
		t.Fatalf("after a restart: %q", got)
	}
}

// What the phone or the workspace may have forgotten, and what each does
// then: the phone can always open what it gets once it has looked.
func TestSecretLost(t *testing.T) {
	r := newRig(t, nil)
	ph := newPhone(r)
	store := filepath.Join(r.s.o.Dir, "push.json")
	keep := func() { ph.secrets = append([]Secret{ph.exchange()}, ph.secrets...); ph.look() }
	keep()
	a := ph.secrets[0].ID
	old, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	keep()

	// The workspace's store comes back from a backup: the phone still has
	// the secret of then, opens with it, and its look leaves it in use.
	restore := func(raw []byte) {
		r.s.st.mu.Lock()
		defer r.s.st.mu.Unlock()
		var st fileState
		if err := json.Unmarshal(raw, &st); err != nil {
			t.Fatal(err)
		}
		r.s.st.st.Devices = st.Devices
	}
	now, _ := os.ReadFile(store)
	restore(old)
	if got := ph.opens(); got != a {
		t.Fatalf("a store from a backup: %q, want %q", got, a)
	}
	if got := ph.look(); got != a {
		t.Fatalf("…after the phone looked: %q, want %q", got, a)
	}
	restore(now)

	// The phone comes back from a backup of its own, without the last one,
	// or a look it sent before it had the last one comes late: the one before
	// is used again, which it has. A look that names both changes nothing
	// then, and the next secret takes over as ever.
	had := ph.secrets
	ph.secrets = had[1:]
	if got := ph.look(); got != had[1].ID || ph.opens() != had[1].ID {
		t.Fatalf("a phone with the secret before the one in use: listed %q, want %q", got, had[1].ID)
	}
	ph.secrets = had
	if got := ph.look(); got != had[1].ID || ph.opens() != had[1].ID {
		t.Fatalf("…and then with both: listed %q, want %q", got, had[1].ID)
	}
	keep()
	if got := ph.look(); got != ph.secrets[0].ID {
		t.Fatalf("the next secret: listed %q, want %q", got, ph.secrets[0].ID)
	}

	// From a backup further back, with neither of the two: the X25519 key
	// alone, which it opens.
	keep()
	had = ph.secrets
	ph.secrets = had[2:]
	if got := ph.look(); got != "" || ph.opens() != "" {
		t.Fatalf("a phone without the secret in use and the one before: listed %q", got)
	}
	ph.secrets = had
	keep()

	// An app from before secrets is put back on the phone: its look names none.
	had, ph.secrets = ph.secrets, nil
	if got := ph.ask("/devices/push"); got != "" || ph.opens() != "" {
		t.Fatalf("an app from before: listed %q", got)
	}
	ph.secrets = had
	keep()

	// The phone lost all its keys: another X25519 key ends the secret too.
	ph.key, _ = ecdh.X25519().GenerateKey(nil)
	ph.secrets = nil
	if code, out := ph.register(nil); code != 200 || out["device"].(map[string]any)["secretId"] != nil {
		t.Fatalf("another key: %d %v", code, out)
	}
	if ph.opens() != "" {
		t.Fatal("sealed with a secret of the lost keys")
	}
}

// What a phone's notifications are sealed with changes on its own word, and
// each change is in xbind's log: a new secret by its id, and a warning when
// the X25519 key is alone again, as after a look that names no secret (an app
// from before, or somebody with the phone's session). Never the secret.
func TestSecretChangesAreLogged(t *testing.T) {
	logs := &lockedLog{}
	r := newRig(t, func(o *Options) { o.Log = slog.New(slog.NewTextHandler(logs, nil)) })
	ph := newPhone(r)
	count := func(what string) int { return strings.Count(logs.String(), what) }
	a := ph.exchange()
	ph.secrets = []Secret{a}
	ph.look()
	ph.look() // (nothing changed: nothing said)
	if n := count("sealed with another secret"); n != 1 || !strings.Contains(logs.String(), "secret="+a.ID) || !strings.Contains(logs.String(), "device=dev-1") {
		t.Fatalf("a new secret: %d lines\n%s", n, logs.String())
	}
	if count("level=WARN") != 0 {
		t.Fatalf("a warning with nothing lost:\n%s", logs.String())
	}
	ph.ask("/devices/push")
	ph.ask("/devices/push")
	if n := count("sealed to its X25519 key alone"); n != 1 || count("level=WARN") != 1 {
		t.Fatalf("the secret dropped: %d lines\n%s", n, logs.String())
	}
	if strings.Contains(logs.String(), a.Key) {
		t.Fatal("the log shows the secret")
	}
}

// Only the registration's own login says what the phone holds, and a key no
// exchange can be made with changes nothing.
func TestSecretIsThePhonesOwn(t *testing.T) {
	r := newRig(t, nil)
	ph := newPhone(r)
	ph.secrets = []Secret{ph.exchange()}
	id := ph.look()
	for _, p := range []auth.Principal{alice, {UserID: "alice", Via: "device", DeviceID: "dev-2", Gen: "s.dev2"}, bob} {
		if code, _, _ := r.call(p, "GET", "/devices/push", nil); code != 200 {
			t.Fatalf("GET as %+v: %d", p, code)
		}
	}
	if got := ph.opens(); got != id {
		t.Fatalf("somebody else's look changed it: %q, want %q", got, id)
	}
	if before := (&Device{DeviceID: "app-1", Session: alice.Gen}); !before.of(alice) || before.of(ph.p) || before.of(bob) {
		t.Error("a registration made before enrolling is its login's own")
	}
	k, _ := hpke.MLKEM768X25519().GenerateKey()
	pub := k.PublicKey().Bytes()
	for name, x := range map[string]string{"short": b64.EncodeToString(pub[:1215]), "long": b64.EncodeToString(append(pub, 0)),
		"not base64url": "!", "an X25519 key": b64.EncodeToString(ph.key.PublicKey().Bytes())} {
		if code, _ := ph.register(map[string]any{"exchange": x}); code != 400 {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if got := ph.look(); got != id {
		t.Fatalf("a refused exchange changed it: %q, want %q", got, id)
	}
	// nobody is shown the secret itself
	raw, err := os.ReadFile(filepath.Join(r.s.o.Dir, "push.json"))
	if err != nil || !strings.Contains(string(raw), ph.secrets[0].Key) {
		t.Fatalf("the store doesn't hold the secret: %v", err)
	}
	for _, path := range []string{"/devices/push?secrets=" + id, "/push/devices"} {
		p := ph.p
		if path == "/push/devices" {
			p = owner
		}
		_, out, _ := r.call(p, "GET", path, nil)
		if b, _ := json.Marshal(out); strings.Contains(string(b), ph.secrets[0].Key) {
			t.Errorf("GET %s shows the secret", path)
		}
	}
}
