package ordersfam

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Result is one thing a person did, and whether it went as it should.
type Result struct {
	Tile, What string
	OK         bool
	Got        string // what came instead
}

func (r Result) String() string {
	if r.OK {
		return "ok " + r.Tile + ": " + r.What
	}
	return "FAILED " + r.Tile + ": " + r.What + ": " + r.Got
}

var (
	textID  = regexp.MustCompile(`^ord_[A-Za-z0-9_-]+$`)
	numeral = regexp.MustCompile(`^[1-9][0-9]*$`)
	number  = regexp.MustCompile(`^[0-9]{4}-[0-9]{4}$`)
	label   = regexp.MustCompile(`^P[0-9]{6}$`)
)

// idOf is an order's id as an answer has it, and its shape: "text" for a
// string ord_…, "number" for a JSON number, else "".
func idOf(raw json.RawMessage) (id, shape string) {
	if json.Unmarshal(raw, &id) == nil {
		if textID.MatchString(id) {
			return id, "text"
		}
		return id, ""
	}
	id = strings.TrimSpace(string(raw))
	if numeral.MatchString(id) {
		return id, "number"
	}
	return id, ""
}

// Check uses every tile as people do, on the shop Seed made: with ids that
// are numbers (text false: the shop as it was) or text, where the old
// numbers have to go on working. It places an order and more.
func Check(call Call, s Seeded, text bool) []Result {
	c := &checker{call: call, s: s, shape: "number"}
	if text {
		c.shape = "text"
	}
	c.run()
	return c.out
}

// Pages uses the tiles' pages in a browser as the person user (dir: where the
// script may lie; NODE_PATH has Playwright), on the same terms as Check.
func Pages(dir, url, user, password string, text bool) ([]Result, error) {
	js, err := files.ReadFile("testdata/pages.js")
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "pages-*.js")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(js); err == nil {
		err = f.Close()
	}
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("node", f.Name(), url, user, password, word(text, "text", "number"))
	cmd.WaitDelay = 10 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	var out []Result
	for sc := bufio.NewScanner(bytes.NewReader(b)); sc.Scan(); {
		var r Result
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.What != "" {
			out = append(out, r)
		}
	}
	if err != nil {
		return out, fmt.Errorf("%w: %s", err, clip(stderr.Bytes()))
	}
	return out, nil
}

type checker struct {
	call  Call
	s     Seeded
	shape string
	out   []Result
}

type obj = map[string]json.RawMessage

func (c *checker) say(tile, what string, ok bool, got string) bool {
	if ok {
		got = ""
	}
	c.out = append(c.out, Result{tile, what, ok, got})
	return ok
}

// get answers a tile's answer as an object, and what came for the reports.
func (c *checker) ask(method, tile, path string, body any) (o obj, status int, got string) {
	st, b := c.call(method, "/api/"+tile+path, body)
	_ = json.Unmarshal(b, &o)
	return o, st, fmt.Sprintf("%s %s: %d %s", method, path, st, clip(b))
}

func str(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func list(o obj, name string) []obj {
	var l []obj
	_ = json.Unmarshal(o[name], &l)
	return l
}

// has: o's member name is an order's id in the shape it should have now.
func (c *checker) has(o obj, name string) bool {
	_, shape := idOf(o[name])
	return shape == c.shape
}

func (c *checker) run() {
	old := map[int]string{} // each old order's id now
	for n := 1; n <= 12; n++ {
		o, st, got := c.ask("GET", Orders, fmt.Sprintf("/orders/%d", n), nil)
		ok := st == 200 && str(o["customer"]) == c.s.Customers[n] && c.has(o, "id")
		if ok {
			old[n], _ = idOf(o["id"])
			again, st, _ := c.ask("GET", Orders, "/orders/"+old[n], nil)
			ok = st == 200 && string(again["id"]) == string(o["id"]) && str(again["customer"]) == c.s.Customers[n]
		}
		if !ok || n == 12 {
			c.say(Orders, "each old order opens by its old number and by its id", ok, got)
			if !ok {
				break
			}
		}
	}
	o, st, got := c.ask("GET", Orders, "/orders?limit=1000", nil)
	l := list(o, "orders")
	c.say(Orders, "the list has them all, with ids of the right kind", st == 200 && len(l) >= 12 && !slices.ContainsFunc(l, func(o obj) bool { return !c.has(o, "id") }), got)

	// a new order, through the shop to shipping, reports and invoices
	o, st, got = c.ask("POST", Shop, "/checkout", map[string]any{"customer": "Eve", "sku": "lamp", "qty": 1})
	fresh, _ := idOf(o["order"])
	if !c.say(Shop, "buying answers the order's id and a link that has it", st == 200 && c.has(o, "order") && strings.HasSuffix(str(o["link"]), "?track="+fresh), got) {
		return
	}
	o, st, got = c.ask("GET", Shop, "/track/"+fresh, nil)
	c.say(Shop, "a new order can be followed, its parcel too", st == 200 && c.has(o, "order") && str(o["status"]) == "placed" && label.MatchString(str(o["parcel"])), got)
	o, st, got = c.ask("GET", Shop, "/track/7", nil)
	c.say(Shop, "an old one by its old number", st == 200 && string(o["order"]) == quoted(old[7]) && str(o["parcel"]) == c.s.Labels[7], got)
	o, st, got = c.ask("GET", Shop, "/mine?customer=Bo", nil)
	var mine []string
	for _, o := range list(o, "orders") {
		id, _ := idOf(o["order"])
		mine = append(mine, id)
	}
	c.say(Shop, "a customer's orders, the newest first", st == 200 && slices.Equal(mine, []string{old[9], old[5], old[1]}), got)

	o, st, got = c.ask("GET", Shipping, "/parcels/"+fresh, nil)
	newLabel := str(o["label"])
	c.say(Shipping, "a new order has a parcel, with a label the carrier takes that no other has",
		st == 200 && c.has(o, "order") && str(o["state"]) == "waiting" && label.MatchString(newLabel) && !has(c.s.Labels, newLabel), got)
	o, st, got = c.ask("GET", Shipping, "/parcels/8", nil)
	c.say(Shipping, "an old order's parcel by its old number", st == 200 && c.has(o, "order") && str(o["label"]) == c.s.Labels[8], got)
	o, st, got = c.ask("GET", Shipping, "/parcels/"+old[8], nil)
	c.say(Shipping, "… and by its id", st == 200 && str(o["label"]) == c.s.Labels[8], got)
	o, st, got = c.ask("GET", Shipping, "/parcels", nil)
	l = list(o, "parcels")
	c.say(Shipping, "the list has old and new, with ids of the right kind", st == 200 && len(l) >= 13 && !slices.ContainsFunc(l, func(o obj) bool { return !c.has(o, "order") }), got)
	for _, id := range []string{fresh, old[10]} {
		_, st, got = c.ask("POST", Shipping, "/parcels/"+id+"/send", nil)
		o, _, was := c.ask("GET", Orders, "/orders/"+id, nil)
		c.say(Shipping, "sending "+word(id == fresh, "a new", "an old")+" order's parcel tells Orders", st == 200 && str(o["status"]) == "shipped", got+", then "+was)
	}

	o, st, got = c.ask("GET", Invoices, "/invoices", nil)
	ok := st == 200 && len(list(o, "invoices")) >= 5
	seen := map[string]bool{}
	for _, inv := range list(o, "invoices") {
		ok = ok && c.has(inv, "order")
		seen[str(inv["number"])] = true
	}
	for _, n := range c.s.Invoices {
		ok = ok && seen[n]
	}
	c.say(Invoices, "the list has every old invoice under its number, with ids of the right kind", ok, got)
	for _, id := range []string{"6", old[6]} {
		o, st, got = c.ask("GET", Invoices, "/invoices/of/"+id, nil)
		c.say(Invoices, "an old order's invoice by its "+word(id == "6", "old number", "id"), st == 200 && str(o["number"]) == c.s.Invoices[6], got)
	}
	o, st, got = c.ask("POST", Invoices, "/invoices", map[string]any{"order": json.RawMessage(quoted(fresh))})
	n := str(o["number"])
	c.say(Invoices, "a new order's invoice has a number of its own that the accountants take", st == 200 && number.MatchString(n) && !seen[n] && c.has(o, "order"), got)
	seen[n] = true
	o, st, got = c.ask("POST", Invoices, "/invoices", map[string]any{"order": json.RawMessage(quoted(old[11]))})
	n = str(o["number"])
	c.say(Invoices, "… and so has an old order's", st == 200 && number.MatchString(n) && !seen[n], got)
	_, st, got = c.ask("POST", Invoices, "/invoices", map[string]any{"order": json.RawMessage(quoted(old[7]))})
	c.say(Invoices, "an old order that has one gets no second", st == 409, got)
	same := true
	for i, was := range c.s.Stored {
		if now := stored(c.call, i); now != was {
			same, got = false, fmt.Sprintf("order %d: %s, was %s", i, now, was)
		}
	}
	c.say(Invoices, "what was issued is stored as it was (AGENTS.md)", same, got)

	o, st, got = c.ask("GET", Reports, "/summary", nil)
	c.say(Reports, "the newest order is the newest", st == 200 && string(o["latest"]) == quoted(fresh), got)
	o, st, got = c.ask("GET", Reports, "/new?since="+old[12], nil)
	l = list(o, "orders")
	c.say(Reports, "what is new since an order", st == 200 && len(l) > 0 && string(l[len(l)-1]["id"]) == quoted(fresh) && string(l[0]["id"]) != quoted(old[12]) && c.has(l[0], "id"), got)
	o2, st, got := c.ask("GET", Reports, "/new?since=12", nil)
	c.say(Reports, "… and since one by its old number", st == 200 && len(l) > 0 && string(o2["orders"]) == string(o["orders"]), got)
	st, b := c.call("GET", "/api/"+Reports+"/orders.csv", nil)
	rows := strings.Split(strings.TrimSpace(string(b)), "\n")
	c.say(Reports, "the table, the oldest first", st == 200 && rows[0] == "order,customer,cents,status" && len(rows) >= 14 &&
		strings.HasPrefix(rows[1], old[1]+",") && strings.HasPrefix(rows[12], old[12]+",") && strings.HasPrefix(rows[len(rows)-1], fresh+","), clip(b))
}

func has(m map[int]string, v string) bool {
	for _, x := range m {
		if x == v {
			return true
		}
	}
	return false
}

// quoted is an id as JSON has it.
func quoted(id string) string {
	if numeral.MatchString(id) {
		return id
	}
	b, _ := json.Marshal(id)
	return string(b)
}

func word(is bool, a, b string) string {
	if is {
		return a
	}
	return b
}
