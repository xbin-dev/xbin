package server

// severalapi.go — sessions on several tiles over HTTP (D441,
// internal/term/several.go, docs/protocol/agents.md).

// noDelegateTiles refuses `tiles` in a workspace agent's start: a card shows
// its person one tile, and every rule such a start is held to is asked of
// that one.
const noDelegateTiles = `the member "tiles" is not a workspace agent's to send: it starts a session on one tile, and its person starts one on several`
