/**
 * /vendor/tile-delete-words.js — the words and the pure logic of deleting a
 * tile (D351), shared by everything that draws it: the shell's Delete…
 * dialog and its Undo notice (/vendor/bx-tile-delete.js), the admin
 * console's Deleted tiles tab (/vendor/bx-tiles-deleted.js) and a person's
 * partitions page (Download my data). No DOM, no lit, no fetch of its own:
 * hack/tile-delete-words.test.mjs runs it under node.
 *
 * The routes (docs/protocol/tiles.md §Deleting a tile) are a person's own:
 * the shell and /xbin/partitions call them with the page's own session (a
 * raw fetch), the admin console through its frame (xbin.fetch: xbind lets
 * the console's frame stand in for the admin driving it). Each act checks
 * whether this xbind has its route (routeMissing): an older one answers a
 * plain 404 or 405, a route that doesn't offer one option 501 — the control
 * then says so in one line, never a bare error.
 */

const enc = encodeURIComponent;
export const routes = {
  preview: (tile) => `/api/xbin/tiles/delete-preview?tile=${enc(tile)}`,
  del: '/api/xbin/tiles/delete',
  list: '/api/xbin/tiles/deleted',
  one: (id) => `/api/xbin/tiles/deleted/${enc(id)}`,
  restore: (id) => `/api/xbin/tiles/deleted/${enc(id)}/restore`,
  wipe: (id) => `/api/xbin/tiles/deleted/${enc(id)}/wipe`,
  postpone: (id) => `/api/xbin/tiles/deleted/${enc(id)}/postpone`,
  archive: (id) => `/api/xbin/tiles/deleted/${enc(id)}/archive`,
  bindings: '/api/xbin/bindings',
  grants: '/api/xbin/grants',
};

// ---- answers ----

/**
 * routeMissing(status, body): this xbind has no such route (an older one) —
 * a 404 or 405 that isn't one of xbind's JSON refusals (those carry
 * `error`: "no such deleted tile" is an answer, not a missing route), or a
 * 501 (the route doesn't offer what was asked: a GPG recipient).
 */
export function routeMissing(status, body) {
  if (status === 501) return true;
  return (status === 404 || status === 405) && !(body && typeof body === 'object' && typeof body.error === 'string');
}

// what each act is called where it is missing
const ACTS = {
  delete: 'deleting tiles', list: 'a list of deleted tiles', restore: 'restoring a deleted tile',
  wipe: 'wiping a deleted tile at once', postpone: 'postponing a wipe', archive: 'recovery archives',
  mine: 'downloading your data from a deleted tile', gpg: 'encrypting a recovery archive to a GPG key',
};
/** missingWords(act): one line for a control whose route this xbind doesn't have. */
export const missingWords = (act) => `This xbind does not offer ${ACTS[act] ?? act} yet: update xbind.`;

/**
 * answer(r): a fetch Response read once → {ok, status, data, missing, error}:
 * data the JSON (null when it isn't), error the server's own words (or a
 * line naming the status), missing as routeMissing says.
 */
export async function answer(r) {
  let data = null;
  try { data = await r.json(); } catch { data = null; }
  const missing = !r.ok && routeMissing(r.status, data);
  const error = r.ok ? '' : (data && typeof data.error === 'string' && data.error) || `xbind answered ${r.status}`;
  return { ok: r.ok, status: r.status, data, missing, error };
}

// ---- time ----

const t = (at) => (at instanceof Date ? at.getTime() : typeof at === 'number' ? at : Date.parse(at ?? ''));
const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const pad = (n) => String(n).padStart(2, '0');
export const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/** dateWords(at): "Wed 23 Dec 2026", local time ('' for no time). */
export function dateWords(at) {
  const ms = t(at);
  if (!Number.isFinite(ms) || ms <= 0) return '';
  const d = new Date(ms);
  return `${DAYS[d.getDay()]} ${d.getDate()} ${MONTHS[d.getMonth()]} ${d.getFullYear()}`;
}
/** dateTimeWords(at): "Wed 23 Dec 2026, 14:05". */
export function dateTimeWords(at) {
  const day = dateWords(at);
  if (!day) return '';
  const d = new Date(t(at));
  return `${day}, ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
/** untilWords(at, now): "in 6 days", "in 5 hours", "in 12 minutes", "due now", "overdue by 2 days". */
export function untilWords(at, now = Date.now()) {
  const ms = t(at);
  if (!Number.isFinite(ms) || ms <= 0) return '';
  const m = Math.round((ms - t(now)) / 60000);
  const span = (x) => (x < 60 ? plural(x, 'minute') : x < 48 * 60 ? plural(Math.round(x / 60), 'hour') : plural(Math.round(x / 1440), 'day'));
  if (m >= 1) return `in ${span(m)}`;
  if (m > -1) return 'due now';
  return `overdue by ${span(-m)}`;
}
/** agoWords(at, now): "just now", "5 minutes ago", "3 hours ago", "2 days ago". */
export function agoWords(at, now = Date.now()) {
  const ms = t(at);
  if (!Number.isFinite(ms) || ms <= 0) return '';
  const m = Math.round((t(now) - ms) / 60000);
  if (m < 1) return 'just now';
  if (m < 60) return `${plural(m, 'minute')} ago`;
  if (m < 48 * 60) return `${plural(Math.round(m / 60), 'hour')} ago`;
  return `${plural(Math.round(m / 1440), 'day')} ago`;
}
/** soon(at, now): under a day away (or past) — the countdown's warn tint. */
export const soon = (at, now = Date.now()) => Number.isFinite(t(at)) && t(at) - t(now) < 24 * 3600e3;

// ---- who ----

/** byWords(by): who did it — a user id, "the root token", or "xbind". */
export const byWords = (by) => by?.user || (by?.owner ? 'the root token' : 'xbind');

// ---- the preview (GET /tiles/delete-preview) ----

// a binding's ref as the manifest wrote it: "apps/x#inst" or {ref, host?, zone?, listen?}
export function refOf(b) {
  const r = b?.ref;
  if (typeof r === 'string') return { ref: r };
  if (r && typeof r === 'object' && typeof r.ref === 'string') return { ref: r.ref, host: r.host || '', zone: r.zone || '', listen: r.listen || '' };
  return { ref: b?.provider ?? '' };
}
const route = (r) => r.host || r.zone || r.listen || '';

/**
 * bindingLine(b): one unbound binding by name — {consumer, slot, provider,
 * route, cap, mine}: `consumer`'s `slot` bound to `provider` (its ref with
 * an instance), the route (host, zone or listen) an exposed one carried.
 * A consumer "*" is the workspace's default for every tile.
 */
export function bindingLine(b) {
  const r = refOf(b);
  return { consumer: b?.consumer === '*' ? 'every tile (the workspace default)' : b?.consumer ?? '', slot: b?.slot ?? '',
    provider: r.ref || b?.provider || '', route: route(r), cap: b?.cap ?? '', mine: !!b?.mine, ...needOf(b) };
}
/** grantLine(g): {from, target, role, needsAdmin, why}. */
export const grantLine = (g) => ({ from: g?.from ?? '', target: g?.target ?? '', role: g?.role ?? '', ...needOf(g) });
// needOf(x): {needsAdmin, why} — a preview's or an offer's entry that only a workspace admin may put back
// for this person (xbind judges it with POST /bindings' and POST /grants' own checks; an older xbind says nothing)
const needOf = (x) => ({ needsAdmin: !!x?.needsAdmin, why: typeof x?.why === 'string' ? x.why : '' });

// what each of the preview's warnings means, in a sentence (a warning is "KEY: words")
const WARN = {
  ARCHIVER: 'It is the workspace’s archiver: every scheduled backup stops until another is bound.',
  PUBLIC: 'Its public hosts go offline.',
  IMPORTED: 'It follows a repository: its import goes with it, and comes back with a restore.',
};
export function warningOf(w) {
  const s = String(w ?? '');
  const at = s.indexOf(':');
  const key = at > 0 && s.slice(0, at) === s.slice(0, at).toUpperCase() ? s.slice(0, at) : '';
  const rest = key ? s.slice(at + 1).trim() : s;
  return { key, text: WARN[key] ?? (rest ? rest[0].toUpperCase() + rest.slice(1) + (/[.!]$/.test(rest) ? '' : '.') : '') };
}

// what the person can do about a refusal (the server's words say why)
export function refusalHint(refusal) {
  const s = String(refusal ?? '');
  if (/system component/.test(s)) return 'Switch it off instead: Admin, Disable.';
  if (/holds other tiles/.test(s)) return 'Delete or move the tiles inside it first.';
  if (/offloaded/.test(s)) return 'Restore it first (Admin, Enable), then delete it.';
  if (/under way|runs on it|runs —|is being/.test(s)) return 'Try again when that is done.';
  if (/another filesystem/.test(s)) return 'Ask a workspace admin: this version moves a tile’s stores by rename only.';
  if (/chrome|essential/.test(s)) return 'The shell and the admin console are how a workspace undoes things: they stay.';
  if (/storage name|tile-names/.test(s)) return 'Settle its name first: bx tile-names.';
  return '';
}

/**
 * previewModel(pv, {admin}) → what the Delete… dialog draws, in order:
 *   refusal, hint      why it can't be deleted (nothing else is shown then)
 *   stops              what stops now
 *   consumers, own, grants   every binding and grant unbound, both directions, by name
 *   held, wipeAt       what is held and until when (restorable in place)
 *   partitions         people's data in it, and that each downloads their own
 *   notHeld            what a delete never holds or wipes (stays where it is)
 *   notBack            what a restore doesn't bring back
 *   warnings           [{key, text}] (PEOPLE'S DATA and NO DATA OF ITS OWN fold into the lines above)
 *   needsAdmin         how many of the lines only a workspace admin may put back after a restore by this
 *                      person (each line's needsAdmin, why; NEEDS AN ADMIN, a warning, names them)
 *   wipeNow            the admin's second confirmation's words (admins only; null otherwise)
 */
export function previewModel(pv, { admin = false } = {}) {
  const tile = pv?.tile ?? '';
  if (pv?.refusal) return { tile, refusal: pv.refusal, hint: refusalHint(pv.refusal) };
  const deps = (pv.deployments ?? []).filter(Boolean);
  const stops = [deps.length > 1 ? `Its backend stops now, with every deployment (${deps.join(', ')}).` : 'Its backend stops now.',
    'Its terminal and agent sessions end, and no new one opens on it.'];
  if (pv.partitions) stops.push(`${plural(pv.partitions, 'person’s partition', 'people’s partitions')} stop.`);
  if (pv.jobs) stops.push(`${plural(pv.jobs, 'scheduled agent job')} ${pv.jobs === 1 ? 'is' : 'are'} switched off.`);
  if (pv.sandboxes) stops.push(`${plural(pv.sandboxes, 'tile sandbox', 'tile sandboxes')} ${pv.sandboxes === 1 ? 'is' : 'are'} parked.`);
  stops.push('It leaves every screen and listing, for everyone. The path is free at once: a new tile there starts empty.');
  const keys = pv.backupKeys ? `, ${plural(pv.backupKeys, 'backup key')}` : '';
  const held = `Its code, data, vault, history and deployment state${keys}: moved aside, never copied, and restorable in place until the wipe.`;
  const warns = (pv.warnings ?? []).map(warningOf).filter((w) => w.key !== 'PEOPLE\'S DATA' && w.text);
  const partitions = pv.partitions ? `${plural(pv.partitions, 'person has', 'people have')} data in it. It is held with the tile and never goes into an admin’s recovery archive: each of them can download their own from Your partitions until the wipe.` : '';
  const notBack = ['The terminal and agent sessions that end now.'];
  if (pv.partitions) notBack.push('People’s consents to it: a restore asks again.');
  return {
    tile, refusal: '', hint: '', stops,
    consumers: (pv.consumers ?? []).map(bindingLine), own: (pv.own ?? []).map(bindingLine), grants: (pv.grants ?? []).map(grantLine),
    people: pv.people ? plural(pv.people, 'person or org', 'people and orgs') + ' have access to it; their entries are held and come back with it.' : '',
    held, wipeAt: pv.wipesAt ?? '', partitions, notHeld: (pv.kept ?? []).filter(Boolean).map(sentence), notBack, warnings: warns,
    needsAdmin: [...(pv.consumers ?? []), ...(pv.own ?? []), ...(pv.grants ?? [])].filter((x) => x?.needsAdmin).length,
    wipeNow: admin ? wipeNowWords(pv) : null,
  };
}

// sentence(s): the server's line as a sentence (its first letter up, a full stop)
export const sentence = (s) => { const t = String(s ?? '').trim(); return t ? t[0].toUpperCase() + t.slice(1) + (/[.!?]$/.test(t) ? '' : '.') : ''; };

/** wipeNowWords(x): what wiping at once destroys, plainly (x: a preview, or a record with wipe/backupKeys/partitions). */
export function wipeNowWords(x = {}) {
  const keys = typeof x.backupKeys === 'number' ? x.backupKeys : (x.backupKeys ?? []).length;
  const people = typeof x.partitions === 'number' ? x.partitions : (x.partitions ?? []).length;
  const shred = x.wipe?.shred;
  const lines = [
    `Its encryption keys are destroyed: its encrypted data${keys ? ` and ${plural(keys, 'archived backup')}` : ' and its archived backups'} become unreadable.`,
    shred?.viable ? 'Its files are overwritten, then removed.'
      : `Its files are removed${shred?.why ? ` (not overwritten: ${shred.why})` : ''}.`,
  ];
  if (people) lines.push(`${plural(people, 'person’s', 'people’s')} partition data in it goes too.`);
  lines.push('No restore and no recovery archive afterwards. This cannot be undone.');
  return lines;
}

// ---- the delete (POST /tiles/delete) ----

/** typedOK(tile, typed): the path typed exactly (spaces around it forgiven). */
export const typedOK = (tile, typed) => !!tile && String(typed ?? '').trim() === tile;

/**
 * deleteBody(tile, typed, {wipeNow, typedWipe}) → the body, or null while
 * what was typed doesn't say the path (both times for wipe now).
 */
export function deleteBody(tile, typed, { wipeNow = false, typedWipe = '' } = {}) {
  if (!typedOK(tile, typed)) return null;
  if (!wipeNow) return { tile, confirm: tile };
  if (!typedOK(tile, typedWipe)) return null;
  return { tile, confirm: tile, wipe: 'now', confirmWipe: tile };
}

/** deletedLine(ans, now): the notice after a delete — {text, undo} (no Undo for a wipe asked at once). */
export function deletedLine(ans, now = Date.now()) {
  if (ans?.wipeNow) return { text: `${ans.tile} was deleted; its data is wiped now.`, undo: false };
  const on = dateWords(ans?.wipesAt), inN = untilWords(ans?.wipesAt, now);
  return { text: `${ans?.tile} was deleted. Its data is held until ${on}${inN ? ` (${inN})` : ''}, then wiped.`, undo: true };
}

// ---- the restore's offer: the re-apply checklist ----

/**
 * offerRows(offer) → the checklist a restore shows: [{key, kind:
 * binding|grant, line, url, body, checked: true}] for what the restorer
 * may re-apply, every one PRESELECTED (least manual interaction: one click
 * re-applies all, each one still their own act under the route's checks),
 * bindings first; then {kind: admin, text} rows, told, never ticked, never
 * applied — what only a workspace admin puts back (a default visibility, a
 * chrome approval), and each entry xbind's offer says this person may not
 * re-apply (may: false; nx-fix-b B1), which also carries {of: binding|grant,
 * line, why, needsAdmin} (needsAdmin: a workspace admin may; otherwise no
 * one may as things stand, and why says so). An offer from an xbind before
 * the verdict carries no may: every entry is offered as before.
 * A binding re-applies with add: true — it joins whatever the slot holds
 * now, never replaces it.
 */
export function offerRows(offer) {
  const rows = [], held = [], seen = new Set();
  const apart = (of, key, line, x) => held.push({ key: `a:${key}`, kind: 'admin', of, line, why: line.why, needsAdmin: line.needsAdmin,
    text: heldWords(of, line), checked: false });
  for (const b of offer?.bindings ?? []) {
    const r = refOf(b);
    const body = { component: b.consumer, slot: b.slot, provider: r.ref || b.provider, add: true };
    if (r.host) body.host = r.host;
    if (r.zone) body.zone = r.zone;
    if (r.listen) body.listen = r.listen;
    const key = `b:${body.component}\n${body.slot}\n${body.provider}\n${route(r)}`;
    if (seen.has(key) || !body.component || !body.slot || !body.provider) continue;
    seen.add(key);
    if (b.may === false) apart('binding', key, bindingLine(b));
    else rows.push({ key, kind: 'binding', line: bindingLine(b), url: routes.bindings, body, checked: true });
  }
  for (const g of offer?.grants ?? []) {
    const body = { from: g.from, target: g.target, role: g.role };
    const key = `g:${body.from}\n${body.target}\n${body.role}`;
    if (seen.has(key) || !body.from || !body.target || !body.role) continue;
    seen.add(key);
    if (g.may === false) apart('grant', key, grantLine(g));
    else rows.push({ key, kind: 'grant', line: grantLine(g), url: routes.grants, body, checked: true });
  }
  for (const text of offer?.admin ?? []) if (text) held.push({ key: `a:${text}`, kind: 'admin', text, checked: false });
  return [...rows, ...held];
}

/**
 * heldWords(of, line): an entry the restorer may not re-apply, in one line
 * (what a shell from before the verdict shows after "Only a workspace admin
 * puts this back:" — its Undo draws admin rows by their text).
 */
export function heldWords(of, line) {
  const what = of === 'grant' ? `${line.from} may use ${line.target} (${line.role})`
    : `${line.consumer} ${line.slot} bound to ${line.provider}${line.route ? ` (${line.route})` : ''}`;
  if (line.needsAdmin) return line.why ? `${what}: ${line.why}` : what;
  return `${what}: no one can re-apply it as things stand${line.why ? ` (${line.why})` : ''}`;
}

/**
 * reapply(rows, post) → [{key, ok, error}] for each checked binding or
 * grant, one after another (bindings first), through post(url, body) → a
 * fetch Response; an answer's own words say why one couldn't be.
 */
export async function reapply(rows, post) {
  const out = [];
  for (const r of rows) {
    if (!r.checked || (r.kind !== 'binding' && r.kind !== 'grant')) continue;
    try {
      const a = await answer(await post(r.url, r.body));
      out.push({ key: r.key, ok: a.ok, error: a.ok ? '' : a.error });
    } catch (e) {
      out.push({ key: r.key, ok: false, error: String(e?.message ?? e ?? 'offline') });
    }
  }
  return out;
}

/** reapplySummary(rows, results) → "2 bindings and 1 grant re-applied", with what couldn't be. */
export function reapplySummary(rows, results) {
  const kind = new Map(rows.map((r) => [r.key, r.kind]));
  const ok = results.filter((r) => r.ok), bad = results.filter((r) => !r.ok);
  const n = (k) => ok.filter((r) => kind.get(r.key) === k).length;
  const parts = [];
  if (n('binding')) parts.push(plural(n('binding'), 'binding'));
  if (n('grant')) parts.push(plural(n('grant'), 'grant'));
  let s = parts.length ? `${parts.join(' and ')} re-applied` : results.length ? 'nothing re-applied' : 'nothing to re-apply';
  if (bad.length) s += `; ${plural(bad.length, 'row')} couldn’t be`;
  return s;
}

/** restoredLine(ans): "apps/x is back where it was (disabled)." */
export function restoredLine(ans) {
  const st = ans?.lifecycle && ans.lifecycle !== 'enabled' ? ` (${ans.lifecycle}, as it was)` : '';
  return `${ans?.tile} is back where it was${st}.`;
}

// ---- a record (GET /tiles/deleted) ----

/**
 * recordView(rec, now, {admin}) → how a Deleted tiles row reads:
 *   {state, word, tone: ''|warn|danger, working, detail, wipeAt, acts:
 *   {restore, archive, mine, postpone, wipe}}
 * The acts are what xbind allows the viewer (docs/protocol/tiles.md and
 * tile-wipe.md): restore, a workspace admin or a recorded manager (never a
 * record shown only for the viewer's own data in it, mine: true); archive,
 * the whole tile's, where the record says it is available to them; mine,
 * their own partition data in it; postpone and wipe, a workspace admin's
 * (admin: true, the admin console's tab; /xbin/deleted says who views).
 * With the wipe (D352) a record carries wipe {at, overdueSince?, state:
 * scheduled|grace|wiping|failed, error?, shred}; without it (an xbind from
 * before the wipe) it is held until wipesAt, and nothing wipes it yet.
 */
export function recordView(rec, now = Date.now(), { admin = true } = {}) {
  const w = rec?.wipe ?? null;
  const at = w?.at || rec?.wipesAt || '';
  const base = { wipeAt: at, working: false, tone: '', detail: '' };
  const held = rec?.state === 'deleted';
  let v;
  switch (rec?.state) {
    case 'deleting': v = { state: 'deleting', word: 'deleting', working: true, detail: 'the delete is under way' }; break;
    case 'restoring': v = { state: 'restoring', word: 'restoring', working: true, detail: 'a restore is under way' }; break;
    case 'failed': v = { state: 'failed', word: 'failed', tone: 'danger', detail: rec.error || 'a rollback could not put everything back' }; break;
    default:
      if (!w) v = { state: 'held', word: 'held', detail: 'held until its wipe' };
      else if (w.state === 'wiping') v = { state: 'wiping', word: 'wiping', working: true, detail: 'its keys are destroyed first, then its files removed' };
      else if (w.state === 'failed') v = { state: 'wipe-failed', word: 'wipe failed', tone: 'danger', detail: w.error || 'the wipe failed' };
      else if (w.state === 'grace') v = { state: 'grace', word: 'waiting 24 hours', tone: 'warn', detail: `its wipe was overdue when xbind started${w.overdueSince ? ` (since ${dateTimeWords(w.overdueSince)})` : ''}: it waits 24 hours, until ${dateTimeWords(at)}` };
      else v = { state: 'scheduled', word: 'scheduled', detail: 'its wipe is scheduled' };
  }
  v = { ...base, ...v };
  if (!v.tone && held && at && soon(at, now)) v.tone = 'warn';
  const live = held && v.state !== 'wiping';
  v.acts = {
    restore: live && rec?.mine !== true,
    archive: live && rec?.mine !== true && (admin ? rec?.archive?.available !== false : rec?.archive?.available === true),
    mine: live && rec?.archive?.mine === true,
    postpone: live && admin, // (an xbind without the route says so when asked)
    wipe: live && admin,
  };
  if (rec?.restoreError) v.detail = `${v.detail}; the last restore was refused: ${rec.restoreError}`;
  return v;
}

/** gpgOffered(rec): the record says its archive route encrypts to a GPG key (otherwise the sheet offers a password only). */
export const gpgOffered = (rec) => rec?.archive?.recipient === true || rec?.archive?.gpg === true;

// ---- postpone ----

/** postponeDays(v): 1..30 whole days, or 0 when v isn't one. */
export function postponeDays(v) {
  const n = Number(String(v ?? '').trim());
  return Number.isInteger(n) && n >= 1 && n <= 30 ? n : 0;
}
/** postponedTo(at, days): the wipe's new time, days later than at (or now when at is past). */
export function postponedTo(at, days, now = Date.now()) {
  const from = Math.max(t(at) || 0, t(now));
  return new Date(from + days * 86400e3).toISOString();
}

// ---- the recovery archive's password ----

/**
 * PW_ALPHABET: 32 symbols with nothing to misread (Crockford's base32:
 * no i, l, o or u), so a byte's low five bits pick one with no bias (256 is
 * a multiple of 32). A password is PW_GROUPS groups of PW_GROUP, joined by
 * "-": 30 symbols, 150 bits.
 */
export const PW_ALPHABET = '0123456789abcdefghjkmnpqrstvwxyz';
export const PW_GROUP = 5;
export const PW_GROUPS = 6;
export const passwordBits = (n = PW_GROUP * PW_GROUPS, size = PW_ALPHABET.length) => Math.floor(n * Math.log2(size));

/** genPassword(random): random(n) → n random bytes (crypto.getRandomValues by default). */
export function genPassword(random = (n) => globalThis.crypto.getRandomValues(new Uint8Array(n))) {
  const n = PW_GROUP * PW_GROUPS;
  const bytes = random(n);
  if (!bytes || bytes.length < n) throw new Error('no randomness');
  let s = '';
  for (let i = 0; i < n; i++) {
    if (i && i % PW_GROUP === 0) s += '-';
    s += PW_ALPHABET[bytes[i] & 31];
  }
  return s;
}

/**
 * archiveBody({password, recipient, mine}) → POST …/archive's body: only
 * what was given. The password travels in the body alone — never a URL.
 */
export function archiveBody({ password = '', recipient = '', mine = false } = {}) {
  const b = {};
  if (password) b.password = password;
  if (recipient && recipient.trim()) b.recipient = recipient.trim();
  if (mine) b.part = 'mine';
  return b;
}

/** looksArmored(key): an armored OpenPGP public key block. */
export const looksArmored = (k) => /-----BEGIN PGP PUBLIC KEY BLOCK-----[\s\S]+-----END PGP PUBLIC KEY BLOCK-----/.test(String(k ?? ''));
