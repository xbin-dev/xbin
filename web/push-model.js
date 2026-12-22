// web/push-model.js (/vendor/push-model.js) — phone notifications'
// diagnostics in a page (D393): what GET /push/status, GET /push/config,
// POST /push/test and a row's `push` trail say (D391,
// docs/protocol/devices.md §Push notifications), made into what the views
// draw: the devices page's Phone notifications section (push-diag.js), the
// inbox row's fact (bx-inbox.js), the inbox preferences' row (inbox-prefs.js)
// and the settings window's mark on Notifications (settings-sections.js,
// D396). Every sentence a person reads is xbind's `words`, kept
// verbatim; the few labels here are short and plain. Pure — no DOM, one
// import as pure (inbox-model.js: sources and times) — so
// hack/push-model.test.mjs runs it under node (`make js-test`).

import { ago, when, sourceTitle } from './inbox-model.js'; // (pure, as this module is: node runs both)

export { ago, when };

// The codes an inbox row wears a fact for (D393): something went wrong that
// the person did not choose and would not expect. Never off or no-device
// (every row would carry it: the preferences' row says it, D396), muted,
// quiet or kinds (the person's own choice), nor an alert taken back (the
// normal course: the log shows it). The one closed list here: every other
// word is xbind's, and a code xbind adds later is shown as its words say.
export const BADGE = ['stale', 'budget', 'queue', 'relay', 'apple', 'gone', 'restart'];

const str = (v, n = 600) => (typeof v === 'string' ? v.slice(0, n) : '');
const num = (v) => (Number.isFinite(Number(v)) ? Number(v) : 0);
const list = (v) => (Array.isArray(v) ? v : []);

// ---- a notification's trail ----

/** cleanTrail(t): a trail as xbind sent it, strings where strings belong — null when there is none (any state xbind names is kept). */
export function cleanTrail(t) {
  if (!t || typeof t !== 'object' || typeof t.state !== 'string' || !t.state) return null;
  const c = t.cleared && typeof t.cleared === 'object' ? { at: num(t.cleared.at), via: str(t.cleared.via, 128), words: str(t.cleared.words) } : null;
  return { state: t.state, why: str(t.why, 32), words: str(t.words), devices: num(t.devices), delivered: num(t.delivered), at: num(t.at), cleared: c };
}

/** clearedWords(trail): what xbind says of an alert taken back from the phones (its own words, else the plain fact). */
export function clearedWords(trail) {
  const t = cleanTrail(trail);
  if (!t || !t.cleared) return '';
  return t.cleared.words || 'Taken back from your phone.';
}

/**
 * trailMarks(trail) → [{kind, text, words}]: the fact an inbox row wears
 * about its push, only for a code of BADGE — `none` "not sent to a phone",
 * `failed` "not delivered" — with xbind's sentence as its title. Nothing
 * for any other code, a pushed or pending trail, a cleared one, or none.
 */
export function trailMarks(trail) {
  const t = cleanTrail(trail);
  if (!t || !BADGE.includes(t.why) || (t.state !== 'none' && t.state !== 'failed')) return [];
  return [{ kind: t.state, text: t.state === 'failed' ? 'not delivered' : 'not sent to a phone', words: t.words }];
}

/**
 * pushNeedsYou(status) → true when GET /push/status says the person can mend
 * what keeps every phone silent here and a phone waits for it (D396): push is
 * off, they may turn it on (admin: false where the environment sets the
 * relay), and at least one phone of theirs is registered.
 */
export function pushNeedsYou(st) {
  return !!st && typeof st === 'object' && st.enabled === false && st.admin === true && list(st.devices).length > 0;
}

// ---- phones ----

/** names(devices): GET /devices's devices (the person's own sign-in devices) as id → name. */
export function names(devices) {
  const m = new Map();
  for (const d of list(devices)) if (d && typeof d.id === 'string' && d.id && typeof d.name === 'string' && d.name) m.set(d.id, d.name.slice(0, 120));
  return m;
}

/** phoneName(deviceId, devices): the name of a sign-in device with that id, else '' (a registration a browser or an app before enrolling made). */
export const phoneName = (id, devices) => (devices instanceof Map ? devices : names(devices)).get(id) || '';

const kindsWords = (k) => (list(k).length ? list(k).filter((x) => typeof x === 'string').join(', ') : 'all');

/**
 * phonesOf(status, devices) → [{deviceId, name, kinds, lastTry, lastResult,
 * lastWords, sent, failed, stale, ok}]: the person's registrations as GET
 * /push/status lists them (deviceView), each named from their sign-in
 * devices where its id is one. ok: its last result was a delivery (true),
 * a refusal (false), or there was none yet (null).
 */
export function phonesOf(status, devices) {
  const n = names(devices);
  return list(status && status.devices).filter((d) => d && typeof d.deviceId === 'string' && d.deviceId).map((d) => {
    const lastResult = str(d.lastResult, 32);
    return {
      deviceId: d.deviceId.slice(0, 200), name: n.get(d.deviceId) || '', kinds: kindsWords(d.kinds),
      lastTry: num(d.lastTry) || num(d.lastSent), lastResult, lastWords: str(d.lastWords), sent: num(d.sent), failed: num(d.failed),
      stale: !!d.needsNewHandle, ok: lastResult ? lastResult === 'ok' : null,
    };
  });
}

// ---- the person's log ----

/**
 * logOf(status, {titleOf, devices}) → [{id, row, at, from, source, kind,
 * state, words, cleared, others}]: the log GET /push/status answers (newest
 * first, as xbind keeps it): when, from — a tile's name, "xbin", "Your
 * workspace agent" — and xbind's words; cleared: the words of an alert
 * taken back since ('' none); others: the phones it did not reach, each
 * with its own words, when it was handed to more than one.
 */
export function logOf(status, { titleOf, devices } = {}) {
  const n = names(devices);
  return list(status && status.log).filter((e) => e && typeof e === 'object').map((e, i) => {
    const t = cleanTrail(e.push);
    const per = list(e.devices).filter((d) => d && typeof d.deviceId === 'string');
    const others = per.length > 1 ? per.filter((d) => d.result && d.result !== 'ok')
      .map((d) => ({ deviceId: d.deviceId, name: n.get(d.deviceId) || '', words: str(d.words) })) : [];
    const source = str(e.source, 512);
    return {
      id: str(e.id, 128) || `#${i}`, row: str(e.row, 128), at: num(e.at), source, from: sourceTitle(source, titleOf), kind: str(e.kind, 64),
      state: t ? t.state : '', words: t ? t.words : '', cleared: clearedWords(t), others,
    };
  });
}

/** tilesOf(status): the tile sources the log names (for their titles). */
export const tilesOf = (status) => [...new Set(list(status && status.log).map((e) => e && str(e.source, 512)).filter((s) => s && s.includes('/')))];

// ---- the status ----

/** statusOf(answer) → {enabled, why, words, admin, workspace} of GET /push/status, or null (no answer). */
export function statusOf(a) {
  if (!a || typeof a !== 'object') return null;
  return { enabled: !!a.enabled, why: str(a.why, 32), words: str(a.words), admin: !!a.admin, workspace: str(a.workspace, 128) };
}

// ---- a test notification ----

/**
 * testOf(status, body, devices, pushStatus) → {ok, refused, code, words,
 * results}: POST /push/test's answer — 202: each registration's answer
 * ({deviceId, name, result, words, ok, waiting}: waiting — no answer yet
 * within the test's bound) and xbind's sentence; ok when at least one
 * phone accepted it. 409: refused (push off, no phone, every phone stale)
 * with its code: xbind's status sentence (GET /push/status, pushStatus)
 * when its why is that code, else the refusal's error. Anything else: its
 * error.
 */
export function testOf(status, body, devices, st) {
  const b = body && typeof body === 'object' ? body : {};
  if (status === 202 || status === 200) {
    const n = names(devices);
    const results = list(b.results).filter((r) => r && typeof r.deviceId === 'string').map((r) => ({
      deviceId: r.deviceId, name: n.get(r.deviceId) || '', result: str(r.result, 32), words: str(r.words), ok: r.result === 'ok', waiting: r.result === 'pending',
    }));
    return { ok: results.some((r) => r.ok), refused: false, code: '', words: str(b.words), results };
  }
  const code = str(b.code, 32);
  const same = status === 409 && code && st && typeof st === 'object' && st.why === code && str(st.words);
  return { ok: false, refused: status === 409, code, words: same || str(b.words) || str(b.error) || `error ${status}`, results: [] };
}

// ---- the admin's view (GET /push/config) ----

/** relayHost(url): a relay URL's host (and port), for a line; '' for none. */
export function relayHost(url) {
  const u = str(url, 2048);
  if (!u) return '';
  try { return new globalThis.URL(u).host; } catch { return u.replace(/^[a-z]+:\/\//i, '').split('/')[0]; }
}

/**
 * adminOf(config, devices) → {enabled, env, relay, host, keyChecked,
 * keyError, stats, since, errors, stale, registrations} of GET
 * /push/config: env — the environment configures the relay (no button
 * turns it on or off); host — the relay in force, else the one Turn on
 * uses; errors — the last ones, newest first ({at, user, deviceId, name,
 * code, words}).
 */
export function adminOf(c, devices) {
  if (!c || typeof c !== 'object') return null;
  const n = names(devices);
  const s = c.stats && typeof c.stats === 'object' ? c.stats : {};
  const relay = str(c.relay, 2048) || str(c.defaultRelay, 2048);
  return {
    enabled: !!c.enabled, env: c.source === 'env', relay, host: relayHost(relay), keyChecked: num(c.keyChecked), keyError: str(c.keyError),
    stats: { sent: num(s.sent), failed: num(s.failed), retried: num(s.retried), dropped: num(s.dropped), limited: num(s.limited), queued: num(s.queued) },
    since: num(s.since), registrations: num(c.devices), stale: num(c.staleDevices),
    errors: list(c.errors).filter((e) => e && typeof e === 'object').map((e) => ({
      at: num(e.at), user: str(e.user, 128), deviceId: str(e.deviceId, 200), name: n.get(e.deviceId) || '', code: str(e.code, 32), words: str(e.words),
    })).sort((a, b) => b.at - a.at),
  };
}

/** countFacts(admin) → [{key, text}]: the relay's counts in few words — sent and failed always, the rest when not 0. */
export function countFacts(a) {
  if (!a) return [];
  const s = a.stats, out = [{ key: 'sent', text: `${s.sent} sent` }, { key: 'failed', text: `${s.failed} failed` }];
  if (s.limited) out.push({ key: 'limited', text: `${s.limited} held back` });
  if (s.dropped) out.push({ key: 'dropped', text: `${s.dropped} dropped` });
  if (s.retried) out.push({ key: 'retried', text: `${s.retried} retried` });
  if (s.queued) out.push({ key: 'queued', text: `${s.queued} queued` });
  return out;
}

/** agoWords(at, now): an age as a phrase — "just now", "3h ago", "on Dec 3". */
export function agoWords(at, now = Date.now() / 1000) {
  const v = ago(at, now);
  if (!v) return '';
  if (v === 'now') return 'just now';
  return /^\d+[mhd]$/.test(v) ? `${v} ago` : `on ${v}`;
}

/** sinceWords(at, now): when counting began, in few characters — "since 07:30" today, else "since Dec 20" (local time). */
export function sinceWords(at, now = Date.now() / 1000) {
  if (!num(at)) return '';
  const d = new Date(num(at) * 1000), n = new Date(num(now) * 1000);
  if (d.toDateString() === n.toDateString()) return `since ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  const v = ago(at, now);
  return /^\d+[mhd]$/.test(v) ? `since ${['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'][d.getMonth()]} ${d.getDate()}` : `since ${v}`;
}

/** keyFact(admin, now) → {ok, text, title}: the relay key's last check — its error (xbind's words), or when it was found good. */
export function keyFact(a, now = Date.now() / 1000) {
  if (!a || (!a.keyChecked && !a.keyError)) return null;
  if (a.keyError) return { ok: false, text: a.keyError, title: a.keyChecked ? `checked ${when(a.keyChecked)}` : '' };
  return { ok: true, text: `key checked ${agoWords(a.keyChecked, now)}`, title: when(a.keyChecked) };
}
