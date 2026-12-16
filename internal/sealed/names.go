package sealed

// WorkspaceAgent is the name of the workspace agent's row: people's
// workspace agent is the sealed component xbin/wsagent (D231, D227). The
// name stands in every build — xbin Agent's program is that row's build
// (D342, boot's xbinagent.go) — though only the release's table has the
// row: an xbind built with -tags sealedfixture ships no workspace agent,
// and so no xbin Agent of its own.
const WorkspaceAgent = "wsagent"
