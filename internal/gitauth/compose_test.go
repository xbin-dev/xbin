package gitauth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// covers D296 — the store and the git plumbing together, against a real
// sshd: a key xbind made, kept sealed, reaches the run that a draft or a
// tile's scope names and no other; a sealed vault stops the run before it
// dials; nothing of the key is logged.
func TestStoreWithRealRuns(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	sshd := gittest.NewSSHD(t)
	repo, addr := sshd.Repo(t, "acme/tiles")
	commit := repo.Commit(t, map[string]string{"xbin.json": "{}\n", "index.html": "x\n"})

	s, v, _ := newStore(t)
	r := gitsrc.New(t.TempDir())
	r.SSHDir = filepath.Join(t.TempDir(), "no-ssh") // not the developer's: a run has the workspace's key or none
	r.PrivateHosts = func() bool { return true }    // the sshd is this machine
	if err := r.SetKeyDir(filepath.Join(t.TempDir(), "keys")); err != nil {
		t.Fatal(err)
	}
	r.SignIns = s
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	k, err := r.NewKey(ctx, addr, gitsrc.KeyRSA)
	if err != nil {
		t.Fatal(err)
	}
	host, _, err := Place(gitsrc.KindSSH, addr)
	if err != nil {
		t.Fatal(err)
	}
	sg, err := s.MakeKey(NewSignIn{Scope: ScopeDraft, Maker: "user:ana", Host: host}, k)
	if err != nil {
		t.Fatal(err)
	}
	private := string(k.Private)
	clear(k.Private)
	sshd.Authorize(t, sg.PublicKey)

	// no scope: no sign-in fits (none is the workspace's), and the account's own ~/.ssh is none
	_, err = r.Resolve(ctx, addr, "")
	var ge *gitsrc.Error
	if !errors.As(err, &ge) || ge.NeedsSignIn == nil || ge.NeedsSignIn.Kinds[0] != gitsrc.KindSSH {
		t.Fatalf("without a sign-in: %v", err)
	}
	// the draft, named
	res, err := r.Resolve(gitsrc.WithScope(ctx, gitsrc.Scope{SignIn: sg.ID}), addr, "")
	if err != nil || res.Version.Commit != commit {
		t.Fatalf("with the draft: %+v %v", res, err)
	}
	// the tile's, once an import takes it
	if _, err := s.Attach(sg.ID, "apps/x", "user:ana"); err != nil {
		t.Fatal(err)
	}
	tile := gitsrc.WithScope(ctx, gitsrc.Scope{Tile: "apps/x"})
	if _, err := r.Resolve(tile, addr, ""); err != nil {
		t.Fatalf("the tile's: %v", err)
	}
	if _, err := r.Resolve(gitsrc.WithScope(ctx, gitsrc.Scope{Tile: "apps/other"}), addr, ""); err == nil {
		t.Error("another tile's run used apps/x's key")
	}
	// sealed: the run is refused before it dials, saying why
	v.sealed = true
	if _, err := r.Resolve(tile, addr, ""); !errors.Is(err, gitsrc.ErrSignInUnavailable) || !strings.Contains(err.Error(), "sealed") {
		t.Errorf("sealed: %v", err)
	}
	v.sealed = false
	// stop following: gone, and its runs have no key
	if gone := s.TileGone("apps/x", "stopped following"); len(gone) != 1 {
		t.Fatalf("gone: %v", gone)
	}
	if _, err := r.Resolve(tile, addr, ""); err == nil {
		t.Error("a run after the tile's sign-in went still got in")
	}
	body := strings.TrimSpace(strings.Split(strings.SplitN(private, "\n", 2)[1], "\n")[0]) // a line of the key's body
	if len(body) < 20 || strings.Contains(logs.String(), body) || strings.Contains(logs.String(), "PRIVATE KEY") {
		t.Errorf("the log carries the key: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "imports.signin.use") {
		t.Errorf("no use was audited: %s", logs.String())
	}
}
