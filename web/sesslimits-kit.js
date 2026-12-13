/**
 * sesslimits-kit.js — the words and arithmetic of the limits on open
 * sessions per person (D320, docs/isolation.md §Sessions per person) for
 * the surfaces that show them: the Sessions section of xbind's
 * /xbin/limits page and of the admin console's runtime → limits tab
 * (<bx-session-limits>, web/limits-sessions.js), and the terminal's
 * refused start (web/bx-terminal.js).
 *
 * Mirrors internal/sesslimits: a Limit is {value, source: default | own |
 * org, set?, by?, at?} (value 0: an org that sets none), bounds 1–1024,
 * the defaults 32 per person and 64 together. The server decides every
 * act (canSet, the bounds, who governs which scope); this file only says
 * it, and builds the bodies.
 *
 * Pure (no imports): hack/sesslimits.test.mjs runs it under node.
 */

export const BOUNDS = Object.freeze({ min: 1, max: 1024 });
export const DEFAULTS = Object.freeze({ perPerson: 32, total: 64 });

const zeroTime = (t) => !t || typeof t !== 'string' || t.startsWith('0001-');

// ago(iso, now) → "just now", "5 min ago", "3 h ago", "2 d ago", "2026-09-30".
export function ago(iso, now = Date.now()) {
  if (zeroTime(iso)) return '';
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return '';
  const s = Math.max(0, (now - t) / 1000);
  if (s < 90) return 'just now';
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400 * 2) return `${Math.round(s / 3600)} h ago`;
  if (s < 86400 * 30) return `${Math.round(s / 86400)} d ago`;
  return new Date(t).toISOString().slice(0, 10);
}

// who(by) → "bob" for "user:bob"; "root" stays.
export const who = (by) => (String(by ?? '').startsWith('user:') ? String(by).slice(5) : String(by ?? ''));

// parseLimit(text, bounds) → {value} | {clear: true} (empty: back to the
// default, or none) | {error}: what a governor types.
export function parseLimit(text, { min = BOUNDS.min, max = BOUNDS.max } = {}) {
  const t = String(text ?? '').trim();
  if (!t) return { clear: true };
  if (!/^\d+$/.test(t)) return { error: `a whole number from ${min} to ${max}` };
  const n = Number(t);
  if (n < min || n > max) return { error: `a whole number from ${min} to ${max}` };
  return { value: n };
}

// settingText(limit) → "32", or "none" for an org that sets none.
export const settingText = (l) => (l && Number(l.value) > 0 ? String(l.value) : 'none');

// source(limit) → {word, detail}: where a limit comes from — word the
// table's column ("default", "own", "org", "none"), detail who set it.
export function source(l, now = Date.now()) {
  if (!l || !(Number(l.value) > 0)) return { word: 'none', detail: '' };
  const by = who(l.by), when = ago(l.at, now);
  const set = by ? `set by ${by}${when ? `, ${when}` : ''}` : '';
  switch (l.source) {
    case 'own': return { word: 'own', detail: set };
    case 'org': return { word: 'org', detail: set };
  }
  return { word: 'default', detail: l.set ? set : '' };
}

// settingFrom(limit, org) → where a scope's setting comes from: "xbin’s
// default", "set by bob, 2 h ago", or for an org that sets none what holds
// instead.
export function settingFrom(l, org = false, now = Date.now()) {
  if (!l || !(Number(l.value) > 0)) return org ? 'no limit here: the workspace’s holds' : '';
  if (l.source === 'default' && !l.set) return 'xbin’s default';
  return source(l, now).detail || 'set by a governor';
}

// applies(row) → the number that caps the person in the row's scope: an
// org's own limit, else (an org that sets none) the workspace's, which
// holds there too.
export function applies(row) {
  const v = Number(row?.limit?.value) || 0;
  if (v > 0) return v;
  return Number(row?.workspace?.value) || 0;
}

// atLimit(row) → whether a person can open no more in the scope.
export const atLimit = (row) => { const a = applies(row); return a > 0 && Number(row?.open) >= a; };

// use(n) → "3 open".
export const use = (n) => `${Number(n) || 0} open`;

// orgName(scope) → an org's name, else its id.
export const orgName = (s) => s?.name || s?.org || '';

// scopeTitle(scope) → the section's heading.
export const scopeTitle = (s) => (s?.scope === 'org' ? `On ${orgName(s)}’s tiles` : 'In the workspace');

// personName(row) → how a row's person is named: their id (the name
// beside it), "the root token", or "(account deleted)".
export function personName(row) {
  if (!row) return '';
  if (!row.user) return 'the root token';
  return row.user;
}

// totalWarning(workspace) → '' or the note when the limit for each person
// is above the total (allowed; the total holds first).
export function totalWarning(ws) {
  const per = Number(ws?.perPerson?.value) || 0, tot = Number(ws?.total?.value) || 0;
  if (!per || !tot || per <= tot) return '';
  return `The limit for each person (${per}) is above the total for everyone together (${tot}): the total holds first.`;
}

// ownWarning(row, workspace) → '' or the note when a person's own limit
// is above the total.
export function ownWarning(value, ws) {
  const tot = Number(ws?.total?.value) || 0;
  return tot && Number(value) > tot ? `above the total for everyone together (${tot}): the total holds first` : '';
}

// scopeBody(scope, field, value) → PUT /limits/sessions's body (value
// null: back to the default; an org's: none).
export function scopeBody(scope, field, value) {
  const b = { [field]: value ?? null };
  if (scope?.scope === 'org' && scope.org) b.org = scope.org;
  return b;
}

// personBody(scope, value) → PUT /limits/sessions/people/{user}'s body.
export function personBody(scope, value) {
  const b = { limit: value ?? null };
  if (scope?.scope === 'org' && scope.org) b.org = scope.org;
  return b;
}

// personPath(user) → the route of a person's own limit.
export const personPath = (user) => `/limits/sessions/people/${encodeURIComponent(user)}`;

// errorText(status, data): the server's words, or what a status means here.
export function errorText(status, data) {
  if (data && typeof data === 'object' && data.error) return String(data.error);
  if (status === 404) return 'this xbind has no session limits (it predates them)';
  if (status === 403) return 'you can’t change this limit';
  return status ? `error ${status}` : 'xbind can’t be reached';
}

// sessCall(fetcher, method, path, body) → {ok, status, data, error}: one
// call under /api/xbin, never a throw.
export async function sessCall(fetcher, method, path, body) {
  const f = fetcher ?? globalThis.fetch;
  try {
    const r = await f(`/api/xbin${path}`, body === undefined ? { method }
      : { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    const text = await r.text().catch(() => '');
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch { data = null; }
    return { ok: r.ok, status: r.status, data, error: r.ok ? '' : errorText(r.status, data) };
  } catch (e) {
    return { ok: false, status: 0, data: null, error: errorText(0, null) + (e?.message ? ` (${e.message})` : '') };
  }
}

// scopesOf(view) → the scopes to show, the workspace's first.
export function scopesOf(view) {
  const out = [];
  if (view?.workspace) out.push(view.workspace);
  for (const o of view?.orgs ?? []) out.push(o);
  return out;
}

// mineLines(mine) → the viewer's own lines: [{label, open, limit, from}].
export function mineLines(mine, now = Date.now()) {
  if (!mine) return [];
  const out = [{ key: 'you', label: 'Your sessions', open: Number(mine.open) || 0, limit: Number(mine.limit?.value) || 0,
    from: mine.limit?.source === 'own' ? 'your own limit' : 'the limit for each person', detail: source(mine.limit, now).detail }];
  for (const o of mine.orgs ?? []) {
    out.push({ key: `org:${o.org}`, label: `On ${o.name || o.org}’s tiles`, open: Number(o.open) || 0, limit: Number(o.limit?.value) || 0,
      from: o.limit?.source === 'own' ? 'your own limit there' : `${o.name || o.org}’s limit for each person`, detail: source(o.limit, now).detail });
  }
  if (mine.total) out.push({ key: 'total', label: 'Everyone together', open: Number(mine.total.open) || 0, limit: Number(mine.total.value) || 0, from: 'the workspace’s total', detail: '' });
  return out;
}

// refusalPath(cwd) → what a terminal asks after a refused start: what a new
// session on its tile meets (GET /limits/sessions/mine?tile=).
export const refusalPath = (cwd) => `/api/xbin/limits/sessions/mine?tile=${encodeURIComponent(String(cwd ?? ''))}`;

// refusalOf(mine) → the refusal's words when the answer says a new session
// would be refused, else ''.
export const refusalOf = (mine) => (mine && mine.tile && typeof mine.tile.refusal === 'string' ? mine.tile.refusal : '');
