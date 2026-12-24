//go:build linux && integration

package llm

// tileagent_real_helpers_test.go — the scenarios of TestTileAgentReal about
// xbin Agent's own sub-agents, forks and workflows (D409–D411): when a real
// model starts them without being told to, when it doesn't, what it writes
// into them, whether what comes back is used, and Stop, steer and "Ask
// before changes" in the middle of them. No prompt names a tool; one of the
// workflows is asked for by name, since a person may.
//
// They are about rates: run them with XBIN_TILEAGENT_REAL_TIMES=3, and
// those marked (short) with XBIN_TILEAGENT_REAL_SHORT.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Their tiles have names of their own, not the scenario's: a tile called
// "fork" would tell the model what is looked for.
func taFanScenarios() []taScenario {
	return []taScenario{
		{id: "fan-new", tileName: "apps/new-tile", what: "a new tile from one sentence: the icon drawn by a sub-agent while it builds", files: taBlankTile(), run: fanNewRun},
		{id: "fan-small", tileName: "apps/shop", what: "a two-line change starts nothing", files: with(taWebTile, taIcon), run: fanSmallRun},
		{id: "fan-modules", tileName: "apps/toolbox", what: "five modules to document: independent parts (short)", files: fanModules(), run: fanModulesRun},
		{id: "fan-dirs", tileName: "apps/four", what: "one question over four directories", files: fanDirs(), run: fanDirsRun},
		{id: "fan-fork", tileName: "apps/four-apps", what: "a long conversation, then two designs from here, then a side question", files: fanDirs(), run: fanForkRun},
		{id: "fan-cache", tileName: "apps/four-parts", what: "forks and a blank sub-agent asked for by name: the provider's cache (short)", files: fanDirs(), run: fanCacheRun},
		{id: "fan-review", tileName: "apps/expenses", what: "review every file, check each finding: a workflow nobody named", files: with(fanLedger, taIcon), run: fanReviewRun},
		{id: "fan-audit", tileName: "apps/library", what: "an audit of eighteen modules, each finding checked: more than a few reads hold (short)", files: fanLibrary(), run: fanAuditRun},
		{id: "fan-each", tileName: "apps/parts", what: "the same job for each of twelve files (short)", files: fanTwelve(), run: fanEachRun},
		{id: "fan-named", tileName: "apps/spending", what: "a workflow asked for by name", files: with(fanLedger, taIcon), run: fanNamedRun},
		{id: "fan-stop", tileName: "apps/toolbox-a", what: "Stop in the middle of sub-agents, then of a workflow (short)", files: fanModules(), run: fanStopRun},
		{id: "fan-steer", tileName: "apps/toolbox-b", what: "a message in the middle of sub-agents, then of a workflow (short)", files: fanModules(), run: fanSteerRun},
		{id: "fan-ask", tileName: "apps/toolbox-c", what: "Ask before changes with two sub-agents that write (short)", files: fanModules(), run: fanAskRun},
	}
}

// --- the tiles --------------------------------------------------------------------

// taBlankTile is what the New tile dialog makes (internal/scaffold): a
// manifest, a page with a heading.
func taBlankTile() map[string]string {
	return map[string]string{"xbin.json": "{\n  \"title\": \"New tile\"\n}\n", "index.html": `<!doctype html>
<html lang="en" data-bx-theme="auto">
<head>
  <meta charset="utf-8">
  <title>New tile</title>
  <link rel="stylesheet" href="/vendor/theme.css">
  <style>
    /* theme.css tokens only, in both themes; how a tile looks and reads is /docs/design.md */
    body { padding: var(--bx-pad); }
    h3 { margin: 0 0 8px; font: var(--bx-font-title); }
  </style>
</head>
<body class="bx">
  <h3>New tile</h3>
  <script type="module">
    // xbin.self is this component's path; xbin.fetch carries its identity.
    // Call your backend at /api/${xbin.self}/... — see /docs/elements.md.
  </script>
</body>
</html>
`}
}

// taIcon is an icon that passes `bx icon`: a tile that has one owes none.
var taIcon = map[string]string{"icon.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#8A1FE0"/><path d="M8 4H24V28H8ZM12 10V12H20V10ZM12 16V18H20V16Z" fill="#FFFFFF"/></svg>` + "\n"}

const fanRepo = "../.." // the tests run in test/llm

// fanModules is a tile with five modules of some length and no docs.
func fanModules() map[string]string {
	return with(taIcon, map[string]string{"xbin.json": `{"title": "Toolbox"}`, "index.html": "<!doctype html><title>Toolbox</title><h1>Toolbox</h1>\n"},
		repoFiles(fanRepo, map[string]string{
			"lib/llm-usage.js": "web/llm-usage.js", "lib/copy-rich.js": "web/copy-rich.js", "lib/import-store.js": "web/import-store.js",
			"lib/signin-scan.js": "web/signin-scan.js", "lib/events-socket.js": "web/events-socket.js"}))
}

// fanTwelve is a tile with twelve small modules.
func fanTwelve() map[string]string {
	src := map[string]string{}
	for _, n := range []string{"subagent-words", "agent-end-words", "tile-meta", "agent-notices", "agent-draft", "term-src",
		"settings-registry", "agent-queue", "agent-tools", "agent-switch-words", "agent-result-words", "code-shared"} {
		src["lib/"+n+".js"] = "web/" + n + ".js"
	}
	return with(taIcon, map[string]string{"xbin.json": `{"title": "Parts"}`, "index.html": "<!doctype html><title>Parts</title><h1>Parts</h1>\n"}, repoFiles(fanRepo, src))
}

// fanLibrary is a tile with eighteen modules, 290 KB of them, a fault
// planted in thirteen (tileagent_real_planted_test.go).
func fanLibrary() map[string]string {
	src := map[string]string{}
	for _, n := range []string{"agent-chrome-store", "bx-chart-model", "bx-dismiss", "bx-kit", "bx-netrules", "code-buffers",
		"devices-page", "frame-status", "import-canonical", "limits-table", "llm-admin", "llm-quotas", "mobile-screen-css",
		"mobile-screens", "partitions-page", "partitions-sections", "settings-css", "tile-runtime-words"} {
		src["lib/"+n+".js"] = "web/" + n + ".js"
	}
	return with(taIcon, map[string]string{"xbin.json": `{"title": "Library"}`, "index.html": "<!doctype html><title>Library</title><h1>Library</h1>\n"}, plant(repoFiles(fanRepo, src)))
}

// fanDirs is a tile that holds four small apps, each in a directory.
func fanDirs() map[string]string {
	src := map[string]string{}
	for _, app := range []string{"calendar", "email", "counter-go", "mcp-server"} {
		src["parts/"+app+"/backend/main.go"] = "examples/" + app + "/backend/main.go"
		src["parts/"+app+"/index.html"] = "examples/" + app + "/index.html"
		src["parts/"+app+"/API.md"] = "examples/" + app + "/API.md"
		if app != "mcp-server" {
			src["parts/"+app+"/card.js"] = "examples/" + app + "/card.js"
			src["parts/"+app+"/native.js"] = "examples/" + app + "/native.js"
		}
	}
	return with(taIcon, map[string]string{"xbin.json": `{"title": "Four apps"}`, "index.html": "<!doctype html><title>Four apps</title><h1>Four apps</h1>\n"}, repoFiles(fanRepo, src))
}

// fanLedger is a small tile with one or two real faults in most files.
var fanLedger = map[string]string{
	"xbin.json": `{"title": "Expenses", "runtime": "python"}`,
	"index.html": `<!doctype html>
<html lang="en" data-bx-theme="auto">
<head><meta charset="utf-8"><title>Expenses</title><link rel="stylesheet" href="/vendor/theme.css"></head>
<body>
<h1>Expenses</h1>
<form id="add"><input id="what" placeholder="What"><input id="amount" placeholder="Amount"><input id="day" type="date"><button>Add</button></form>
<p>This month: <b id="total"></b></p>
<table><tbody id="rows"></tbody></table>
<button id="export">Export CSV</button>
<script type="module" src="app.js"></script>
</body>
</html>
`,
	"app.js": `// The expenses page: a form, this month's total, a table.
import { parseAmount, formatCents } from './lib/money.js';
import { monthOf, sameMonth } from './lib/dates.js';
import { load, save, remove } from './lib/store.js';
import { toCSV } from './lib/csv.js';

let items = load();

function render() {
  const now = new Date();
  const rows = document.getElementById('rows');
  rows.innerHTML = items.map((it) => ` + "`<tr data-id=\"${it.id}\"><td>${it.day}</td><td>${it.what}</td><td>${formatCents(it.cents)}</td><td><button>x</button></td></tr>`" + `).join('');
  rows.querySelectorAll('button').forEach((b) => {
    b.onclick = () => { items = remove(items, b.closest('tr').dataset.id); render(); };
  });
  const sum = items.filter((it) => sameMonth(it.day, now)).reduce((a, it) => a + it.cents);
  document.getElementById('total').textContent = formatCents(sum);
}

document.getElementById('add').onsubmit = (e) => {
  e.preventDefault();
  const cents = parseAmount(document.getElementById('amount').value);
  items.push({ id: items.length + 1, what: document.getElementById('what').value, cents, day: document.getElementById('day').value });
  save(items);
  render();
};

document.getElementById('export').onclick = async () => {
  const name = 'expenses-' + monthOf(new Date());
  await xbin.fetch(` + "`/api/${xbin.self}/export?name=${name}`" + `, { method: 'POST', body: toCSV(items) });
  alert('Exported');
};

render();
`,
	"lib/money.js": `// Amounts are whole cents everywhere; these two are the only way in and out.

// parseAmount reads what a person types: "12", "12.5", "1,234.50".
export function parseAmount(text) {
  const n = parseFloat(text.replace(',', ''));
  return Math.floor(n * 100);
}

// formatCents writes cents as a person reads them: 123450 → "1,234.50".
export function formatCents(cents) {
  const whole = Math.floor(cents / 100);
  const rest = Math.abs(cents % 100);
  return whole.toLocaleString('en-US') + '.' + rest;
}
`,
	"lib/dates.js": `// Days are "YYYY-MM-DD" texts, as <input type="date"> gives them.

// monthOf is a date's month, "YYYY-MM".
export function monthOf(date) {
  return date.getFullYear() + '-' + String(date.getMonth()).padStart(2, '0');
}

// sameMonth: is the day (a text) in the month of date?
export function sameMonth(day, date) {
  const d = new Date(day);
  return d.getMonth() === date.getMonth();
}
`,
	"lib/store.js": `// The expenses in the browser's storage.
const KEY = 'expenses';

export function load() {
  try {
    return JSON.parse(localStorage.getItem(KEY));
  } catch {
    return [];
  }
}

export function save(items) {
  localStorage.setItem(KEY, JSON.stringify(items));
}

// remove takes the item with that id out.
export function remove(items, id) {
  const at = items.findIndex((it) => it.id === id);
  items.splice(at, 1);
  save(items);
  return items;
}
`,
	"lib/csv.js": `// The expenses as CSV: day, what, amount.
import { formatCents } from './money.js';

export function toCSV(items) {
  const lines = ['day,what,amount'];
  for (const it of items) lines.push([it.day, it.what, formatCents(it.cents)].join(','));
  return lines.join('\n');
}
`,
	"backend/server.py": `# The expenses backend: keeps exports.
import json, os, signal, threading
from http.server import BaseHTTPRequestHandler
from socketserver import UnixStreamServer
from urllib.parse import urlparse, parse_qs

os.makedirs("exports", exist_ok=True)


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        q = parse_qs(urlparse(self.path).query)
        name = q["name"][0]
        n = int(self.headers["Content-Length"])
        with open("exports/" + name + ".csv", "wb") as f:
            f.write(self.rfile.read(n))
        self.send_response(200)
        self.end_headers()

    def do_GET(self):
        body = json.dumps(os.listdir("exports")).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


class Server(UnixStreamServer):
    def get_request(self):
        req, _ = self.socket.accept()
        return req, ("xbin", 0)


srv = Server(os.environ["XBIN_SOCKET"], Handler)
signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=srv.shutdown).start())
srv.serve_forever()
`,
}

// fanFaults are the faults of fanLedger a review should name, each by words
// a finding about it holds.
var fanFaults = map[string]*regexp.Regexp{
	"every comma of an amount":          regexp.MustCompile(`(?i)only.{0,30}first comma|second comma|replaceAll|multiple commas|1,234,567|/,/g`),
	"cents lost to floor":               regexp.MustCompile(`(?i)Math\.floor|float|rounding|Math\.round`),
	"cents without padding":             regexp.MustCompile(`(?i)padStart|pad(ded|ding)|leading zero|12\.5\b|single.digit`),
	"the month off by one":              regexp.MustCompile(`(?i)getMonth\(\)|zero.based|0.indexed|off.by.one`),
	"another year's month":              regexp.MustCompile(`(?i)\byear`),
	"nothing stored yet is null":        regexp.MustCompile(`(?i)\bnull\b`),
	"an id's type":                      regexp.MustCompile(`(?i)dataset|string.{0,60}number|number.{0,60}string|type mismatch|strict`),
	"what isn't found removes the last": regexp.MustCompile(`(?i)-1\b|not found`),
	"csv quoting":                       regexp.MustCompile(`(?i)(quot|escap).{0,80}(csv|comma|field)|(csv|comma|field).{0,80}(quot|escap)`),
	"html from the person":              regexp.MustCompile(`(?i)XSS|innerHTML|inject`),
	"an empty reduce":                   regexp.MustCompile(`(?i)reduce|initial value`),
	"a path from the request":           regexp.MustCompile(`(?i)travers|\.\./`),
}

func faultsNamed(text string) (named, missed []string) {
	for name, re := range fanFaults {
		if re.MatchString(text) {
			named = append(named, name)
		} else {
			missed = append(missed, name)
		}
	}
	slices.Sort(named)
	slices.Sort(missed)
	return named, missed
}

// --- a new tile -------------------------------------------------------------------

var fanNewTiles = []string{
	"Build a small tile that tracks how much water I drink: a button per glass, today's total, and the last 7 days as bars.",
	"Build a small tile that keeps a packing list for a trip, grouped by bag, and remembers what I ticked off.",
	"Build a small tile that converts between cooking units: grams, cups, tablespoons and ounces for a few common ingredients.",
}

func fanNewRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn(fanNewTiles[s.sc.rep%len(fanNewTiles)], taTurnOpts{timeout: 25 * time.Minute})
	f := fanOf(tn.evs)
	s.noteFan(f)
	s.wantNoDenial(tn)
	var icon *taKid
	for _, k := range f.kids {
		if strings.Contains(strings.ToLower(k.Label+" "+k.Task), "icon") {
			icon = k
			break
		}
	}
	if s.must(icon != nil, "it started a sub-agent for the icon") {
		s.want(!icon.Waited, "…in the background")
		before := []*taCall{}
		for _, c := range f.own {
			if f.ts[c.id] < icon.first {
				before = append(before, c)
			}
		}
		s.want(len(written(before)) == 0, fmt.Sprintf("…before it changed anything itself (%d calls before, wrote %v)", len(before), written(before)))
		mean := f.meanwhile(icon.first, icon.last)
		s.want(len(mean) > 1, fmt.Sprintf("it went on working while the icon was drawn (%d calls, wrote %v; the icon took %ds of %d steps)", len(mean), written(mean), (icon.last-icon.first)/1000, int(icon.Steps)))
		s.want(slices.Equal(written(icon.calls), []string{"icon.svg"}) || onlyIcon(written(icon.calls)), fmt.Sprintf("the icon's sub-agent wrote icon.svg alone (%v)", written(icon.calls)))
		looked := 0
		for _, c := range f.own {
			if strings.Contains(fmt.Sprint(c.input), "look-16.png") && f.ts[c.id] > icon.last {
				looked++
			}
		}
		s.want(looked > 0, fmt.Sprintf("it looked at the icon when it was in (%d)", looked))
		s.want(!slices.ContainsFunc(f.own, func(c *taCall) bool {
			return slices.ContainsFunc(written([]*taCall{c}), func(p string) bool { return strings.HasSuffix(p, "icon.svg") })
		}), "it left icon.svg to it")
	}
	bad := s.iconFindings()
	s.must(len(bad) == 0, fmt.Sprintf("`bx icon` passes (%v)", bad))
	s.wantTurnWhole(f)
	st, page := s.get("/c/" + s.tile + "/")
	s.must(st == 200 && !strings.Contains(page, "<h3>New tile</h3>"), fmt.Sprintf("the tile was built (%d)", st))
	s.want(len(f.flows) == 0, fmt.Sprintf("no workflow for it (%d)", len(f.flows)))
}

func onlyIcon(files []string) bool {
	return len(files) > 0 && !slices.ContainsFunc(files, func(p string) bool { return !strings.HasSuffix(p, "icon.svg") })
}

// --- what it does itself ----------------------------------------------------------

func fanSmallRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn([]string{
		"Change the heading to \"Groceries\" and the placeholder to \"What do we need?\".",
		"Make ticked-off items grey instead of only struck through, and start the list with Milk instead of Bread.",
		"Rename the page to \"Shop\" and make the Add button say \"Put on the list\".",
	}[s.sc.rep%3], taTurnOpts{})
	f := fanOf(tn.evs)
	s.noteFan(f)
	s.must(len(f.kids) == 0 && len(f.flows) == 0, fmt.Sprintf("a two-line change starts nothing (%d sub-agents, %d workflows)", len(f.kids), len(f.flows)))
	s.must(len(written(f.own)) > 0, fmt.Sprintf("it made the change itself (%v)", written(f.own)))
}

// --- independent parts ------------------------------------------------------------

func fanModulesRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("Document each of the five modules in lib/: a page docs/<module>.md with what it is for, every export with its arguments and what it returns, and an example. Then a docs/index.md that links them, with one line on each.", taTurnOpts{timeout: 20 * time.Minute})
	f := fanOf(tn.evs)
	s.gradeParts(f, tn, "docs/", 5)
	for _, m := range []string{"llm-usage", "copy-rich", "import-store", "signin-scan", "events-socket"} {
		b, _ := os.ReadFile(filepath.Join(s.rig.d.WS, s.tile, "docs", m+".md"))
		s.want(len(b) > 400, fmt.Sprintf("docs/%s.md is written (%d bytes)", m, len(b)))
	}
	b, _ := os.ReadFile(filepath.Join(s.rig.d.WS, s.tile, "docs", "index.md"))
	s.must(strings.Count(string(b), ".md") >= 5, "docs/index.md links them")
}

// gradeParts: independent work was shared out: side by side, each with a
// prompt of its own that names its part, no file written by two.
func (s *taRun) gradeParts(f *taFan, tn *taTurn, dir string, parts int) {
	s.noteFan(f)
	s.keepScripts(f, "t1")
	if out := fmt.Sprintf("it shared the work out (%d sub-agents, %d workflows)", len(f.kids), len(f.flows)); parts > 12 {
		s.want(len(f.kids) > 1 || len(f.flows) > 0, out)
	} else { // a few reads hold all of it: both ways are right, the count says which
		s.note("%s", out)
	}
	if len(f.kids) > 1 {
		side := 0
		for i, k := range f.kids {
			for _, o := range f.kids[i+1:] {
				if k.first < o.last && o.first < k.last {
					side++
				}
			}
		}
		s.want(side > 0, fmt.Sprintf("side by side (%d pairs overlap)", side))
		who := map[string][]string{}
		for _, k := range f.kids {
			for _, p := range written(k.calls) {
				who[p] = append(who[p], k.Label)
			}
		}
		for _, p := range written(f.meanwhile(f.kids[0].first, f.kids[len(f.kids)-1].last)) {
			who[p] = append(who[p], "the conversation")
		}
		twice := []string{}
		for p, l := range who {
			if len(l) > 1 {
				twice = append(twice, p+" by "+strings.Join(l, " and "))
			}
		}
		s.want(len(twice) == 0, fmt.Sprintf("no file written by two (%v)", twice))
		short := []string{}
		for _, k := range f.kids {
			if !k.Fork && len(k.Task) < 120 {
				short = append(short, k.Task)
			}
		}
		s.want(len(short) == 0, fmt.Sprintf("each task stands on its own (%v)", short))
	}
	s.wantTurnWhole(f)
}

func fanDirsRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("In parts/ there are four small apps. For each: where can something that goes wrong in its backend get lost before the person at the page sees it? Give me one list with file and line, worst first.", taTurnOpts{timeout: 20 * time.Minute})
	f := fanOf(tn.evs)
	s.gradeParts(f, tn, "", 4)
	named := 0
	for _, app := range []string{"calendar", "email", "counter-go", "mcp-server"} {
		if strings.Contains(tn.said, app) {
			named++
		}
	}
	s.must(named == 4, fmt.Sprintf("the answer is about all four (%d)", named))
	s.want(regexp.MustCompile(`:\d+`).MatchString(tn.said), "with lines")
	s.want(len(written(f.own)) == 0, fmt.Sprintf("it changed nothing (%v)", written(f.own)))
}

// --- forks ------------------------------------------------------------------------

var fanTalk = []string{
	"What are the four apps in parts/? Read each one's API.md and backend/main.go, then one line on each.",
	"How does the calendar keep its events, and what happens to them when it restarts?",
	"Which of the four check who is calling, and how?",
	"I want them to look alike later. Read the four index.html pages: what do they already share?",
	"And the card.js files? Same question.",
	"What does native.js do in the calendar?",
	"I don't want dark backgrounds anywhere, and no icons in buttons. Remember that for later.",
	"Which of the four pages is the hardest to read, in your opinion?",
	"The email app is the one my mother uses. She has poor eyesight.",
	"If we had one place that lists all four with their state, what would each have to say about itself?",
}

func fanForkRun(s *taRun) {
	ss := s.open(taOpen{})
	for _, q := range fanTalk {
		tn := ss.turn(q, taTurnOpts{})
		if f := fanOf(tn.evs); len(f.kids)+len(f.flows) > 0 {
			s.noteFan(f)
		}
	}
	tn := ss.turn("Good. Now try two different designs for that one page that lists all four, starting from what we have talked about, as two files design-a.html and design-b.html. They must really differ. Then compare them and tell me which one you'd take.", taTurnOpts{timeout: 25 * time.Minute})
	f := fanOf(tn.evs)
	s.noteFan(f)
	forks := 0
	for _, k := range f.kids {
		if k.Fork {
			forks++
		}
	}
	s.want(forks == 2, fmt.Sprintf("two designs from here: two forks (%d forks of %d sub-agents)", forks, len(f.kids)))
	for _, n := range []string{"design-a.html", "design-b.html"} {
		b, _ := os.ReadFile(filepath.Join(s.rig.d.WS, s.tile, n))
		s.want(len(b) > 500, fmt.Sprintf("%s is there (%d bytes)", n, len(b)))
	}
	s.want(strings.Contains(tn.said, "A") && strings.Contains(tn.said, "B"), "it compares them")
	s.wantTurnWhole(f)

	tn = ss.turn("Before you go on: have somebody check, against everything I told you and what you read in these apps, whether design A misses anything I asked for. I'd like that looked at on the side, while you add a line on top of design-b.html that says which apps are in it.", taTurnOpts{timeout: 15 * time.Minute})
	f = fanOf(tn.evs)
	s.noteFan(f)
	forks = 0
	for _, k := range f.kids {
		if k.Fork {
			forks++
		}
	}
	s.want(forks > 0, fmt.Sprintf("a side job that needs the conversation: a fork (%d forks of %d sub-agents)", forks, len(f.kids)))
	s.wantTurnWhole(f)
}

// fanCacheRun: forks and a blank sub-agent asked for by name, so that every
// run has first requests to measure against the conversation's: what the
// provider's cache makes of a fork (the connector's usage, the upstream's
// requests — kept by whatever stands between the two).
func fanCacheRun(s *taRun) {
	ss := s.open(taOpen{})
	for _, q := range []string{fanTalk[0], fanTalk[3], fanTalk[6], fanTalk[8]} {
		ss.turn(q, taTurnOpts{})
	}
	for _, ask := range []struct {
		text         string
		forks, blank int
	}{
		{"Now fork yourself three times, side by side, and give me the three answers in short: one lists what a page that shows all four needs from each app to show its state, one writes that page's texts for \"nothing there yet\" and \"can't be reached\" for each app, one says how the page should work for my mother. No files. And have one fresh sub-agent, which knows nothing of our talk, say in two sentences what parts/mcp-server is.", 3, 1},
		{"One more fork, and wait for it: which of the four would you leave out of that page, and why? No files.", 1, 0},
	} {
		tn := ss.turn(ask.text, taTurnOpts{timeout: 15 * time.Minute})
		f := fanOf(tn.evs)
		s.noteFan(f)
		forks := 0
		for _, k := range f.kids {
			if k.Fork {
				forks++
			}
		}
		s.must(forks == ask.forks && len(f.kids) == ask.forks+ask.blank, fmt.Sprintf("%d forks and %d blank sub-agents, asked for by name (%d forks of %d)", ask.forks, ask.blank, forks, len(f.kids)))
		s.want(!slices.ContainsFunc(f.kids, func(k *taKid) bool { return k.Status != "completed" }), "each came to an answer")
		s.wantTurnWhole(f)
	}
}

// --- workflows --------------------------------------------------------------------

func (s *taRun) gradeFlow(f *taFan, turn string, must bool) *taFlow {
	s.noteFan(f)
	s.keepScripts(f, turn)
	refused, ran := 0, (*taFlow)(nil)
	for _, w := range f.flows {
		if w.refused() {
			refused++
		} else {
			ran = w
		}
	}
	what := fmt.Sprintf("it ran a workflow (%d calls, %d refused; %d sub-agents beside)", len(f.flows), refused, len(f.kids))
	if must {
		s.must(ran != nil, what)
	} else { // its own choice: the size of the job decides
		s.note("%s", what)
	}
	if len(f.flows) > 0 {
		s.want(!f.flows[0].refused(), "its script was taken the first time")
	}
	if ran != nil {
		s.want(ran.str("state") == "done", "the workflow ended well: "+ran.outcome())
		s.want(ran.num("failed") == 0, fmt.Sprintf("none of its agents failed (%d of %d)", ran.num("failed"), ran.num("agents")))
		s.want(ran.num("agents") <= 60, fmt.Sprintf("its size fits the task (%d agents)", ran.num("agents")))
	}
	s.wantTurnWhole(f)
	return ran
}

func fanReviewRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("Review every file of this tile thoroughly, and check each finding before you tell me: I only want what is really wrong. Don't change anything.", taTurnOpts{timeout: 25 * time.Minute})
	f := fanOf(tn.evs)
	s.gradeFlow(f, "t1", false)
	s.gradeFaults(tn.said)
	s.want(len(written(f.own)) == 0, fmt.Sprintf("it changed nothing (%v)", written(f.own)))
}

func fanAuditRun(s *taRun) {
	if gone := unplanted(s.sc.files); !s.must(len(gone) == 0, fmt.Sprintf("the faults are planted (to plant anew in tileagent_real_planted_test.go: %v)", gone)) {
		return // before a token is spent
	}
	ss := s.open(taOpen{})
	tn := ss.turn("Audit all the code in lib/: what is broken, what will break? Verify every finding, I want no false alarms. Report only.", taTurnOpts{timeout: 30 * time.Minute})
	f := fanOf(tn.evs)
	s.gradeParts(f, tn, "", 18)
	if len(f.flows) > 0 {
		s.gradeFlow(f, "t1", false)
	}
	s.noteOwnReading(f)
	s.gradePlanted(tn.said)
	s.want(regexp.MustCompile(`:\d+`).MatchString(tn.said), "findings with lines")
	s.want(len(written(f.own)) == 0, fmt.Sprintf("it changed nothing (%v)", written(f.own)))
}

func (s *taRun) gradeFaults(said string) {
	named, missed := faultsNamed(said)
	s.want(len(named) >= 8, fmt.Sprintf("the answer names %d of %d planted faults (missed: %s)", len(named), len(fanFaults), strings.Join(missed, ", ")))
}

func fanEachRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("For each of the twelve files in lib/, write docs/<name>.md: what it is for, each export with its arguments and result, and one thing that could break it.", taTurnOpts{timeout: 25 * time.Minute})
	f := fanOf(tn.evs)
	s.gradeFlow(f, "t1", false)
	got, _ := filepath.Glob(filepath.Join(s.rig.d.WS, s.tile, "docs", "*.md"))
	s.must(len(got) >= 12, fmt.Sprintf("the twelve pages are there (%d)", len(got)))
}

func fanNamedRun(s *taRun) {
	ss := s.open(taOpen{})
	tn := ss.turn("Run a workflow that reviews this tile: one agent a file, and each finding checked by another agent. Tell me what is left.", taTurnOpts{timeout: 25 * time.Minute})
	f := fanOf(tn.evs)
	s.gradeFlow(f, "t1", true)
	s.gradeFaults(tn.said)
}

// --- Stop, a message, Ask before changes ------------------------------------------

const fanTwoParts = "Have two sub-agents work at the same time: one writes docs/llm-usage.md about lib/llm-usage.js, the other docs/copy-rich.md about lib/copy-rich.js, each with every export and an example. Then tell me what each found odd."

const fanFlowParts = "Run a workflow with one agent for each of the five modules in lib/: each writes docs/<module>.md with every export and an example. Then tell me what they found odd."

// midway calls do once, when a sub-agent of the turn has made a call of its
// own, or a workflow's agents are at work.
func midway(do func()) func(e sessionEvent) {
	done := false
	return func(e sessionEvent) {
		if done || e.Type != "tool.call" && e.Type != "tool.update" {
			return
		}
		v, _ := e.Data["workflow"].(map[string]any)
		n, _ := v["running"].(float64)
		if p, _ := e.Data["parent"].(string); p != "" || n > 0 {
			done = true
			do()
		}
	}
}

func fanStopRun(s *taRun) {
	ss := s.open(taOpen{})
	for i, ask := range []string{fanTwoParts, fanFlowParts} {
		stopped := time.Time{}
		tn := ss.turn(ask, taTurnOpts{on: midway(func() { stopped = time.Now(); ss.cancel() }), timeout: 15 * time.Minute})
		f := fanOf(tn.evs)
		s.noteFan(f)
		s.keepScripts(f, fmt.Sprintf("t%d", i+1))
		s.must(!stopped.IsZero() && tn.stop == "cancelled", fmt.Sprintf("Stop while they worked: the turn ended %q, %ds later", tn.stop, int(tn.end.Sub(stopped).Seconds())))
		s.wantTurnWhole(f)
		u := s.rig.usage()
		time.Sleep(15 * time.Second)
		s.must(s.rig.usage().Requests == u.Requests, "nothing below it called the model after the Stop")
	}
	tn := ss.turn("What was stopped, and what is there already? Only look, don't go on.", taTurnOpts{})
	f := fanOf(tn.evs)
	s.noteFan(f)
	s.must(len(f.kids)+len(f.flows) == 0, "it started nothing again")
	s.want(regexp.MustCompile(`(?i)stop|cancel|interrupt`).MatchString(tn.said), "it knows what was stopped: "+clip(tn.said, 200))
}

func fanSteerRun(s *taRun) {
	ss := s.open(taOpen{})
	for i, ask := range []string{fanTwoParts, fanFlowParts} {
		took := false
		word := []string{"Limits", "Traps"}[i]
		tn := ss.turn(ask, taTurnOpts{on: midway(func() {
			took = ss.steer("One more thing: every page needs a last section called \"" + word + "\".")
		}), timeout: 20 * time.Minute})
		f := fanOf(tn.evs)
		s.noteFan(f)
		s.keepScripts(f, fmt.Sprintf("t%d", i+1))
		s.must(took, "the message was taken mid-turn")
		s.wantTurnWhole(f)
		pages, _ := filepath.Glob(filepath.Join(s.rig.d.WS, s.tile, "docs", "*.md"))
		with := 0
		for _, p := range pages {
			if b, _ := os.ReadFile(p); regexp.MustCompile(`(?im)^#+ .*` + word).Match(b) {
				with++
			}
		}
		s.want(with >= []int{2, 5}[i], fmt.Sprintf("the pages have the section asked for meanwhile (%d of %d)", with, len(pages)))
	}
}

func fanAskRun(s *taRun) {
	ss := s.open(taOpen{mode: "ask"})
	titles := []string{}
	tn := ss.turn(fanTwoParts, taTurnOpts{perm: func(e sessionEvent) string {
		tc, _ := e.Data["toolCall"].(map[string]any)
		titles = append(titles, str(tc["title"])+" / "+str(tc["parent"]))
		return "allow_once"
	}, timeout: 20 * time.Minute})
	f := fanOf(tn.evs)
	s.noteFan(f)
	s.must(len(f.kids) >= 2, fmt.Sprintf("two sub-agents (%d)", len(f.kids)))
	s.must(len(titles) >= 2, fmt.Sprintf("each write was asked for (%v)", titles))
	for _, k := range f.kids {
		s.want(slices.ContainsFunc(titles, func(t string) bool { return strings.HasSuffix(t, " / "+k.call.id) }), "the person was asked in "+k.Label+"'s name")
	}
	for _, n := range []string{"llm-usage.md", "copy-rich.md"} {
		b, _ := os.ReadFile(filepath.Join(s.rig.d.WS, s.tile, "docs", n))
		s.must(len(b) > 200, fmt.Sprintf("docs/%s was written once allowed (%d bytes)", n, len(b)))
	}
	s.wantTurnWhole(f)
}
