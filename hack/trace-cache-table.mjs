// hack/trace-cache-table.mjs — the prompt cache of a served trajectory,
// call by call, as the debugger's kit computes it (web/trace/model/cache.js,
// D366): for every call its tokens in, the provider's cached count, the new
// input, what could have been cached (the prefix the call before it in its
// conversation sent unchanged, estimated) and the verdict — none, a break
// (where the prefix changed), a miss and its likely cause, the first call,
// not known, not judged — each read from the two recipes, not guessed from
// the index. The real-model scenarios run it on a real conversation
// (test/isolated/wsagent_real_checks_test.go, scenario 37) so a person can
// see whether the thresholds make sense on a provider's own numbers.
//
//   TRACE_HEADER='Authorization: Bearer …' node hack/trace-cache-table.mjs <trace-url> [--out DIR]
//
// <trace-url> is a trace's routes' root (docs/protocol/trace.md
// §Transports): a workspace agent's http://<xbind>/api/xbin/wsagent/runs/<id>/trace,
// a tile agent session's …/api/xbin/term/sessions/<id>/trace. TRACE_HEADER
// is sent with every read — a credential, so it comes from the environment,
// never the command line. --out writes cache-table.md and cache-table.json
// there. Exit 0: computed, every row consistent (cached ≤ in, new input =
// in − cached, a cached count not known stays null and so does its new
// input); 1: a row is not (each named); 2: the trajectory could not be read.
import { writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { HttpSource } from '../web/trace/sources/http.js';
import { cachedSource } from '../web/trace/sources/cache.js';
import { CallIndex, INDEX_FIELDS } from '../web/trace/model/index.js';
import { CALL_COLS } from '../web/trace/model/shapes.js';
import { CacheLedger } from '../web/trace/model/cache.js';
import { T } from '../web/trace/detect/thresholds.js';

/** A verdict in words: what the table's last column says. */
export function verdictWords(v, purpose) {
  switch (v.kind) {
    case 'ok': return 'none';
    case 'first': return 'first call of its conversation';
    case 'break': return `break (${v.cause === 'part' ? `at entry ${v.at}, ${v.partKind || 'a part'}` : v.cause || 'unknown'})`;
    case 'miss': return `miss (likely cause: ${v.cause || 'unknown'})`;
    case 'unknown': return 'not known (no cached count)';
    case 'other': return `not judged (${purpose || 'no purpose'})`;
    case 'drop': return 'drop (recipes not read)';
  }
  return v.kind;
}

/**
 * The table of a TraceSource: every call's row and the problems found in
 * them ([] when every row is consistent).
 * notes: rows whose provider read more than "could have been cached" (by
 * more than T.cacheSlack) — the estimate follows the request body's order,
 * and a provider that reads the prompt in another order (a tool list sent
 * after the messages, rendered before them) cached what the body puts after
 * the change: that row's verdict is not to be trusted.
 * @returns {Promise<{rows: object[], totals: object, problems: string[], notes: string[], head: object}>}
 */
export async function cacheTable(source) {
  const src = cachedSource(source);
  const head = await src.head();
  const calls = new CallIndex();
  calls.t0 = head.t0 || 0;
  const fields = INDEX_FIELDS.filter((f) => CALL_COLS.some((c) => c[0] === f));
  for (let next = head.totals?.calls ? 1 : null, guard = 0; next !== null && guard < 10000; guard++) {
    const page = await src.calls({ from: next, limit: head.limits?.calls, fields });
    calls.add(page);
    next = page.next;
  }
  const ledger = new CacheLedger(calls, { read: (n) => src.whole(n) });
  const rows = [], problems = [], notes = [];
  for (let n = 1; n <= calls.count; n++) {
    const v = await ledger.read(n); // from the two recipes (the index's guess only when a read failed)
    const inN = calls.num('in', n), idx = ledger.row(n), purpose = calls.str('purpose', n);
    const row = { n, run: calls.str('run', n), purpose, model: calls.str('model', n), in: inN < 0 ? null : inN, cached: v.cached, fresh: v.fresh,
      could: v.kind === 'other' || v.kind === 'first' ? null : Math.round(v.could), verdict: v.kind, cause: v.cause, at: v.at, partKind: v.partKind,
      gapMs: v.gap === null || v.gap === undefined ? null : Math.round(v.gap), exact: v.exact, words: verdictWords(v, purpose) };
    rows.push(row);
    const bad = (why) => problems.push(`call ${n}: ${why}`);
    if (row.in === null) bad('no tokens in');
    if (row.cached === null) {
      if (row.fresh !== null) bad(`cached not known, new input ${row.fresh}: it should stay null`);
      if (idx && idx.cached !== null) bad(`the index knows cached ${idx.cached}, the verdict not`);
    } else {
      if (row.cached < 0) bad(`cached ${row.cached} < 0`);
      if (row.in !== null && row.cached > row.in) bad(`cached ${row.cached} > in ${row.in}`);
      if (row.in !== null && row.fresh !== Math.max(0, row.in - row.cached)) bad(`new input ${row.fresh} ≠ in ${row.in} − cached ${row.cached}`);
      if (idx && idx.cached !== row.cached) bad(`the index says cached ${idx.cached}, the verdict ${row.cached}`);
    }
    if (row.could !== null && (row.could < 0 || (row.in !== null && row.could > row.in + 1))) bad(`could have been cached ${row.could}, outside 0…in (${row.in})`);
    if (!v.exact && ledger.wants(n)) bad('its recipes could not be read');
    if (row.cached !== null && row.could !== null && row.cached > row.could + T.cacheSlack) {
      notes.push(`call ${n}: the provider read ${row.cached} cached, more than the ${row.could} the body's order says could have been — its prompt is not in the body's order (a tool list sent after the messages, read before them?): the verdict "${row.words}" is not to be trusted`);
    }
  }
  return { rows, totals: ledger.totals(), problems, notes, head };
}

const fmt = (x) => (x === null || x === undefined ? '—' : typeof x === 'number' ? String(x) : String(x).replace(/\|/g, '\\|'));

/** The table as markdown. */
export function tableMarkdown(t) {
  const out = ['| # | Purpose | Model | In | Cached | New input | Could have been cached | Gap (s) | Verdict |', '|---|---|---|---|---|---|---|---|---|'];
  for (const r of t.rows) {
    out.push(`| ${r.n} | ${fmt(r.purpose)} | ${fmt(r.model)} | ${fmt(r.in)} | ${fmt(r.cached)} | ${fmt(r.fresh)} | ${fmt(r.could)} | ${r.gapMs === null ? '—' : (r.gapMs / 1000).toFixed(1)} | ${fmt(r.words)} |`);
  }
  const s = t.totals;
  out.push('', `Calls ${s.calls}, a cached count known for ${s.known}; in ${s.in}, cached ${fmt(s.cached)}, new input ${s.fresh}; misses ${s.misses} (${Math.round(s.missed)} tokens), breaks ${s.breaks} (${Math.round(s.lost)} tokens, estimated).`);
  if (t.notes?.length) out.push(`\nRows to read with care:\n${t.notes.map((x) => `- ${x}`).join('\n')}`);
  out.push(t.problems.length ? `\nInconsistent rows:\n${t.problems.map((p) => `- ${p}`).join('\n')}` : '\nEvery row is consistent (cached ≤ in, new input = in − cached, not known stays null).');
  return out.join('\n') + '\n';
}

async function main(argv) {
  const args = argv.slice(2);
  let out = '';
  const pos = [];
  for (let i = 0; i < args.length; i++) {
    if (args[i] === '--out') out = args[++i] || '';
    else pos.push(args[i]);
  }
  if (pos.length !== 1) {
    process.stderr.write('usage: TRACE_HEADER="Name: value" node hack/trace-cache-table.mjs <trace-url> [--out DIR]\n');
    return 2;
  }
  const headers = {};
  const h = process.env.TRACE_HEADER || '';
  if (h) {
    const i = h.indexOf(':');
    if (i < 1) { process.stderr.write('TRACE_HEADER: "Name: value"\n'); return 2; }
    headers[h.slice(0, i).trim()] = h.slice(i + 1).trim();
  }
  let t;
  try {
    t = await cacheTable(HttpSource(pos[0], globalThis.fetch.bind(globalThis), { headers }));
  } catch (e) {
    process.stderr.write(`the trajectory could not be read: ${e?.body?.error || e?.message || e}\n`);
    return 2;
  }
  const md = tableMarkdown(t);
  process.stdout.write(md);
  if (out) {
    mkdirSync(out, { recursive: true });
    writeFileSync(join(out, 'cache-table.md'), md);
    writeFileSync(join(out, 'cache-table.json'), JSON.stringify({ rows: t.rows, totals: t.totals, problems: t.problems, notes: t.notes }, null, 1) + '\n');
  }
  return t.problems.length ? 1 : 0;
}

if (import.meta.url === `file://${process.argv[1]}`) process.exitCode = await main(process.argv);
