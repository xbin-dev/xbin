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
 *                                     credential, never another scheme
 *                                     (checkLink; the feature `action.link`)
 *
 * Exactly one kind. Paths go through the app's confinement (xb/tile-resource.js,
 * the rule images and uploads follow, D103): `call.path` only ever reaches
 * /api/<self>/… — never another tile, a nested tile, xbind's own /api/xbin/…
 * (so never a route that decides: the tile's credential is refused there
 * anyway, D233) — `web` only /c/<self>/…, `share.file` only the tile's own.
 *
 *   checkAction(a, {self, known, valued})  → {ok: normalized} | {error}
 *   checkLink(url)                         → {url, host} | {error}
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
export function checkLink(url) {
  if (typeof url !== 'string') return { error: 'an https URL (a string)' };
  if (url.length > LINK_MAX) return { error: `over ${LINK_MAX} characters` };
  if (/[\u0000-\u0020\u007f-\u009f\\]|[\p{Cf}\p{Z}]/u.test(url)) return { error: 'no spaces, backslashes, control or format characters' };
  if (!/^https:\/\//i.test(url)) return { error: 'https only (no other scheme, no relative URL)' };
  const rest = url.slice(8);
  const end = rest.search(/[/?#]/);
  const authority = (end < 0 ? rest : rest.slice(0, end)).toLowerCase();
  if (authority.includes('@')) return { error: 'no user or password in the URL' };
  const m = /^(\[[0-9a-f:.]+\]|[^:]*)(?::(\d{1,5}))?$/.exec(authority);
  if (!m) return { error: 'not a host and port' };
  if (!m[1]) return { error: 'no host' };
  const port = m[2];
  if (port !== undefined && (Number(port) < 1 || Number(port) > 65535)) return { error: 'a port is 1–65535' };
  const host = m[1];
  if (!host.startsWith('[') && !host.split('.').every((l) => HOST_LABEL.test(l))) return { error: 'the host is ASCII letters, digits and hyphens (punycode for others)' };
  return { url: `https://${rest}`, host: authority };
}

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
      const l = checkLink(v);
      if (l.error) return { error: `link: ${l.error}` };
      return { ok: { kind, url: l.url, host: l.host } };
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
 *   link(url, host)                                                the app's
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
    case 'link': return { kind: x.kind, ok: (await ctx.link?.(x.url, x.host)) !== false };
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
