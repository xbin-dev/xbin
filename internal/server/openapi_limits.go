package server

// openapi_limits.go — the tile resource limits routes (D203,
// docs/protocol.md §Tile limits). endpoints() appends them.

const limitsTag = "Limits"

func limitsEndpoints() []ep {
	const person = "a person's own session, app or device, the root token, the shell's frame (its driver), or the admin console driven by a workspace admin; never a tile's backend, frame, terminal or agent"
	kind := str("memMiB | diskGiB | vmMemMiB | vmVCPUs | sbxMemMiB | sbxVCPUs | sbxDiskGiB (or the bx alias: memory, disk, vm-memory, …)")
	target := []oapi{queryParam("tile", "the tile (diskGiB: one that roots its scope)", false),
		queryParam("scope", "diskGiB: the scope (its path or data key; workspace = the workspace scope)", false), queryParam("kind", "the kind", true)}
	return []ep{
		{"GET", "/limits", limitsTag, "Tiles' resource limits", "any caller; what it lists depends on who asks",
			"Every value an integer in its kind's unit (MiB, GiB, vCPUs). No query: {tiles: [Row], defaults, enforced, orgCeilings, canSetCeilings} — rows for every tile a workspace admin sees, an org admin's org's, a person's own or managed tiles, a tile credential's own. " +
				"Row: {tile, scope, scopeKey, rootsScope, org?, limits: {<kind>: {effective, default, max, enforced, ask?, covered?, pending?, set?, approved?, dormant?, usage?, applied?, appliesAt?, hit?, note?, approvers, canDecide?, canRevert?, choices?}}} — only kinds that apply to the tile, or that its manifest asks (note: why the ask is ignored). " +
				"tile=: {tile: Row, capacity?: {<kind>: {kind, max, total, free, reserve, promised}}} (capacity and choices: approvers only; readers and the tile's own credentials read the row). " +
				"pending=1: {pending: [{tile, scope?, kind, unit, why: ask|cap, ask?, hit?, effective, approvable, mine, approvers}]} — what the viewer may approve or manages. A shell frame reads as its driver.",
			[]oapi{queryParam("tile", "one tile's row", false), queryParam("pending", "1: what waits for the caller", false)}, nil,
			"{tiles, defaults, enforced, orgCeilings, canSetCeilings} | {tile, capacity?} | {pending}"},
		{"POST", "/limits", limitsTag, "Approve, raise or set a tile's limit", person + ": a workspace admin, or an admin of the owning org up to the org's ceiling",
			"source: manifest-ask (approve the manifest's ask, up to what it asks: applies while it asks), raise or admin-set (holds whatever the manifest says). value above the default (400 otherwise: DELETE goes back to it) and at most the maximum (400). " +
				"403: not an approver, above the org's ceiling, force by a non-workspace-admin. 409: doesn't fit the workspace (why), unless force by a workspace admin — fit is checked under the store's lock. 500: data/tile-limits.json can't be read (never overwritten). " +
				"The decision clears the kind's hit; memory applies live (a lower value at the next start), disk at once, VM sizes at the next start (restart: now). Audited; publishes a limits event.",
			nil, jsonBody("the decision", oapi{"tile": str("the tile"), "scope": str("diskGiB: the scope, instead of its root tile"), "kind": kind, "value": integer(),
				"source": str("manifest-ask | raise | admin-set"), "restart": boolean(), "force": boolean()}, "kind", "value", "source"), "{tile: Row}"},
		{"DELETE", "/limits", limitsTag, "Put a tile's limit back to its default", person + ": the tile's managers (its user-owner, the owning org's admins) or a workspace admin",
			"Both decisions on the kind go; a manifest ask still standing is pending again. Audited.", target, nil, "{tile: Row}"},
		{"POST", "/limits/dismiss", limitsTag, "Dismiss a tile's cap hit for everyone", person + ": an approver of the kind",
			"The sticky at-cap alert (an OOM kill, a full quota, a sandbox refused) goes for everyone; the next hit shows again. An alert's dismiss names this route. 204.", target, nil, "204"},
		{"GET", "/limits/sessions", limitsTag, "Open sessions per person: the limits and the use", "a person; a tile's own credentials 403",
			"Terminals and agent sessions are one pool (D320). {defaults: {perPerson: 32, total: 64}, bounds: {min: 1, max: 1024}, canSetWorkspace, unreadable?, workspace? (workspace admins), orgs: [Scope] (every org to a workspace admin, the orgs an org admin admins), mine: Mine}. " +
				"Scope: {scope: workspace|org, org?, name?, perPerson: Limit + {open: the most one person has open now in the scope}, total? (workspace: Limit + {open: every session now}), people: [{user (\"\" the root token), name?, open, limit: Limit, workspace? (an org's rows: their workspace limit), gone?}], candidates?, canSet}. " +
				"Limit: {value (0: an org that sets none), source: default|own|org, set? (a default a governor set), by?, at?}. unreadable: data/session-limits.json can't be read — xbin's defaults apply.",
			nil, nil, "{defaults, bounds, canSetWorkspace, workspace?, orgs, mine, unreadable?}"},
		{"GET", "/limits/sessions/mine", limitsTag, "Your open sessions and the limits on them", "a person; a tile's own credentials 403",
			"{user, open, limit: Limit, total: Limit + {open}, orgs: [{org, name?, open, limit}] (the orgs whose limit applies to you on their tiles), tile?: {tile, org?, refusal?, cap?}}. tile=: what a new session on that tile (or a directory in it) would meet now — refusal: the words it would be refused with, cap: person|org|total.",
			[]oapi{queryParam("tile", "a tile (or a directory in one): what a new session there would meet", false)}, nil, "Mine"},
		{"PUT", "/limits/sessions", limitsTag, "Set a scope's session limits", person + ": a workspace admin (the workspace, every org), an admin of the org (its own); never a workspace agent",
			"{org?, perPerson?: n|null, total?: n|null}: without org the workspace's — perPerson (each person's default, 32 when unset) and total (every session together, 64 when unset); with org that org's perPerson (each person on its tiles; none when unset). n: a whole number 1–1024; null goes back to the default (an org's: none). A lower limit never ends a session: it refuses new ones until fewer are open. " +
				"400: bad value, total with org, nothing named; 403: not a governor of the scope; 404: no such org; 500: data/session-limits.json can't be read (never overwritten). Audited (old → new); publishes a limits event.",
			nil, jsonBody("the settings", oapi{"org": str("an org id; absent: the workspace"), "perPerson": integer(), "total": integer()}), "as GET /limits/sessions"},
		{"PUT", "/limits/sessions/people/{user}", limitsTag, "Set a person's own session limit", person + ": a workspace admin (the workspace, every org), an admin of the org (its own); never a workspace agent",
			"{org?, limit: n|null}: the person's own limit in the workspace (replaces the default for them), or with org on that org's tiles (replaces the org's for each person). null goes back to the default. Bound to the account: deleting it (or the org) drops the rule, and a later account of the same id inherits nothing. The root token is no account (404): the default applies to it. Audited; publishes a limits event.",
			[]oapi{pathParam("user", "account id")}, jsonBody("the limit", oapi{"org": str("an org id; absent: the workspace"), "limit": integer()}, "limit"), "as GET /limits/sessions"},
		{"PUT", "/orgs/{org}/limits", "Orgs", "Set an org's per-tile resource ceilings", "xbin:users",
			"{memMiB?: n|null, …}: the most an admin of the org may approve for one tile it owns, per kind (null or 0 removes a kind; a kind not named keeps its ceiling). A kind without one: the org's admins can't raise it. GET /orgs carries limits.",
			[]oapi{pathParam("org", "org id")}, jsonBody("the ceilings", oapi{"memMiB": integer(), "diskGiB": integer(), "vmMemMiB": integer(), "vmVCPUs": integer(),
				"sbxMemMiB": integer(), "sbxVCPUs": integer(), "sbxDiskGiB": integer()}), "{limits}"},
	}
}
