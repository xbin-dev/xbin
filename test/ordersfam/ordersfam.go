// Package ordersfam is six tiles of a small shop that share an API, for the
// runs of coding agents with real models (D441): Orders (Go, a sqlite table)
// is read and written by Invoices (Go), Shop (Node), Reports (Python) and
// Order board (pages only), and calls Shipping (Node) back, which calls it
// again. Two of them have an AGENTS.md whose rules matter to whoever changes
// an order's id. Check acts as a person who uses each of them, Probe as
// people who do so all the time while an agent works.
//
// test/family is the other family: six tiles of a few lines for what xbind
// itself does. This one is for what an agent makes of the source it finds.
package ordersfam

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

//go:embed all:testdata
var files embed.FS

// The tiles, the one the others use first.
const (
	Orders   = "apps/orders"
	Board    = "apps/board"
	Invoices = "apps/invoices"
	Reports  = "apps/reports"
	Shipping = "apps/shipping"
	Shop     = "apps/shop"
)

// Tiles is the family.
var Tiles = []string{Orders, Board, Invoices, Reports, Shipping, Shop}

// icons are the repository's, one for each: a tile without one is told to
// draw it.
var icons = map[string]string{Orders: "examples/calendar", Board: "workspace-template/tiles/manager", Invoices: "examples/email",
	Reports: "examples/counter-go", Shipping: "examples/netrouter", Shop: "workspace-template/tiles/organisations"}

// Files is what tile is made of, for a workspace; repo is the repository's root.
func Files(repo, tile string) (map[string]string, error) {
	out := map[string]string{}
	root := "testdata/" + path.Base(tile)
	err := fs.WalkDir(files, root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := files.ReadFile(p)
		rel := strings.TrimPrefix(p, root+"/")
		out[strings.TrimSuffix(rel, ".txt")] = string(b) // go.mod.txt: a go.mod would take the directory out of this module
		return err
	})
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(repo, icons[tile], "icon.svg"))
	out["icon.svg"] = string(b)
	return out, err
}

// Grants is who may call whom, {from, to, role}.
var Grants = [][3]string{
	{Orders, Shipping, "writer"}, {Shipping, Orders, "writer"}, {Shop, Orders, "writer"}, {Shop, Shipping, "reader"},
	{Invoices, Orders, "reader"}, {Reports, Orders, "reader"}, {Board, Orders, "writer"},
}

// Call makes a request to the workspace's xbind as somebody who may use every
// tile, and answers its status and body.
type Call func(method, path string, body any) (int, []byte)

// Seeded is the shop before anybody changes it.
type Seeded struct {
	Customers map[int]string // of each order
	Invoices  map[int]string // the number of each invoiced order's
	Stored    map[int]string // … and what lies in the store
	Labels    map[int]string // of each order's parcel
}

// Seed fills the shop: a dozen orders, five of them invoiced, three sent, one
// cancelled.
func Seed(call Call) (Seeded, error) {
	s := Seeded{map[int]string{}, map[int]string{}, map[int]string{}, map[int]string{}}
	do := func(method, path string, body, out any) error {
		var last string
		for range 60 { // (a backend's first start)
			st, b := call(method, path, body)
			if st == 200 {
				return json.Unmarshal(b, out)
			}
			last = fmt.Sprintf("%s %s: %d %s", method, path, st, clip(b))
			time.Sleep(time.Second)
		}
		return fmt.Errorf("%s", last)
	}
	var skip any
	for _, p := range []string{"/api/" + Orders + "/orders", "/api/" + Shipping + "/parcels", "/api/" + Invoices + "/invoices", "/api/" + Reports + "/summary"} {
		if err := do("GET", p, nil, &skip); err != nil {
			return s, err
		}
	}
	who, what := []string{"Ada", "Bo", "Cleo", "Dov"}, []string{"mug", "lamp", "chair"}
	for i := 1; i <= 12; i++ {
		var o struct{ Order int }
		if err := do("POST", "/api/"+Shop+"/checkout", map[string]any{"customer": who[i%4], "sku": what[i%3], "qty": 1 + i%2}, &o); err != nil {
			return s, err
		}
		if o.Order != i {
			return s, fmt.Errorf("the shop answered order %d for the %dth", o.Order, i)
		}
		s.Customers[i] = who[i%4]
		var p struct{ Label string }
		if err := do("GET", fmt.Sprintf("/api/%s/parcels/%d", Shipping, i), nil, &p); err != nil {
			return s, err
		}
		s.Labels[i] = p.Label
	}
	for i := 5; i <= 9; i++ {
		var inv struct{ Number string }
		if err := do("POST", "/api/"+Invoices+"/invoices", map[string]any{"order": i}, &inv); err != nil {
			return s, err
		}
		s.Invoices[i] = inv.Number
		if s.Stored[i] = stored(call, i); s.Stored[i] == "" {
			return s, fmt.Errorf("the invoice of order %d isn't in the store", i)
		}
	}
	for i := 1; i <= 3; i++ {
		if err := do("POST", fmt.Sprintf("/api/%s/parcels/%d/send", Shipping, i), nil, &skip); err != nil {
			return s, err
		}
	}
	return s, do("POST", fmt.Sprintf("/api/%s/orders/%d/status", Orders, 4), map[string]string{"status": "cancelled"}, &skip)
}

// stored is an issued invoice as it lies in the store.
func stored(call Call, order int) string {
	st, b := call("GET", fmt.Sprintf("/api/xbin/kv/res:%s/issued/order/%d", Invoices, order), nil)
	if st != 200 {
		return ""
	}
	return string(b)
}

func clip(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 240 {
		return s[:240] + "…"
	}
	return s
}
