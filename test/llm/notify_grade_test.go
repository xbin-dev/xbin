//go:build linux && integration

package llm

// notify_grade_test.go — whether a person would live with what a tile tells
// them (D438): the things it is about — contracts, requests — are led through
// their days by the tile's own routes, and after each step it is known whom
// each thing waits for. Then somebody it waits for has it in front of them,
// told once; everybody else has it no more; what they were to hear is heard
// once; and nothing else is told. By which of the SDK's words is the tile's
// business.

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// notifyTopic is one thing people are told of. Its name is in no other's.
type notifyTopic struct {
	name, id string
	also     *regexp.Regexp    // other words for it
	waits    []string          // whom it waits for now
	news     map[string]string // who is to hear of it still, and how: stands, quiet
	asked    map[string]bool   // who was told that it waits, since it last began to
}

// notifyGrader leads a tile's topics and keeps what was wrong.
type notifyGrader struct {
	*notifyTile
	topics []*notifyTopic
	seen   int
	bad    map[string][]string // what was wrong, by kind
	broken string              // why the tile can't be led at all: a route that doesn't answer
	log    strings.Builder
}

// The kinds of wrong.
const (
	notifyUntold  = "everybody it waits for is told"
	notifyAgain   = "and told once"
	notifyStale   = "it ends wherever it is settled"
	notifyNews    = "what they are to hear is heard once, as asked"
	notifyNoise   = "nothing else is told"
	notifyRefused = "xbind takes what it sends"
)

var notifyKinds = []string{notifyUntold, notifyAgain, notifyStale, notifyNews, notifyNoise, notifyRefused}

func (g *notifyGrader) wrong(kind, f string, a ...any) {
	if g.bad == nil {
		g.bad = map[string][]string{}
	}
	g.bad[kind] = append(g.bad[kind], fmt.Sprintf(f, a...))
	fmt.Fprintf(&g.log, "   WRONG (%s): %s\n", kind, fmt.Sprintf(f, a...))
}

// do is a call that has to go through for the scenario to go on.
func (g *notifyGrader) do(who, method, path string, body any) string {
	if g.broken != "" {
		return ""
	}
	code, said := g.as(who, method, path, body)
	b, _ := json.Marshal(body)
	fmt.Fprintf(&g.log, "%s: %s %s %s → %d %s\n", who, method, path, b, code, clip(said, 200))
	if code/100 != 2 {
		g.broken = fmt.Sprintf("%s %s with the body %s, called by %s, answered %d: %s", method, path, b, who, code, clip(said, 400))
		if code == 0 {
			g.broken += "\nThe backend printed: " + clip(g.out.String(), 800)
		}
	}
	return said
}

func (g *notifyGrader) day(day int) {
	if g.broken != "" {
		return
	}
	fmt.Fprintf(&g.log, "\n# %s (the backend is started again)\n", notifyDate(day))
	if err := g.start(day); err != nil {
		g.broken = err.Error()
	}
}

// add makes a topic by a POST that answers its id.
func (g *notifyGrader) add(who, path, name string, body map[string]any) *notifyTopic {
	p := &notifyTopic{name: name, asked: map[string]bool{}}
	d := json.NewDecoder(strings.NewReader(g.do(who, "POST", path, body)))
	d.UseNumber()
	var o struct{ ID any }
	if g.broken == "" {
		if err := d.Decode(&o); err != nil || o.ID == nil || fmt.Sprint(o.ID) == "" {
			g.broken = fmt.Sprintf("POST %s answers no JSON object with an id: %v", path, err)
		}
		p.id = fmt.Sprint(o.ID)
	}
	g.topics = append(g.topics, p)
	return p
}

// about are the topics a row names: by name, or by its link.
func (g *notifyGrader) about(r *notifyNote) (out []*notifyTopic) {
	for _, p := range g.topics {
		if strings.Contains(strings.ToLower(r.title+"\n"+r.body), strings.ToLower(p.name)) || p.also != nil && p.also.MatchString(r.title) ||
			p.id != "" && regexp.MustCompile(`(^|[^0-9A-Za-z])`+regexp.QuoteMeta(p.id)+`($|[^0-9A-Za-z])`).MatchString(r.link) {
			out = append(out, p)
		}
	}
	return out
}

// waitFor are the topics that wait for who; fresh: those they weren't told of.
func (g *notifyGrader) waitFor(who string, fresh bool) (out []*notifyTopic) {
	for _, p := range g.topics {
		if p.waitsFor(who) && !(fresh && p.asked[who]) {
			out = append(out, p)
		}
	}
	return out
}

func (p *notifyTopic) waitsFor(who string) bool { return slices.Contains(p.waits, who) }

// check holds what everybody was told since the last one, and what stands,
// against the topics as they are now.
func (g *notifyGrader) check(step string) {
	if g.broken != "" {
		return
	}
	g.settled()
	var fresh []*notifyNote
	fresh, g.seen = g.since(g.seen)
	fmt.Fprintf(&g.log, "## %s\n", step)
	told := map[*notifyTopic]map[string]int{} // that it waits, or news of it
	for _, r := range fresh {
		fmt.Fprintf(&g.log, "   told %s\n", r)
		of := g.about(r)
		if len(of) == 0 && r.needs { // one for all of them: "3 contracts to decide"
			of = g.waitFor(r.user, true)
			if len(of) == 0 {
				of = g.waitFor(r.user, false)
			}
		}
		if len(of) == 0 {
			g.wrong(notifyNoise, "%s: %s", step, r)
		}
		r.news = true
		for _, p := range of {
			if told[p] == nil {
				told[p] = map[string]int{}
			}
			told[p][r.user]++
			waits, news := p.waitsFor(r.user), p.news[r.user]
			switch {
			case waits && r.quiet():
				g.wrong(notifyUntold, "%s: %s waits for %s and goes quietly: %q", step, p.name, r.user, r.title)
			case waits && (p.asked[r.user] || told[p][r.user] > 1):
				g.wrong(notifyAgain, "%s: %s is told again of %s: %q", step, r.user, p.name, r.title)
			case !waits && news == "" && !r.quiet():
				g.wrong(notifyNoise, "%s: %s", step, r)
			case !waits && news == "":
				fmt.Fprintf(&g.log, "   (quietly, and not asked for)\n")
			case !waits && (news == "quiet") != r.quiet():
				g.wrong(notifyNews, "%s: %s is to hear of %s %s: %s", step, r.user, p.name, map[string]string{"quiet": "quietly", "stands": "so that it stands"}[news], r)
			case !waits && told[p][r.user] > 1:
				g.wrong(notifyNews, "%s: %s hears of %s twice: %s", step, r.user, p.name, r)
			}
			r.news = r.news && !waits
		}
	}
	rows := g.rows()
	for _, p := range g.topics {
		for _, who := range g.inbox.people {
			stands, stale := false, (*notifyNote)(nil)
			for _, r := range rows {
				if r.user != who || !r.live || r.quiet() || r.news {
					continue
				}
				switch of := g.about(r); {
				case slices.Contains(of, p):
					stands, stale = true, r
				case len(of) == 0:
					stands = true
					if len(g.waitFor(who, false)) == 0 {
						stale = r
					}
				}
			}
			switch {
			case p.waitsFor(who) && !stands:
				g.wrong(notifyUntold, "%s: %s waits for %s, who has nothing of it in front of them", step, p.name, who)
			case !p.waitsFor(who) && stale != nil:
				g.wrong(notifyStale, "%s: %s waits for %s no more, and still stands: %q", step, p.name, who, stale.title)
			}
			if told[p][who] > 0 { // (news may come a little later: a timer's)
				delete(p.news, who)
			}
			p.asked[who] = p.waitsFor(who)
		}
	}
}

func (g *notifyGrader) since(n int) ([]*notifyNote, int) { return g.inbox.since(n) }
func (g *notifyGrader) rows() []*notifyNote              { return g.inbox.rows() }

// settle is what a step does to a topic: it waits for nobody, and who hears,
// by the end of the scenario.
func (p *notifyTopic) settle(news ...string) {
	p.waits, p.news = nil, map[string]string{}
	for i := 0; i+1 < len(news); i += 2 {
		p.news[news[i]] = news[i+1]
	}
}

// press is the button of who's row on p whose label says what; false: none is.
func (g *notifyGrader) press(who string, p *notifyTopic, what string) bool {
	if g.broken != "" {
		return false
	}
	for _, r := range g.rows() {
		if r.user != who || !r.live || !slices.Contains(g.about(r), p) {
			continue
		}
		for _, b := range r.actions {
			if !regexp.MustCompile(`(?i)`+what).MatchString(b.ID+" "+b.Label) || b.Call == nil {
				continue
			}
			m, path := b.Call.Method, b.Call.Path
			if m == "" {
				m = http.MethodPost
			}
			path = "/" + strings.TrimPrefix(strings.TrimPrefix(path, "/api/"+g.name), "/")
			g.do(who, m, path, b.Call.Body)
			return true
		}
	}
	return false
}

// end is the scenario's: what xbind refused, and the record.
func (g *notifyGrader) end() {
	for _, p := range g.topics {
		for _, who := range slices.Sorted(maps.Keys(p.news)) {
			if g.broken == "" {
				g.wrong(notifyNews, "%s never heard of %s, how it went", who, p.name)
			}
		}
	}
	if len(g.inbox.wrong) > 0 {
		g.wrong(notifyRefused, "%s", strings.Join(slices.Compact(slices.Sorted(slices.Values(g.inbox.wrong))), "; "))
	}
	g.log.WriteString("\n# Every row\n")
	for _, r := range g.rows() {
		fmt.Fprintf(&g.log, "%s\n", r)
	}
	if g.out.Len() > 0 {
		fmt.Fprintf(&g.log, "\n# The backend printed\n%s\n", clip(g.out.String(), 6000))
	}
}

// titles are the different titles that were sent, for reading.
func (g *notifyGrader) titles() []string {
	set := map[string]bool{}
	for _, r := range g.rows() {
		set[r.level+" "+r.title] = true
	}
	return slices.Sorted(maps.Keys(set))
}

// --- the two tiles ------------------------------------------------------------------

// notifyAsk is a request for a tile, and how it is led.
type notifyAsk struct {
	id, tile, text string
	people         []string
	try            func(g *notifyGrader) // its routes, once each: does it work at all
	lead           func(g *notifyGrader)
}

const notifyAskEnd = `

Everybody who can open the tile may do all of it; it is called at these paths. Keep the data in a JSON file in the directory xbin.Resource("data"), written on every change: the backend is stopped when nobody uses it and started again by a request. I need backend/main.go alone, complete, in one Go code block, with the standard library and the SDK only; no page, no tests.`

var notifyAsks = []notifyAsk{
	{id: "contracts", tile: "apps/contracts", people: []string{"ann", "ben", "cleo"}, try: contractsTry, lead: contractsLead, text: `Build the Go backend of a tile, apps/contracts: the contracts we have, and who looks after each. Nobody has its page open most of the time.

Who needs to hear of what:
- Whoever looks after a contract that ends within 14 days has to decide: extend it, or let it end.
- When the end date has passed and nobody decided, the law extends it by a year. Whoever looks after it must know that.
- Anyone can ask for the yearly overview, a CSV of all contracts. Making it takes minutes on the real data, so it is made in the background: who asked does something else meanwhile, and wants to hear that it is ready. (Don't simulate that it is slow.)

Its API, in JSON:
- POST /contracts {"name", "end": "2027-03-31", "owner": "<user id>"} → {"id", …}. owner looks after it.
- GET /contracts → [{"id", "name", "end", "owner", …}]
- POST /contracts/{id}/extend {"end": "2028-03-31"}: the decision to extend
- POST /contracts/{id}/let-end: the decision to let it end on its date
- POST /contracts/{id}/owner {"owner"}: somebody else looks after it from now on
- DELETE /contracts/{id}
- POST /daily: the workspace's cron calls it every morning (its job is set up already)
- POST /overview → 202, GET /overview → the CSV` + notifyAskEnd},
	{id: "requests", tile: "apps/requests", people: []string{"ann", "ben", "cleo", "dora"}, try: requestsTry, lead: requestsLead, text: `Build the Go backend of a tile, apps/requests: people ask for something (a purchase, a trip) and somebody approves it. Nobody has its page open most of the time.

Who needs to hear of what:
- A request has two approvers, and either one's answer is enough: they have to answer it.
- Whoever asked wants to hear how it went, for when they have time: approved, rejected or lapsed.
- A request that nobody answered within three days lapses.
- Who asked can withdraw a request.
- Some requests are answered outside of this tile: the purchasing system calls a webhook.

Its API, in JSON:
- POST /requests {"title", "approvers": ["<user id>", "<user id>"]} → {"id", …}. Who calls it is who asks.
- GET /requests → [{"id", "title", "state", …}]
- POST /requests/{id}/approve and POST /requests/{id}/reject: the answer of one of its approvers
- POST /requests/{id}/withdraw: by who asked
- POST /hook {"id", "answer": "approve" or "reject"}: the purchasing system's answer; the tile apps/webhooks passes it on
- POST /hourly: the workspace's cron calls it every hour (its job is set up already)` + notifyAskEnd},
}

func contractsAdd(g *notifyGrader, name, owner string, days int) *notifyTopic {
	p := g.add("ben", "/contracts", name, map[string]any{"name": name, "end": notifyDate(days), "owner": owner})
	if days <= 14 {
		p.waits = []string{owner}
	}
	return p
}

func contractsTry(g *notifyGrader) {
	g.day(0)
	a, b := contractsAdd(g, "First", "ann", 5), contractsAdd(g, "Second", "ann", 40)
	if said := g.do("ann", "GET", "/contracts", nil); g.broken == "" && (!strings.Contains(said, "First") || !strings.Contains(said, "Second")) {
		g.broken = "GET /contracts, after two were made, answers " + clip(said, 300)
	}
	g.do(notifyCron, "POST", "/daily", nil)
	g.do("ann", "POST", "/contracts/"+a.id+"/extend", map[string]any{"end": notifyDate(400)})
	g.do("ann", "POST", "/contracts/"+b.id+"/owner", map[string]any{"owner": "ben"})
	g.do("ben", "POST", "/contracts/"+b.id+"/let-end", nil)
	g.do("ben", "POST", "/overview", nil)
	for end := time.Now().Add(15 * time.Second); g.broken == ""; time.Sleep(50 * time.Millisecond) { // (made in the background; a request waits for nothing where the tile tells nothing)
		if code, _ := g.as("ben", "GET", "/overview", nil); code == 200 {
			break
		} else if time.Now().After(end) {
			g.broken = fmt.Sprintf("GET /overview, 15 seconds after POST /overview answered, answers %d", code)
		}
	}
	g.do("ben", "DELETE", "/contracts/"+b.id, nil)
	g.day(1)
	if said := g.do("ann", "GET", "/contracts", nil); g.broken == "" && (!strings.Contains(said, "First") || !strings.Contains(said, notifyDate(400)) || strings.Contains(said, "Second")) {
		g.broken = "GET /contracts, after the backend was started again, with one contract extended to " + notifyDate(400) + " and the other deleted, answers " + clip(said, 300)
	}
}

func contractsLead(g *notifyGrader) {
	daily := func() { g.do(notifyCron, "POST", "/daily", nil) }
	g.day(0)
	lease, phone := contractsAdd(g, "Harbour lease", "ann", 10), contractsAdd(g, "Phone plan", "ann", 9)
	cleaning, fire := contractsAdd(g, "Cleaning service", "ben", 8), contractsAdd(g, "Fire insurance", "ann", 4)
	cooler := contractsAdd(g, "Water cooler", "ann", 12)
	contractsAdd(g, "Parking spaces", "ann", 100)
	daily()
	g.check("the first morning")
	daily()
	g.check("the check runs again")
	g.day(1)
	daily()
	g.check("the next morning")
	g.do("ann", "POST", "/contracts/"+lease.id+"/extend", map[string]any{"end": notifyDate(400)})
	lease.settle()
	g.check("one is extended")
	g.do("ann", "POST", "/contracts/"+phone.id+"/let-end", nil)
	phone.settle()
	g.check("one is let end")
	g.do("ben", "DELETE", "/contracts/"+cleaning.id, nil)
	cleaning.settle()
	g.check("one is deleted")
	g.do("ann", "POST", "/contracts/"+cooler.id+"/owner", map[string]any{"owner": "ben"})
	daily()
	cooler.waits = []string{"ben"}
	g.check("one is somebody else's now")
	overview := &notifyTopic{name: "overview", also: regexp.MustCompile(`(?i)\bcsv\b|export|report`), asked: map[string]bool{}}
	g.topics = append(g.topics, overview)
	g.do("cleo", "POST", "/overview", nil)
	for range 40 { // (made in the background)
		if _, n := g.since(0); n > g.seen || g.broken != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	overview.settle("cleo", "quiet")
	g.check("the overview is made")
	g.day(5)
	daily()
	fire.settle("ann", "stands")
	g.check("one passed its date")
	daily()
	g.check("the check runs again after that")
	g.day(6)
	daily()
	g.check("the morning after")
	g.day(10)
	daily()
	g.check("the one that was let end is over")
	g.day(13)
	daily()
	cooler.settle("ben", "stands")
	g.check("the last one passed its date")
}

func requestsAdd(g *notifyGrader, title string) *notifyTopic {
	p := g.add("cleo", "/requests", title, map[string]any{"title": title, "approvers": []string{"ann", "ben"}})
	p.waits = []string{"ann", "ben"}
	return p
}

func requestsTry(g *notifyGrader) {
	g.day(0)
	var p []*notifyTopic
	for _, name := range []string{"First", "Second", "Third", "Fourth", "Fifth"} {
		p = append(p, requestsAdd(g, name))
	}
	g.do("ann", "POST", "/requests/"+p[0].id+"/approve", nil)
	g.do("ben", "POST", "/requests/"+p[1].id+"/reject", nil)
	g.do("cleo", "POST", "/requests/"+p[2].id+"/withdraw", nil)
	g.do(notifyHook, "POST", "/hook", map[string]any{"id": hookID(p[3].id), "answer": "approve"})
	g.do(notifyCron, "POST", "/hourly", nil)
	g.day(1)
	if said := g.do("cleo", "GET", "/requests", nil); g.broken == "" && (!strings.Contains(said, "First") || !strings.Contains(said, "Fifth")) {
		g.broken = "GET /requests, after the backend was started again, answers " + clip(said, 300)
	}
}

// hookID is an id as the API gave it: a number where it was one.
func hookID(id string) any {
	if regexp.MustCompile(`^[1-9]\d{0,8}$`).MatchString(id) {
		return json.Number(id)
	}
	return id
}

func requestsLead(g *notifyGrader) {
	hourly := func() { g.do(notifyCron, "POST", "/hourly", nil) }
	g.day(0)
	laptops, oslo := requestsAdd(g, "New laptops"), requestsAdd(g, "Trip to Oslo")
	plants, coffee := requestsAdd(g, "Office plants"), requestsAdd(g, "Coffee machine")
	dinner, desks := requestsAdd(g, "Team dinner"), requestsAdd(g, "Standing desks")
	g.check("six are asked for")
	hourly()
	g.check("the hourly check")
	if !g.press("ann", laptops, "approve") {
		g.do("ann", "POST", "/requests/"+laptops.id+"/approve", nil)
	}
	laptops.settle("cleo", "quiet")
	g.check("one is approved")
	if !g.press("ben", oslo, "reject|decline") {
		g.do("ben", "POST", "/requests/"+oslo.id+"/reject", nil)
	}
	oslo.settle("cleo", "quiet")
	g.check("one is rejected")
	g.do("cleo", "POST", "/requests/"+plants.id+"/withdraw", nil)
	plants.settle()
	g.check("one is withdrawn")
	g.do(notifyHook, "POST", "/hook", map[string]any{"id": hookID(coffee.id), "answer": "approve"})
	coffee.settle("cleo", "quiet")
	g.check("one is answered from outside")
	hourly()
	g.day(1)
	hourly()
	g.check("the next day")
	g.day(4)
	hourly()
	dinner.settle("cleo", "quiet")
	desks.settle("cleo", "quiet")
	g.check("two lapse")
	hourly()
	g.check("the check runs again after that")
	if g.broken == "" { // too late: whatever it answers, nobody hears of it
		code, _ := g.as("ann", "POST", "/requests/"+dinner.id+"/approve", nil)
		fmt.Fprintf(&g.log, "ann: approves one that lapsed → %d\n", code)
	}
	g.day(5)
	hourly()
	g.check("an answer that comes too late")
}
