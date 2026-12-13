package sbx

// class.go — what a running sandbox is for, in the three classes the admin
// console counts (D323): an app's, a person's session, or a sandbox an app
// made. Every Kind maps to one: the console's "active sandboxes" chart and
// its figures are these counts, so a row the registry lists is never left
// out of them.

// Class is what a running sandbox is for.
type Class string

const (
	// ClassApps is a tile's backend: any generation of any deployment, a
	// person's partition's instance included (Kind Backend).
	ClassApps Class = "apps"
	// ClassTerminals is a person's session: a shell (Kind Terminal) or a
	// coding agent's (Kind Agent) — the agent template's harness sessions
	// are agent sessions too.
	ClassTerminals Class = "terminals"
	// ClassSub is a sandbox an app made: a tile sandbox a manager tile runs
	// through cap:sandboxes (Kind Tile, D120) — a coding-sandbox manager's
	// boxes and the previews served from them — and any row nested under
	// another (Parent).
	ClassSub Class = "sub"
)

// ClassOf is e's class. A kind this release doesn't know counts by where it
// sits: under a parent it is an app's sub-sandbox; else it is listed for its
// tile, as a backend is.
func ClassOf(e Entry) Class {
	switch e.Kind {
	case Backend:
		return ClassApps
	case Terminal, Agent:
		return ClassTerminals
	case Tile:
		return ClassSub
	}
	if e.Parent != "" {
		return ClassSub
	}
	return ClassApps
}

// Counts is how many sandboxes of each class run.
type Counts struct {
	Apps      int `json:"apps"`
	Terminals int `json:"terminals"`
	Sub       int `json:"sub"`
}

// Total is every running sandbox.
func (c Counts) Total() int { return c.Apps + c.Terminals + c.Sub }

// Add counts one more of class k.
func (c *Counts) Add(k Class) {
	switch k {
	case ClassApps:
		c.Apps++
	case ClassTerminals:
		c.Terminals++
	default:
		c.Sub++
	}
}

// Counts is how many live entries of each class the registry lists now: one
// pass over its table under its lock, nothing copied.
func (r *Registry) Counts() Counts {
	var c Counts
	if r == nil {
		return c
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.entries {
		c.Add(ClassOf(*e))
	}
	return c
}
