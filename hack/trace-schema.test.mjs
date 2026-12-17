// hack/trace-schema.test.mjs — the trace protocol's contract holds together
// (D354, D355), run by `make js-test`:
//   - the one table (web/trace/model/shapes.js) is whole: every type parses,
//     every truth string has a letter per source, every per-kind row names
//     real fields, every enumeration a reference table needs is covered;
//   - what is made from it is current — the protocol page's tables
//     (docs/protocol/trace.md), the typedefs (web/trace/model/schema.js),
//     sdk/acp/testdata/trace/shapes.json — so the three cannot drift: after
//     editing the table, `node hack/trace-docs.mjs --write`;
//   - the validator (web/trace/model/validate.js) refuses what the table
//     refuses;
//   - the kit's revision, its extension points (web/trace/kit.js), and the
//     model layer's purity (no lit, no DOM: a native view and node load it);
//   - SHA-256 (web/trace/model/sha256.js) against node's.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { createHash, randomBytes } from 'node:crypto';
import * as S from '../web/trace/model/shapes.js';
import * as schema from '../web/trace/model/schema.js';
import { validate, checkTable, fieldsOf, parseType } from '../web/trace/model/validate.js';
import { Sha256, sha256Hex, utf8Len } from '../web/trace/model/sha256.js';
import { TRACE } from '../web/trace/rev.js';
import * as kit from '../web/trace/kit.js';
import { DOC, SCHEMA, SHAPES_JSON, makeDoc, makeSchema, makeShapesJSON } from './trace-docs.mjs';

const H = 'a'.repeat(64);

test('the table is whole', () => {
  assert.deepEqual(checkTable(), []);
  const kinds = S.ENUMS.PartKind[0];
  assert.deepEqual(Object.keys(S.PART_GROUP).sort(), [...kinds].sort(), 'PART_GROUP: a group for every part kind');
  for (const g of Object.values(S.PART_GROUP)) assert.ok(S.ENUMS.PartGroup[0].includes(g), `PART_GROUP: ${g} is a PartGroup`);
  assert.deepEqual(Object.keys(S.DRIFT).sort(), [...S.ENUMS.DriftCode[0]].sort(), 'DRIFT: words for every drift code');
  assert.deepEqual(Object.keys(S.EDGES).sort(), [...S.ENUMS.EdgeKind[0]].sort(), 'EDGES: every edge kind');
  assert.deepEqual(S.ENUMS.StepKind[0], ['compaction', 'tool', ...S.ENUMS.EventKind[0]], 'StepKind: a compaction, a tool call, or an event');
  for (const [name, req, ans] of S.READS) {
    if (req) assert.ok(S.SHAPES[req], `${name}: ${req}`);
    assert.ok(S.SHAPES[ans], `${name}: ${ans}`);
  }
  for (const name of Object.keys(S.UNIONS)) assert.ok(!S.SHAPES[name] && !S.ENUMS[name], `${name}: a union's name is its own`);
  for (const name of Object.keys(S.ENUMS)) assert.ok(!S.SHAPES[name], `${name}: an enumeration's name is its own`);
  const cols = S.CALL_COLS.map((c) => c[0]);
  assert.equal(new Set(cols).size, cols.length, 'CALL_COLS: each column once');
  for (const g of S.ENUMS.PartGroup[0]) assert.ok(cols.includes(`g.${g}`), `CALL_COLS: g.${g}`);
  for (const [k, v] of Object.entries(S.LIMITS)) assert.ok(Number.isSafeInteger(v) && v > 0, `LIMITS.${k}`);
  for (const f of fieldsOf('Limits')) assert.ok(f.name in S.LIMITS, `Limits.${f.name} is a bound of LIMITS`);
  const bits = Object.values(S.CALL_FLAGS).map((f) => f[0]);
  assert.ok(bits.every((b) => b > 0 && (b & (b - 1)) === 0) && new Set(bits).size === bits.length, 'CALL_FLAGS: one bit each');
  assert.equal(S.INDEX_BUDGET.calls, 5000);
  assert.ok(S.INDEX_BUDGET.bytes <= 300000, 'the index budget is the study\'s: about 300 KB raw for 5,000 calls');
});

test('the protocol page, the typedefs and shapes.json are what the table makes', () => {
  const doc = readFileSync(DOC, 'utf8');
  const d = makeDoc(doc);
  assert.deepEqual(d.missing, [], 'every shape and reference table has its block on the page');
  assert.deepEqual(d.unknown, [], 'every block on the page is one the table makes');
  assert.ok(d.text === doc, 'docs/protocol/trace.md is stale: node hack/trace-docs.mjs --write');
  const sch = readFileSync(SCHEMA, 'utf8');
  assert.ok(makeSchema(sch) === sch, 'web/trace/model/schema.js is stale: node hack/trace-docs.mjs --write');
  assert.ok(readFileSync(SHAPES_JSON, 'utf8') === makeShapesJSON(), 'sdk/acp/testdata/trace/shapes.json is stale: node hack/trace-docs.mjs --write');
  for (const name of Object.keys(S.SHAPES)) assert.match(sch, new RegExp(`@typedef \\{object\\} ${name}\\n`), `a typedef for ${name}`);
  for (const name of Object.keys(S.ENUMS)) assert.match(sch, new RegExp(`\\} ${name}\\n`), `a typedef for ${name}`);
  assert.equal(schema.SHAPES, S.SHAPES, 'schema.js re-exports the table');
  assert.equal(typeof schema.validate, 'function');
  const index = readFileSync(new URL('../docs/protocol.md', import.meta.url), 'utf8');
  assert.ok(/\[protocol\/trace\.md\]\(\/docs\/protocol\/trace\.md\)/.test(index), 'docs/protocol.md lists the page');
});

test('the page shows as route rows only the routes xbind mounts', () => {
  // internal/apicheck reads fenced rows that start with a method as mounted
  // routes: xbind's trace routes are (D354, a tile agent session's, live and
  // ended); an agent template instance's /runs/{id}/trace/… are its own
  // backend's, in its API.md, never a row here
  const doc = readFileSync(DOC, 'utf8');
  let fence = false, rows = 0;
  for (const line of doc.split('\n')) {
    if (line.startsWith('```')) { fence = !fence; continue; }
    if (!fence || !/^(GET|POST|PUT|PATCH|DELETE|ANY)\s/.test(line)) continue;
    rows++;
    assert.match(line, /^(GET|POST)\s+\/(term\/sessions|agent\/history)\/<id>\/trace\//, line);
  }
  assert.equal(rows, 12, 'the six routes of a live session and of an ended one (D356: an analysis\'s stop)');
});

test('validate: the shapes, the unions, the per-kind fields', () => {
  const att = { at: 1, status: 200, ms: 5, ttftMs: null, retryAfter: null, heldMs: 0, error: '' };
  assert.deepEqual(validate('Attempt', att), []);
  assert.match(validate('Attempt', { ...att, ms: 1.5 }).join(), /ms: 1.5 is not an integer/);
  assert.match(validate('Attempt', { ...att, ttftMs: undefined }).join(), /ttftMs: missing/);
  assert.match(validate('Attempt', { ...att, extra: 1 }).join(), /extra: not a field of Attempt/);
  assert.deepEqual(validate('Attempt', { ...att, extra: 1 }, { strict: false }), [], 'a reader of a newer source runs loose');
  assert.match(validate('Attempt', { ...att, status: null }).join(), /status: null/);
  assert.match(validate('Window', { tokens: 1, from: 'guessed' }).join(), /not a WindowFrom/);
  assert.match(validate('Blob', { sha256: 'ABC', mime: 'x', size: 1, gone: false }).join(), /not a hash/);
  assert.deepEqual(validate('ref[]', ['call:1', `part:${H}`]), []);
  assert.match(validate('ref', 'call').join(), /not a ref/);
  assert.match(validate('int[2]', [1, 2, 3]).join(), /3 items, not 2/);
  assert.deepEqual(validate('map<num[]>', { a: [1, 2.5] }), []);
  assert.deepEqual(validate('RecipeEntry', { lit: '{', at: 0 }), [], 'a literal entry');
  assert.deepEqual(validate('RecipeEntry', { h: H, kind: 'msg.user', at: 1, len: 3, tokens: 1 }), [], 'a part entry');
  assert.match(validate('RecipeEntry', { h: H, at: 1 }).join(), /kind: missing/);
  const base = { seq: 1, at: 1, run: 'r1', truth: 'exact' };
  assert.deepEqual(validate('Step', { ...base, kind: 'approval', tool: 'call_1', ms: 5, outcome: 'allow_once', by: 'ana' }), []);
  assert.match(validate('Step', { ...base, kind: 'approval', tool: 'call_1', ms: 5 }).join(), /outcome: missing \(a approval event has it\)/);
  assert.match(validate('Step', { ...base, kind: 'cancel', by: 'ana', key: 'x' }).join(), /a cancel event has no key/);
  assert.match(validate('Step', { ...base, kind: 'tool' }).join(), /id: missing/, 'kind tool is a ToolCall');
  assert.match(validate('Step', { ...base, kind: 'nope', text: 'x' }).join(), /not a EventKind/);
  assert.deepEqual(validate('Prov', { kind: 'file', file: 'AGENTS.md', sha256: H, cut: true }), []);
  assert.match(validate('Prov', { kind: 'file', file: 'AGENTS.md' }).join(), /sha256: missing/);
  assert.match(validate('Prov', { kind: 'go', file: 'a.go', line: 1, name: 'x', sha256: H }).join(), /a go source has no sha256/);
  assert.throws(() => parseType('Nope'), /no primitive, shape, union or enumeration/);
  assert.throws(() => parseType('int|str'), /one type, optionally \|null/);
  assert.equal(fieldsOf('Event').find((f) => f.name === 'kind').type, 'EventKind', 'Event.kind replaces StepBase.kind in its place');
  assert.deepEqual(fieldsOf('Event').slice(0, 5).map((f) => f.name), ['seq', 'at', 'run', 'kind', 'truth']);
});

test('the kit: its revision, its extension points, createDebugger checks what it is given', () => {
  assert.ok(Number.isSafeInteger(TRACE) && TRACE >= 1);
  const rev = readFileSync(new URL('../web/trace/rev.js', import.meta.url), 'utf8');
  for (let n = 1; n <= TRACE; n++) assert.match(rev, new RegExp(`^ \\*\\s+${n}\\s`, 'm'), `rev.js says what revision ${n} brought`);
  assert.deepEqual(kit.HOSTS, ['xbind', 'agtt', 'ws']);
  assert.ok(TRACE >= 2, 'revision 2 builds the debugger');
  assert.equal(typeof kit.NOT_BUILT, 'string', 'kept: an export is never taken away');
  assert.throws(() => kit.createDebugger({}), /`el`/);
  const el = { appendChild() {}, ownerDocument: {} };
  assert.throws(() => kit.createDebugger({ el }), /`source`/);
  assert.throws(() => kit.createDebugger({ el, source: { head() {} } }), /`host`/);
  assert.throws(() => kit.createDebugger({ el, source: { head() {} }, host: { close() {} }, extensions: {} }), /`extensions`/);
  assert.deepEqual(kit.VIEW_IDS, ['graph', 'inspector', 'prompts', 'findings', 'analyses']);
  const det = (x) => kit.checkExt({ id: 'd', detectors: [{ id: 'x.d', title: 't', severity: 'info', needs: ['calls'], run: async () => {}, ...x }] });
  assert.deepEqual(det({ wants: ['parts', 'steps'], cols: ['g.result', 'bytes'] }), [], 'rev. 2: wants, cols, an async run');
  assert.ok(det({ wants: ['nope'] }).some((p) => p.includes('wants')));
  assert.ok(det({ cols: ['g.nope'] }).some((p) => p.includes('cols')));
  const ok = { id: 'mine', views: [{ id: 'jobs', title: 'Jobs', load: async () => ({}) }],
    detectors: [{ id: 'x.slow-job', title: 'Slow job', severity: 'warn', needs: ['steps'], run: () => {} }],
    kinds: [{ kind: 'x.job', label: 'Job', token: '--bx-term-green' }], provenance: [{ match: () => true, label: () => 'mine' }],
    menus: [{ id: 'open', where: 'call', label: 'Open', run: () => {} }] };
  assert.deepEqual(kit.checkExt(ok), []);
  const bad = kit.checkExt({ id: '', detectors: [{ id: 'slow', title: 't', severity: 'loud', needs: ['nope'], run: 1 }],
    kinds: [{ kind: 'job', label: 'J', token: 'green' }], menus: [{ id: 'm', where: 'everywhere', label: 'M', run: () => {} }], views: 'x' });
  for (const want of ['id: a string', 'detectors[0].id: x.<name>', 'severity', 'needs', 'run: a function', 'kinds[0].kind', 'token', 'menus[0].where', 'views: an array']) {
    assert.ok(bad.some((p) => p.includes(want)), `checkExt reports ${want}: ${bad.join('; ')}`);
  }
});

test('the model layer is pure: relative imports only, no lit, no DOM', () => {
  const dir = new URL('../web/trace/model/', import.meta.url);
  const files = readdirSync(dir).filter((f) => f.endsWith('.js'));
  assert.ok(files.length >= 8);
  for (const f of [...files.map((x) => `model/${x}`), 'kit.js', 'rev.js']) {
    const src = readFileSync(new URL(`../web/trace/${f}`, import.meta.url), 'utf8');
    for (const m of src.matchAll(/^\s*(?:import|export)\b[^'"]*?from\s+'([^']+)'/gm)) assert.match(m[1], /^\.\.?\//, `${f} imports ${m[1]}: relative only`);
    const code = src.replace(/\/\*[\s\S]*?\*\/|\/\/.*$/gm, '');
    const hit = /\b(?:document|window|customElements|localStorage|sessionStorage)\s*\.|\bMath\.random\s*\(|\bDate\.now\s*\(|\bnew Date\(\s*\)|lit-all/.exec(code);
    assert.ok(!hit, `${f} stays pure and seeded: ${hit?.[0]}`);
  }
});

test('sha256: node\'s digest, incremental, any length; utf8Len', () => {
  for (let n = 0; n < 260; n++) {
    const b = randomBytes(n * 13 % 700);
    assert.equal(sha256Hex(b), createHash('sha256').update(b).digest('hex'));
  }
  const s = 'héllo — wörld \u{1D465} '.repeat(97);
  assert.equal(sha256Hex(s), createHash('sha256').update(s).digest('hex'));
  const bytes = Buffer.from(s);
  for (const step of [1, 37, 64, 65, 500]) {
    const h = new Sha256();
    for (let i = 0; i < bytes.length; i += step) h.update(bytes.subarray(i, i + step));
    assert.equal(h.hex(), sha256Hex(s), `fed ${step} bytes at a time`);
  }
  assert.equal(utf8Len(s), Buffer.byteLength(s));
  assert.equal(utf8Len('\uD800'), 3, 'a lone surrogate is U+FFFD');
  assert.equal(sha256Hex(''), 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855');
});
