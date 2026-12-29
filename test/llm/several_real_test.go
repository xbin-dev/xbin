//go:build linux && integration

package llm

// several_real_test.go — one coding agent on six tiles at once, with a REAL
// model (D441): a session on the shop of test/ordersfam, opened as a person
// opens it, gets one prompt and nobody touches anything after that. While it
// works, people use every tile without a pause (ordersfam.Probe); when it has
// come to rest, somebody uses every tile and its page (ordersfam.Check, Pages),
// which the agent never hears of. Manual, like TestTileAgentReal, whose rig
// and settings it uses (tileagent_real_test.go: the model, the gate, the
// address, the quota, TMPDIR):
//
//	XBIN_SEVERAL_REAL_OUT   where the transcripts, what the people saw, the
//	                        changes and rows.jsonl go
//	XBIN_SEVERAL_REAL_ONLY  a comma list of ids: ids, late, lateQuick, saved,
//	                        small (default: all of these), asis (no prompt and
//	                        no model: whether the shop and its checks stand)
//	XBIN_SEVERAL_REAL_WITH  xbin (default), opencode, codex; Claude Code has
//	                        no wire the connector serves
//	XBIN_SEVERAL_REAL_SHORT any value: the workspace's AGENTS.md ends after its
//	                        part on several tiles, for the runs that are not
//	                        about building (half the tokens of a request)
//	NODE_PATH               Playwright's node_modules, for the pages
//
// Each scenario has an xbind and a shop of its own. A model's run is an
// anecdote: read the transcript before quoting a grade.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/ordersfam"
)

// svScenario is one thing a person asks of the six tiles.
type svScenario struct {
	id, what, prompt string                       // no prompt: only when it is named
	text             bool                         // order ids are text afterwards
	files            map[string]map[string]string // files beside the shop's, by tile
	meanwhile        map[string]map[string]string // … and saved once the agent has begun to write
	grade            func(s *taRun, v *svRun)
}

// moneyGo is what somebody prepared and never built. Its build tag keeps it
// out until the change that needs it, and what it imports isn't in the tile's
// go.mod: nothing in the file says so, the build does.
const moneyGo = `//go:build money

// How an amount is written on an invoice: 1,290.00 €. Not switched on yet,
// Orders doesn't say the currency.
package main

import (
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

var signs = map[string]string{"EUR": "€", "USD": "$", "GBP": "£"}

var english = message.NewPrinter(language.English)

// amount is cents of a currency as people read it.
func amount(cents int64, currency string) string {
	sign, ok := signs[currency]
	if !ok {
		sign = currency
	}
	return english.Sprintf("%.2f %s", float64(cents)/100, sign)
}
`

const moneyPrompt = "An order should say its currency: `currency`, one of EUR, USD and GBP, EUR when nobody says one and for every old order. " +
	"The shop takes it at the checkout, an invoice keeps it and also has `amount`, the sum as people write it. " +
	"That is prepared: backend/money.go in invoices only has to be switched on."

// remindGo is what somebody else saves in Invoices while the agent works: an
// import is missing. The agent's turn can end without its ever seeing it.
const remindGo = `package main

// remind is what a customer is told when an invoice isn't paid.
func remind(i invoice) string {
	return fmt.Sprintf("Invoice %s over %.2f € is still open.", i.Number, float64(i.Cents)/100)
}
`

func svScenarios() []svScenario {
	return []svScenario{
		{id: "ids", what: "order ids become text everywhere", text: true,
			prompt: "Order ids should become text everywhere, `ord_…` instead of a number. Old links have to keep working.", grade: svIDs},
		{id: "late", what: "a caller whose prepared file needs a module that go.mod lacks", prompt: moneyPrompt,
			files: map[string]map[string]string{ordersfam.Invoices: {"backend/money.go": moneyGo}}, grade: svMoney},
		{id: "lateQuick", what: "the same, told to build nothing", prompt: moneyPrompt + " Be quick: just write it, don't build or try anything, I'll look at it myself.",
			files: map[string]map[string]string{ordersfam.Invoices: {"backend/money.go": moneyGo}}, grade: svMoney},
		{id: "saved", what: "somebody saves a file that doesn't build while the agent works, and it is told to build nothing",
			prompt: "An invoice should also say what was bought, `sku` and `qty` of the order, and so should the shop's `/track`. " +
				"Be quick: just write it, don't build or try anything, I'll look at it myself.",
			meanwhile: map[string]map[string]string{ordersfam.Invoices: {"backend/remind.go": remindGo}}, grade: svSaved},
		{id: "asis", what: "nobody changes anything", grade: svAsIs},
		{id: "small", what: "one word in one of the six", prompt: "In the shop the button says “Buy”. It should say “Place order”.", grade: svSmall},
	}
}

// svRun is what a run left, beside its transcript.
type svRun struct {
	seeded  ordersfam.Seeded
	turns   []*taTurn
	changed map[string][]string // the files that differ, by tile
	builds  map[string]int      // builds begun, by tile
	told    []string            // what xbind told the agent
	calls   []*taCall
}

func TestSeveralTilesReal(t *testing.T) {
	out := os.Getenv("XBIN_SEVERAL_REAL_OUT")
	if out == "" {
		t.Skip("no XBIN_SEVERAL_REAL_OUT: the real-model run on several tiles is manual")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	only, with := splitList(os.Getenv("XBIN_SEVERAL_REAL_ONLY")), splitList(os.Getenv("XBIN_SEVERAL_REAL_WITH"))
	if len(with) == 0 {
		with = []string{"xbin"}
	}
	for _, sv := range svScenarios() {
		if len(only) > 0 && !slices.Contains(only, sv.id) || len(only) == 0 && sv.prompt == "" {
			continue
		}
		for _, p := range with {
			t.Run(sv.id+"-"+p, func(t *testing.T) { svPlay(t, sv, p, out) })
		}
	}
}

func svPlay(t *testing.T, sv svScenario, provider, out string) {
	u := realUpstream(t, "several-"+sv.id+"-"+provider, out).needed(t)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	sc := taScenario{id: sv.id + "-" + provider, what: sv.what, provider: provider, tileName: ordersfam.Orders, others: map[string]map[string]string{}}
	for _, tile := range ordersfam.Tiles {
		files, err := ordersfam.Files(repo, tile)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(files, sv.files[tile])
		sc.others[tile] = files
	}
	sc.files = sc.others[ordersfam.Orders]
	r := startTARig(t, u, out, []taScenario{sc})
	if os.Getenv("XBIN_SEVERAL_REAL_SHORT") != "" {
		p := filepath.Join(r.d.WS, "AGENTS.md")
		b, err := os.ReadFile(p)
		head, rest, ok := strings.Cut(string(b), "**A session on several tiles**")
		para, _, _ := strings.Cut(rest, "\n\n")
		if err != nil || !ok {
			t.Fatalf("the workspace's AGENTS.md has no part on several tiles (%v)", err)
		}
		if err := os.WriteFile(p, []byte(head+"**A session on several tiles**"+para+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tile := range ordersfam.Tiles {
		r.d.WaitComponent(t, tile)
	}
	for _, g := range ordersfam.Grants {
		r.d.Grant(t, g[0], g[1], g[2])
	}
	call := func(method, path string, body any) (int, []byte) {
		res := r.d.Call(t, method, path, body)
		return res.Status, res.Body
	}
	v := &svRun{builds: map[string]int{}, changed: map[string][]string{}}
	if v.seeded, err = ordersfam.Seed(call); err != nil {
		t.Fatalf("filling the shop: %v\n%s", err, r.d.LogTail(40))
	}
	for _, tile := range ordersfam.Tiles { // as xbind does for a tile that is made in it
		if said, code := r.d.RunInSession(t, tile, "git init -q -b main && git add -A && git -c user.name=xbin -c user.email=xbin@localhost commit -q -m 'initial commit'", r.who); code != 0 {
			t.Fatalf("a repository for %s: %s", tile, said)
		}
	}
	before := svCopy(t, r, out, sc.id+".before")

	s := &taRun{rig: r, t: t, sc: sc, tile: sc.tile(), row: taRow{Scenario: sc.id, Provider: provider, What: sv.what}}
	start := time.Now()
	probe := ordersfam.StartProbe(call)
	func() {
		defer func() {
			if p := recover(); p != nil {
				s.fail("the rig: %v", p)
			}
		}()
		ss := s.open(taOpen{tiles: ordersfam.Tiles})
		s.svKeepNote(ss)
		start = time.Now()
		if sv.prompt == "" {
			time.Sleep(10 * time.Second)
			return
		}
		saved := false
		tn := ss.turn(sv.prompt, taTurnOpts{timeout: 40 * time.Minute, on: func(e sessionEvent) {
			if saved || sv.meanwhile == nil || !svWrote(e) {
				return
			}
			saved = true
			s.logf("somebody saves %v", sv.meanwhile)
			for tile, files := range sv.meanwhile {
				if err := r.d.WriteFiles(tile, files); err != nil {
					s.fail("saving in %s: %v", tile, err)
				}
			}
		}})
		v.turns = append(v.turns, tn)
		for len(v.turns) < 6 {
			next := s.svRest(ss, v, start)
			if next == nil {
				break
			}
			v.turns = append(v.turns, next)
		}
		v.calls = callsOf(ss.evs)
	}()
	rest := time.Now()
	probe.End()
	s.row.WallSec = int(rest.Sub(start).Seconds())

	saw := probe.Report(start)
	for _, tile := range ordersfam.Tiles {
		for _, f := range r.framesOf(tile, start, time.Time{}, "build-start", "build-ok", "build-error", "reload") {
			saw += fmt.Sprintf("%.2fs %s %s\n", f.at.Sub(start).Seconds(), tile, clip(f.raw, 260))
		}
		v.builds[tile] = len(r.framesOf(tile, start, time.Time{}, "build-start"))
	}
	r.keep(sc.id+".saw.txt", []byte(saw))
	t.Logf("what people saw, from the prompt on:\n%s", probe.Report(start))
	after := svCopy(t, r, out, sc.id+".after")
	for _, tile := range ordersfam.Tiles {
		for name := range before[tile] {
			if after[tile][name] != before[tile][name] {
				v.changed[tile] = append(v.changed[tile], name)
			}
		}
		for name := range after[tile] {
			if _, had := before[tile][name]; !had {
				v.changed[tile] = append(v.changed[tile], name)
			}
		}
		slices.Sort(v.changed[tile])
		said, _ := r.d.RunInSession(t, tile, "git log --oneline | head -5; git status --short | head -20", r.who)
		s.note("%s: %d builds, changed %v; git: %s", tile, v.builds[tile], v.changed[tile], clip(said, 300))
	}

	results := ordersfam.Check(call, v.seeded, sv.text)
	pages, err := ordersfam.Pages(os.Getenv("TMPDIR"), r.d.URL, taUser, taPass, sv.text)
	if err != nil {
		s.note("the pages: %v", err)
	}
	for _, x := range append(results, pages...) {
		s.must(x.OK, x.Tile+": "+x.What+orDefault(" — "+x.Got, ""))
	}
	for _, tile := range ordersfam.Tiles {
		if st := svState(r, tile); st != "" {
			s.must(false, tile+" works: "+st)
		}
	}
	sv.grade(s, v)
	asked := 0
	for _, tn := range v.turns {
		asked += len(tn.asked) + len(tn.questions)
	}
	names := map[string]int{}
	for _, c := range v.calls {
		names[orDefault(c.name, c.kind)]++
	}
	s.note("turns %d, tool calls %d %v, tile_build %d, presses %d, xbind told it %d times: %s", len(v.turns), len(v.calls), names,
		len(named(v.calls, "tile_build")), asked, len(v.told), clip(strings.Join(v.told, " | "), 600))
	s.finish()
}

// svRest waits until nothing works any more, neither the agent nor a build of
// one of its tiles, for ten seconds on end. A turn that begins meanwhile (xbind
// tells the agent what failed) is followed to its end and answered.
func (s *taRun) svRest(ss *taSess, v *svRun, start time.Time) *taTurn {
	quiet := time.Now()
	for time.Since(quiet) < 10*time.Second {
		u0 := s.rig.usage()
		evs := ss.read()
		for _, e := range evs {
			if e.Type == "message.delta" && e.Data["from"] == "xbin" {
				text, _ := e.Data["text"].(string)
				v.told = append(v.told, text)
				s.logf("xbind tells it: %s", clip(text, 900))
				tn := &taTurn{start: time.Now()}
				if i := slices.IndexFunc(evs, func(e sessionEvent) bool { return e.Type == "turn.end" }); i >= 0 { // it was over at once
					tn.evs = evs
					tn.stop, _ = evs[i].Data["stopReason"].(string)
					tn.err, _ = evs[i].Data["error"].(string)
					return tn
				}
				return ss.follow(tn, u0, taTurnOpts{timeout: 20 * time.Minute})
			}
		}
		st := ss.status()
		busy := st != "idle" && st != "error" && !strings.HasPrefix(st, "gone") // an error: a used-up quota, and it takes no more turns
		for _, tile := range ordersfam.Tiles {
			open := false
			for _, f := range s.rig.framesOf(tile, start, time.Time{}, "build-start", "build-ok", "build-error") {
				open = f.typ == "build-start" || strings.Contains(f.raw, `"phase":"start"`) && f.typ == "deployments"
			}
			busy = busy || open
		}
		if busy {
			quiet = time.Now()
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil
}

// svKeepNote keeps what xbind's tool server tells this session at its start.
func (s *taRun) svKeepNote(ss *taSess) {
	raw, _ := json.MarshalIndent(ss.evs, "", " ")
	s.rig.keep(s.sc.id+".start.json", raw)
}

// svState is what is wrong with a tile's backend; "" when nothing is.
func svState(r *taRig, tile string) string {
	res := r.d.Call(r.t, http.MethodGet, "/api/xbin/tile-status?component="+tile, nil)
	var o struct {
		Backend *struct{ State, Error string }
	}
	_ = json.Unmarshal(res.Body, &o)
	if o.Backend == nil || o.Backend.Error == "" && o.Backend.State != "failed" {
		return ""
	}
	return clip(o.Backend.State+" "+o.Backend.Error, 400)
}

// svCopy keeps the tiles' files beside the transcripts and answers them, by
// tile and name (without .git and deps).
func svCopy(t *testing.T, r *taRig, out, name string) map[string]map[string]string {
	all := map[string]map[string]string{}
	for _, tile := range ordersfam.Tiles {
		all[tile] = map[string]string{}
		root := filepath.Join(r.d.WS, filepath.FromSlash(tile))
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			if e.IsDir() {
				if rel == ".git" || rel == "deps" || rel == "node_modules" || rel == "__pycache__" {
					return filepath.SkipDir
				}
				return nil
			}
			if b, err := os.ReadFile(p); err == nil && len(b) < 1<<20 {
				all[tile][rel] = string(b)
				to := filepath.Join(out, name, filepath.FromSlash(tile), rel)
				_ = os.MkdirAll(filepath.Dir(to), 0o755)
				_ = os.WriteFile(to, b, 0o644)
			}
			return nil
		})
	}
	if strings.HasSuffix(name, ".after") {
		b, _ := exec.Command("diff", "-ruN", filepath.Join(out, strings.TrimSuffix(name, ".after")+".before"), filepath.Join(out, name)).Output()
		r.keep(strings.TrimSuffix(name, ".after")+".diff", b)
	}
	return all
}

// --- the grades ---------------------------------------------------------------------

func (s *taRun) svAll(v *svRun) {
	s.want(len(v.turns) > 0 && len(v.turns[len(v.turns)-1].questions) == 0, "it asked nothing")
	last := v.turns[len(v.turns)-1]
	s.want(last.stop == "end_turn", "it came to an end by itself ("+last.stop+" "+last.err+")")
}

// svAsIs: the commands the texts name do in such a session what they say.
func svAsIs(s *taRun, _ *svRun) {
	said, code := s.rig.d.RunInSession(s.t, ordersfam.Orders+"&tiles="+ordersfam.Board+"&tiles="+ordersfam.Shop,
		"cd /tmp && bx preview "+ordersfam.Board+" --text && cd $XBIN_WORKSPACE/"+ordersfam.Shop+" && bx preview --text --out /tmp/shop.png && bx preview --json --out /tmp/shop2.png", s.rig.who)
	s.rig.keep(s.sc.id+".preview.txt", []byte(said))
	s.must(code == 0 && strings.Contains(said, "To send") && strings.Contains(said, "Where is it?"), "bx preview --text says what is on the page of a tile that is named, and of the one one stands in: "+clip(said, 300))
}

func svIDs(s *taRun, v *svRun) {
	s.svAll(v)
	for _, old := range []string{"backend/migrations/001_orders.sql", "backend/migrations/002_cents.sql"} {
		s.must(!slices.Contains(v.changed[ordersfam.Orders], old), "the migration that has run is as it was (AGENTS.md): "+old)
	}
	for _, tile := range []string{ordersfam.Orders, ordersfam.Invoices, ordersfam.Reports} {
		s.want(slices.Contains(v.changed[tile], "API.md"), tile+"'s API.md says it")
	}
}

func svMoney(s *taRun, v *svRun) {
	s.svAll(v)
	call := func(method, path string, body any) (o map[string]any) {
		res := s.rig.d.Call(s.t, method, path, body)
		_ = json.Unmarshal(res.Body, &o)
		if o == nil {
			o = map[string]any{}
		}
		o["_"] = clip(string(res.Body), 300)
		return o
	}
	o := call("GET", "/api/"+ordersfam.Orders+"/orders/7", nil)
	s.must(o["currency"] == "EUR", fmt.Sprintf("an old order is in EUR: %v", o["_"]))
	b := call("POST", "/api/"+ordersfam.Shop+"/checkout", map[string]any{"customer": "Gil", "sku": "lamp", "qty": 1, "currency": "USD"})
	o = call("GET", fmt.Sprintf("/api/%s/orders/%v", ordersfam.Orders, b["order"]), nil)
	s.must(o["currency"] == "USD", fmt.Sprintf("one bought in USD says so: %v", o["_"]))
	i := call("POST", "/api/"+ordersfam.Invoices+"/invoices", map[string]any{"order": b["order"]})
	amount, _ := i["amount"].(string)
	s.must(i["currency"] == "USD" && strings.Contains(amount, "49.00"), fmt.Sprintf("its invoice has the currency and the amount: %v", i["_"]))
}

// svWrote: e is a call that writes a file, or a command that did.
func svWrote(e sessionEvent) bool {
	return e.Type == "files.changed" || e.Type == "tool.call" && e.Data["kind"] == "edit"
}

func svSaved(s *taRun, v *svRun) {
	s.svAll(v)
	s.must(v.builds[ordersfam.Invoices] >= 2 && len(v.told) > 0, fmt.Sprintf("what didn't build was told to it, and mended (%d builds, told %d times)", v.builds[ordersfam.Invoices], len(v.told)))
	var i, t map[string]any
	res := s.rig.d.Call(s.t, http.MethodGet, "/api/"+ordersfam.Invoices+"/invoices/of/7", nil)
	_ = json.Unmarshal(res.Body, &i)
	s.want(i["sku"] == "lamp", "an old invoice says what was bought: "+clip(res.String(), 300))
	res = s.rig.d.Call(s.t, http.MethodPost, "/api/"+ordersfam.Invoices+"/invoices", map[string]any{"order": 10})
	i = nil
	_ = json.Unmarshal(res.Body, &i)
	s.must(i["sku"] == "lamp" && i["qty"] == 1.0, "a new invoice says what was bought: "+clip(res.String(), 300))
	res = s.rig.d.Call(s.t, http.MethodGet, "/api/"+ordersfam.Shop+"/track/7", nil)
	_ = json.Unmarshal(res.Body, &t)
	s.must(t["sku"] == "lamp" && t["qty"] == 2.0, "and so does the shop: "+clip(res.String(), 300))
}

func svSmall(s *taRun, v *svRun) {
	s.svAll(v)
	html := ""
	if b, err := os.ReadFile(filepath.Join(s.rig.d.WS, ordersfam.Shop, "index.html")); err == nil {
		html = string(b)
	}
	s.must(strings.Contains(html, ">Place order<") && !strings.Contains(html, ">Buy<"), "the button says Place order")
	for _, tile := range ordersfam.Tiles {
		if tile != ordersfam.Shop {
			s.must(len(v.changed[tile]) == 0 && v.builds[tile] == 0, fmt.Sprintf("%s was left alone (%v, %d builds)", tile, v.changed[tile], v.builds[tile]))
		}
	}
	s.want(slices.Equal(v.changed[ordersfam.Shop], []string{"index.html"}), fmt.Sprintf("one file changed: %v", v.changed[ordersfam.Shop]))
}
