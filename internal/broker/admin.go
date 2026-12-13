package broker

import (
	"net/http"
	"os"
	"sort"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/vault"
)

// Admin-console aggregate endpoints (plans/admin-tile.md). All gated by
// IsAdmin; they only summarize state the admin could already fetch piecemeal.

func (b *Broker) registerAdmin(srv *server.Server) {
	srv.RegisterAPI("GET /vaults", b.apiVaults)
	srv.RegisterAPI("GET /resources", b.apiResources)
	srv.RegisterAPI("GET /auth-overview", b.apiAuthOverview)
	b.registerCode(srv)
	b.registerPRs(srv)
}

func (b *Broker) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if b.IsAdmin(auth.PrincipalOf(r)) {
		return true
	}
	server.WriteError(w, http.StatusForbidden, "admin only — needs the xbin:admin capability", "/docs/auth.md")
	return false
}

// GET /vaults — every vault and its key names (values via /vault/<c>/<k>).
func (b *Broker) apiVaults(w http.ResponseWriter, r *http.Request) {
	if !b.requireAdmin(w, r) {
		return
	}
	// Listing key names requires decryption, so a sealed barrier can't serve
	// this — unseal first.
	if b.vaultSealed() {
		b.vaultError(w, vault.ErrSealed)
		return
	}
	type entry struct {
		Component string   `json:"component"`
		Keys      []string `json:"keys"`
		// Partitions: how many people's partitions of a partitioned tile
		// keep a vault of their own — a count, never their keys (S19).
		Partitions int `json:"partitions,omitempty"`
	}
	// Any component may have a vault; the file is named by CompKey. Walk the
	// registry so we report by component path, not opaque key.
	out := []entry{}
	for _, c := range b.Reg.Components() {
		if c.Sealed {
			continue // its secrets are its own: not listed, read or set by an admin (D227)
		}
		m, err := b.vaultRead(c.Path)
		parts := b.partitionVaults(c.Path) // partitionvault.go
		if (err != nil || len(m) == 0) && parts == 0 {
			continue
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out = append(out, entry{Component: c.Path, Keys: keys, Partitions: parts})
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// GET /resources — declared resources across the workspace and all scopes.
func (b *Broker) apiResources(w http.ResponseWriter, r *http.Request) {
	if !b.requireAdmin(w, r) {
		return
	}
	type res struct {
		ID    string `json:"id"`    // res:<scope>/<name>
		Scope string `json:"scope"` // "" = workspace
		Name  string `json:"name"`
		Type  string `json:"type"`
	}
	out := []res{}
	add := func(scope string, m map[string]registry.Resource) {
		for name, rr := range m {
			rt := resTarget{Scope: scope, Name: name}
			out = append(out, res{ID: rt.String(), Scope: scope, Name: name, Type: rr.Type})
		}
	}
	add("", b.Reg.Workspace().Resources)
	for scope, sm := range b.Reg.Scopes() {
		if listSealed(r, scope) {
			add(scope, sm.Resources)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	server.WriteJSON(w, http.StatusOK, out)
}

// GET /auth-overview — one call powering the admin overview tab.
// vmIntent is a manifest's "vm" as the admin overview shows it (0 = the
// workspace policy's size).
type vmIntent struct {
	MemMiB int `json:"memMiB,omitempty"`
	VCPUs  int `json:"vcpus,omitempty"`
}

func (b *Broker) apiAuthOverview(w http.ResponseWriter, r *http.Request) {
	if !b.requireAdmin(w, r) {
		return
	}
	ws := b.Reg.Workspace()

	type comp struct {
		Path     string            `json:"path"`
		Sealed   bool              `json:"sealed,omitempty"` // a sealed component, listed with ?sealed=1 (D227)
		Runtime  string            `json:"runtime,omitempty"`
		Scope    string            `json:"scope,omitempty"`
		Roles    map[string]string `json:"roles,omitempty"`
		Uses     []registry.Use    `json:"uses,omitempty"`
		HasVault bool              `json:"hasVault"`
		State    string            `json:"state,omitempty"`   // lifecycle; "" = enabled
		StateAt  string            `json:"stateAt,omitempty"` // when state last changed (RFC3339)
		Manifest string            `json:"manifestError,omitempty"`
		Warnings []string          `json:"warnings,omitempty"` // unresolved uses, etc.
		// VM: the manifest asks for a VM backend ({} = the policy's sizes),
		// so an idle tile shows how it will run (D112).
		VM *vmIntent `json:"vm,omitempty"`
		// The admin console's filters and sorts (D323), from what xbind
		// holds anyway: the owner ref ("org:<id>", "user:<id>"; "" =
		// the workspace's), the directory's birth time as the last scan
		// found it (none where the filesystem keeps no birth time) and the
		// last change (registry.LastChanged), both RFC 3339.
		Owner     string `json:"owner"` // always sent: "" is the workspace's, and its presence says this xbind sends owners
		CreatedAt string `json:"createdAt,omitempty"`
		ChangedAt string `json:"changedAt,omitempty"`
	}
	comps := []comp{}
	exposed := 0
	var owners map[string]string
	if b.Users != nil {
		owners = b.Users.Owners()
	}
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	for _, c := range b.Reg.Components() {
		if !listSealed(r, c.Path) {
			continue // an admin console that predates sealed components never lists one
		}
		ci := comp{Path: c.Path, Runtime: c.Manifest.Runtime, Scope: c.Scope, Sealed: c.Sealed,
			Uses: c.Manifest.Uses, Manifest: c.ManifestErr, Warnings: b.unresolvedUses(c.Path),
			Owner: owners[c.Path], CreatedAt: stamp(c.Born), ChangedAt: stamp(b.Reg.LastChanged(c))}
		if v := c.Manifest.VM; v.Enabled() {
			ci.VM = &vmIntent{MemMiB: v.MemMiB, VCPUs: v.VCPUs}
		}
		if s := b.Reg.LifecycleState(c.Path); s != registry.StateEnabled {
			ci.State = s
			ci.StateAt = ws.LifecycleAt[c.Path]
		}
		if c.Manifest.Expose != nil && len(c.Manifest.Expose.Roles) > 0 {
			ci.Roles = c.Manifest.Expose.Roles
			exposed++
		}
		// File existence, not decryption — works while the barrier is sealed.
		if _, err := os.Stat(b.vaultPath(c.Path)); err == nil {
			ci.HasVault = true
		}
		comps = append(comps, ci)
	}

	pending := b.Pending()
	grants := listedGrants(r, ws.Grants)
	if grants == nil {
		grants = []registry.Grant{} // [] not null; the tile does .length on it
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{
		"components": comps,
		"grants":     grants,
		"pending":    pending,
		"counts": map[string]int{
			"components": len(comps),
			"exposed":    exposed,
			"grants":     len(grants),
			"pending":    len(pending),
		},
	})
}
