#!/usr/bin/env node
// hack/trace-docs.mjs — what is made from the trace protocol's one table
// (web/trace/model/shapes.js, D354):
//   - the shape tables and the reference tables of docs/protocol/trace.md,
//     each between `<!-- generated:<name> … -->` and `<!-- /generated:<name> -->`;
//   - the typedefs of web/trace/model/schema.js, between
//     `/* generated:typedefs … */` and `/* /generated:typedefs */`;
//   - sdk/acp/testdata/trace/shapes.json, the table for Go and Swift.
//
//   node hack/trace-docs.mjs            list what it makes
//   node hack/trace-docs.mjs --write    rewrite all three
//   node hack/trace-docs.mjs --check    exit 1 when any is stale
//
// hack/trace-schema.test.mjs (make js-test) fails when they disagree with
// the table. Edit the table, then --write; never the generated text.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import * as S from '../web/trace/model/shapes.js';
import { fieldsOf, parseType } from '../web/trace/model/validate.js';

export const DOC = fileURLToPath(new URL('../docs/protocol/trace.md', import.meta.url));
export const SCHEMA = fileURLToPath(new URL('../web/trace/model/schema.js', import.meta.url));
export const SHAPES_JSON = fileURLToPath(new URL('../sdk/acp/testdata/trace/shapes.json', import.meta.url));

const cell = (s) => String(s).replace(/\|/g, '\\|').replace(/\n/g, ' ');
const code = (s) => `\`${cell(s)}\``;
const row = (xs) => `| ${xs.join(' | ')} |`;
const table = (head, rows) => [row(head), row(head.map(() => '---')), ...rows.map(row)].join('\n');
const TRUTH_SHOW = { x: 'x', r: 'r', i: 'i', e: 'e', a: 'a', '-': '–' };

// ---- the protocol page ---------------------------------------------------------------------
function shapeBlock(name) {
  const sh = S.SHAPES[name];
  const own = sh.fields.map((f) => (sh.truth ? { name: f[0], type: f[1], truth: f[2], doc: f[3] } : { name: f[0], type: f[1], doc: f[2] }));
  const cols = sh.truth ? ['Field', 'Type', ...S.TRUTH_COLUMNS.map((c) => c[0]), 'Meaning'] : ['Field', 'Type', 'Meaning'];
  const rows = own.map((f) => [code(f.name), code(f.type), ...(sh.truth ? (f.truth ? [...f.truth].map((c) => TRUTH_SHOW[c]) : S.TRUTH_COLUMNS.map(() => '')) : []), cell(f.doc)]);
  const lead = sh.extends ? `\n\nThe fields of \`${sh.extends}\`, then (a field of the same name replaces the base's):` : '';
  return `#### \`${name}\`\n\n${cell(sh.doc[0].toUpperCase() + sh.doc.slice(1))}.${lead}\n\n${table(cols, rows)}`;
}

const blocks = {
  truth: () => table(['Letter', 'Truth', 'Meaning'], Object.entries(S.TRUTH_CODES).map(([k, [w, d]]) => [code(k), code(w), cell(d)])) +
    '\n\n' + table(['Column', 'The source'], S.TRUTH_COLUMNS.map(([k, d]) => [cell(k), cell(d)])),
  reads: () => table(['Read', 'Request', 'Answer'], S.READS.map(([r, q, a]) => [code(r), q ? code(q) : '(nothing)', code(a)])),
  limits: () => table(['Bound', 'Value'], Object.entries(S.LIMITS).map(([k, v]) => [code(k), String(v)])),
  enums: () => table(['Enumeration', 'Values', 'Meaning'], Object.entries(S.ENUMS).map(([k, [vs, d]]) => [code(k), vs.map(code).join(' '), cell(d)])),
  unions: () => table(['Union', 'Resolved', 'Meaning'], Object.entries(S.UNIONS).map(([k, u]) => [code(k),
    cell(u.has ? `\`${u.yes}\` when it has \`${u.has}\`, else \`${u.no}\`` : `by \`${u.by}\`: ${Object.entries(u.cases).map(([v, s]) => `\`${v}\` → \`${s}\``).join(', ')}, else \`${u.else}\``), cell(u.doc)])),
  cols: () => table(['Column', 'Kind', 'Default', 'Value'], S.CALL_COLS.map(([k, t, d, doc]) => [code(k), t, d ? 'yes' : '', cell(doc)])),
  flags: () => table(['Flag', 'Bit', 'Meaning'], Object.entries(S.CALL_FLAGS).map(([k, [b, d]]) => [code(k), String(b), cell(d)])),
  'part-kinds': () => table(['Kind', 'Group'], Object.entries(S.PART_GROUP).map(([k, g]) => [code(k), code(g)])),
  prov: () => table(['Kind', 'Has', 'May have', 'Meaning'], Object.entries(S.PROV_FIELDS).map(([k, [r, o, d]]) => [code(k), r.map(code).join(' '), o.map(code).join(' '), cell(d)])),
  events: () => table(['Kind', 'Has', 'May have', 'Meaning'], Object.entries(S.EVENT_FIELDS).map(([k, [r, o, d]]) => [code(k), r.map(code).join(' '), o.map(code).join(' '), cell(d)])),
  drift: () => table(['Code', 'What may differ'], Object.entries(S.DRIFT).map(([k, d]) => [code(k), cell(d)])),
  edges: () => table(['Edge', 'From → to', 'Carried by'], Object.entries(S.EDGES).map(([k, [ft, by]]) => [code(k), cell(ft), cell(by)])),
  detectors: () => table(['Detector', 'Finds'], Object.entries(S.DETECTORS).map(([k, d]) => [code(k), cell(d)])),
};
for (const name of Object.keys(S.SHAPES)) blocks[`shape ${name}`] = () => shapeBlock(name);

const MARK = /<!-- generated:([^()]+?) \(node hack\/trace-docs\.mjs --write\) -->\n[\s\S]*?<!-- \/generated:\1 -->/g;

/** The page with every generated block made again; the names of the blocks it has and lacks. */
export function makeDoc(text) {
  const seen = new Set();
  const out = text.replace(MARK, (all, name) => {
    seen.add(name);
    if (!blocks[name]) return all;
    return `<!-- generated:${name} (node hack/trace-docs.mjs --write) -->\n${blocks[name]()}\n<!-- /generated:${name} -->`;
  });
  return { text: out, seen, missing: Object.keys(blocks).filter((b) => !seen.has(b)), unknown: [...seen].filter((b) => !blocks[b]) };
}

// ---- the typedefs --------------------------------------------------------------------------
function jsType(t) {
  if (t.prim) return { str: 'string', hash: 'string', ref: 'string', int: 'number', num: 'number', bool: 'boolean', obj: 'Object<string, *>', any: '*' }[t.prim];
  if (t.name) return t.name;
  if (t.map) return `Object<string, ${jsType(t.map)}>`;
  const inner = jsType(t.array);
  if (t.len) return `[${Array(t.len).fill(inner).join(', ')}]`;
  return /^[A-Za-z]+$/.test(inner) ? `${inner}[]` : `Array<${inner}>`;
}
const jsdoc = (type) => { const p = parseType(type); const t = jsType(p.t); return p.nullable ? `${t}|null` : t; };

export function makeTypedefs() {
  const out = [];
  for (const [name, [vs, d]] of Object.entries(S.ENUMS)) out.push(`/**\n * ${name}: ${d}.\n * @typedef {${vs.map((v) => `'${v}'`).join('|')}} ${name}\n */`);
  for (const [name, u] of Object.entries(S.UNIONS)) out.push(`/**\n * ${name}: ${u.doc}.\n * @typedef {${u.has ? `${u.yes}|${u.no}` : [...new Set([...Object.values(u.cases), u.else])].join('|')}} ${name}\n */`);
  for (const name of Object.keys(S.SHAPES)) {
    const sh = S.SHAPES[name];
    const fields = fieldsOf(name);
    const w = Math.max(...fields.map((f) => jsdoc(f.type).length + (parseType(f.type).opt ? 2 : 0) + f.name.length));
    const lines = fields.map((f) => {
      const opt = parseType(f.type).opt;
      const head = `{${jsdoc(f.type)}} ${opt ? `[${f.name}]` : f.name}`;
      return ` * @property ${head.padEnd(w + 3)} ${f.doc}${f.truth ? ` [truth ${f.truth}]` : ''}`;
    });
    out.push(`/**\n * ${name}${sh.extends ? ` (extends ${sh.extends})` : ''}: ${sh.doc}.\n * @typedef {object} ${name}\n${lines.join('\n')}\n */`);
  }
  return out.join('\n\n');
}
const TD = /\/\* generated:typedefs \(node hack\/trace-docs\.mjs --write\) \*\/\n[\s\S]*?\/\* \/generated:typedefs \*\//;
export function makeSchema(text) {
  if (!TD.test(text)) throw new Error('web/trace/model/schema.js: no generated:typedefs block');
  return text.replace(TD, () => `/* generated:typedefs (node hack/trace-docs.mjs --write) */\n${makeTypedefs()}\n/* /generated:typedefs */`);
}

// ---- the table for Go and Swift ------------------------------------------------------------
export function makeShapesJSON() {
  const shapes = {};
  for (const [name, sh] of Object.entries(S.SHAPES)) {
    shapes[name] = { group: sh.group, truth: !!sh.truth, extends: sh.extends || '', doc: sh.doc,
      fields: fieldsOf(name).map((f) => { const p = parseType(f.type); return { name: f.name, type: f.type, optional: p.opt, nullable: p.nullable, truth: f.truth ?? '', doc: f.doc }; }) };
  }
  const t = {
    comment: 'Generated from web/trace/model/shapes.js by node hack/trace-docs.mjs --write; docs/protocol/trace.md says what it means. Do not edit.',
    protocol: S.PROTOCOL, truthColumns: S.TRUTH_COLUMNS.map((c) => c[0]), truthCodes: Object.fromEntries(Object.entries(S.TRUTH_CODES).map(([k, v]) => [k, v[0]])),
    refKinds: S.REF_KINDS, enums: Object.fromEntries(Object.entries(S.ENUMS).map(([k, v]) => [k, v[0]])), unions: S.UNIONS, shapes,
    reads: S.READS.map(([name, request, answer]) => ({ name, request, answer })), limits: S.LIMITS, indexBudget: S.INDEX_BUDGET,
    callCols: S.CALL_COLS.map(([name, kind, def]) => ({ name, kind, default: def })), callFlags: Object.fromEntries(Object.entries(S.CALL_FLAGS).map(([k, v]) => [k, v[0]])),
    partGroup: S.PART_GROUP, eventFields: Object.fromEntries(Object.entries(S.EVENT_FIELDS).map(([k, [r, o]]) => [k, { required: r, optional: o }])),
    provFields: Object.fromEntries(Object.entries(S.PROV_FIELDS).map(([k, [r, o]]) => [k, { required: r, optional: o }])),
    drift: Object.keys(S.DRIFT), edges: Object.keys(S.EDGES), detectors: Object.keys(S.DETECTORS),
  };
  return JSON.stringify(t, null, 2) + '\n';
}

// ---- the command ---------------------------------------------------------------------------
if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const mode = process.argv[2] || '';
  const doc = readFileSync(DOC, 'utf8');
  const d = makeDoc(doc);
  const schema = readFileSync(SCHEMA, 'utf8');
  const s = makeSchema(schema);
  let json = '';
  try { json = readFileSync(SHAPES_JSON, 'utf8'); } catch { /* not made yet */ }
  const j = makeShapesJSON();
  const stale = [];
  if (d.text !== doc) stale.push('docs/protocol/trace.md');
  if (s !== schema) stale.push('web/trace/model/schema.js');
  if (j !== json) stale.push('sdk/acp/testdata/trace/shapes.json');
  const problems = [...d.missing.map((m) => `docs/protocol/trace.md has no generated:${m} block`), ...d.unknown.map((m) => `docs/protocol/trace.md: generated:${m} is nothing this makes`)];
  if (mode === '--write') {
    writeFileSync(DOC, d.text);
    writeFileSync(SCHEMA, s);
    mkdirSync(fileURLToPath(new URL('../sdk/acp/testdata/trace/', import.meta.url)), { recursive: true });
    writeFileSync(SHAPES_JSON, j);
    console.log(`trace-docs: wrote ${stale.length ? stale.join(', ') : 'nothing new'}`);
  } else if (mode === '--check') {
    if (stale.length) console.error(`trace-docs: stale: ${stale.join(', ')} — run node hack/trace-docs.mjs --write`);
  } else {
    console.log(`blocks: ${Object.keys(blocks).length}; stale: ${stale.join(', ') || 'none'}`);
  }
  for (const p of problems) console.error(`trace-docs: ${p}`);
  if (mode === '--check' && (stale.length || problems.length)) process.exit(1);
  if (problems.length) process.exit(1);
}
