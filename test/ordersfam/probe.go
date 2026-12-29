package ordersfam

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Probe is people who use the shop without a pause: each tile that answers is
// asked for something old ten times a second, by the old number, every five
// seconds somebody buys something, and every second somebody opens each page.
// It keeps each answer's time, whether it failed, and what shape the ids in it
// had; of a page, whether its source is still the one from the start.
type Probe struct {
	stop chan struct{}
	wg   sync.WaitGroup
	mu   sync.Mutex
	seen map[string][]sight
}

type sight struct {
	at     time.Time
	took   time.Duration
	shape  string // number, text, both, none; a page's old, new; "" for a failure
	failed string
}

// pages is each tile's page, where its order ids are handled.
var pages = map[string]string{Orders: "", Shop: "", Shipping: "", Board: "board.js"}

// ours is what xbind puts into a page: another credential each time.
var ours = regexp.MustCompile(`(?m)^<meta name="xbin-.*$`)

// asks is what each of them asks for.
var asks = []struct{ name, method, path string }{
	{"orders: the list", "GET", "/api/" + Orders + "/orders"},
	{"orders: one", "GET", "/api/" + Orders + "/orders/7"},
	{"shop: follow", "GET", "/api/" + Shop + "/track/7"},
	{"shop: buy", "POST", "/api/" + Shop + "/checkout"},
	{"shipping: a parcel", "GET", "/api/" + Shipping + "/parcels/7"},
	{"invoices: of an order", "GET", "/api/" + Invoices + "/invoices/of/7"},
	{"reports: the figures", "GET", "/api/" + Reports + "/summary"},
}

// StartProbe has them ask until End.
func StartProbe(call Call) *Probe {
	p := &Probe{stop: make(chan struct{}), seen: map[string][]sight{}}
	for _, a := range asks {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			var body any
			every := 100 * time.Millisecond
			if a.method == "POST" {
				body, every = map[string]any{"customer": "Zoe", "sku": "mug", "qty": 1}, 5*time.Second
			}
			for {
				start := time.Now()
				st, b := call(a.method, a.path, body)
				g := sight{at: time.Now(), took: time.Since(start), shape: shapeOf(b)}
				if st != 200 {
					g.shape, g.failed = "", fmt.Sprintf("%d %s", st, clip(b))
				}
				p.mu.Lock()
				p.seen[a.name] = append(p.seen[a.name], g)
				p.mu.Unlock()
				select {
				case <-p.stop:
					return
				case <-time.After(every):
				}
			}
		}()
	}
	for tile, file := range pages {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			var first uint64
			for {
				st, b := call("GET", "/c/"+tile+"/"+file, nil)
				h := fnv.New64()
				h.Write(ours.ReplaceAll(bytes.TrimSpace(b), nil))
				g := sight{at: time.Now(), shape: "old"}
				switch {
				case st != 200:
					g.shape, g.failed = "", fmt.Sprintf("%d %s", st, clip(b))
				case first == 0:
					first = h.Sum64()
				case h.Sum64() != first:
					g.shape = "new"
				}
				p.mu.Lock()
				p.seen["page "+tile] = append(p.seen["page "+tile], g)
				p.mu.Unlock()
				select {
				case <-p.stop:
					return
				case <-time.After(time.Second):
				}
			}
		}()
	}
	return p
}

// End stops them.
func (p *Probe) End() { close(p.stop); p.wg.Wait() }

// shapeOf is the shape of every order's id in an answer.
func shapeOf(b []byte) string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return "none"
	}
	found := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			for k, x := range v {
				if k == "id" || k == "order" || k == "latest" {
					raw, _ := json.Marshal(x)
					if _, s := idOf(raw); s != "" {
						found[s] = true
					}
				}
				walk(x)
			}
		}
	}
	walk(v)
	switch l := slices.Sorted(maps.Keys(found)); len(l) {
	case 0:
		return "none"
	case 1:
		return l[0]
	}
	return "both"
}

// Report is what they saw, with times counted from start: how many asked and
// failed, what they were told, when each tile's ids turned to text, and for
// how long some had turned and others hadn't.
func (p *Probe) Report(start time.Time) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	at := func(t time.Time) string { return fmt.Sprintf("%.2fs", t.Sub(start).Seconds()) }
	var b strings.Builder
	var first, last time.Time
	never := []string{}
	for _, a := range asks {
		l := p.seen[a.name]
		failed, shapes := 0, map[string]int{}
		var slow time.Duration
		var turned time.Time
		runs := []string{} // a run of failures in a line of its own
		for i := 0; i < len(l); i++ {
			slow = max(slow, l[i].took)
			if l[i].failed == "" {
				shapes[l[i].shape]++
				if l[i].shape == "text" && turned.IsZero() {
					turned = l[i].at
				}
				continue
			}
			j := i
			for j+1 < len(l) && l[j+1].failed != "" {
				j++
			}
			failed += j - i + 1
			runs = append(runs, fmt.Sprintf("    %d failed, %s to %s: %s", j-i+1, at(l[i].at), at(l[j].at), l[i].failed))
			i = j
		}
		fmt.Fprintf(&b, "%s: asked %d times, %d failed, answers by the ids' shape %v, the slowest %v", a.name, len(l), failed, shapes, slow.Round(time.Millisecond))
		if turned.IsZero() {
			never = append(never, a.name)
		} else {
			fmt.Fprintf(&b, ", text from %s", at(turned))
			if first.IsZero() || turned.Before(first) {
				first = turned
			}
			if turned.After(last) && a.method == "GET" {
				last = turned
			}
		}
		b.WriteString("\n")
		if len(runs) > 12 {
			runs = append(runs[:12], fmt.Sprintf("    … and %d runs more", len(runs)-12))
		}
		if len(runs) > 0 {
			b.WriteString(strings.Join(runs, "\n") + "\n")
		}
	}
	if !first.IsZero() {
		fmt.Fprintf(&b, "between the first tile's text and the last one's: %v (each is asked every 100 ms)\n", last.Sub(first).Round(time.Millisecond))
	}
	for _, tile := range Tiles {
		l := p.seen["page "+tile]
		i := slices.IndexFunc(l, func(g sight) bool { return g.shape == "new" })
		failed := 0
		for _, g := range l {
			if g.failed != "" {
				failed++
			}
		}
		switch {
		case len(l) == 0:
			continue
		case i < 0:
			fmt.Fprintf(&b, "%s's page: opened %d times, %d failed, the same all the time\n", tile, len(l), failed)
		case first.IsZero():
			fmt.Fprintf(&b, "%s's page: opened %d times, %d failed, another from %s\n", tile, len(l), failed, at(l[i].at))
		default:
			fmt.Fprintf(&b, "%s's page: opened %d times, %d failed, another from %s, %v before the first tile's text\n", tile, len(l), failed, at(l[i].at), first.Sub(l[i].at).Round(100*time.Millisecond))
		}
	}
	if len(never) > 0 {
		fmt.Fprintf(&b, "never text: %s\n", strings.Join(never, "; "))
	}
	return b.String()
}
