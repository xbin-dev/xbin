package server

// deployclass.go — xbind's API is default-deny for non-primary principals
// (D127r; 09-fabric §6's enforcement). Every /api/xbin/* route pattern has a
// class in one table:
//
//   - deployment-scoped: the handler acts on the caller's own deployment
//     (dormant, namespaced or per-deployment), or applies the deployment gates
//     11-contract gives it;
//   - primary-only: a non-primary principal is refused, and the call has no
//     effect for it;
//   - neutral: the route has no deployment dimension, and behaves as today.
//
// handleAPI asks classGate before the API mux runs a handler. A principal
// bound to a deployment that isn't its tile's primary is refused on a
// primary-only route and on a route without a class, reads included: a
// handler nobody converted keys on p.Component and would otherwise act on
// the primary's state. People, the owner token and the cron and bus
// deliveries are bound to nothing and never meet the check, and neither
// does any credential of a tile without a deployment record, whose every
// principal is its primary's (12-compat PO-5). A guard over the route
// inventory keeps the table complete (internal/apicheck's
// TestDeploymentRouteClasses).

import (
	"errors"
	"net/http"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// RouteClass is a /api/xbin/* route's class for non-primary principals (D127r).
type RouteClass uint8

const (
	// Unclassified: no row. Non-primary principals are refused, reads included.
	Unclassified RouteClass = iota
	// DeploymentScoped: the handler acts on the caller's deployment.
	DeploymentScoped
	// PrimaryOnly: refused for non-primary principals.
	PrimaryOnly
	// Neutral: no deployment dimension; unchanged.
	Neutral
)

func (c RouteClass) String() string {
	switch c {
	case DeploymentScoped:
		return "deployment-scoped"
	case PrimaryOnly:
		return "primary-only"
	case Neutral:
		return "neutral"
	}
	return "unclassified"
}

// RouteClassOf is the class of the route RegisterAPI mounted as pattern.
func RouteClassOf(pattern string) RouteClass { return routeClasses[pattern] }

// RouteClasses returns a copy of the table, pattern → class.
func RouteClasses() map[string]RouteClass {
	out := make(map[string]RouteClass, len(routeClasses))
	for p, c := range routeClasses {
		out[p] = c
	}
	return out
}

// primaryOnlyFor names the neutral routes that are primary-only for one kind
// of principal (Via): deciding a PR is, for instance principals (D127r), so a
// non-primary backend never merges into the work tree.
var primaryOnlyFor = map[string]string{
	"POST /code/pr/state": "instance",
}

// routeClasses is the table (09-fabric §6). Governance (users, orgs, sets,
// policy, grants, bindings, ownership, tile creation, lifecycle) and every
// admin API are primary-only, reads included: a non-primary principal never
// holds a governance capability (D127k). A person's own account, devices and
// sessions, the public sign-in routes and plain reads of workspace facts are
// neutral.
var routeClasses = map[string]RouteClass{
	// ---- the tile's self-scoped stores (09-fabric §6's rows) ----
	// dormant: stored under the deployment, in effect only while it is the
	// primary, or, for cron and bus, while its deliveries are on (D127h)
	"GET /cron/jobs":                   DeploymentScoped,
	"PUT /cron/jobs":                   DeploymentScoped,
	"DELETE /cron/jobs/{name}":         DeploymentScoped,
	"GET /bus/subscriptions":           DeploymentScoped,
	"PUT /bus/subscriptions":           DeploymentScoped,
	"DELETE /bus/subscriptions/{name}": DeploymentScoped,
	"PUT /iface-instances":             DeploymentScoped,
	"PUT /ingress-hosts":               DeploymentScoped,
	"GET /ingress-routes":              DeploymentScoped,
	"POST /notify":                     DeploymentScoped,
	"POST /notify/waiting":             DeploymentScoped, // a non-primary deployment tells nobody: listed as would-notify (D438)
	"POST /notify/resolve":             DeploymentScoped, // a non-primary deployment made no rows: answered suppressed (D347)
	// namespaced: the deployment's own (scope, name) data (08-data.md)
	"POST /bus/publish":      DeploymentScoped,
	"GET /kv/{rest...}":      DeploymentScoped,
	"PUT /kv/{rest...}":      DeploymentScoped,
	"DELETE /kv/{rest...}":   DeploymentScoped,
	"GET /blob/{rest...}":    DeploymentScoped,
	"PUT /blob/{rest...}":    DeploymentScoped,
	"DELETE /blob/{rest...}": DeploymentScoped,
	// per-deployment: a tile-keyed store that gains the deployment key
	"GET /vault/{rest...}":    DeploymentScoped,
	"PUT /vault/{rest...}":    DeploymentScoped,
	"DELETE /vault/{rest...}": DeploymentScoped,
	"GET /tile-report":        DeploymentScoped,
	"POST /tile-report":       DeploymentScoped,
	"POST /tile-changed":      DeploymentScoped, // a non-primary deployment's change names it, for its audience (D349)
	"GET /logs":               DeploymentScoped,
	"GET /tile-status":        DeploymentScoped,
	"GET /prefs":              DeploymentScoped,
	"GET /prefs/{key}":        DeploymentScoped,
	"PUT /prefs/{key}":        DeploymentScoped,
	"DELETE /prefs/{key}":     DeploymentScoped,
	"GET /frame-token":        DeploymentScoped,
	"POST /path-tickets":      DeploymentScoped,
	"GET /sandboxes":          DeploymentScoped,
	// a tile's hold and its build now (D344): judged as reload now
	// (MayBuildNow), refusing instance and frame principals of every
	// deployment; it builds what live reload follows
	"GET /tile-build":  DeploymentScoped,
	"POST /tile-build": DeploymentScoped,
	// a session's target (11-contract §7.4): the handler applies its gates
	"POST /term/sessions":              DeploymentScoped,
	"POST /term/sessions/{id}/restart": DeploymentScoped,

	// ---- the tile-sandbox runtime (D120): a manager's routes are keyed by
	// the caller's deployment (tilesbx keyOf): main's sandboxes, and 501 for
	// any other deployment until its own set exists (plans/
	// tile-sandbox-runtime.md §14). The policy is the admin's. ----
	"DELETE /sandboxes/{name}":                       DeploymentScoped,
	"/sandboxes/{name}/ports/{port}/{path...}":       DeploymentScoped,
	"DELETE /sandboxes/{name}/execs/{id}":            DeploymentScoped,
	"DELETE /sandboxes/{name}/snapshots/{sid}":       DeploymentScoped,
	"GET /sandboxes/{name}":                          DeploymentScoped,
	"GET /sandboxes/{name}/execs":                    DeploymentScoped,
	"GET /sandboxes/{name}/execs/{id}":               DeploymentScoped,
	"GET /sandboxes/{name}/execs/{id}/output":        DeploymentScoped,
	"GET /sandboxes/{name}/execs/{id}/tty":           DeploymentScoped,
	"GET /sandboxes/{name}/execs/{id}/stdio":         DeploymentScoped,
	"GET /sandboxes/{name}/files/content":            DeploymentScoped,
	"GET /sandboxes/{name}/files/list":               DeploymentScoped,
	"GET /sandboxes/{name}/files/stat":               DeploymentScoped,
	"GET /sandboxes/{name}/snapshots":                DeploymentScoped,
	"GET /sandboxes/{name}/tar":                      DeploymentScoped,
	"GET /sandboxes/{name}/tty":                      DeploymentScoped,
	"GET /sandboxes/policy":                          PrimaryOnly,
	"GET /sandboxes/runtime":                         DeploymentScoped,
	"PATCH /sandboxes/{name}":                        DeploymentScoped,
	"POST /sandboxes":                                DeploymentScoped,
	"POST /sandboxes/copy":                           DeploymentScoped,
	"POST /sandboxes/{name}/execs":                   DeploymentScoped,
	"POST /sandboxes/{name}/execs/{id}/resize":       DeploymentScoped,
	"POST /sandboxes/{name}/execs/{id}/signal":       DeploymentScoped,
	"POST /sandboxes/{name}/execs/{id}/stdin":        DeploymentScoped,
	"POST /sandboxes/{name}/files/mkdir":             DeploymentScoped,
	"POST /sandboxes/{name}/files/move":              DeploymentScoped,
	"POST /sandboxes/{name}/files/remove":            DeploymentScoped,
	"POST /sandboxes/{name}/rebase":                  DeploymentScoped,
	"POST /sandboxes/{name}/reset":                   DeploymentScoped,
	"POST /sandboxes/{name}/run":                     DeploymentScoped,
	"POST /sandboxes/{name}/snapshots":               DeploymentScoped,
	"POST /sandboxes/{name}/snapshots/{sid}/restore": DeploymentScoped,
	"POST /sandboxes/{name}/start":                   DeploymentScoped,
	"POST /sandboxes/{name}/stop":                    DeploymentScoped,
	"PUT /sandboxes/{name}/files/content":            DeploymentScoped,
	"PUT /sandboxes/{name}/tar":                      DeploymentScoped,
	"PUT /sandboxes/policy":                          PrimaryOnly,

	// ---- the deployments API (11-contract §1): its handlers apply §0.5's
	// gates, refusing instance and frame principals of every deployment ----
	"GET /deployments":                     DeploymentScoped,
	"GET /deployments/log":                 DeploymentScoped,
	"GET /deployments/diff":                DeploymentScoped,
	"POST /deployments/live-reload/pause":  DeploymentScoped,
	"POST /deployments/live-reload/resume": DeploymentScoped,
	"POST /deployments/live-reload/now":    DeploymentScoped,
	"POST /deployments/live-reload/attach": DeploymentScoped,
	"POST /deployments/add":                DeploymentScoped,
	"POST /deployments/remove":             DeploymentScoped,
	"POST /deployments/deploy":             DeploymentScoped,
	"POST /deployments/promote":            DeploymentScoped,
	"POST /deployments/rollback":           DeploymentScoped,
	"POST /deployments/primary":            DeploymentScoped,
	"POST /deployments/protect":            DeploymentScoped,
	"POST /deployments/edge":               DeploymentScoped,
	"POST /deployments/deliveries":         DeploymentScoped,
	"POST /deployments/always-on":          DeploymentScoped,
	"POST /deployments/limits":             DeploymentScoped,
	"POST /deployments/seed":               DeploymentScoped,
	"POST /deployments/reset":              DeploymentScoped,
	"POST /deployments/vault-copy":         DeploymentScoped,
	"POST /deployments/backup":             DeploymentScoped,
	"GET /deployments/backups":             DeploymentScoped,
	"POST /deployments/restore":            DeploymentScoped,
	"POST /deployments/backup-schedule":    DeploymentScoped,
	"POST /deployments/run-now":            DeploymentScoped,
	"POST /deployments/purge":              DeploymentScoped, // a tile manager's act, judged by the plane
	"POST /deployments/branch":             DeploymentScoped,
	"GET /checkpoints/{rest...}":           Neutral, // the fetch remote: refused for instance and frame principals by its handler

	// sign-ins for imports (D296): a person's, from the primary
	"GET /imports/signins":               PrimaryOnly,
	"POST /imports/signins":              PrimaryOnly,
	"DELETE /imports/signins/{id}":       PrimaryOnly,
	"POST /imports/signins/{id}/hostkey": PrimaryOnly,

	// ---- code: the work tree has no deployment dimension; another tile's
	// code is reached through the edge policy ----
	"GET /code/tree":                  Neutral,
	"GET /code/file":                  Neutral,
	"PUT /code/file":                  PrimaryOnly, // a person's edit (D285): no tile credential writes code here
	"GET /git/log":                    Neutral,
	"GET /git/diff":                   Neutral,
	"GET /git/activity":               Neutral,
	"GET /git/remote-info":            Neutral,
	"GET /imports/resolve":            PrimaryOnly, // imported tiles (D288): made and listed from the primary, as every creation
	"GET /imports":                    PrimaryOnly,
	"POST /code/prs":                  Neutral,
	"GET /code/prs":                   Neutral,
	"GET /code/prs/summary":           Neutral,
	"GET /code/pr":                    Neutral,
	"GET /code/pr/series":             Neutral,
	"POST /code/pr/comment":           Neutral,
	"POST /code/pr/state":             Neutral, // primary-only for instance principals (primaryOnlyFor)
	"GET /templates":                  Neutral,
	"GET /templates/updates":          Neutral,
	"GET /templates/{repo}/{rest...}": Neutral,
	"GET /builtins":                   Neutral,
	"GET /builtins/updates":           Neutral,

	// ---- tile creation and a tile's life ----
	"POST /create":           PrimaryOnly,
	"POST /clone":            PrimaryOnly,
	"POST /git/import":       PrimaryOnly,
	"POST /imports/attach":   PrimaryOnly, // a tile manager's own session, never a tile's credential (D292)
	"POST /imports":          PrimaryOnly,
	"POST /imports/check":    PrimaryOnly, // an imported tile's acts (D289): a person's, from the primary
	"POST /imports/update":   PrimaryOnly,
	"POST /imports/fetch":    PrimaryOnly,
	"POST /imports/settings": PrimaryOnly,
	"POST /imports/detach":   PrimaryOnly,
	"POST /imports/moved":    PrimaryOnly, // Follow it there, or stay (the review of 2026-12-07)
	"POST /templates/new":    PrimaryOnly,
	"POST /builtins/import":  PrimaryOnly,
	"POST /builtins/update":  PrimaryOnly,
	"POST /lifecycle":        PrimaryOnly,
	// deleting a tile (D351): a person's own act, never a tile's credential
	"GET /tiles/delete-preview":                PrimaryOnly,
	"POST /tiles/delete":                       PrimaryOnly,
	"GET /tiles/deleted":                       PrimaryOnly,
	"GET /tiles/deleted/{id}":                  PrimaryOnly,
	"POST /tiles/deleted/{id}/restore":         PrimaryOnly,
	"POST /tiles/deleted/{id}/wipe":            PrimaryOnly, // D352
	"POST /tiles/deleted/{id}/postpone":        PrimaryOnly,
	"POST /tiles/deleted/{id}/archive":         PrimaryOnly,
	"GET /tiles/deleted/{id}/archive/{ticket}": PrimaryOnly,
	"POST /partitions/mode":                    PrimaryOnly, // a tile manager's keep/switch, a person's act (plans/partitions/01 §2.5)

	// ---- grants, bindings, ownership and access ----
	"GET /grants":                   Neutral,
	"POST /grants":                  PrimaryOnly,
	"DELETE /grants":                PrimaryOnly,
	"GET /bindings":                 Neutral,
	"POST /bindings":                PrimaryOnly,
	"DELETE /bindings":              PrimaryOnly,
	"GET /partitions/binds":         Neutral,     // a person's own, or every one for admins; the handler refuses tile code (plans/partitions/05 §3)
	"POST /partitions/binds":        PrimaryOnly, // a person's own act (PersonOnly)
	"DELETE /partitions/binds":      PrimaryOnly, // the person, or an admin
	"GET /owner":                    Neutral,
	"GET /owner/preview":            PrimaryOnly,
	"POST /owner":                   PrimaryOnly,
	"GET /access":                   PrimaryOnly,
	"GET /access/{user}":            Neutral, // a person's level on the calling tile: the tile's, as X-XBin-User-Level
	"PUT /access":                   PrimaryOnly,
	"GET /access-matrix":            PrimaryOnly,
	"GET /access-requests":          Neutral,
	"POST /access-requests":         Neutral,
	"POST /access-requests/approve": PrimaryOnly,
	"DELETE /access-requests":       Neutral,

	// ---- users, orgs, sets, policy ----
	"GET /users":                        PrimaryOnly,
	"POST /users":                       PrimaryOnly,
	"PATCH /users/{id}":                 PrimaryOnly,
	"POST /users/{id}/invite":           PrimaryOnly,
	"DELETE /users/{id}":                PrimaryOnly,
	"DELETE /users/{id}/sessions":       PrimaryOnly,
	"GET /users/{id}/devices":           PrimaryOnly,
	"GET /devices/limits":               PrimaryOnly,
	"PUT /devices/limits":               PrimaryOnly,
	"GET /sessions":                     PrimaryOnly,
	"GET /users-directory":              PrimaryOnly,
	"GET /auth-settings":                PrimaryOnly,
	"PATCH /auth-settings":              PrimaryOnly,
	"POST /auth-settings/sso/test":      PrimaryOnly,
	"GET /orgs":                         PrimaryOnly,
	"POST /orgs":                        PrimaryOnly,
	"PATCH /orgs/{org}":                 PrimaryOnly,
	"DELETE /orgs/{org}":                PrimaryOnly,
	"PUT /orgs/{org}/members/{user}":    PrimaryOnly,
	"DELETE /orgs/{org}/members/{user}": PrimaryOnly,
	"PUT /orgs/{org}/sso-groups":        PrimaryOnly,
	"GET /orgs/{org}/policy":            PrimaryOnly,
	"PUT /orgs/{org}/policy":            PrimaryOnly,
	"GET /policy":                       PrimaryOnly,
	"PUT /policy":                       PrimaryOnly,
	"GET /defaults":                     PrimaryOnly,
	"PUT /defaults":                     PrimaryOnly,
	"GET /net-sets":                     PrimaryOnly,
	"PUT /net-sets/{name}":              PrimaryOnly,
	"DELETE /net-sets/{name}":           PrimaryOnly,
	"GET /permission-sets":              PrimaryOnly,
	"PUT /permission-sets/{name}":       PrimaryOnly,
	"DELETE /permission-sets/{name}":    PrimaryOnly,
	"GET /screens":                      Neutral,
	"PUT /screens/default":              PrimaryOnly,
	"PUT /screens/org":                  PrimaryOnly,
	"DELETE /screens/org":               PrimaryOnly,
	"PUT /screens/folders":              PrimaryOnly,

	// ---- admin APIs: the workspace's operator ----
	"POST /backup":                             PrimaryOnly,
	"GET /backups":                             PrimaryOnly,
	"POST /restore":                            PrimaryOnly,
	"GET /backup-schedule":                     PrimaryOnly,
	"POST /backup-schedule":                    PrimaryOnly,
	"DELETE /backup-schedule":                  PrimaryOnly,
	"GET /backup-keys":                         PrimaryOnly,
	"POST /backup-keys/export":                 PrimaryOnly,
	"POST /backup-keys/import":                 PrimaryOnly,
	"POST /backup/erase":                       PrimaryOnly,
	"GET /partitions/backups":                  PrimaryOnly, // a person's partition's archives: the person or an admin (plans/partitions/11 §4)
	"POST /partitions/restore":                 PrimaryOnly, // … restored into their partition: a person's act, never tile code
	"GET /vault-status":                        PrimaryOnly,
	"POST /vault-unseal":                       PrimaryOnly,
	"POST /vault-seal":                         PrimaryOnly,
	"POST /vault-rekey":                        PrimaryOnly,
	"GET /vaults":                              PrimaryOnly,
	"GET /resources":                           PrimaryOnly,
	"GET /auth-overview":                       PrimaryOnly,
	"GET /sealed":                              PrimaryOnly, // the admins' read of sealed components (D227)
	"GET /backends":                            PrimaryOnly,
	"GET /runtime":                             PrimaryOnly,
	"GET /capacity":                            PrimaryOnly,
	"GET /tiles/runtime":                       PrimaryOnly, // read by people only (D384)
	"GET /tiles/runtime/peers":                 PrimaryOnly, // read by people only (D385)
	"GET /tiles/runtime/procs":                 PrimaryOnly, // a person's alone (D387): no tile credential reads or acts on it
	"POST /tiles/runtime/kill":                 PrimaryOnly,
	"POST /tiles/runtime/backend":              PrimaryOnly,
	"GET /ingress":                             PrimaryOnly,
	"GET /gpus":                                PrimaryOnly,
	"GET /go-build-versions":                   PrimaryOnly,
	"POST /go-build-versions/check":            PrimaryOnly,
	"POST /go-build-versions/dismiss":          PrimaryOnly,
	"POST /unreadable-files/dismiss":           PrimaryOnly,
	"GET /kernel-use":                          PrimaryOnly, // what a tile's backends use that the next release refuses: people's, and the tile's own terminal's
	"POST /kernel-use/dismiss":                 PrimaryOnly,
	"PUT /vm/policy":                           PrimaryOnly,
	"POST /auth-rotate-token":                  PrimaryOnly,
	"POST /impersonate":                        PrimaryOnly,
	"POST /preview":                            PrimaryOnly, // a preview shows what people see: the primary (D234)
	"POST /impersonate/stop":                   PrimaryOnly,
	"PUT /native-runtime":                      PrimaryOnly,
	"PUT /chrome":                              PrimaryOnly,
	"PUT /agent-levels":                        PrimaryOnly,
	"PUT /branding":                            PrimaryOnly,
	"PUT /workspace-policies":                  PrimaryOnly,
	"POST /partitions/limits":                  PrimaryOnly, // admins and tile managers judged in the handler; never tile code (06 §6)
	"POST /limits":                             PrimaryOnly, // tile limits (D203): a person's decision; never tile code
	"DELETE /limits":                           PrimaryOnly,
	"POST /limits/dismiss":                     PrimaryOnly,
	"GET /tile-names":                          PrimaryOnly, // the storage-name table (registry tilenames.go): an admin's, never tile code
	"POST /tile-names/assign":                  PrimaryOnly,
	"POST /tile-names/release":                 PrimaryOnly,
	"PUT /orgs/{org}/limits":                   PrimaryOnly,
	"GET /limits/sessions":                     PrimaryOnly, // the session limits (D320): people's, never tile code
	"GET /limits/sessions/mine":                PrimaryOnly,
	"PUT /limits/sessions":                     PrimaryOnly,
	"PUT /limits/sessions/people/{user}":       PrimaryOnly,
	"GET /agents/policy":                       PrimaryOnly, // org constraints on agents (D229): people's and admins', never tile code
	"PUT /agents/policy":                       PrimaryOnly,
	"PUT /orgs/{org}/agents":                   PrimaryOnly,
	"PUT /orgs/{org}/agents/pin":               PrimaryOnly,
	"GET /agents/connection":                   PrimaryOnly,
	"GET /agent/prefs":                         PrimaryOnly, // a person's agent preferences (D229)
	"PUT /agent/prefs":                         PrimaryOnly,
	"DELETE /agent/requests":                   PrimaryOnly,
	"GET /agent/signins":                       PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"POST /agent/signins":                      PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"PUT /agent/signins/{id}":                  PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"DELETE /agent/signins/{id}":               PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"DELETE /agent/signins/notice":             PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"GET /agent/signins/uses":                  PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"GET /agent/usage":                         PrimaryOnly, // a person's coding agents' account and plan usage (D360): never tile code
	"POST /agent/signins/guided":               PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"POST /agent/signins/guided/{flow}":        PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"DELETE /agent/signins/guided/{flow}":      PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"GET /agent/signins/people":                PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"DELETE /agent/signins/people/{user}/{id}": PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"PUT /agent/signins/policy":                PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"POST /agent/signins/trust":                PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"DELETE /agent/signins/trust/{id}":         PrimaryOnly, // saved coding-agent sign-ins (D230): people's and admins', never tile code
	"DELETE /agent/signins/homes/{id}":         PrimaryOnly, // a person's fresh homes (D245, D255): the person's, never tile code
	"GET /agent/signins/home":                  PrimaryOnly, // which home on a tile (D255): the person's, never tile code
	"PUT /agent/signins/home":                  PrimaryOnly, // the person's answer (D255), never tile code
	"PUT /workspace-settings":                  PrimaryOnly,
	"GET /push/config":                         PrimaryOnly,
	"PUT /push/config":                         PrimaryOnly,
	"GET /app-tunnel":                          PrimaryOnly,
	"PUT /app-tunnel":                          PrimaryOnly,
	"POST /app-tunnel/relay-tokens":            PrimaryOnly,
	"POST /app-tunnel/test":                    PrimaryOnly,
	"GET /llm/config":                          PrimaryOnly, // the LLM connector's settings, usage and quotas (D226)
	"PUT /llm/config":                          PrimaryOnly,
	"PUT /llm/upstreams/{name}":                PrimaryOnly,
	"DELETE /llm/upstreams/{name}":             PrimaryOnly,
	"POST /llm/upstreams/{name}/test":          PrimaryOnly,
	"POST /llm/upstreams/{name}/replay-reset":  PrimaryOnly,
	"GET /llm/usage":                           PrimaryOnly,
	"GET /llm/quotas":                          PrimaryOnly,
	"PUT /llm/quotas":                          PrimaryOnly,
	"POST /llm/setup/dismiss":                  PrimaryOnly,
	"GET /agent/harnesses":                     PrimaryOnly, // the coding agents' managed versions (D339)
	"POST /agent/harnesses/check":              PrimaryOnly,
	"POST /agent/harnesses/{id}/update":        PrimaryOnly,
	"POST /agent/harnesses/{id}/use":           PrimaryOnly,
	"POST /agent/harnesses/alert/dismiss":      PrimaryOnly,
	"GET /agent/jobs":                          Neutral, // scheduled tile-agent jobs (D346): a person's, by person and tile; the handlers judge every caller
	"POST /agent/jobs":                         Neutral,
	"GET /agent/jobs/{id}":                     Neutral,
	"PATCH /agent/jobs/{id}":                   Neutral,
	"DELETE /agent/jobs/{id}":                  Neutral,
	"POST /agent/jobs/{id}/on":                 Neutral,
	"POST /agent/jobs/{id}/off":                Neutral,
	"POST /agent/jobs/{id}/run":                Neutral,
	"DELETE /push/config":                      PrimaryOnly,
	"GET /push/devices":                        PrimaryOnly,
	"DELETE /push/devices/{user}":              PrimaryOnly,
	"DELETE /push/devices/{user}/{deviceId}":   PrimaryOnly,

	// ---- reads of workspace facts ----
	"GET /preview":              Neutral, // availability and limits (D234)
	"GET /whoami":               Neutral, // gains deployment for a bound element principal (11-contract §7.7)
	"GET /docs/search":          Neutral,
	"GET /docs/page":            Neutral,
	"GET /status":               Neutral,
	"GET /components":           Neutral, // the primary summary only (11-contract §8)
	"GET /components/{path...}": Neutral,
	"GET /tile-assets":          Neutral,
	"GET /tile-icon":            Neutral, // the primary's icon, the same for every caller who sees the tile (D368)
	"GET /tile-icon/check":      Neutral,
	"GET /openapi.json":         Neutral,
	"GET /alerts":               Neutral,
	"GET /limits":               Neutral, // a tile credential reads its own row (D203)
	"GET /vm":                   Neutral,
	"GET /homes":                Neutral, // people's homes: no tile, no deployment (D254)
	"GET /term-net":             Neutral,
	"GET /native-runtime":       Neutral,
	"GET /native/packs":         Neutral, // each tile answered as its /c/ plane answers the caller (D349)
	"GET /chrome":               Neutral,
	"GET /agent-levels":         Neutral,
	"GET /branding":             Neutral,
	"GET /workspace-policies":   Neutral, // people and admins; the handler refuses tile code (PD-55)
	"GET /workspace-settings":   Neutral,

	// ---- a person's own sign-in, account, devices and sessions ----
	"POST /login":                        Neutral,
	"GET /login/methods":                 Neutral,
	"POST /invite/check":                 Neutral,
	"POST /invite/redeem":                Neutral,
	"POST /devices/enroll":               Neutral,
	"POST /devices/enroll-code":          Neutral,
	"POST /web-ticket":                   Neutral,
	"POST /account/password":             Neutral,
	"GET /first-run":                     Neutral,
	"POST /first-run/session":            Neutral,
	"POST /first-run/demo":               Neutral,
	"GET /devices":                       Neutral,
	"DELETE /devices/{id}":               Neutral,
	"GET /devices/pairing/{id}":          Neutral,
	"POST /devices/pairing/{id}/confirm": Neutral,
	"POST /devices/{id}/tunnel":          Neutral,
	"GET /app-tunnel/client":             Neutral,
	// the LLM connector's calls (D226): the tile's binding admits them, whichever deployment calls
	"POST /llm/v1/chat/completions":                        Neutral,
	"POST /llm/v1/responses":                               Neutral,
	"GET /llm/v1/models":                                   Neutral,
	"GET /llm/preferred":                                   Neutral,
	"GET /llm":                                             Neutral,
	"POST /devices/push":                                   Neutral,
	"GET /devices/push":                                    Neutral,
	"DELETE /devices/push/{deviceId}":                      Neutral,
	"POST /devices/push/activities":                        Neutral,
	"DELETE /devices/push/{deviceId}/activities/{session}": Neutral,
	"GET /push/prefs":                                      Neutral,
	"PUT /push/prefs":                                      Neutral,
	"GET /notifications":                                   Neutral,
	"GET /notifications/counts":                            Neutral,
	"POST /notifications/read":                             Neutral,
	"POST /notifications/dismiss":                          Neutral,
	"POST /notifications/restore":                          Neutral,
	"POST /notifications/{id}/read":                        Neutral,
	"POST /notifications/{id}/act":                         Neutral,
	"GET /notifications/{id}/picture":                      Neutral,
	"GET /push/picture/{token}":                            Neutral, // anyone's: its token is its credential (D438)
	"GET /notifications/prefs":                             Neutral,
	"PUT /notifications/prefs":                             Neutral,
	"POST /push/test":                                      Neutral,
	"GET /push/status":                                     Neutral,
	"GET /term/sessions":                                   Neutral,
	"GET /term/sessions/tiles":                             Neutral, // a person's alone
	"PATCH /term/sessions/{id}":                            Neutral,
	"GET /term/sessions/{id}":                              Neutral,
	"DELETE /term/sessions/{id}":                           Neutral,
	"POST /term/sessions/{id}/prompt":                      Neutral,
	"POST /term/sessions/{id}/queue":                       Neutral,
	"DELETE /term/sessions/{id}/queue":                     Neutral,
	"DELETE /term/sessions/{id}/restart":                   Neutral,
	"DELETE /term/sessions/{id}/queue/{qid}":               Neutral,
	"POST /term/sessions/{id}/cancel":                      Neutral,
	"POST /term/sessions/{id}/permissions/{pid}":           Neutral,
	"POST /term/sessions/{id}/elicitations/{eid}":          Neutral,
	"POST /term/sessions/{id}/signin/device":               PrimaryOnly, // a session's device-code sign-in: its person's alone
	"GET /term/sessions/{id}/signin/device":                PrimaryOnly,
	"DELETE /term/sessions/{id}/signin/device":             PrimaryOnly,
	"POST /term/sessions/{id}/options":                     Neutral,
	"GET /term/sessions/{id}/events":                       Neutral,
	"GET /term/sessions/{id}/image":                        Neutral,
	"GET /term/sessions/{id}/log":                          Neutral,
	"GET /term/sessions/{id}/diff":                         Neutral,
	"GET /agent/providers":                                 Neutral,
	"GET /agent/history":                                   Neutral,
	"GET /agent/history/{id}/events":                       Neutral,
	"GET /agent/history/{id}/image":                        Neutral,
	"GET /term/sessions/{id}/trace/{read}":                 Neutral,
	"GET /term/sessions/{id}/trace/call/{n}":               Neutral,
	"GET /term/sessions/{id}/trace/body/{n}":               Neutral,
	"GET /term/sessions/{id}/trace/analyses/{aid}":         Neutral,
	"POST /term/sessions/{id}/trace/analyses":              Neutral,
	"POST /term/sessions/{id}/trace/analyses/{aid}/stop":   Neutral,
	"GET /agent/history/{id}/trace/{read}":                 Neutral,
	"GET /agent/history/{id}/trace/call/{n}":               Neutral,
	"GET /agent/history/{id}/trace/body/{n}":               Neutral,
	"GET /agent/history/{id}/trace/analyses/{aid}":         Neutral,
	"POST /agent/history/{id}/trace/analyses":              Neutral,
	"POST /agent/history/{id}/trace/analyses/{aid}/stop":   Neutral,
	"DELETE /agent/history/{id}":                           Neutral,

	// ---- cross-tile partition edges (plans/partitions 05 §2, 06 §6.1): a
	// person's own consents and ledger — people are bound to no deployment,
	// and the handlers refuse every tile credential — and the admin's view
	// of the edges ----
	"GET /partitions/consents":    PrimaryOnly,
	"POST /partitions/consents":   PrimaryOnly,
	"DELETE /partitions/consents": PrimaryOnly,
	"GET /partitions/ledger":      PrimaryOnly,
	"GET /partitions/edges":       PrimaryOnly,

	// ---- partitions' operations (plans/partitions 06 §5-§9): the listing is
	// a read of workspace facts (tile code gets the tile-level fields only);
	// the acts are a person's, never a tile credential's ----
	"GET /partitions":                     Neutral,
	"POST /partitions/stop":               PrimaryOnly,
	"POST /partitions/reset":              PrimaryOnly,
	"POST /partitions/purge":              PrimaryOnly,
	"POST /partitions/share-log":          PrimaryOnly,
	"DELETE /partitions/share-log":        PrimaryOnly,
	"POST /partitions/credential-confirm": PrimaryOnly,
	"POST /partitions/reviewed":           PrimaryOnly,

	// ---- partition mail (plans/partitions 04 §3): people's partitions run
	// on the primary only, and so does its mail ----
	"POST /partitions/mail":     PrimaryOnly,
	"GET /partitions/mail":      PrimaryOnly,
	"POST /partitions/mail/ack": PrimaryOnly,

	// ---- a bound tile's LLM keys for the harnesses it runs (D226): the
	// binding admits them, whichever deployment asks ----
	"POST /llm/keys":            Neutral,
	"DELETE /llm/keys/{id}":     Neutral,
	"POST /llm/keys/{id}/renew": Neutral,
	"DELETE /llm/keys":          Neutral,

	// ---- delegation (D228, delegateapi.go): primary-only. Its callers are
	// people, a sealed holder's page and the delegate gate; a sealed
	// component has no deployments, and no tile credential bound to a
	// non-primary deployment has any business with a person's approvals ----
	"GET /delegate/state":                     PrimaryOnly,
	"POST /delegate/sessions":                 PrimaryOnly,
	"GET /delegate/sessions/{id}":             PrimaryOnly,
	"PATCH /delegate/sessions/{id}":           PrimaryOnly,
	"DELETE /delegate/sessions/{id}":          PrimaryOnly,
	"GET /delegate/sessions/{id}/connection":  PrimaryOnly,
	"GET /delegate/map":                       PrimaryOnly,
	"GET /delegate/tile":                      PrimaryOnly,
	"GET /delegate/updates":                   PrimaryOnly,
	"GET /delegate/term-sessions":             PrimaryOnly,
	"POST /delegate/term-sessions/end":        PrimaryOnly,
	"POST /delegate/term-sessions/{id}/nudge": PrimaryOnly,
	"POST /delegate/accounts/lookup":          PrimaryOnly,
	"POST /delegate/web/fetch":                PrimaryOnly,
	"POST /delegate/mcp/call":                 PrimaryOnly,
	"GET /delegate/mcp/servers":               PrimaryOnly,
	"POST /delegate/mcp/tools":                PrimaryOnly,
	"POST /delegate/mcp/test":                 PrimaryOnly,
	"GET /delegate/start-defaults":            PrimaryOnly,
	"POST /delegate/sessions/{id}/allows":     PrimaryOnly,
	"POST /delegate/sessions/{id}/taint":      PrimaryOnly,
	"PUT /delegate/state":                     PrimaryOnly,
	"GET /delegate/workspace":                 PrimaryOnly,
	"PUT /delegate/workspace":                 PrimaryOnly,
	"POST /delegate/page/dismiss":             PrimaryOnly,
	"POST /notifications/page/dismiss":        PrimaryOnly, // the person, or the shell they drive (D347)
	"GET /delegate/audit":                     PrimaryOnly,
	"POST /delegate/requests":                 PrimaryOnly,
	"GET /delegate/requests":                  PrimaryOnly,
	"GET /delegate/requests/{id}":             PrimaryOnly,
	"POST /delegate/requests/{id}/approve":    PrimaryOnly,
	"POST /delegate/requests/{id}/deny":       PrimaryOnly,
	"POST /delegate/requests/{id}/retry":      PrimaryOnly,
	"DELETE /delegate/requests/{id}":          PrimaryOnly,
	"POST /delegate/announce":                 PrimaryOnly, // what the agent's turn filed, announced at its end (D383)
	"GET /delegate/approvals":                 PrimaryOnly,
	"POST /delegate/approvals":                PrimaryOnly,
	"DELETE /delegate/approvals/{id}":         PrimaryOnly,
	"POST /delegate/changesets":               PrimaryOnly,
	"POST /delegate/plans":                    PrimaryOnly,
	"POST /delegate/changesets/{id}/ask":      PrimaryOnly,
	"GET /delegate/changesets":                PrimaryOnly,
	"GET /delegate/changesets/{id}":           PrimaryOnly,
	"DELETE /delegate/changesets/{id}":        PrimaryOnly,
	"POST /delegate/changesets/{id}/approve":  PrimaryOnly,
	"POST /delegate/changesets/{id}/reject":   PrimaryOnly,
	"POST /delegate/changesets/{id}/undo":     PrimaryOnly,

	// the person's pick of a provider (D280)
	"GET /delegate/changesets/{id}/choices":   PrimaryOnly,
	"POST /delegate/changesets/{id}/describe": PrimaryOnly,
}

// classGate applies D127r to one /api/xbin request, r2 as the API mux sees it.
// dep names the caller's bound deployment when that isn't main, for the
// audit line, and "" otherwise; deny, when set, answers in the handler's
// place. Only a tile principal (an instance, frame or terminal credential)
// bound elsewhere than its tile's primary, or bound to nothing (a removed
// deployment, a session following a protected primary; 11-contract §7.1),
// asks the table.
func (s *Server) classGate(r2 *http.Request) (dep string, deny http.HandlerFunc) {
	p := auth.PrincipalOf(r2)
	if p.Component == "" || (p.Via != "instance" && p.Via != "frame" && p.Via != "terminal") || s.apiMux == nil {
		return "", nil
	}
	tile := s.credentialTile(p) // an xbin.window sub-path binds as its tile
	bound, err := s.boundDeployment(p, tile)
	if err == nil && bound != util.MainDeployment {
		dep = bound
	}
	if err == nil && bound == s.primaryOf(tile) {
		return dep, nil
	}
	_, pattern := s.apiMux.Handler(r2)
	if pattern == "" {
		return dep, nil // no route: the mux answers 404 or 405 and runs nothing
	}
	class := routeClasses[pattern]
	switch {
	case class == DeploymentScoped, class == Neutral && primaryOnlyFor[pattern] != p.Via:
		return dep, nil // the handler decides, on the caller's deployment
	case err != nil && errors.Is(err, util.ErrNoDeployment):
		return dep, refusal(http.StatusNotFound, err.Error())
	case err != nil:
		return dep, refusal(http.StatusForbidden, err.Error())
	case class == Unclassified:
		return dep, refusal(http.StatusForbidden,
			"this route isn't available to a non-primary deployment's credentials yet ("+bound+")")
	case class == Neutral:
		return dep, refusal(http.StatusForbidden,
			"deciding a PR is the primary's act: a non-primary deployment's backend can't do it ("+bound+")")
	}
	return dep, refusal(http.StatusForbidden,
		"this route is the primary's alone: a non-primary deployment's credentials can't use it ("+bound+")")
}

// refusal answers a class refusal with the API's error shape: /docs/auth.md
// for a 403, /docs/protocol.md otherwise (11-contract §1.14).
func refusal(status int, msg string) http.HandlerFunc {
	docs := "/docs/protocol.md"
	if status == http.StatusForbidden {
		docs = "/docs/auth.md"
	}
	return func(w http.ResponseWriter, _ *http.Request) { WriteError(w, status, msg, docs) }
}
