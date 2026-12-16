/**
 * trace/model/validate.js — does a value have the shape the trace protocol
 * says (/vendor/trace/model/validate.js, D354)? Read from the table itself
 * (model/shapes.js), so it cannot drift from the typedefs or the protocol
 * page, which are made from the same table. Pure, no DOM: a source's tests,
 * a builder's extension tests and the kit's own load it.
 *
 *   validate('Call', value)            → [] or ['request.recipe[3].h: not a hash', …]
 *   validate('Step[]', items)          → any type the table's grammar allows
 *   validate('Head', head, {strict: false})  a newer source's extra fields allowed
 *
 * Strict (the default) also refuses fields a shape does not have — a
 * source's tests run strict so a field nobody documented cannot ship; a
 * reader of a newer source runs loose (shapes only grow).
 */
import { SHAPES, ENUMS, UNIONS, EVENT_FIELDS, PROV_FIELDS, REF_KINDS, TRUTH_COLUMNS, TRUTH_CODES } from './shapes.js';

const HASH = /^[0-9a-f]{64}$/;
const REF = new RegExp(`^(${REF_KINDS.join('|')}):\\S+$`);
const PRIMS = new Set(['str', 'int', 'num', 'bool', 'obj', 'any', 'hash', 'ref']);

const parsed = new Map();

/**
 * A type string as a tree: {opt, nullable, t} where t is
 * {prim} | {name} | {array: t, len} | {map: t}.
 * @param {string} s
 */
export function parseType(s) {
  let hit = parsed.get(s);
  if (hit) return hit;
  let rest = s.trim();
  const opt = rest.endsWith('?');
  if (opt) rest = rest.slice(0, -1);
  const alts = splitTop(rest, '|');
  const nullable = alts.includes('null');
  const kept = alts.filter((a) => a !== 'null');
  if (kept.length !== 1) throw new Error(`trace type ${JSON.stringify(s)}: one type, optionally |null`);
  hit = { opt, nullable, t: parseCore(kept[0], s) };
  parsed.set(s, hit);
  return hit;
}

function splitTop(s, sep) {
  const out = [];
  let depth = 0, start = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c === '<' || c === '[') depth++;
    else if (c === '>' || c === ']') depth--;
    else if (c === sep && depth === 0) { out.push(s.slice(start, i)); start = i + 1; }
  }
  out.push(s.slice(start));
  return out.map((x) => x.trim());
}

function parseCore(s, whole) {
  const arr = /^(.*)\[(\d*)\]$/.exec(s);
  if (arr) return { array: parseCore(arr[1], whole), len: arr[2] ? Number(arr[2]) : 0 };
  const map = /^map<(.+)>$/.exec(s);
  if (map) return { map: parseCore(map[1], whole) };
  if (PRIMS.has(s)) return { prim: s };
  if (SHAPES[s] || UNIONS[s] || ENUMS[s]) return { name: s };
  throw new Error(`trace type ${JSON.stringify(whole)}: ${JSON.stringify(s)} is no primitive, shape, union or enumeration`);
}

/**
 * A shape's fields with its base's first (a field of the same name replaces
 * the base's, in its place), as [{name, type, truth, doc}].
 * @param {string} name
 */
export function fieldsOf(name) {
  const sh = SHAPES[name];
  if (!sh) throw new Error(`no trace shape ${name}`);
  const own = sh.fields.map((f) => (sh.truth ? { name: f[0], type: f[1], truth: f[2], doc: f[3] } : { name: f[0], type: f[1], truth: null, doc: f[2] }));
  if (!sh.extends) return own;
  const base = fieldsOf(sh.extends);
  const out = base.map((b) => own.find((o) => o.name === b.name) || b);
  for (const o of own) if (!base.some((b) => b.name === o.name)) out.push(o);
  return out;
}

const isObj = (v) => v !== null && typeof v === 'object' && !Array.isArray(v);

/**
 * The problems of a value against a type (a shape's name or any type
 * string); [] when it has the shape.
 * @param {string} type
 * @param {*} value
 * @param {{strict?: boolean, path?: string}} [opts]
 * @returns {string[]}
 */
export function validate(type, value, opts = {}) {
  const out = [];
  const strict = opts.strict !== false;
  check(parseType(type), value, opts.path || type, out, strict);
  return out;
}

function check(pt, v, path, out, strict) {
  if (v === undefined) {
    if (!pt.opt) out.push(`${path}: missing`);
    return;
  }
  if (v === null) {
    if (!pt.nullable) out.push(`${path}: null`);
    return;
  }
  core(pt.t, v, path, out, strict);
}

function core(t, v, path, out, strict) {
  if (t.prim) return prim(t.prim, v, path, out);
  if (t.array) {
    if (!Array.isArray(v)) return void out.push(`${path}: not an array`);
    if (t.len && v.length !== t.len) out.push(`${path}: ${v.length} items, not ${t.len}`);
    v.forEach((x, i) => (x === null || x === undefined ? out.push(`${path}[${i}]: ${x}`) : core(t.array, x, `${path}[${i}]`, out, strict)));
    return;
  }
  if (t.map) {
    if (!isObj(v)) return void out.push(`${path}: not an object`);
    for (const [k, x] of Object.entries(v)) x === null ? out.push(`${path}.${k}: null`) : core(t.map, x, `${path}.${k}`, out, strict);
    return;
  }
  const name = t.name;
  if (ENUMS[name]) {
    if (!ENUMS[name][0].includes(v)) out.push(`${path}: ${JSON.stringify(v)} is not a ${name} (${ENUMS[name][0].join(', ')})`);
    return;
  }
  if (UNIONS[name]) return union(UNIONS[name], v, path, out, strict);
  shape(name, v, path, out, strict);
}

function prim(p, v, path, out) {
  const bad = (what) => out.push(`${path}: ${JSON.stringify(v)?.slice(0, 80)} is not ${what}`);
  switch (p) {
    case 'str': if (typeof v !== 'string') bad('a string'); break;
    case 'int': if (!Number.isSafeInteger(v)) bad('an integer'); break;
    case 'num': if (typeof v !== 'number' || !Number.isFinite(v)) bad('a number'); break;
    case 'bool': if (typeof v !== 'boolean') bad('a boolean'); break;
    case 'obj': if (!isObj(v)) bad('an object'); break;
    case 'any': break;
    case 'hash': if (typeof v !== 'string' || !HASH.test(v)) bad('a hash (64 lowercase hex digits)'); break;
    case 'ref': if (typeof v !== 'string' || !REF.test(v)) bad(`a ref (${REF_KINDS.join('|')}:<id>)`); break;
  }
}

function union(u, v, path, out, strict) {
  if (!isObj(v)) return void out.push(`${path}: not an object`);
  const name = u.has ? (u.has in v ? u.yes : u.no) : (u.cases[v[u.by]] || u.else);
  shape(name, v, path, out, strict);
}

function shape(name, v, path, out, strict) {
  if (!isObj(v)) return void out.push(`${path}: not an object (${name})`);
  const fields = fieldsOf(name);
  for (const f of fields) check(parseType(f.type), v[f.name], `${path}.${f.name}`, out, strict);
  if (strict) {
    for (const k of Object.keys(v)) if (!fields.some((f) => f.name === k)) out.push(`${path}.${k}: not a field of ${name}`);
  }
  const kinds = name === 'Event' ? EVENT_FIELDS : name === 'Prov' ? PROV_FIELDS : null;
  if (!kinds || !kinds[v.kind]) return;
  const [req, opt] = kinds[v.kind];
  const own = name === 'Event' ? new Set(fieldsOf('StepBase').map((f) => f.name)) : new Set(['kind']);
  for (const k of req) if (v[k] === undefined) out.push(`${path}.${k}: missing (a ${v.kind} ${name === 'Event' ? 'event' : 'source'} has it)`);
  if (strict) {
    for (const k of Object.keys(v)) {
      if (!own.has(k) && !req.includes(k) && !opt.includes(k) && fields.some((f) => f.name === k)) out.push(`${path}.${k}: a ${v.kind} ${name === 'Event' ? 'event' : 'source'} has no ${k}`);
    }
  }
}

/**
 * The problems of the table itself: every type parses, every truth string
 * has a letter per column, every per-kind field exists — what
 * hack/trace-schema.test.mjs asks first.
 * @returns {string[]}
 */
export function checkTable() {
  const out = [];
  const codes = Object.keys(TRUTH_CODES);
  for (const [name, sh] of Object.entries(SHAPES)) {
    if (sh.extends && !SHAPES[sh.extends]) out.push(`${name}: extends ${sh.extends}, no shape`);
    const seen = new Set();
    for (const f of sh.fields) {
      const n = sh.truth ? 4 : 3;
      if (f.length !== n) { out.push(`${name}.${f[0]}: ${f.length} entries, not ${n}`); continue; }
      if (seen.has(f[0])) out.push(`${name}.${f[0]}: twice`);
      seen.add(f[0]);
      try { parseType(f[1]); } catch (e) { out.push(`${name}.${f[0]}: ${e.message}`); }
      if (sh.truth && f[2] !== '' && (f[2].length !== TRUTH_COLUMNS.length || [...f[2]].some((c) => !codes.includes(c)))) {
        out.push(`${name}.${f[0]}: truth ${JSON.stringify(f[2])} is not ${TRUTH_COLUMNS.length} of ${codes.join('')}`);
      }
    }
  }
  for (const [table, shapeName] of [[EVENT_FIELDS, 'Event'], [PROV_FIELDS, 'Prov']]) {
    const names = new Set(fieldsOf(shapeName).map((f) => f.name));
    const kinds = shapeName === 'Event' ? ENUMS.EventKind[0] : ENUMS.ProvKind[0];
    for (const k of kinds) if (!table[k]) out.push(`${shapeName}: kind ${k} has no row`);
    for (const [k, [req, opt]] of Object.entries(table)) {
      if (!kinds.includes(k)) out.push(`${shapeName}: row ${k} is no kind`);
      for (const f of [...req, ...opt]) if (!names.has(f)) out.push(`${shapeName} ${k}: ${f} is not a field`);
    }
  }
  for (const [name, u] of Object.entries(UNIONS)) {
    for (const s of u.has ? [u.yes, u.no] : [...Object.values(u.cases), u.else]) if (!SHAPES[s]) out.push(`union ${name}: ${s} is no shape`);
  }
  return out;
}
