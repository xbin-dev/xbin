package broker

// deployhooks.go — what the broker exposes to tile deployments: the hooks the
// deployments plane installs at boot, the manager gate, and the broker's
// answers to the server's deployment questions. Every hook is nil-safe, and
// nil answers exactly as a workspace without tile deployments does today.

import (
	"context"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
)

// DeploymentHooks are installed into the broker by the deployments plane at
// boot (Broker embeds them).
type DeploymentHooks struct {
	// The tile's life (D119i): a deployment record belongs to the tile it was
	// made for — its path, owner ref and creation stamp — and never applies
	// to a new tile at that path.

	// RewriteDeploymentOwner rewrites the owner ref of tile's deployment
	// record in the same step as a transfer (D39), before the tile restarts,
	// so a pinned primary stays pinned (a record whose owner ref doesn't
	// match is ignored). nil, or a tile without a record: nothing to do.
	RewriteDeploymentOwner func(tile, ownerRef string) error
	// AdoptDeploymentRecord binds an imported tile's record that was made
	// for another owner, and so holds the tile, to the owner the tile has
	// now, and reports whether it did (D288): a workspace admin's transfer
	// says whose the tile is. nil, or any other record: nothing.
	AdoptDeploymentRecord func(tile string) (bool, error)
	// ResetDeploymentState drops path's deployment state (its record and
	// view repository) before a creation path assigns the new tile's owner,
	// so a tile created at a path starts in the zero state, whoever creates
	// it. nil: nothing to reset.
	ResetDeploymentState func(path string) error
	// SetAsideDeploymentState is ResetDeploymentState for a creation that
	// can still be refused: undo puts the record and journal back, keep
	// drops them (tileClaim). nil: ResetDeploymentState, with no undo.
	SetAsideDeploymentState func(path string) (undo func() error, keep func(), err error)
	// DeploymentLeftovers lists the deployment state still keyed by path
	// that a new tile there would find (a record, a checkpoint store,
	// non-main data namespaces), for pathLeftovers' refusal list (D82).
	// nil: none.
	DeploymentLeftovers func(path string) []string
	// RestoreDeploymentState puts a restore's validated deployment section
	// back (deploymentRestorer, backup_deploy.go): it rebuilds the tile's
	// checkpoint store from the staged objects and installs the archived
	// record only when the tile has none. nil: the section is left out.
	RestoreDeploymentState func(ctx context.Context, tile string, record []byte, objects string, refs map[string]string) error

	// The server's deployment questions (server.Policy): brokerPolicy
	// answers through these, and nil answers as server.NoopPolicy does.
	DeploymentCodeRoot     func(c *registry.Component, dep string) (root string, pinned bool, err error)
	DeploymentExists       func(tile, name string) bool
	AddressableDeployments func(p auth.Principal, tile string) []string
	// DeploymentSummary answers /components' primary summary of tile
	// (server.PrimarySummaryPolicy); nil: no entry has one.
	DeploymentSummary func(tile string) (primary string, pinned, protected, ok bool)
}

// MayManageDeployments is the manager gate of the deployments plane: a
// person in their own session (no tile credential: terminal, agent, frame,
// instance, cron or bus) who is a workspace admin or manages the tile — its
// user-owner or an admin of its owning org (D24, D33). No element principal
// passes, whatever xbin or xbin:users grants its tile holds.
func (b *Broker) MayManageDeployments(p auth.Principal, tile string) bool {
	return p.Component == "" && (b.IsAdmin(p) || b.mayManageTile(p, tile))
}

// AdminFrameDriver is the person behind p when p may stand in for them at
// the deployments plane's manager gate (D127m, extended by the owner
// 2026-09-28: protection is managed from the admin tile too): a frame of a
// tile holding the xbin admin capability, acting in its primary, whose token
// was minted under that person's own login (auth.Principal.LoginFrame: a
// session or the root token, never a view-as one, never one a terminal or
// agent session minted), and who is still an enabled account. The answer
// is a human principal: the plane judges the person with
// MayManageDeployments, never the tile, whose grant only opens the door.
// Every other credential — terminal, agent, instance, cron, bus, any frame
// of a tile without xbin admin — gets false, whatever its tile holds.
func (b *Broker) AdminFrameDriver(p auth.Principal) (auth.Principal, bool) {
	if !p.LoginFrame() {
		return auth.Principal{}, false
	}
	if role, ok := b.governanceRole(p, "xbin"); !ok || !roleSatisfies(role, "admin", nil) {
		return auth.Principal{}, false // never a non-primary principal (D127k)
	}
	if p.UserID == "" {
		return auth.Principal{Owner: true, Via: p.Via, Gen: p.Gen}, true // the root token's login
	}
	if b.Users == nil {
		return auth.Principal{}, false
	}
	u, ok := b.Users.Get(p.UserID)
	if !ok || u.Disabled {
		return auth.Principal{}, false
	}
	acc, _ := b.Users.Access(p.UserID)
	return auth.Principal{UserID: p.UserID, User: u, Access: acc, Via: p.Via, Gen: p.Gen}, true
}

// rewriteDeploymentOwner is the transfer's seam: RewriteDeploymentOwner, or
// nothing.
func (b *Broker) rewriteDeploymentOwner(tile, ownerRef string) error {
	if f := b.RewriteDeploymentOwner; f != nil {
		return f(tile, ownerRef)
	}
	return nil
}

// adoptDeploymentRecord is an admin's transfer's seam: AdoptDeploymentRecord,
// or nothing.
func (b *Broker) adoptDeploymentRecord(tile string) (bool, error) {
	if f := b.AdoptDeploymentRecord; f != nil {
		return f(tile)
	}
	return false, nil
}

// resetDeploymentState is the creation paths' seam: ResetDeploymentState,
// or nothing.
func (b *Broker) resetDeploymentState(path string) error {
	if f := b.ResetDeploymentState; f != nil {
		return f(path)
	}
	return nil
}

// setAsideDeploymentState is SetAsideDeploymentState, or the reset with
// nothing to undo.
func (b *Broker) setAsideDeploymentState(path string) (undo func() error, keep func(), err error) {
	if f := b.SetAsideDeploymentState; f != nil {
		return f(path)
	}
	return func() error { return nil }, func() {}, b.resetDeploymentState(path)
}

// deploymentLeftovers is pathLeftovers' seam: DeploymentLeftovers, or none.
func (b *Broker) deploymentLeftovers(path string) []string {
	if f := b.DeploymentLeftovers; f != nil {
		return f(path)
	}
	return nil
}

func (p brokerPolicy) CodeRoot(c *registry.Component, dep string) (string, bool, error) {
	if f := p.b.DeploymentCodeRoot; f != nil {
		return f(c, dep)
	}
	return server.NoopPolicy{}.CodeRoot(c, dep)
}

func (p brokerPolicy) HasDeployment(tile, name string) bool {
	if f := p.b.DeploymentExists; f != nil {
		return f(tile, name)
	}
	return server.NoopPolicy{}.HasDeployment(tile, name)
}

func (p brokerPolicy) Addressable(pr auth.Principal, tile string) []string {
	if f := p.b.AddressableDeployments; f != nil {
		return f(pr, tile)
	}
	return server.NoopPolicy{}.Addressable(pr, tile)
}

// brokerPolicy answers /components' deployments summary (WP-19).
var _ server.PrimarySummaryPolicy = brokerPolicy{}

func (p brokerPolicy) PrimarySummary(tile string) (string, bool, bool, bool) {
	if f := p.b.DeploymentSummary; f != nil {
		return f(tile)
	}
	return "", false, false, false
}

// brokerPolicy answers /components' import entry (D288, imports.go).
var _ server.ImportSummaryPolicy = brokerPolicy{}

func (p brokerPolicy) ImportSummary(tile string) *server.ImportInfo { return p.b.importInfo(tile) }

// brokerPolicy judges a person's agent's dry run of POST /imports/check (D291, importacts.go).
var _ server.ImportCheckJudge = brokerPolicy{}

func (p brokerPolicy) JudgeImportCheck(pr auth.Principal, tile string) error {
	return p.b.JudgeImportCheck(pr, tile)
}

// brokerPolicy names every deployment of a tile, so origins mode maps each
// deployment's origin label back to (tile, deployment) (WP-38).
var _ server.DeploymentNamesPolicy = brokerPolicy{}

func (p brokerPolicy) DeploymentsOf(tile string) (string, []string) {
	return p.b.deploymentsOf(tile)
}
