/**
 * xb/rt-build.js — renders a template value into the wire tree
 * (native/spec/tree.md): node keys, props from bindings and text content,
 * events, validation against the vocabulary (web/xb/vocab.js) and the app's
 * caps, markdown tokens, and the lazily materialized tabs.
 *
 * Keys: a template child at slot i of parent K is `K.i`; a keyed child (from
 * repeat or key=) at slot i is `K.i:<key>`; a hole holding a single-root
 * template gives that root the hole's key, a multi-root one gives its roots
 * `<hole>.<i>`; array items are `<hole>.<i>`; strings become `text` nodes.
 */
import { VOCAB, TOKENS } from '/vendor/xb/vocab.js';
import { parse, isTemplate, isRepeat, isLitTemplate, nothing } from '/vendor/xb/rt-template.js';
import { cloneJSON } from '/vendor/xb/rt-diff.js';
import { checkAction, VALUED, ROWED } from '/vendor/xb/actions.js';
import { timeText, fillTime } from '/vendor/xb/kit-format.js';
import { parseShortcut } from '/vendor/xb/controls-model.js';
import { wireKeys } from '/vendor/xb/rt-lists.js';
import { editParts, EDITS_MAX } from '/vendor/xb/rt-edits.js';
import { textMarks, markTokens } from '/vendor/xb/rt-highlights.js';

// A moment an app below a soft prop's revision can't format itself (tree.md
// §8): the runtime writes the words into the prop that app does draw —
// fixed when rendered, as a tile would have written them — [the moment, its
// format, the prop it lands in, the default format, into a `{time}` slot].
// localeHour12() → whether the runtime's locale reads a 12-hour clock
const localeHour12 = () => { try { return new Intl.DateTimeFormat(undefined, { hour: 'numeric' }).resolvedOptions().hour12 === true; } catch { return false; } };
const TIME_FALLBACK = {
  row: [['detailAt', 'detailFormat', 'detail', 'relative', false], ['titleAt', 'titleFormat', 'title', 'time', true]],
  button: [['labelAt', 'labelFormat', 'label', 'time', true]],
};

const PRIMS = VOCAB.prims;
export const TEXT_PROPS = Object.fromEntries(Object.entries(PRIMS).filter(([, p]) => p.text).map(([n, p]) => [n, p.text]));
const own = (o, k) => Object.prototype.hasOwnProperty.call(o, k);

const describe = (v) => (v === null ? 'null' : Array.isArray(v) ? 'an array' : typeof v === 'object' ? 'an object' : `${typeof v} ${JSON.stringify(v)}`);

// checkValue(v, schema, warn, rev) → {v} (possibly coerced) | {bad: reason}.
// `rev`: the app's revision of the primitive; a soft field of a shape that is
// newer is left out of the value, as a soft prop is of the node (tree.md §8).
export function checkValue(v, schema, warn = () => {}, rev = Infinity) {
  const types = [].concat(schema.type);
  const scalar = (s) => {
    if (schema.enum && !schema.enum.includes(s)) return { bad: `${JSON.stringify(s)} is not one of ${schema.enum.join(', ')}` };
    if (schema.token) {
      const set = TOKENS[schema.token] || [];
      if (!set.includes(s)) {
        if (schema.token === 'icon') { warn(`unknown icon ${JSON.stringify(s)} (a placeholder is drawn)`); return { v: s }; }
        return { bad: `${JSON.stringify(s)} is not a ${schema.token} token (${set.join(', ')})` };
      }
    }
    return { v: s };
  };
  for (const ty of types) {
    switch (ty) {
      case 'string': if (typeof v === 'string') return scalar(v); break;
      case 'number': if (typeof v === 'number') return Number.isFinite(v) ? { v } : { bad: `${v} is not a finite number` }; break;
      case 'bool': if (typeof v === 'boolean') return { v }; break;
      case 'json': return { v: cloneJSON(v) };
      case 'array':
        if (Array.isArray(v)) {
          if (!schema.of) return { v: cloneJSON(v) };
          const out = [];
          for (let i = 0; i < v.length; i++) {
            const r = checkValue(v[i], schema.of, warn, rev);
            if (r.bad) return { bad: `[${i}]: ${r.bad}` };
            out.push(r.v);
          }
          return { v: out };
        }
        break;
      case 'object':
        if (v && typeof v === 'object' && !Array.isArray(v)) {
          if (!schema.shape) return { v: cloneJSON(v) };
          const out = {};
          for (const f of Object.keys(v)) {
            if (v[f] === undefined || v[f] === null) continue;
            if (!own(schema.shape, f)) { warn(`unknown field ${f}`); const c = cloneJSON(v[f]); if (c !== undefined) out[f] = c; continue; }
            if (schema.shape[f].soft && schema.shape[f].since > rev) continue; // the app does without it
            const r = checkValue(v[f], schema.shape[f], warn, rev);
            if (r.bad) return { bad: `.${f}: ${r.bad}` };
            out[f] = r.v;
          }
          return { v: out };
        }
        break;
    }
  }
  if (typeof v === 'number' && Number.isFinite(v) && types.includes('string')) return scalar(String(v));
  return { bad: `wants ${types.join(' or ')}, got ${describe(v)}` };
}

// A static attribute is a string (or true when bare); convert it to the
// prop's type before checking.
function fromStatic(v, schema) {
  const types = [].concat(schema.type);
  if (v === true) return types.includes('bool') || types.includes('json') ? true : '';
  if (types.includes('string')) return v;
  if (types.includes('bool')) return v === '' || v === 'true' ? true : v === 'false' ? false : v;
  if (types.includes('number') && v.trim() !== '' && Number.isFinite(Number(v))) return Number(v);
  if (types.some((t) => t === 'json' || t === 'array' || t === 'object')) { try { return JSON.parse(v); } catch { return v; } }
  return v;
}

const str = (v) => (v == null || v === nothing || v === false ? '' : typeof v === 'string' ? v : String(v));

// Built: what html`` results a tile hands over again gave (a row it keeps
// while nothing about it changed): the same object at the same place gives
// the same nodes, so a build costs what changed and the diff passes over the
// rest (`a === b`). Kept from an object's second build on. Not kept: a
// template something was said about (a diagnostic is said by a build), one
// with words that go by the clock. A node the app reported a value for
// (rt-runtime.js event) is built anew: the tile's own value has to be
// compared with it again.
const SEEN = {};
export class Built {
  constructor() { this.of = new WeakMap(); this.touched = new Map(); this.n = 0; this.reused = 0; }
  touch(k) { if (this.touched.size > 2000) { this.of = new WeakMap(); this.touched.clear(); } this.touched.set(k, this.n); }
  holds(m) { if (this.touched.size) for (const k of m.keys) if (this.touched.get(k) >= m.n) return false; return true; }
}

// buildTree(value, env) → {root, handlers: Map<k, {type: fn}>, own: Map<k, the tile's own key>}
// env: {caps, diag(level, code, message, where), unsupported(message, where), md: MarkdownCache, built?: Built}
export function buildTree(value, env) {
  if (env.built) env.built.n++;
  const b = new Builder(env);
  const out = [];
  b.child(value, 'r', out, null);
  const root = out.length === 1 ? out[0] : { k: 'r', t: 'fragment', c: out };
  if (root.t === 'fragment' && out.length !== 1) b.uniq('r');
  return { root, handlers: b.handlers, own: b.own };
}

class Builder {
  constructor(env) {
    this.said = 0; // diagnostics so far, and words made from the clock: what they are in is built each time
    this.env = env.built ? { ...env, diag: (...a) => { this.said++; env.diag(...a); }, unsupported: (...a) => { this.said++; env.unsupported(...a); },
      md: { tokens: (...a) => { this.log?.md.push(a); return env.md.tokens(...a); } } } : env;
    this.built = env.built ?? null;
    this.log = null; // what the template being kept adds: {keys, handlers, own, md}
    this.caps = env.caps;
    this.features = new Set(env.caps.features || []);
    this.keys = new Set();
    this.handlers = new Map();
    this.own = new Map(); // the keys the tile gave: key=, else its repeat item's (rt-lists.js)
    this.item = null; // the repeat item being rendered, until an element's children start
  }

  uniq(k) {
    if (!this.keys.has(k)) { this.keys.add(k); this.log?.keys.push(k); return k; }
    this.said++;
    let n = 2;
    while (this.keys.has(`${k}~${n}`)) n++;
    this.env.diag('warn', 'duplicate-key', `duplicate key ${JSON.stringify(k)} — renamed ${k}~${n} (keys must be unique among siblings)`, '');
    this.keys.add(`${k}~${n}`);
    return `${k}~${n}`;
  }

  child(value, P, out, cx) {
    if (value == null || value === nothing || value === false || value === true || value === '') return;
    if (isTemplate(value)) return this.template(value, P, out, cx);
    if (isRepeat(value)) return this.repeat(value, P, out, cx);
    if (typeof value === 'string' || typeof value === 'number' || typeof value === 'bigint') {
      out.push({ k: this.uniq(P), t: 'text', p: { text: String(value) } });
      return;
    }
    if (typeof value === 'object' && (Array.isArray(value) || typeof value[Symbol.iterator] === 'function')) {
      let i = 0;
      for (const v of value) this.child(v, `${P}.${i++}`, out, cx);
      return;
    }
    if (isLitTemplate(value)) this.env.diag('error', 'lit-template', "a lit template (html from 'lit') cannot render natively — use html from /vendor/xb-native.js", P);
    else this.env.diag('warn', 'bad-child', `cannot render ${describe(value)} as a child`, P);
  }

  repeat(r, P, out, cx) {
    let i = 0;
    for (const item of r.items ?? []) {
      const key = r.keyFn ? r.keyFn(item, i) : i;
      const outer = this.item;
      this.item = r.keyFn ? String(key) : outer;
      this.child(r.tplFn(item, i), `${P}:${key}`, out, cx);
      this.item = outer;
      i++;
    }
  }

  template(t, P, out, cx) {
    const { built } = this;
    if (!built) return this.make(t, P, out, cx);
    const m = built.of.get(t), sel = cx?.selected;
    if (m === undefined) { built.of.set(t, SEEN); return this.make(t, P, out, cx); }
    if (m !== SEEN && m.P === P && m.item === this.item && m.sel === sel && built.holds(m) && this.again(m, out)) return undefined;
    const outer = this.log, from = out.length, said = this.said, item = this.item;
    const log = this.log = { keys: [], handlers: [], own: [], md: [] };
    this.make(t, P, out, cx);
    this.log = outer;
    if (outer) for (const f of Object.keys(log)) for (const x of log[f]) outer[f].push(x);
    built.of.set(t, this.said === said ? { P, item, sel, n: built.n, nodes: out.slice(from), ...log } : SEEN);
    return undefined;
  }

  // again(m, out): a kept template's nodes in their place once more, unless
  // one of its keys is taken here.
  again(m, out) {
    for (const k of m.keys) if (this.keys.has(k)) return false;
    const { log } = this;
    for (const k of m.keys) { this.keys.add(k); log?.keys.push(k); }
    for (const x of m.handlers) { this.handlers.set(x[0], x[1]); log?.handlers.push(x); }
    for (const x of m.own) { this.own.set(x[0], x[1]); log?.own.push(x); }
    for (const a of m.md) this.env.md.tokens(...a); // (its words stay in the markdown cache, and in the log)
    out.push(...m.nodes);
    this.built.reused++;
    return true;
  }

  make(t, P, out, cx) {
    const T = parse(t.strings, TEXT_PROPS);
    if (T.roots.length === 1) this.slot(T.roots[0], t.values, P, out, cx, T);
    else T.roots.forEach((s, i) => this.slot(s, t.values, `${P}.${i}`, out, cx, T));
  }

  slot(s, values, P, out, cx, T) {
    if (s.k === 'hole') this.child(values[s.i], P, out, cx);
    else if (s.k === 'text') out.push({ k: this.uniq(P), t: 'text', p: { text: s.s } });
    else this.element(s, values, P, out, cx, T);
  }

  element(s, values, P, out, cx, T) {
    const env = this.env;
    const tag = s.tag;
    const where = T.where ? `${T.where} ${s.at}` : s.at;
    const spec = own(PRIMS, tag) ? PRIMS[tag] : null;
    const capsRev = this.caps.prims ? this.caps.prims[tag] : undefined;
    if (env.allow && !env.allow.includes(tag)) { // a widget's small vocabulary (tree.md §13), a card's (§15)
      if (spec && capsRev == null && env.kit?.includes(tag)) {
        // a primitive of the card vocabulary (D350) this app doesn't know —
        // an app before cards: its standard card instead (tree.md §15)
        env.unsupported(`the app does not support <${tag}>`, where);
        return;
      }
      env.diag('error', 'widget-tag', `<${tag}> cannot be in a ${env.cards ? 'card' : 'widget'} (${env.allow.join(', ')}) — dropped`, where);
      return;
    }
    if (!spec) {
      if (capsRev == null) {
        env.diag('error', 'unknown-tag', `<${tag}> is not a primitive of the vocabulary`, where);
        env.unsupported(`<${tag}> is not a primitive`, where);
      } else env.diag('info', 'unvalidated', `<${tag}> is unknown to this runtime but the app supports it — not validated`, where);
    } else if (capsRev == null) env.unsupported(`the app does not support <${tag}>`, where);

    const props = {};
    const soft = {}; // soft props this app's revision lacks: left out of its tree (tree.md §8)
    const events = [];
    let handlers = null;
    let key;
    const setProp = (name, v, isStatic) => {
      if (!spec) { const c = cloneJSON(v); if (c !== undefined) props[name] = c; return; }
      const schema = own(spec.props, name) ? spec.props[name] : null;
      if (!schema) { env.diag('warn', 'unknown-prop', `<${tag}> has no prop ${name} — dropped`, where); return; }
      if (schema.runtime) { env.diag('warn', 'runtime-prop', `<${tag}> ${name} is set by the runtime — dropped`, where); return; }
      const r = checkValue(isStatic ? fromStatic(v, schema) : v, schema,
        (msg) => env.diag('warn', 'bad-value', `<${tag}> ${name}: ${msg}`, where), capsRev ?? Infinity);
      if (r.bad) { env.diag('warn', schema.token ? 'bad-token' : 'bad-type', `<${tag}> ${name}: ${r.bad} — dropped`, where); return; }
      if (schema.since && capsRev != null && schema.since > capsRev) {
        if (schema.soft) { soft[name] = r.v; return; } // the app does without it
        env.unsupported(`the app does not support <${tag}> ${name} (rev ${schema.since})`, where);
      }
      if (capsRev != null) {
        for (const x of [].concat(r.v)) {
          const es = typeof x === 'string' && (schema.enumSince?.[x] ?? schema.of?.enumSince?.[x]);
          if (es && es > capsRev && schema.soft) { soft[name] = r.v; return; } // (a newer value of a soft prop: as if it weren't given)
          if (es && es > capsRev) env.unsupported(`the app does not support <${tag}> ${name}="${x}" (rev ${es})`, where);
        }
      }
      if (schema.features && typeof r.v === 'string' && schema.features[r.v] && !this.features.has(schema.features[r.v])) {
        env.unsupported(`the app does not support <${tag}> ${name}="${r.v}" (${schema.features[r.v]})`, where);
      }
      props[name] = r.v;
    };

    for (const a of s.attrs) {
      if (a.kind === 'event') {
        const fn = values[a.i];
        if (typeof fn !== 'function') {
          if (fn != null && fn !== nothing && fn !== false) env.diag('warn', 'bad-handler', `<${tag}> @${a.name} wants a function, got ${describe(fn)}`, where);
          continue;
        }
        if (spec && !own(spec.events, a.name)) { env.diag('warn', 'unknown-event', `<${tag}> has no event ${a.name} — dropped`, where); continue; }
        const evSince = spec?.events[a.name].since;
        if (evSince && capsRev != null && evSince > capsRev && spec.events[a.name].soft) continue; // (D419: the app never sends it, and draws the rest)
        if (evSince && capsRev != null && evSince > capsRev) env.unsupported(`the app does not support <${tag}> @${a.name} (rev ${evSince})`, where);
        if (!events.includes(a.name)) events.push(a.name);
        (handlers ||= {})[a.name] = fn;
        continue;
      }
      let v;
      if (a.kind === 'static') v = a.value;
      else if (a.kind === 'bool') { const x = values[a.i]; v = x === nothing ? false : !!x; }
      else if (a.parts.length === 1 && typeof a.parts[0] === 'object') {
        v = values[a.parts[0].i];
        if (v === nothing || v === undefined || v === null) continue;
      } else v = a.parts.map((p) => (typeof p === 'string' ? p : str(values[p.i]))).join('');
      if (a.name === 'key' && !(spec && own(spec.props, 'key'))) { key = v; continue; }
      setProp(a.name, v, a.kind === 'static');
    }
    if (s.textProp) {
      if (s.badKids) env.diag('warn', 'bad-children', `<${tag}> takes text only — elements inside it are dropped`, where);
      if (s.text) {
        const v = s.text.map((p) => {
          if (typeof p === 'string') return p;
          const x = values[p.i];
          if (isTemplate(x) || isRepeat(x)) { env.diag('warn', 'bad-children', `<${tag}> takes text only — a template inside it is dropped`, where); return ''; }
          return str(x);
        }).join('');
        setProp(s.textProp, v, false);
      }
    }

    if (spec && TIME_FALLBACK[tag]) this.timeFallback(tag, props, soft);
    if (spec) this.actions(tag, props, where);
    if (tag === 'button' && props.shortcut !== undefined) { // keys no app could bind (D419)
      const { error } = parseShortcut(props.shortcut);
      if (error) { env.diag('warn', 'bad-value', `<button> shortcut: ${error} — dropped`, where); delete props.shortcut; }
    }

    const k = this.uniq(key !== undefined && key !== null && key !== nothing ? `${P}:${str(key)}` : P);
    const node = { k, t: tag };
    const item = this.item;
    const mine = key !== undefined && key !== null && key !== nothing ? str(key) : item;
    if (mine !== null) { this.own.set(k, mine); this.log?.own.push([k, mine]); }

    if (tag === 'markdown' || (tag === 'message' && props.markdown === true && typeof props.text === 'string')) {
      const src = tag === 'markdown' ? props.source ?? '' : props.text;
      delete props.source;
      props.tokens = env.md.tokens(k, src, props.streaming === true, { tables: this.features.has('markdown.tables') });
    }
    if (props.highlights !== undefined && spec?.props.highlights) { // where they are, found once for every renderer (tree.md §11)
      const { highlights } = props, o = { ids: events.includes('highlight') };
      delete props.highlights;
      if (highlights.some((h) => h.text === undefined && (props.tokens || h.start === undefined || h.end === undefined))) {
        env.diag('warn', 'bad-value', `<${tag}> highlights: each wants the words as text${props.tokens ? '' : ', or start and end'} — one without marks nothing`, where);
      }
      if (props.tokens) props.tokens = markTokens(props.tokens, highlights, o);
      else { const marks = textMarks(props.text, highlights, o); if (marks) props.marks = marks; }
    }
    if (tag === 'edits') { // the word diff, made once for every renderer (tree.md §18)
      const { before = '', after = '' } = props;
      if (Math.max(before.length, after.length) > EDITS_MAX) env.diag('warn', 'edits-long', `<edits> compares at most ${EDITS_MAX} characters word by word — a longer text is one change`, where);
      delete props.before; delete props.after;
      props.parts = editParts(before, after);
    }
    if (Object.keys(props).length) node.p = props;
    if (events.length) node.e = events;
    if (handlers) { this.handlers.set(k, handlers); this.log?.handlers.push([k, handlers]); }

    if (s.kids && s.kids.length) {
      const rule = spec ? spec.children : { any: true };
      if (rule.none) env.diag('warn', 'bad-children', `<${tag}> takes no children — dropped`, where);
      else if (tag === 'tab' && cx && cx.selected !== undefined && props.key !== cx.selected) node.c = []; // not materialized
      else {
        const kcx = rule.lazy === 'selected' && typeof props.selected === 'string' ? { selected: props.selected } : null;
        const c = [];
        this.item = null; // what is inside is not the item itself
        s.kids.forEach((ks, i) => this.slot(ks, values, `${k}.${i}`, c, kcx, T));
        this.item = item;
        node.c = c;
        if (rule.only) {
          for (const ch of c) {
            if (!rule.only.includes(ch.t)) env.diag('warn', 'child-rule', `<${tag}> takes ${rule.only.join(', ')} — not <${ch.t}>`, where);
            else if (rule.since?.[ch.t] && capsRev != null && rule.since[ch.t] > capsRev) {
              env.unsupported(`the app does not support <${ch.t}> inside <${tag}> (rev ${rule.since[ch.t]})`, where);
            }
          }
        }
        if ((rule.min != null && c.length < rule.min) || (rule.max != null && c.length > rule.max)) {
          env.diag('warn', 'child-rule', `<${tag}> takes ${rule.min === rule.max ? `exactly ${rule.min}` : `${rule.min ?? 0}…${rule.max ?? '∞'}`} children, got ${c.length}`, where);
        }
      }
    }
    if (tag === 'list' && Array.isArray(props.selected)) props.selected = wireKeys(node, props.selected, this.own);
    out.push(node);
  }

  // timeFallback(tag, props, soft): for an app below the revision of a
  // moment's prop (`detailAt`, `titleAt`, `labelAt`), the words it would
  // have shown, in the runtime's locale at render time.
  timeFallback(tag, props, soft) {
    for (const [at, format, into, dflt, slot] of TIME_FALLBACK[tag]) {
      if (soft[at] === undefined) continue;
      this.said++;
      // the clock: the tile's, else the locale's choice of 12 or 24 hours on
      // the kit's own clock ("3:30 PM", "15:30": the same words on every ICU)
      const hour12 = typeof soft.hour12 === 'boolean' ? soft.hour12 : localeHour12();
      const words = timeText({ at: soft[at], format: soft[format], hour12 }, Date.now(), undefined, undefined, dflt);
      if (slot) { if (typeof props[into] === 'string') props[into] = fillTime(props[into], words); } else if (props[into] === undefined) props[into] = words;
    }
  }

  // actions(tag, props, where): a node's `action` (and a kv's rows') checked
  // as the app will run them (D350, tree.md §14, xb/actions.js) — one kind,
  // a call only to the tile's own API, a control's only a call; a broken one
  // is dropped with a `bad-action` diagnostic (the app would refuse it).
  actions(tag, props, where) {
    const opts = { self: this.env.self ?? '', valued: VALUED.has(tag) };
    const check = (a, at) => {
      const c = checkAction(a, opts);
      if (c.error) this.env.diag('warn', 'bad-action', `<${tag}> ${at}: ${c.error} — dropped`, where);
      // a link (an https page outside the workspace) needs the app's `action.link`
      else if (c.ok.kind === 'link' && !this.features.has('action.link')) this.env.unsupported(`the app does not support <${tag}> ${at} link (action.link)`, where);
      // …and one to Mail, the phone or Messages its `open.schemes` (D420)
      else if (c.ok.kind === 'link' && c.ok.scheme && !this.features.has('open.schemes')) this.env.unsupported(`the app does not support <${tag}> ${at} link ${c.ok.scheme}: (open.schemes)`, where);
      return !c.error;
    };
    if (props.action !== undefined && !check(props.action, 'action')) delete props.action;
    if (ROWED.has(tag) && Array.isArray(props.rows)) {
      props.rows.forEach((r, i) => { if (r && r.action !== undefined && !check(r.action, `rows[${i}].action`)) delete r.action; });
    }
  }
}
