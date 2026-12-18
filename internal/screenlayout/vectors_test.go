package screenlayout

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The vectors JavaScript holds this package to (hack/screen-layout.test.mjs,
// `make js-test`): every Tiled tree xbind writes is one tiling.js leaves as
// it is (normalise(clean(tree), tiledPaths(tiles))), clean() and
// readingOrder() read what this package reads, and every layout xbind
// writes passes mobile-screens.js writerProblems. TestVectorsGolden fails
// when testdata/vectors.json is not what this package writes now:
//
//	UPDATE_SCREEN_VECTORS=1 go test ./internal/screenlayout -run TestVectorsGolden

const vectorsFile = "testdata/vectors.json"

type tiledVector struct {
	Name   string          `json:"name"`
	Layout json.RawMessage `json:"layout"`
	Screen json.RawMessage `json:"screen"` // the screen xbind writes: its tiles and arrange.tiling
	Tree   *Tree           `json:"tree"`
}

type cleanVector struct {
	In  json.RawMessage `json:"in"`
	Out *Tree           `json:"out"`
}

type orderVector struct {
	Name   string          `json:"name"`
	Screen json.RawMessage `json:"screen"`
	Order  []string        `json:"order"`
}

type layoutVector struct {
	Name   string          `json:"name"`
	Layout json.RawMessage `json:"layout"`
}

type vectorSet struct {
	Note    string         `json:"note"`
	Tiled   []tiledVector  `json:"tiled"`
	Clean   []cleanVector  `json:"clean"`
	Order   []orderVector  `json:"order"`
	Layouts []layoutVector `json:"layouts"`
}

func all(string) bool { return true }

func mustWeb(t testing.TB, s string) Node {
	n, err := ParseWeb(json.RawMessage(s))
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return n
}

func mustScreen(t testing.TB, s string) Screen {
	sc, err := ParseScreen(json.RawMessage(s))
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return sc
}

func ids(prefix string) func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("%s%d", prefix, n) }
}

func buildVectors(t testing.TB) vectorSet {
	v := vectorSet{Note: "written by internal/screenlayout (TestVectorsGolden); read by hack/screen-layout.test.mjs — do not edit by hand"}
	for _, c := range []struct{ name, layout string }{
		{"one tile", `"apps/a"`},
		{"two side by side", `{"row":["apps/a","apps/b"]}`},
		{"three in a column", `["apps/a","apps/b","apps/c"]`},
		{"sizes", `{"row":[{"tile":"apps/a","size":2},"apps/b",{"col":["apps/c","apps/d"],"size":1.5}]}`},
		{"a size past the bounds", `{"row":[{"tile":"apps/a","size":40},"apps/b"]}`},
		{"nested", `{"col":[{"row":["apps/a","apps/b","apps/c"]},{"row":["apps/d",{"col":["apps/e","apps/f"]}],"size":3}]}`},
		{"a long row", func() string {
			s := `{"row":[`
			for i := 0; i < 64; i++ {
				if i > 0 {
					s += ","
				}
				s += fmt.Sprintf(`"t/%02d"`, i)
			}
			return s + `]}`
		}()},
	} {
		e, err := NewWeb("s1", "Screen", "", ModeTiled, mustWeb(t, c.layout))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		v.Tiled = append(v.Tiled, tiledVector{Name: c.name, Layout: json.RawMessage(c.layout), Screen: mustRaw(e.Screen), Tree: e.Screen.Tiling()})
	}
	// an arrangement beside tiles the conversation may not see, and a float pinned into the tree
	base := mustScreen(t, `{"id":"h","name":"Home","mode":"tiled","tiles":[
		{"path":"apps/a","x":0,"y":0,"w":576,"h":384},{"path":"secret/x","x":576,"y":0,"w":576,"h":384},
		{"path":"apps/f","x":0,"y":0,"w":576,"h":384,"float":{"x":10,"y":10,"w":300,"h":200,"z":1}},
		{"path":"secret/y","x":0,"y":384,"w":576,"h":384}],
		"arrange":{"docWidth":900,"tiling":{"split":"col","ratio":0.3,"a":{"split":"row","ratio":0.5,"a":{"leaf":"apps/a"},"b":{"leaf":"secret/x"}},"b":{"leaf":"secret/y"}}}}`)
	seen := func(p string) bool { return p[:5] == "apps/" }
	e, err := ArrangeWeb(base, mustWeb(t, `{"row":["apps/f",{"tile":"apps/new","size":2},"apps/a"]}`), seen)
	if err != nil {
		t.Fatal(err)
	}
	v.Tiled = append(v.Tiled, tiledVector{Name: "kept beside", Layout: json.RawMessage(`{"row":["apps/f",{"tile":"apps/new","size":2},"apps/a"]}`), Screen: mustRaw(e.Screen), Tree: e.Screen.Tiling()})

	for _, in := range []string{`null`, `"x"`, `[]`, `{"leaf":""}`, `{"leaf":"a"}`, `{"leaf":7}`,
		`{"split":"col","ratio":"0.25","a":{"leaf":"a"},"b":{"leaf":"b"}}`,
		`{"split":"diag","ratio":2,"a":{"leaf":"a"},"b":{"leaf":"a"}}`,
		`{"split":"row","a":{"leaf":"a"},"b":{"split":"col","ratio":null,"a":{"leaf":"b"},"b":{"leaf":"c"}}}`,
		`{"split":"row","ratio":true,"a":{"leaf":"a"},"b":{"leaf":"b"}}`,
		`{"split":"row","ratio":[0.3],"a":{"leaf":"a"},"b":{"leaf":"b"}}`,
		`{"split":"row","ratio":0.05,"a":{"leaf":"a"},"b":{"x":1}}`,
		`{"split":"col","ratio":-3,"a":{"leaf":"a"},"b":{"leaf":"b"}}`,
	} {
		v.Clean = append(v.Clean, cleanVector{In: json.RawMessage(in), Out: CleanRaw(json.RawMessage(in))})
	}

	for _, c := range []struct{ name, screen string }{
		{"canvas", `{"id":"c","tiles":[{"path":"b","x":576,"y":0,"w":576,"h":384},{"path":"a","x":0,"y":0,"w":576,"h":384},{"path":"f","x":0,"y":0,"w":9,"h":9,"float":{"x":1}},{"path":"c","x":0,"y":384,"w":576,"h":384},{"path":"a","x":9,"y":9}]}`},
		{"document", `{"id":"d","mode":"doc","tiles":[{"path":"loose","x":0,"y":0,"w":1,"h":1},{"path":"r1b","x":0,"y":0,"doc":{"row":1,"col":1,"cols":2}},{"path":"r1a","x":5,"y":5,"doc":{"row":1,"col":0,"cols":2}},{"path":"r0","doc":{"row":"0","col":0,"cols":4}},{"path":"spill1","doc":{"row":5,"col":0,"cols":1}},{"path":"spill2","doc":{"row":5,"col":1}}]}`},
		{"fixed", `{"id":"f","mode":"fixed","tiles":[{"path":"wide","x":2000,"y":0,"w":576,"h":384},{"path":"placed","x":0,"y":0,"w":576,"h":384,"fixed":{"x":0,"y":480,"w":576,"h":384}},{"path":"free","x":0,"y":0,"w":576,"h":384},{"path":"under","x":0,"y":480,"w":576,"h":384}]}`},
		{"tiled", `{"id":"t","mode":"tiled","tiles":[{"path":"x","x":0,"y":0},{"path":"y","x":0,"y":0},{"path":"z","x":9,"y":9}],"arrange":{"tiling":{"split":"row","ratio":0.5,"a":{"leaf":"y"},"b":{"leaf":"gone"}}}}`},
	} {
		s := mustScreen(t, c.screen)
		v.Order = append(v.Order, orderVector{Name: c.name, Screen: json.RawMessage(c.screen), Order: ReadingOrder(s)})
	}

	// whole layouts as xbind writes them: a phone screen into a layout without a web one (Home seeded),
	// a phone screen beside web ones, a web screen after the web ones, a phone screen arranged
	info := func(p string) TileCard {
		switch p {
		case "apps/native":
			return TileCard{Native: true}
		case "apps/small":
			return TileCard{Card: &CardBox{2, 2}, Min: &CardBox{1, 1}, Max: &CardBox{4, 3}}
		case "apps/auto":
			return TileCard{Card: &CardBox{4, 0}, Min: &CardBox{4, 0}}
		}
		return TileCard{}
	}
	id := ids("n")
	def := json.RawMessage(`{"tiles":[{"path":"apps/a","x":0,"y":0,"w":576,"h":384},{"path":"hidden/b","x":576,"y":0,"w":576,"h":384}],"mode":"tiled","arrange":{"tiling":{"split":"row","ratio":0.5,"a":{"leaf":"apps/a"},"b":{"leaf":"hidden/b"}}}}`)
	readable := func(p string) bool { return p != "hidden/b" }
	empty, _ := ParseLayout(nil)
	cards := []Card{{Tile: "apps/native"}, {Tile: "apps/small", Span: 6, Rows: 8}, {Tile: "apps/auto", Rows: 3}, {Tile: "apps/plain", Span: 3, Rows: RowsAuto}}
	ph := NewPhone(id(), "On call", "🚦", ArrangePhone(NewPhone("x", "x", "", nil), cards, all, info).Cards)
	l1, _ := empty.Add(ph, func() Screen { return HomeScreen(id(), def, readable) })
	v.Layouts = append(v.Layouts, layoutVector{"a phone screen into an empty layout", mustRaw(l1)})

	l2raw := json.RawMessage(`{"screens":[{"id":"w1","name":"Home","tiles":[]},{"id":"m1","name":"Old","mode":"mobile","parked":true,"tiles":[{"path":"apps/a","x":0,"y":0,"w":576,"h":384,"mobile":{"i":0,"span":2,"rows":2}},{"path":"secret/s","x":576,"y":0,"w":576,"h":384,"mobile":{"i":1,"span":4,"rows":"auto"}}],"arrange":{"mobile":{"v":1}}}],"active":"m1","side":{"folders":[{"id":"f","name":"F","items":["#mobile:m1"]}]},"tabOrder":["w1"],"recent":["apps/a"],"hiddenOrg":{},"drafts":{"org":{},"folders":{}}}`)
	l2, _ := ParseLayout(l2raw)
	web, err := NewWeb(id(), "Sales", "📈", ModeTiled, mustWeb(t, `{"row":["apps/a","apps/b"]}`))
	if err != nil {
		t.Fatal(err)
	}
	l2, _ = l2.Add(web.Screen, func() Screen { t.Fatal("no Home: there is a web screen"); return Screen{} })
	old, _ := l2.Screen("m1")
	pe := ArrangePhone(old, []Card{{Tile: "apps/b", Span: 12, Rows: 1}, {Tile: "apps/a"}}, func(p string) bool { return p != "secret/s" }, info)
	l2, _ = l2.With(pe.Screen)
	ph2 := NewPhone(id(), "Second", "", []Card{{Tile: "apps/x", Span: 2, Rows: 2}})
	l2, _ = l2.Add(ph2, func() Screen { t.Fatal("no Home"); return Screen{} })
	v.Layouts = append(v.Layouts, layoutVector{"web and phone screens added and arranged", mustRaw(l2)})
	return v
}

func TestVectorsGolden(t *testing.T) {
	got, err := json.MarshalIndent(buildVectors(t), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("UPDATE_SCREEN_VECTORS") != "" {
		if err := os.MkdirAll(filepath.Dir(vectorsFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(vectorsFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(vectorsFile)
	if err != nil {
		t.Fatalf("%v: write it with UPDATE_SCREEN_VECTORS=1 go test ./internal/screenlayout -run TestVectorsGolden", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date: what this package writes changed, and the JavaScript tests read the file. Regenerate it (UPDATE_SCREEN_VECTORS=1 go test ./internal/screenlayout -run TestVectorsGolden), run make js-test, and review the diff", vectorsFile)
	}
}

// The trees in the vectors are what the shell draws them as: fitted to
// their screen's tiles they are the same tree (the Go half of the JS check).
func TestVectorTreesAreFitted(t *testing.T) {
	for _, v := range buildVectors(t).Tiled {
		s := mustScreen(t, string(v.Screen))
		stored := CleanRaw(s.Arrange()["tiling"])
		if got := Normalise(stored, tiledPaths(s.Tiles())); string(mustRaw(got)) != string(mustRaw(stored)) {
			t.Errorf("%s: normalise changes the tree:\n%s\n%s", v.Name, mustRaw(stored), mustRaw(got))
		}
	}
}
