/**
 * xb/actions.js — the rules of a native node's `action` (D350,
 * native/spec/tree.md §14): what THE APP does on a tap — or a control's
 * change — whether or not the tile's runtime is live, so a card drawn from a
 * kept copy still responds. The reference for every executor: the runtime
 * checks a tile's actions with it as it renders (a `bad-action` diagnostic,
 * the action dropped), the preview host (xb/preview-host.js) and the node
 * runner (hack/xbn) run them with it, and XbinCore's NativeAction.swift
 * gives the same answers (native/spec/action-vectors.json holds both).
 *
 *   {open: "<route>"}                 an inner screen: the tile's view at #<route>
 *   {web: "<path>"}                   the tile's web page at /c/<self>/<path>
 *   {copy: "<text>"}                  the clipboard
 *   {share: {text?, url?, file?}}     the share sheet (file: a path of the tile)
 *   {call: {method?, path, body?, confirm?, then?}}
 *                                     a request to the tile's OWN API with its
 *                                     own credential: POST (default), PUT,
 *                                     PATCH or DELETE; JSON body; a control's
 *                                     new value rides as the body's `value`
 *   {link: "https://…"}               an https page outside the workspace, in
 *                                     the system browser — never the tile's
 *                                     credential (the feature `action.link`);
 *                                     with the feature `open.schemes` a
 *                                     `mailto:`, `tel:` or `sms:` address too:
 *                                     Mail, the phone, Messages (checkOpen)
 *
 * Exactly one kind. Paths go through the app's confinement (xb/tile-resource.js,
 * the rule images and uploads follow, D103): `call.path` only ever reaches
 * /api/<self>/… — never another tile, a nested tile, xbind's own /api/xbin/…
 * (so never a route that decides: the tile's credential is refused there
 * anyway, D233) — `web` only /c/<self>/…, `share.file` only the tile's own.
 *
 *   checkAction(a, {self, known, valued})  → {ok: normalized} | {error}
 *   checkLink(url)                         → {url, host} | {error}  (https alone)
 *   checkOpen(url)                         → {url, scheme, host?, number?} | {error}
 *                                            (what xbin.native.open takes)
 *   openWords(opened)                      → where it goes, in words
 *   callBody(body, value)                  → the body a control's call sends
 *   runAction(a, ctx)                      → what happened (see below)
 */
import { apiPath, assetPath, pagePath } from '/vendor/xb/tile-resource.js';

export const ACTION_KINDS = ['open', 'web', 'copy', 'share', 'call', 'link'];
const KINDS_WORDS = ACTION_KINDS.join(', ');
export const CALL_METHODS = ['POST', 'PUT', 'PATCH', 'DELETE'];
// The longest route, copied text and shared text an action may carry.
export const ACTION_TEXT_MAX = 64 * 1024;
const ROUTE_MAX = 512;
// The longest URL a link action may carry (UTF-16 units).
export const LINK_MAX = 2048;

const own = (o, k) => o != null && Object.prototype.hasOwnProperty.call(o, k);
const isObj = (v) => v != null && typeof v === 'object' && !Array.isArray(v);
const ctl = (s) => /[\u0000-\u001f\u007f]/.test(s);

// checkLink(url) — an https URL the app may open outside itself (D350's
// `link`, tree.md §14) → {url, host}: the URL with its scheme lower-cased,
// and its host (and port) lower-cased, which the app names before leaving;
// or {error}. Refused: any scheme but https (javascript:, data:, file:,
// http:, a custom one), a scheme-relative or relative URL, a user or
// password before the host, a backslash, a space, a control or format
// character (C0, DEL, C1, bidi overrides, zero-widths), a host that isn't
// plain ASCII letters, digits and hyphens (punycode for others) or a
// bracketed IPv6 address, a port outside 1–65535, more than 2048 characters.
const HOST_LABEL = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;
// …and as the names in use are, in a page opened from a letter: an underscore too
const HOST_LABEL_ = /^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/;
export function checkLink(url) {
  if (typeof url !== 'string') return { error: 'an https URL (a string)' };
  const w = webURL(url, 'https');
  return w.error ? w : { url: w.url, host: w.host };
}

const HIDDEN = /[\u0000-\u0020\u007f-\u009f\\]|[\p{Cf}\p{Z}]/u;
const NO_HIDDEN = 'no spaces, backslashes, control or format characters';

// webURL(url, scheme, max, label) — an http or https URL by checkLink's rules.
function webURL(url, scheme, max = LINK_MAX, label = HOST_LABEL) {
  if (url.length > max) return { error: `over ${max} characters` };
  if (HIDDEN.test(url)) return { error: NO_HIDDEN };
  const head = `${scheme}://`;
  if (url.slice(0, head.length).toLowerCase() !== head) return { error: 'https only (no other scheme, no relative URL)' };
  const rest = url.slice(head.length);
  const end = rest.search(/[/?#]/);
  const authority = (end < 0 ? rest : rest.slice(0, end)).toLowerCase();
  if (authority.includes('@')) return { error: 'no user or password in the URL' };
  const m = /^(\[[0-9a-f:.]+\]|[^:]*)(?::(\d{1,5}))?$/.exec(authority);
  if (!m) return { error: 'not a host and port' };
  if (!m[1]) return { error: 'no host' };
  const port = m[2];
  if (port !== undefined && (Number(port) < 1 || Number(port) > 65535)) return { error: 'a port is 1–65535' };
  const host = m[1];
  if (!host.startsWith('[') && !host.split('.').every((l) => label.test(l))) return { error: 'the host is ASCII letters, digits and hyphens (punycode for others)' };
  return { url: head + rest, scheme, host: authority };
}

// The schemes a tile's code may open (D420); a `link` action: all but http.
export const OPEN_SCHEMES = ['https', 'http', 'mailto', 'tel', 'sms'];
// The longest page address `open` takes: the links of letters carry their whole tracking in them.
export const OPEN_MAX = 16 * 1024;
// The longest draft a mailto: may carry (UTF-16 units).
export const MAILTO_MAX = 64 * 1024;
const NUMBER_MAX = 64;
const ADDRESSES_MAX = 100;
const MAIL_FIELDS = ['to', 'cc', 'bcc', 'subject', 'body', 'in-reply-to'];

/**
 * checkOpen(url) — what `xbin.native.open` may hand to the system (D420,
 * tree.md §5 `open`) → {url, scheme, host?, number?}, the scheme in lower
 * case, or {error}:
 *   https, http   a page: checkLink's rules (host, no user), 16 KiB, and a
 *                 host may have an underscore in it
 *   mailto        a draft, sent by nobody but the person in Mail: `to`, `cc`,
 *                 `bcc` (plain addresses), `subject`, `body` and
 *                 `in-reply-to`, each once, percent-encoded; line breaks in
 *                 `body` alone (elsewhere they'd be headers of the tile's
 *                 own); no other field (`attach`, `from`, …); 64 KiB
 *   tel           a number: digits after an optional `+`, then also * # , ;
 *                 (an extension) — one that BEGINS with * or # is a code to
 *                 the operator (call forwarding), never opened. What only
 *                 parts the digits (- . ( ) and %20) is left out, and the
 *                 (0) after a country's code
 *   sms           such numbers, and at most a `body`
 * Anything else is refused: another scheme whatever its case, one after a
 * blank, a relative URL, control and format characters.
 */
export function checkOpen(url) {
  if (typeof url !== 'string') return { error: 'a URL (a string)' };
  const m = /^(https?|mailto|tel|sms):/i.exec(url);
  if (!m) return { error: 'https, http, mailto, tel or sms only (no other scheme, no relative URL)' };
  const scheme = m[1].toLowerCase();
  if (scheme === 'https' || scheme === 'http') return webURL(url, scheme, OPEN_MAX, HOST_LABEL_);
  if (url.length > (scheme === 'mailto' ? MAILTO_MAX : LINK_MAX)) return { error: `over ${scheme === 'mailto' ? '64 KiB' : `${LINK_MAX} characters`}` };
  if (HIDDEN.test(url)) return { error: `${NO_HIDDEN} (percent-encode them)` };
  const rest = url.slice(scheme.length + 1);
  const q = rest.indexOf('?');
  const head = q < 0 || scheme === 'tel' ? rest : rest.slice(0, q);
  const number = scheme === 'mailto' ? '' : plainNumber(head);
  if (scheme === 'tel') {
    const bad = badNumber(number);
    return bad ? { error: bad } : { url: `tel:${number}`, scheme, number };
  }
  const fields = openFields(q < 0 ? null : rest.slice(q + 1), scheme === 'sms' ? ['body'] : MAIL_FIELDS);
  if (fields.error) return fields;
  if (scheme === 'sms') {
    if (head || fields.body === undefined) { const bad = badNumber(number); if (bad) return { error: bad }; }
    return { url: `sms:${number}${q < 0 ? '' : rest.slice(q)}`, scheme, number };
  }
  const to = decodeOpen(head);
  if (to === null || head.includes('#')) return { error: 'not a percent-encoded address' };
  for (const list of [to, fields.to, fields.cc, fields.bcc]) if (list && !addresses(list)) return { error: 'an address is name@host, several with commas between' };
  if (fields.subject !== undefined && /[\u0000-\u001f\u007f-\u009f\u2028-\u202e\u2066-\u2069]/.test(fields.subject)) return { error: 'the subject is one line, no control characters' };
  if (fields['in-reply-to'] !== undefined && !/^[\u0021-\u007e]{1,998}$/.test(fields['in-reply-to'])) return { error: 'in-reply-to is one message id' };
  return { url: `mailto:${rest}`, scheme };
}

// plainNumber(s): a number as it is dialled: without what only parts its digits (RFC 3966's), and without the (0) one
// leaves out behind a country's code (+44 (0)20 …).
const plainNumber = (s) => (s.startsWith('+') ? s.replace('(0)', '') : s).replace(/%20|[-.()]/g, '');
function badNumber(s) {
  if (s.length > NUMBER_MAX) return `a number is at most ${NUMBER_MAX} characters`;
  return /^\+?[0-9][0-9*#,;]*$/.test(s) ? '' : 'a number is digits (a + before them; * # , ; after the first)';
}

// openFields(query, allowed) → {name: decoded value}, or {error}: every field
// named once, plainly, and one of `allowed`; a line break only in `body`.
function openFields(query, allowed) {
  const out = {};
  if (!query) return out;
  if (query.includes('#')) return { error: 'a # is written %23' };
  for (const part of query.split('&')) {
    const eq = part.indexOf('=');
    const name = (eq < 0 ? part : part.slice(0, eq)).toLowerCase();
    if (!allowed.includes(name)) return { error: `only ${allowed.join(', ')} (got ${JSON.stringify(name.slice(0, 40))})` };
    if (own(out, name)) return { error: `${name} twice` };
    const v = decodeOpen(eq < 0 ? '' : part.slice(eq + 1));
    if (v === null) return { error: `${name} is not percent-encoded text` };
    if (name === 'body' && /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/.test(v)) return { error: 'no control characters in the body' };
    out[name] = v;
  }
  return out;
}
const decodeOpen = (s) => { try { return decodeURIComponent(s); } catch { return null; } };

// addresses(list): plain addresses with commas between — no names, no
// comments, nothing that hides (a name could say another address).
function addresses(list) {
  const l = list.split(',').map((x) => x.replace(/^ +| +$/g, ''));
  return l.length <= ADDRESSES_MAX && l.every((a) => a.length <= 320 && /^[^@]+@[^@]+$/.test(a)
    && !/[\u0000-\u0020\u007f-\u009f<>()[\]:;"\\]|[\p{Cf}\p{Z}]/u.test(a));
}

// openWords(o) — where a checked URL goes, as the control that opens it says
// it (its accessible name, its tooltip); XbinCore NativeLink.accessibilityWords.
export function openWords(o) {
  switch (o?.scheme ?? (o?.host ? 'https' : '')) {
    case 'https': case 'http': return `opens ${o.host} outside the app`;
    case 'mailto': return 'opens Mail';
    case 'tel': return `calls ${o.number}`;
    case 'sms': return o.number ? `writes to ${o.number} in Messages` : 'opens Messages';
    default: return '';
  }
}

// linkWords(a), linkPlace(a) — what a control with a link action adds to its
// accessible name, and shows as its title: the host, the number, Mail; ''
// for any other action, and for a link the app refuses.
const linked = (a) => { const l = typeof a?.link === 'string' ? checkOpen(a.link) : null; return l && !l.error && l.scheme !== 'http' ? l : null; };
export const linkWords = (a) => openWords(linked(a));
export const linkPlace = (a) => { const l = linked(a); return l ? l.host || l.number || (l.scheme === 'mailto' ? 'Mail' : 'Messages') : ''; };

/**
 * checkAction(a, {self, known, valued}) — is `a` an action the app would
 * run for tile `self` (`known`: the workspace's tile paths, for nested
 * tiles; `valued`: it sits on a control whose change it follows — a call
 * is the only kind there)? → {ok: {kind, …}} with the resolved paths, or
 * {error: why}. Without `self` (a runtime that doesn't know its tile) the
 * paths are checked for shape only.
 */
export function checkAction(a, { self = '', known = [], valued = false } = {}) {
  if (!isObj(a)) return { error: `an action is an object with one of ${KINDS_WORDS}` };
  const kinds = ACTION_KINDS.filter((k) => own(a, k) && a[k] !== undefined && a[k] !== null);
  const extra = Object.keys(a).filter((k) => !ACTION_KINDS.includes(k));
  if (extra.length) return { error: `unknown kind ${extra.map((k) => JSON.stringify(k)).join(', ')} (${KINDS_WORDS})` };
  if (kinds.length !== 1) return { error: kinds.length ? `one kind per action, got ${kinds.join(' and ')}` : `no kind (${KINDS_WORDS})` };
  const kind = kinds[0];
  if (valued && kind !== 'call') return { error: `a control's action is a call (got ${kind})` };
  const v = a[kind];
  const base = String(self ?? '');
  switch (kind) {
    case 'open': {
      if (typeof v !== 'string') return { error: 'open is a route (a string)' };
      const route = v.startsWith('#') ? v.slice(1) : v;
      if (route.length > ROUTE_MAX || ctl(route)) return { error: `open: not a route (at most ${ROUTE_MAX} characters, no control characters)` };
      return { ok: { kind, route } };
    }
    case 'web': {
      if (typeof v !== 'string') return { error: 'web is a path of the tile (a string)' };
      if (!base) return { ok: { kind, path: v } };
      const path = v.trim() === '' ? pagePath('./', base, known) : pagePath(v, base, known);
      if (!path) return { error: `web: ${JSON.stringify(v)} is not a page of this tile` };
      return { ok: { kind, path } };
    }
    case 'copy':
      if (typeof v !== 'string') return { error: 'copy is the text to copy' };
      if (v.length > ACTION_TEXT_MAX) return { error: 'copy: over 64 KiB' };
      return { ok: { kind, text: v } };
    case 'share': {
      if (!isObj(v)) return { error: 'share is {text?, url?, file?}' };
      const out = { kind };
      if (v.text != null) { if (typeof v.text !== 'string' || v.text.length > ACTION_TEXT_MAX) return { error: 'share.text is text (at most 64 KiB)' }; out.text = v.text; }
      if (v.url != null) {
        if (typeof v.url !== 'string' || !/^https?:\/\/[^\s]+$/i.test(v.url)) return { error: 'share.url is an http(s) URL' };
        out.url = v.url;
      }
      if (v.file != null) {
        if (typeof v.file !== 'string') return { error: 'share.file is a path of the tile' };
        const file = base ? assetPath(v.file, base, known) : v.file;
        if (!file) return { error: `share.file: ${JSON.stringify(v.file)} is not a file of this tile` };
        out.file = file;
      }
      if (out.text === undefined && out.url === undefined && out.file === undefined) return { error: 'share: nothing to share (text, url or file)' };
      return { ok: out };
    }
    case 'call': {
      if (!isObj(v)) return { error: 'call is {method?, path, body?, confirm?, then?}' };
      const method = v.method == null ? 'POST' : String(v.method).toUpperCase();
      if (!CALL_METHODS.includes(method)) return { error: `call.method ${JSON.stringify(v.method)}: POST, PUT, PATCH or DELETE` };
      if (typeof v.path !== 'string' || !v.path.trim()) return { error: 'call.path is a path of the tile\'s own API' };
      const path = base ? apiPath(v.path, base, known) : v.path;
      if (!path) return { error: `call.path ${JSON.stringify(v.path)} is not this tile's own API (/api/${base}/…)` };
      if (v.then != null && v.then !== 'refresh') return { error: `call.then ${JSON.stringify(v.then)}: refresh` };
      if (v.confirm != null && !isObj(v.confirm)) return { error: 'call.confirm is {title, message, label, destructive}' };
      const out = { kind, method, path };
      if (v.body !== undefined) out.body = v.body;
      if (v.confirm) out.confirm = v.confirm;
      if (v.then) out.then = v.then;
      return { ok: out };
    }
    case 'link': {
      const l = checkOpen(v);
      if (l.error) return { error: `link: ${l.error}` };
      if (l.scheme === 'http') return { error: 'link: https, mailto, tel or sms (no http)' };
      if (l.scheme === 'https') {
        const w = checkLink(v); // (kept with a card, named on it: a link's own length and host rules)
        return w.error ? { error: `link: ${w.error}` } : { ok: { kind, url: w.url, host: w.host } };
      }
      return { ok: { kind, url: l.url, scheme: l.scheme, ...(l.number ? { number: l.number } : {}) } };
    }
    default: return { error: 'unknown kind' };
  }
}

/**
 * callBody(body, value) — the body a control's call sends: its new `value`
 * merged into an object body (`{value}` alone when there is none); any other
 * body as it is. `value` undefined: the body as it is (a tap).
 */
export function callBody(body, value) {
  if (value === undefined) return body;
  if (body === undefined || body === null) return { value };
  if (isObj(body)) return { ...body, value };
  return body;
}

/**
 * runAction(a, ctx) — runs action `a` as the app does. ctx:
 *   self, known, valued     as checkAction
 *   value                   a control's new value (calls carry it)
 *   fetch(path, init)       the tile's own credential (xbin.fetch, the app's transport)
 *   confirm(opts)           → bool: asks first (call.confirm); default yes
 *   copy(text), share({text, url, file}), open(route), web(path),
 *   link(url, host, words)                                         the app's
 *   refresh()               a call's then: "refresh" after a 2xx
 * → {kind, ok, status?, body?, error?}. A refused action runs nothing.
 */
export async function runAction(a, ctx = {}) {
  const c = checkAction(a, ctx);
  if (c.error) return { ok: false, error: c.error, refused: true };
  const x = c.ok;
  switch (x.kind) {
    case 'open': await ctx.open?.(x.route); return { kind: x.kind, ok: true };
    case 'web': await ctx.web?.(x.path); return { kind: x.kind, ok: true };
    case 'link': return { kind: x.kind, ok: (await ctx.link?.(x.url, x.host, openWords(x))) !== false };
    case 'copy': return { kind: x.kind, ok: (await ctx.copy?.(x.text)) !== false };
    case 'share': {
      const s = {};
      for (const f of ['text', 'url', 'file']) if (x[f] !== undefined) s[f] = x[f];
      return { kind: x.kind, ok: (await ctx.share?.(s)) !== false };
    }
    case 'call': {
      if (x.confirm && typeof ctx.confirm === 'function' && !(await ctx.confirm(x.confirm))) return { kind: x.kind, ok: false, cancelled: true };
      if (typeof ctx.fetch !== 'function') return { kind: x.kind, ok: false, error: 'no transport' };
      const body = callBody(x.body, ctx.value);
      const init = { method: x.method };
      if (body !== undefined) { init.headers = { 'Content-Type': 'application/json' }; init.body = JSON.stringify(body); }
      let r;
      try { r = await ctx.fetch(x.path, init); } catch (e) { return { kind: x.kind, ok: false, status: 0, error: String(e?.message ?? e) }; }
      const text = await r.text().catch(() => '');
      let data = null;
      try { data = text ? JSON.parse(text) : null; } catch { data = text; }
      const ok = r.status >= 200 && r.status < 300;
      if (ok && x.then === 'refresh') await ctx.refresh?.();
      return { kind: x.kind, ok, status: r.status, body: data };
    }
    default: return { ok: false, error: 'unknown kind' };
  }
}

/**
 * actionOf(node, payload) — the action a user's event on `node` runs: its
 * `action`, or for a `kv` the tapped row's (`payload.index`). null: none.
 */
export function actionOf(node, payload = {}) {
  if (!node) return null;
  if (ROWED.has(node.t)) {
    const i = Number(payload?.index);
    const row = Array.isArray(node.p?.rows) && Number.isInteger(i) ? node.p.rows[i] : null;
    return row?.action ?? null;
  }
  return node.p?.action ?? null;
}

// Primitives whose actions sit on their `rows` (a tap {index} runs that row's).
export const ROWED = new Set(['kv', 'agenda']);
// Primitives whose action follows a change of their value (a call carrying it).
export const VALUED = new Set(['toggle', 'picker', 'stepper', 'slider']);
// The event each primitive's action follows.
export const actionEvent = (t) => (VALUED.has(t) ? 'change' : 'tap');
