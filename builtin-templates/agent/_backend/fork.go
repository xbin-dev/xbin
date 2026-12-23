// fork.go — a sub-agent that starts with its parent's whole conversation
// (D410, plans/agent-fanout.md §3).
package main

// forkOrigin is where a fork came from, and whose prompt it is rendered
// with: the system message and the tool list are the parent's, byte for
// byte, so that the provider's prompt cache holds. What the run may do is
// decided by its real place, never by this.
type forkOrigin struct {
	Run    int64  `json:"run"`              // the run it was forked from
	Parent int64  `json:"parent,omitempty"` // … that run's own parent,
	Depth  int    `json:"depth,omitempty"`  // … depth,
	Origin string `json:"origin,omitempty"` // … and origin
	Seq    int    `json:"seq"`              // the last message of the parent's it holds
	Call   string `json:"call,omitempty"`   // the tool call that made it
}
