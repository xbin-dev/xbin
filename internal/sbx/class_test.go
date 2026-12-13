package sbx

import "testing"

// Every kind the registry knows counts in exactly one class (D323): the
// admin console's chart and figures add up to the rows GET /sandboxes lists.
func TestClassOfEveryKind(t *testing.T) {
	for _, c := range []struct {
		e    Entry
		want Class
	}{
		{Entry{Kind: Backend}, ClassApps},
		{Entry{Kind: Backend, Deployment: "dev"}, ClassApps},            // another deployment's generation
		{Entry{Kind: Backend, Partition: "user:alice"}, ClassApps},      // a person's partition's instance
		{Entry{Kind: Terminal}, ClassTerminals},                         //
		{Entry{Kind: Agent, Label: "claude"}, ClassTerminals},           // a coding agent's session
		{Entry{Kind: Tile, Name: "box-a"}, ClassSub},                    // a manager tile's sandbox (D120)
		{Entry{Kind: Tile, Parent: "backend:x:g1"}, ClassSub},           //
		{Entry{Kind: "preview", Parent: "backend:x:g1"}, ClassSub},      // a kind this release doesn't know, nested
		{Entry{Kind: "something-new"}, ClassApps},                       // …and one at the top, for its tile
		{Entry{Kind: Terminal, Parent: "backend:x:g1"}, ClassTerminals}, // a known kind is its kind's
	} {
		if got := ClassOf(c.e); got != c.want {
			t.Errorf("ClassOf(%+v) = %q, want %q", c.e, got, c.want)
		}
	}
	// the constants the registry declares, each mapped (a new Kind fails here
	// until it is given a class on purpose)
	for _, k := range []Kind{Backend, Terminal, Agent, Tile} {
		switch ClassOf(Entry{Kind: k}) {
		case ClassApps, ClassTerminals, ClassSub:
		default:
			t.Errorf("kind %q has no class", k)
		}
	}
}

func TestCountsReadTheTable(t *testing.T) {
	var nilReg *Registry
	if c := nilReg.Counts(); c.Total() != 0 {
		t.Fatalf("a nil registry counts %+v", c)
	}
	r := New()
	rms := []func(){
		r.Add(Entry{ID: "b1", Kind: Backend, Tile: "apps/a"}),
		r.Add(Entry{ID: "b2", Kind: Backend, Tile: "apps/a", Deployment: "dev"}),
		r.Add(Entry{ID: "t1", Kind: Terminal, Tile: "apps/a"}),
		r.Add(Entry{ID: "a1", Kind: Agent, Tile: "apps/a"}),
		r.Add(Entry{ID: "s1", Kind: Tile, Tile: "apps/a", Name: "box"}),
	}
	if c := r.Counts(); c != (Counts{Apps: 2, Terminals: 2, Sub: 1}) || c.Total() != 5 {
		t.Fatalf("counts %+v", c)
	}
	rms[0]()
	rms[4]()
	if c := r.Counts(); c != (Counts{Apps: 1, Terminals: 2}) {
		t.Fatalf("after two ended: %+v", c)
	}
	// the counts are the listing's, class by class
	var fromList Counts
	for _, e := range r.List(Filter{}) {
		fromList.Add(ClassOf(e))
	}
	if fromList != r.Counts() {
		t.Fatalf("counts %+v differ from the listing's %+v", r.Counts(), fromList)
	}
}
