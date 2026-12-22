/**
 * chat/pretty-model.js — what "Show Pretty" makes of a value (D364): the
 * pure half of /vendor/chat/pretty.js, which draws it. No DOM here.
 *
 * A prompt or a tool's description inside a raw request is one JSON string
 * with \n escapes, which nobody reads. The viewer lays the same value out
 * for a person, and this module decides how:
 *
 *   sourceOf(src)     a text or a value → {kind, value, raw()}: text that
 *                     parses as JSON is a value ('json'), any other text is
 *                     one text ('text'); raw() is what Raw shows and Copy
 *                     copies — the text as given, or the value as JSON
 *   strOf(s, jd)      how a string draws: 'inline' (short, one line),
 *                     'md' (long or with a line break: a markdown block),
 *                     'json' (itself JSON: parsed and laid out in place,
 *                     marked as JSON in a string — at most LIMITS.jsonDepth
 *                     levels deep, 'jsontext' past that), 'data' (a data:
 *                     URL: its type and size, never its bytes), 'opaque'
 *                     (a long token of base64-ish characters: its size)
 *   shapeOf(v)        the shapes people read most, known without special
 *                     knowledge: 'message' (a request's message: the role
 *                     is its heading, its content blocks in order, its
 *                     tool calls), 'tool' (a tool: its name the heading,
 *                     its description as markdown, its parameters' JSON
 *                     schema as a table), 'call' (a tool call: its name,
 *                     its arguments laid out), 'choice' (a response's
 *                     choice), 'block' (a content block with a `type`)
 *   headOf(v, i)      an item's heading: {title, sub}
 *   partsOf(v)        an object's rows in the order drawn: {key, value,
 *                     as} — as 'text' (the value without its key's line:
 *                     a message's text, a tool's description), 'items'
 *                     (an array whose items draw in place), 'item' (a
 *                     value drawn as an item with its own heading),
 *                     'schema' (with `rows`), or none (a key and its value)
 *   schemaRows(s)     a JSON schema's properties as table rows {name,
 *                     type, required, description}; nested objects as
 *                     a.b, arrays of objects as a[].b; null when the schema
 *                     is not an object's
 *   sizeOf(v)         a value's size in units of its JSON text, about
 *   gist(v)           a closed block's first words
 *   inlineCall(call)  what an opened call lays out where it is, with no
 *                     pop-up (D399, revision 12): its arguments and its
 *                     answer, when both together are small (INLINE)
 *
 * Every limit is in LIMITS: what opens by itself, how much one open draws
 * before everything else starts closed, how many items at a time.
 */

export const LIMITS = Object.freeze({
  inline: 120, // a string this long or shorter, on one line, sits inline; longer, or with a line break, it is a markdown block
  openBytes: 16384, // below the root's own sections, a container opens by itself when it is this size or smaller…
  eager: 65536, // …and while what this open (or a person's open of a section) has drawn stays under this; past it, blocks start closed
  page: 100, // an array's items, an object's keys, drawn at a time ("Show more" draws the next ones)
  md: 262144, // a string's first this many units are markdown; the rest is shown as text when asked for
  raw: 1048576, // Raw shows this much at first, the rest when asked for (Copy copies it all)
  jsonDepth: 4, // JSON in a string is parsed in place this many levels deep; deeper, it is its text
  depth: 64, // nesting drawn; deeper, a value is its JSON text
  head: 120, // a heading's first words, at most
});

const isObj = (v) => v !== null && typeof v === 'object' && !Array.isArray(v);
const own = (o, k) => Object.prototype.hasOwnProperty.call(o, k);

/** jsonIn(s): the object or array a string holds as JSON — {value} — or undefined. */
export function jsonIn(s) {
  if (typeof s !== 'string' || s.length < 2) return undefined;
  const t = s.trim();
  const a = t[0], z = t[t.length - 1];
  if (!((a === '{' && z === '}') || (a === '[' && z === ']'))) return undefined;
  try {
    const v = JSON.parse(t);
    return v !== null && typeof v === 'object' ? { value: v } : undefined;
  } catch { return undefined; } // not JSON, or too deep for the parser: text
}

/**
 * sourceOf(src): what was given, as the viewer takes it. A string that
 * parses as JSON (an object, an array or a JSON string) is that value;
 * any other string is a text; anything else is a value.
 */
export function sourceOf(src) {
  if (typeof src === 'string') {
    const j = jsonIn(src);
    if (j) return { kind: 'json', value: j.value, raw: () => src };
    const t = src.trim();
    if (t.length >= 2 && t[0] === '"' && t[t.length - 1] === '"') {
      try { const v = JSON.parse(t); if (typeof v === 'string') return { kind: 'json', value: v, raw: () => src }; } catch { /* a text in quotes */ }
    }
    return { kind: 'text', value: src, raw: () => src };
  }
  let raw = null;
  return { kind: 'value', value: src, raw: () => (raw ??= jsonText(src, 2)) };
}

/** jsonText(v, indent): v as JSON text; a value too deep for JSON.stringify says so. */
export function jsonText(v, indent) {
  try { const s = JSON.stringify(v, null, indent); return s === undefined ? String(v) : s; } catch { return '(too deeply nested to show)'; }
}

const DATA_URL = /^data:([\w.+-]+\/[\w.+-]+)?(?:;[\w.+-]+=[\w.+-]+)*;base64,/i;
const OPAQUE = /^[A-Za-z0-9+/=_-]+$/;

/**
 * strOf(s, jd): how string s draws, {kind, value?, mime?}; jd is how deep
 * in JSON-in-a-string it sits (0: not inside one).
 */
export function strOf(s, jd = 0) {
  const d = DATA_URL.exec(s);
  if (d) return { kind: 'data', mime: d[1] || 'data', size: s.length - d[0].length };
  const t = s.trimStart();
  if (t[0] === '{' || t[0] === '[') {
    if (jd >= LIMITS.jsonDepth) { if (jsonIn(s)) return { kind: 'jsontext' }; }
    else { const j = jsonIn(s); if (j) return { kind: 'json', value: j.value }; }
  }
  if (s.length <= LIMITS.inline && !/[\r\n]/.test(s)) return { kind: 'inline' };
  if (s.length >= 256 && OPAQUE.test(s)) return { kind: 'opaque' };
  return { kind: 'md' };
}

const SIZES = new WeakMap();
/** sizeOf(v): about the length of v's JSON text (cached per object); deeper than LIMITS.depth counts as big. */
export function sizeOf(v, depth = 0) {
  if (v === null || typeof v !== 'object') return typeof v === 'string' ? v.length + 2 : String(v).length;
  const c = SIZES.get(v);
  if (c !== undefined) return c;
  let n = 2;
  if (depth > LIMITS.depth) n = LIMITS.md;
  else if (Array.isArray(v)) for (const x of v) n += sizeOf(x, depth + 1) + 1;
  else for (const k in v) if (own(v, k)) n += k.length + 4 + sizeOf(v[k], depth + 1);
  SIZES.set(v, n);
  return n;
}

/** sizeWords(n): a size for a person: 812 B, 12.4 KB, 3.1 MB. */
export function sizeWords(n) {
  if (n < 1000) return `${n} B`;
  if (n < 1e6) return `${(n / 1e3).toFixed(n < 1e4 ? 1 : 0)} KB`;
  return `${(n / 1e6).toFixed(1)} MB`;
}

const TEXTISH = new Set(['text', 'input_text', 'output_text', 'summary_text', 'reasoning_text']);
const CALLS = new Set(['tool_use', 'server_tool_use', 'function_call', 'custom_tool_call', 'mcp_call']);
const short = (s) => (typeof s === 'string' ? (s.length > LIMITS.head ? `${s.slice(0, LIMITS.head)}…` : s) : typeof s === 'number' ? String(s) : '');

/** shapeOf(v): 'message' | 'tool' | 'call' | 'choice' | 'block' | null. */
export function shapeOf(v) {
  if (!isObj(v)) return null;
  if (typeof v.role === 'string' && (own(v, 'content') || own(v, 'tool_calls'))) return 'message';
  if (v.type === 'function' && isObj(v.function) && typeof v.function.name === 'string') return own(v.function, 'arguments') ? 'call' : 'tool';
  if (CALLS.has(v.type) && typeof v.name === 'string') return 'call';
  if (typeof v.name === 'string' && !own(v, 'role') && (typeof v.description === 'string' || isObj(v.parameters) || isObj(v.input_schema) || isObj(v.inputSchema))) return 'tool';
  if (own(v, 'finish_reason') && (isObj(v.message) || isObj(v.delta))) return 'choice';
  if (typeof v.type === 'string') return 'block';
  return null;
}

/** headOf(v): an item's heading, {title, sub}. */
export function headOf(v) {
  switch (shapeOf(v)) {
    case 'message': return { title: v.role + (typeof v.name === 'string' && v.name ? ` ${short(v.name)}` : ''), sub: short(v.tool_call_id ? `for ${v.tool_call_id}` : '') };
    case 'tool': { const f = isObj(v.function) ? v.function : v; return { title: short(f.name), sub: 'tool' }; }
    case 'call': { const f = isObj(v.function) ? v.function : v; return { title: short(f.name), sub: short(`call ${v.id || v.call_id || ''}`.trim()) }; }
    case 'choice': return { title: `choice ${v.index ?? ''}`.trim(), sub: short(v.finish_reason || '') };
    case 'block': {
      const of = v.tool_use_id || v.call_id || '';
      return { title: short(v.type), sub: short(of ? `for ${of}` : '') };
    }
  }
  if (!isObj(v)) return { title: '', sub: '' };
  for (const k of ['name', 'title', 'id', 'key', 'kind']) if (typeof v[k] === 'string' && v[k]) return { title: short(v[k]), sub: '' };
  return { title: '', sub: '' };
}

/** partsOf(v): an object's rows, in the order drawn ({key, value, as, rows?}). */
export function partsOf(v) {
  const shape = shapeOf(v);
  const out = [];
  const rest = (o, skip) => { for (const k of Object.keys(o)) if (!skip.has(k)) out.push({ key: k, value: o[k] }); };
  switch (shape) {
    case 'message': {
      if (typeof v.content === 'string') out.push({ key: 'content', value: v.content, as: 'text' });
      else if (Array.isArray(v.content)) out.push({ key: 'content', value: v.content, as: 'items' });
      else if (v.content != null) out.push({ key: 'content', value: v.content });
      const calls = Array.isArray(v.tool_calls);
      if (calls) out.push({ key: 'tool_calls', value: v.tool_calls, as: 'items' });
      rest(v, new Set(['role', 'name', 'content', 'tool_call_id', ...(calls ? ['tool_calls'] : [])])); // (the role, name and call id are its heading)
      break;
    }
    case 'tool': {
      const f = isObj(v.function) && v.type === 'function' ? v.function : v;
      if (typeof f.description === 'string') out.push({ key: 'description', value: f.description, as: 'text' });
      const sk = ['parameters', 'input_schema', 'inputSchema'].find((k) => isObj(f[k]));
      if (sk) {
        const rows = schemaRows(f[sk]);
        out.push(rows ? { key: sk, value: f[sk], as: 'schema', rows } : { key: sk, value: f[sk] });
      }
      rest(f, new Set(['name', 'description', sk]));
      if (f !== v) rest(v, new Set(['type', 'function']));
      break;
    }
    case 'call': {
      const f = isObj(v.function) && v.type === 'function' ? v.function : v;
      const ak = own(f, 'arguments') ? 'arguments' : own(f, 'input') ? 'input' : '';
      if (ak) out.push({ key: ak, value: f[ak], as: 'text' });
      rest(f, new Set(['name', ak, 'id', 'call_id', 'type']));
      if (f !== v) rest(v, new Set(['type', 'function', 'id']));
      break;
    }
    case 'choice': {
      const m = isObj(v.message) ? 'message' : 'delta';
      out.push({ key: m, value: v[m], as: 'item' });
      rest(v, new Set([m, 'index', 'finish_reason']));
      break;
    }
    case 'block': {
      const body = TEXTISH.has(v.type) && typeof v.text === 'string' ? 'text'
        : typeof v.thinking === 'string' ? 'thinking'
          : v.type === 'tool_result' && own(v, 'content') ? 'content'
            : own(v, 'output') && /output|result/.test(v.type) ? 'output'
              : Array.isArray(v.summary) ? 'summary' : '';
      if (body) out.push({ key: body, value: v[body], as: Array.isArray(v[body]) ? 'items' : 'text' });
      rest(v, new Set(['type', body, 'tool_use_id', 'call_id']));
      break;
    }
    default:
      rest(v, new Set());
  }
  return out;
}

/** typeWords(p): a schema's type in a word or a few: string, integer[], "a" | "b", object. */
export function typeWords(p, depth = 0) {
  if (!isObj(p) || depth > 6) return '';
  if (Array.isArray(p.enum)) return p.enum.slice(0, 12).map((x) => jsonText(x)).join(' | ') + (p.enum.length > 12 ? ' | …' : '');
  if (own(p, 'const')) return jsonText(p.const);
  const alts = p.anyOf || p.oneOf;
  if (Array.isArray(alts)) return alts.map((a) => typeWords(a, depth + 1)).filter(Boolean).join(' | ');
  let t = Array.isArray(p.type) ? p.type.join(' | ') : typeof p.type === 'string' ? p.type : isObj(p.properties) ? 'object' : '';
  if (t === 'array') { const it = typeWords(p.items, depth + 1); t = it ? (/[ |]/.test(it) ? `(${it})[]` : `${it}[]`) : 'array'; }
  if (typeof p.format === 'string') t += ` (${p.format})`;
  return t;
}

/**
 * schemaRows(s): the table of a JSON schema for an object — a row a
 * property, nested objects' properties as a.b and arrays of objects' as
 * a[].b (three levels down, 400 rows at most); [] for an object that takes
 * nothing; null when s is not an object's schema (then it draws as JSON).
 */
export function schemaRows(s) {
  if (!isObj(s)) return null;
  if (!isObj(s.properties)) return (s.type === 'object' || s.type === undefined) && !s.anyOf && !s.oneOf && !s.allOf && !s.$ref ? [] : null;
  const out = [];
  const walk = (o, prefix, depth) => {
    const req = new Set(Array.isArray(o.required) ? o.required : []);
    for (const [name, p] of Object.entries(o.properties)) {
      if (out.length >= 400) return;
      const full = prefix + name;
      const desc = isObj(p) && typeof p.description === 'string' ? p.description : '';
      const dflt = isObj(p) && own(p, 'default') ? `Default: ${jsonText(p.default)}` : '';
      out.push({ name: full, type: typeWords(p), required: req.has(name), description: [desc, dflt].filter(Boolean).join('\n\n') });
      if (depth < 3 && isObj(p)) {
        if (isObj(p.properties)) walk(p, `${full}.`, depth + 1);
        else if (isObj(p.items) && isObj(p.items.properties)) walk(p.items, `${full}[].`, depth + 1);
      }
    }
  };
  walk(s, '', 0);
  return out;
}

/** firstLine(s): a text's first words, on one line. */
export function firstLine(s) {
  const t = String(s).trimStart().slice(0, LIMITS.head * 2).replace(/\s+/g, ' ').trim();
  return t.length > LIMITS.head ? `${t.slice(0, LIMITS.head)}…` : t;
}

/** gistStr(s): a string's first words — of the value it holds when it is (smallish) JSON, so no escape shows */
function gistStr(s) {
  const j = s.length <= 65536 ? jsonIn(s) : undefined;
  return j ? gist(j.value) : firstLine(s);
}

/**
 * gist(v): a closed block's first words — a text's first line, a
 * message's first text, an object's first keys and values, an array's
 * count. Never an escape: a string that is JSON gives its value's.
 */
export function gist(v) {
  if (typeof v === 'string') return gistStr(v);
  if (Array.isArray(v)) return `${v.length} ${v.length === 1 ? 'item' : 'items'}`;
  if (!isObj(v)) return jsonText(v);
  const sh = shapeOf(v);
  if (sh === 'message') {
    if (typeof v.content === 'string') return gistStr(v.content);
    const t = Array.isArray(v.content) && v.content.find((b) => isObj(b) && typeof b.text === 'string');
    if (t) return firstLine(t.text);
    if (Array.isArray(v.tool_calls)) return v.tool_calls.map((c) => headOf(c).title).join(', ');
  }
  if (sh === 'tool') { const f = isObj(v.function) ? v.function : v; if (typeof f.description === 'string') return firstLine(f.description); }
  if (sh === 'block' && typeof v.text === 'string') return firstLine(v.text);
  const out = [];
  let len = 0;
  for (const k of Object.keys(v)) {
    const x = v[k];
    const w = typeof x === 'string' ? (jsonIn(x.length <= 4096 ? x : '') ? '{…}' : firstLine(x))
      : x === null || typeof x !== 'object' ? String(x) : Array.isArray(x) ? `[${x.length}]` : '{…}';
    out.push(`${k}: ${w}`);
    len += k.length + w.length + 4;
    if (len > LIMITS.head) break;
  }
  return firstLine(out.join(', '));
}

// ---- laid out in place (D399) ------------------------------------------------------------------

/** A call's values are laid out in its card up to this: bytes, and lines as they are drawn, a line of text taking one more for every `line` characters. */
export const INLINE = Object.freeze({ bytes: 4096, lines: 16, line: 100 });

// calls whose answer is somebody's source, or that have a view of their own: never laid out in place
const VERBATIM = new Set(['read', 'search', 'edit', 'delete', 'move', 'execute', 'switch_mode']);

const textLinesOf = (s) => String(s).replace(/\n$/, '').split('\n').reduce((n, l) => n + Math.max(1, Math.ceil(l.length / INLINE.line)), 0);
/** linesOf(v): the lines a value takes laid out — a row a scalar, its key's own line for what is nested. */
export function linesOf(v, depth = 0) {
  if (depth > LIMITS.depth) return Infinity;
  if (typeof v === 'string') { const j = jsonIn(v); return j ? linesOf(j.value, depth + 1) + (depth ? 1 : 0) : textLinesOf(v); }
  if (v === null || typeof v !== 'object') return 1;
  let n = 0;
  for (const x of Array.isArray(v) ? v : Object.values(v)) { n += linesOf(x, depth + 1) + (x && typeof x === 'object' ? 1 : 0); if (n > INLINE.lines) return n; }
  return Math.max(1, n);
}
const utf8Len = (s) => { let n = 0; for (const c of s) { const p = c.codePointAt(0); n += p < 0x80 ? 1 : p < 0x800 ? 2 : p < 0x10000 ? 3 : 4; } return n; };
/** bytesOf(v): a value's size as sent — a text's own bytes, anything else's as JSON. */
export const bytesOf = (v) => { const s = typeof v === 'string' ? v : jsonText(v); return s.length > INLINE.bytes ? s.length : utf8Len(s); };

const saysSomething = (v) => v != null && v !== '' && !(typeof v === 'object' && !Object.keys(v).length);

/**
 * inlineCall({kind, args, answers}): what an opened call shows laid out in
 * place of its raw arguments and answer — [{as: 'value', value} | {as:
 * 'text', value}], the arguments first — or null: draw it as ever, with
 * Show Pretty. answers: what came back, each a text or a value.
 *   - not a kind whose answer is source or that has a view of its own;
 *   - something to lay out: arguments, or an answer that is JSON (a text
 *     alone reads as it is);
 *   - all of it at most INLINE.bytes and INLINE.lines.
 * A text answer stays a text: the card draws it as it draws any.
 */
export function inlineCall(call) {
  if (!call || VERBATIM.has(call.kind)) return null;
  const parts = [];
  if (saysSomething(call.args)) parts.push(typeof call.args === 'object' ? { as: 'value', value: call.args } : { as: 'text', value: String(call.args) });
  for (const a of call.answers || []) {
    if (!saysSomething(a)) continue;
    const j = typeof a === 'string' ? jsonIn(a) : { value: a };
    parts.push(j && saysSomething(j.value) ? { as: 'value', value: j.value } : { as: 'text', value: typeof a === 'string' ? a : jsonText(a) });
  }
  if (!parts.some((p) => p.as === 'value')) return null;
  let bytes = 0, lines = 0;
  for (const v of [call.args, ...(call.answers || [])]) if (saysSomething(v)) bytes += bytesOf(v);
  for (const p of parts) lines += linesOf(p.value);
  return bytes <= INLINE.bytes && lines <= INLINE.lines ? parts : null;
}
