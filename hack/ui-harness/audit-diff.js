#!/usr/bin/env node
// hack/ui-harness/audit-diff.js — what the layout audit (audit.js) found in
// one harness run that it didn't find in another: the text a change made
// not fit.
//
//   node hack/ui-harness/audit-diff.js <run before> <run after> [--json]
//
// Each argument is a run's directory (run.sh --all prints it: the one
// holding summary.txt and logs/), both run with HARNESS_LAYOUT_AUDIT=1 over
// the same passes. A finding is new when the same element (its signature
// and its text, digits aside) at the same screenshot had none of its kind
// before, and worse when its overflow grew by more than 2 px (a line, for
// `lines`). The report groups them by the element they are in — the
// nearest custom element, or the frame's document — then by kind, with the
// number of screenshots and up to three to look at.
const fs = require('fs');
const path = require('path');

// read(run) → the run's findings by key; read.seen: the screenshots it looked at.
function read(run) {
  const out = new Map();
  const seen = new Set();
  out.seen = seen;
  // all.js keeps each run's file as logs/<pass>@<mode>.layout-audit.jsonl
  // (a green run's own tree is removed)
  const logs = path.join(run, 'logs');
  for (const name of fs.existsSync(logs) ? fs.readdirSync(logs) : []) {
    if (!name.endsWith('.layout-audit.jsonl')) continue;
    const pass = name.replace(/\.layout-audit\.jsonl$/, '');
    for (const line of fs.readFileSync(path.join(logs, name), 'utf8').split('\n')) {
      if (!line) continue;
      const r = JSON.parse(line);
      if (r.kind === 'seen') { seen.add(`${pass}/${r.shot}`); continue; }
      const key = [pass, r.shot, r.frame, r.sig, r.text.replace(/\d+/g, '#'), r.kind].join('\u0001');
      const was = out.get(key);
      if (!was || r.by > was.by) out.set(key, { pass, ...r });
    }
  }
  return out;
}

const ORDER = ['cut-x', 'spill-x', 'cut-y', 'lines', 'ellipsis'];
// The element a finding is in: the nearest custom element of its signature,
// else the frame's document, else the page.
const home = (r) => {
  const hosts = r.sig.split(' > ').map((s) => s.split(/[.#]/)[0]).filter((s) => s.includes('-'));
  return hosts.length ? hosts.at(-1) : r.frame || '(page)';
};

function diff(before, after) {
  const groups = new Map();
  for (const [key, r] of after) {
    const was = before.get(key);
    const state = !was ? 'new' : r.by > was.by + (r.kind === 'lines' ? 0 : 2) ? 'worse' : '';
    if (!state) continue;
    const g = [home(r), r.kind, state, r.sig, r.text.replace(/\d+/g, '#')].join('\u0001');
    if (!groups.has(g)) groups.set(g, { in: home(r), kind: r.kind, state, sig: r.sig, text: r.text, by: 0, was: 0, shots: [] });
    const e = groups.get(g);
    e.by = Math.max(e.by, r.by);
    e.was = Math.max(e.was, was ? was.by : 0);
    e.shots.push(`${r.pass}/${r.shot}`);
  }
  return [...groups.values()].sort((a, b) => a.in.localeCompare(b.in) || ORDER.indexOf(a.kind) - ORDER.indexOf(b.kind) || b.shots.length - a.shots.length);
}

function main(argv) {
  const json = argv.includes('--json');
  const [a, b] = argv.filter((x) => !x.startsWith('--'));
  if (!a || !b) { console.error('usage: audit-diff.js <run before> <run after> [--json]'); process.exit(2); }
  const before = read(a), after = read(b);
  const both = [...after.seen].filter((x) => before.seen.has(x)).length;
  console.error(`screenshots looked at: ${before.seen.size} before, ${after.seen.size} after, ${both} in both`);
  if (!both) { console.error('audit-diff: the two runs share no audited screenshot (was HARNESS_LAYOUT_AUDIT=1 set for both?)'); process.exit(2); }
  const found = diff(before, after).filter((f) => f.shots.some((x) => before.seen.has(x)));
  if (json) { console.log(JSON.stringify(found, null, 1)); return; }
  let at = '';
  for (const f of found) {
    if (f.in !== at) { at = f.in; console.log(`\n== ${at}`); }
    const n = new Set(f.shots).size;
    const by = f.kind === 'lines' ? `${f.by} lines` : `${f.by}px${f.state === 'worse' ? ` (was ${f.was})` : ''}`;
    console.log(`${f.kind.padEnd(8)} ${f.state.padEnd(5)} ${by.padEnd(16)} ${JSON.stringify(f.text)}\n         ${f.sig}\n         ${n} shot(s): ${[...new Set(f.shots)].slice(0, 3).join(', ')}`);
  }
  const count = (k) => found.filter((f) => f.kind === k).length;
  console.log(`\n${found.length} finding(s): ${ORDER.map((k) => `${k} ${count(k)}`).join(', ')}`);
}

if (require.main === module) main(process.argv.slice(2));
module.exports = { read, diff };
