package boot

// tempdemo.go — a temporary demo workspace (XBIN_TEMP_DEMO, D304;
// docs/auth.md §Temporary demo workspaces): boot's half of it. xbind makes
// the vault's passphrase itself and opens the vault with it at every
// start, so the first-run sheet has no vault to ask about; the other half
// — the account, and the sign-in link that signs in as it — is the
// server's (internal/server/firstrun_demo.go), which gets the same state.

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/tempdemo"
	"github.com/xbin-dev/xbin/internal/vault"
)

// demoVault opens a temporary demo's vault with the passphrase xbind keeps
// for it, making both on the first boot. It answers true when the vault
// step is done; false leaves the vault to the ordinary modes
// (ResolveVaultMode) — always when this is no demo, and in a demo
//
//   - whose host gives a passphrase (XBIN_VAULT_PASSPHRASE) or runs without
//     a vault (--insecure-vault): there is nothing of xbind's to make;
//   - whose vault was set up before it was a demo, under a passphrase
//     xbind was never given, or was given another since (a rekey): it
//     starts sealed and its admin opens it, as before;
//   - that has accounts already and no vault yet: people use it, and a
//     vault of theirs is never created under a key kept beside its data —
//     xbind makes a passphrase only for a workspace nobody has an account
//     in (or one it made the passphrase for before).
func (st *State) demoVault() (bool, error) {
	cfg, brk := st.Cfg, st.Broker
	if !cfg.tempDemo() {
		return false, nil
	}
	d, err := tempdemo.Open(filepath.Join(st.WS, ".xbin"))
	if err != nil {
		return false, fmt.Errorf("XBIN_TEMP_DEMO: %w", err)
	}
	st.demo = d
	slog.Warn("temporary demo workspace (XBIN_TEMP_DEMO): whoever has the sign-in link is its admin, and nobody is asked for a password or a vault passphrase — never for a workspace that holds anything worth keeping")
	if cfg.VaultPassphrase != "" || cfg.InsecureVault {
		return false, nil
	}
	pass := d.VaultPassphrase()
	if pass == "" {
		if brk.Barrier().Initialized() {
			slog.Warn("temporary demo: the vault was set up before this workspace was a demo, with a passphrase xbind does not hold — it stays as it is")
			return false, nil
		}
		if st.Users != nil && st.Users.Count() > 0 {
			slog.Warn("temporary demo: this workspace has accounts that people made and no vault yet — xbind makes no passphrase for it: its admin sets the vault up, as before")
			return false, nil
		}
		if pass, err = d.NewVaultPassphrase(); err != nil {
			return false, fmt.Errorf("XBIN_TEMP_DEMO: keeping the vault's passphrase: %w", err)
		}
	}
	if err := brk.UnsealOrInit(pass); err != nil {
		if errors.Is(err, vault.ErrBadPassphrase) {
			slog.Warn("temporary demo: the vault no longer opens with the passphrase xbind keeps for it (it was changed) — it stays sealed until an admin opens it")
			return false, nil
		}
		return false, fmt.Errorf("vault unseal (the demo's passphrase): %w", err)
	}
	slog.Warn("vault: opened with the passphrase xbind keeps beside it (.xbin/" + tempdemo.File + ") — a temporary demo's vault protects nothing at rest")
	return true, nil
}
