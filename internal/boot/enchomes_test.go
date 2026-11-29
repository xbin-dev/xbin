package boot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/sealed"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D254 — the operator's switch is one Config field on the
// --tile-deployments precedent: --homes-encrypt / XBIN_HOMES_ENCRYPT, auto
// by default, auto or off and nothing else; the flag beats the env.
func TestHomesEncryptSwitch(t *testing.T) {
	var cfg Config
	fs := newFlagSet()
	cfg.RegisterFlags(fs)
	if err := fs.Parse(nil); err != nil || cfg.HomesEncrypt != "auto" || cfg.homesEncryptOff() {
		t.Fatalf("default --homes-encrypt = %q (%v), want auto", cfg.HomesEncrypt, err)
	}
	t.Setenv("XBIN_HOMES_ENCRYPT", "off")
	var envCfg Config
	fs = newFlagSet()
	envCfg.RegisterFlags(fs)
	if err := fs.Parse(nil); err != nil || !envCfg.homesEncryptOff() {
		t.Errorf("XBIN_HOMES_ENCRYPT=off gives %q (%v)", envCfg.HomesEncrypt, err)
	}
	fs = newFlagSet()
	envCfg.RegisterFlags(fs)
	if err := fs.Parse([]string{"--homes-encrypt", "auto"}); err != nil || envCfg.homesEncryptOff() {
		t.Errorf("the flag beats the env: %q (%v)", envCfg.HomesEncrypt, err)
	}
	for _, v := range []string{"", "auto", "off"} {
		if _, err := (&Config{Workspace: ".", HomesEncrypt: v}).Validate(); err != nil {
			t.Errorf("--homes-encrypt=%q refused: %v", v, err)
		}
	}
	for _, v := range []string{"on", "yes", "OFF", "false"} {
		if _, err := (&Config{Workspace: ".", HomesEncrypt: v}).Validate(); err == nil {
			t.Errorf("--homes-encrypt=%q accepted", v)
		}
	}
}

// covers D254 — the users store's uid guard as boot wires it: an account
// whose record lost its uid, with its volume on disk under the old one,
// gets no new uid (not for a partition either, which mints through the
// same EnsureUID); it may get back the very uid its volume has; an account
// with no volume gets one as ever.
func TestHomesUIDGuard(t *testing.T) {
	ws := t.TempDir()
	const old = "0123456789abcdef0123456789abcdef"
	vol := filepath.Join(ws, "homes", ".enc", "alice."+old)
	for p, body := range map[string]string{
		filepath.Join(vol, "state.json"):                      `{"v":1,"state":"encrypted","account":"alice","instance":"` + old + `","since":1,"born":true}`,
		filepath.Join(vol, "vol", "gocryptfs.conf"):           "{}",
		filepath.Join(ws, "homes", ".enc", ".xbin-homestore"): "xbind's\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	us, err := users.Open(filepath.Join(ws, "data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alice", "bob"} {
		if _, err := us.Upsert(users.User{ID: id, Role: users.RoleUser}, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	store := homestore.New(homestore.Options{Root: ws, Retired: us.WasRetired})
	us.SetUIDGuard(homesUIDGuard(store))
	if uid, err := us.EnsureUID("alice", ""); !errors.Is(err, homestore.ErrHomeDetached) || uid != "" || !strings.Contains(err.Error(), "alice."+old) {
		t.Fatalf("a new uid beside alice's lost home: %q %v", uid, err)
	}
	if u, _ := us.Get("alice"); u.UID != "" {
		t.Fatalf("alice was given %q", u.UID)
	}
	if uid, err := us.EnsureUID("alice", old); err != nil || uid != old {
		t.Fatalf("alice's own uid back: %q %v", uid, err)
	}
	if uid, err := us.EnsureUID("bob", ""); err != nil || !users.UIDOK(uid) {
		t.Fatalf("bob, with no volume: %q %v", uid, err)
	}
}

// The boot ORDER (the review's F3): the users store's uid guard is there
// from the step that opens the store — before the proxy step's first
// schedule re-adopts partition uids, before anything else can give one.
// With a volume of alice's on disk under the uid her record lost, a uid
// given right after that step is refused by the guard itself
// (ErrHomeDetached), not merely by the store's no-guard refusal.
func TestTheUIDGuardIsInstalledWithTheUsersStore(t *testing.T) {
	quiet(t)
	ws := zsWorkspace(t)
	const old = "0123456789abcdef0123456789abcdef"
	vol := filepath.Join(ws, "homes", ".enc", "alice."+old)
	for p, body := range map[string]string{
		filepath.Join(vol, "state.json"):                      `{"v":1,"state":"encrypted","account":"alice","instance":"` + old + `","since":1,"born":true}`,
		filepath.Join(vol, "vol", "gocryptfs.conf"):           "{}",
		filepath.Join(ws, "homes", ".enc", ".xbin-homestore"): "xbind's\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &Config{Workspace: ws, Listen: "127.0.0.1:0", InsecureVault: true,
		Privileges: NoPrivileges{}, Version: "test", LimitMem: "2G", Sealed: []sealed.Spec{}}
	d, err := cfg.Validate()
	if err != nil {
		t.Fatal(err)
	}
	st := &State{Cfg: cfg, WS: d.ws, Started: time.Now(), priv: cfg.Privileges}
	for _, s := range Steps {
		if err := s.Run(st); err != nil {
			t.Fatalf("boot step %s: %v", s.Name, err)
		}
		if st.Users != nil {
			break // the step that opened the store: nothing ran after it yet
		}
	}
	if st.Users == nil || !st.Users.HasUIDGuard() {
		t.Fatal("the users store is open with no uid guard")
	}
	if _, err := st.Users.Upsert(users.User{ID: "alice", Role: users.RoleUser}, "password1"); err != nil {
		t.Fatal(err)
	}
	if uid, err := st.Users.EnsureUID("alice", ""); !errors.Is(err, homestore.ErrHomeDetached) || uid != "" {
		t.Fatalf("a uid right after the users store opened, beside alice's lost home: %q %v", uid, err)
	}
}
