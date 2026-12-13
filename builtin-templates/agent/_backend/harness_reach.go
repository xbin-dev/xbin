package main

// harness_reach.go — a coding agent in a sandbox manager's box is told what
// the box bounds, in its own setting (sdk/acp reach.go, D312), and runs
// with its mode table as it is there.
//
//   - A box the manager isolates from its host in one of the contract's
//     words (vm, container, namespace, cloud-vm — not "other") owns its
//     /tmp and its home: those are named to the coding agent (opencode's
//     external_directory, Claude Code's working directories, Codex's
//     writable roots, Gemini CLI's include directories), so it doesn't ask
//     a person about them.
//   - A box the manager says is confined (the contract's optional
//     `confined`: everything it shows is its own, every mount read-only —
//     coding-sandbox says so of an xbind runtime box with no writable
//     mount) gets the rest: opencode asks about no directory, Claude Code
//     reads anywhere, and the mode table is the one the coding agent has
//     there (acp.Provider.Confined: Codex works in its full access, which
//     lifts only its own sandbox). A manager that doesn't say — an older
//     one, another substrate — is taken as not confined.
//
// Nothing for a box isolated as "other": the template can't tell what of
// its host such a box shows.

import "github.com/xbin-dev/xbin/sdk/acp"

// boxIsolation: the contract's words for what keeps a box from its host.
var boxIsolation = map[string]bool{"vm": true, "container": true, "namespace": true, "cloud-vm": true}

// inBox is prov as it runs in box: its mode table there.
func inBox(box *sbxSandbox, prov acp.Provider) acp.Provider {
	if box != nil && box.Confined && boxIsolation[box.Isolation] {
		return prov.Confined()
	}
	return prov
}

// harnessReach is what prov's adapter is started with in box (zero for a
// box the template can't vouch for).
func harnessReach(box *sbxSandbox, prov acp.Provider) acp.ReachSetup {
	if box == nil || !boxIsolation[box.Isolation] {
		return acp.ReachSetup{}
	}
	return prov.ReachSetup(acp.SandboxDirs{Tmp: "/tmp", Home: box.Home, Confined: box.Confined})
}
