// web/import-model.js — the words of imported tiles (D290): a tile whose code
// is a git repository's, or a folder of one, kept up to date by xbind
// (docs/protocol/imports.md). Pure functions from what the imports API
// answers to what people read — the Source section of a tile's Deploy panel,
// its status bar chip, the read-only line above an imported tile's code, the
// create dialog's Import from git card, the admin console's table — and the
// look-up the create dialog runs as a person types. No DOM; nothing fetched
// here: hack/import-model.test.mjs runs it under node (`make js-test`).
//
// The inputs, as spec'd (an older xbind answers 404 and none of this shows):
//   an item of GET /api/xbin/imports — {tile, import, state, effective,
//     next?, can}: `import` the record's field ({spec, url, folder, follow,
//     policy, current, hold?, seeded?}), `state` what the checker last saw
//     ({seen[], failed?, review?, check?}), `effective` the policy in force
//     ({mode, wait, every}), `next` the version that would install
//     ({commit, tag?, installsAt?}), `can` what this viewer may do
//     ({check, update, settings}: booleans, or {ok, why});
//   GET /api/xbin/imports/resolve's answer, for the create dialog;
//   a /components row's `import` ({spec, version, update?, held?}).
//
// The words follow spec §1: imported tile, source, follows, version, update,
// check, wait, held, editable deployment. A version reads as its tag when it
// has one, else the 7-digit commit, always as a mono part. Facts are parts
// of their own, never joined by a middle dot. Times are relative ("3 hours
// ago", "in 19 hours") with the exact time kept for a title.

// ---- small facts ----

export const short = (c) => String(c || '').slice(0, 7);
// versionText(v): a version as people read it — its tag, else the 7-digit commit
export const versionText = (v) => (v?.tag ? String(v.tag) : short(v?.commit));
const may = (c) => c === true || c?.ok === true;
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;
const ms = (at) => { const t = typeof at === 'number' ? at : Date.parse(at); return Number.isFinite(t) ? t : NaN; };

// who(by): "user:ana" → "ana"; "xbind" stays; "owner" → "the owner"
export function who(by) {
  if (!by) return '';
  if (by === 'owner') return 'the owner';
  return String(by).replace(/^(user|org):/, '');
}

// ago(at, now): "just now", "5 minutes ago", "3 hours ago", "2 days ago"
export function ago(at, now = Date.now()) {
  const t = ms(at);
  if (!Number.isFinite(t)) return '';
  const s = Math.max(0, Math.floor((now - t) / 1000));
  if (s < 60) return 'just now';
  const m = Math.floor(s / 60);
  if (m < 60) return `${plural(m, 'minute', 'minutes')} ago`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${plural(h, 'hour', 'hours')} ago`;
  return `${plural(Math.floor(h / 24), 'day', 'days')} ago`;
}

// inTime(at, now): "in 19 hours", "in 5 minutes", "in 3 days"; a time past
// or under a minute away is "in a moment"
export function inTime(at, now = Date.now()) {
  const t = ms(at);
  if (!Number.isFinite(t)) return '';
  const m = Math.round((t - now) / 60000);
  if (m < 1) return 'in a moment';
  if (m < 60) return `in ${plural(m, 'minute', 'minutes')}`;
  const h = Math.round(m / 60);
  if (h < 24) return `in ${plural(h, 'hour', 'hours')}`;
  return `in ${plural(Math.round(h / 24), 'day', 'days')}`;
}

const pad = (n) => String(n).padStart(2, '0');
// clock(at): "02:40", local time
export const clock = (at) => { const d = new Date(ms(at)); return Number.isFinite(d.getTime()) ? `${pad(d.getHours())}:${pad(d.getMinutes())}` : ''; };
const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
// dayMonth(at, now): "4 December" (with the year when it isn't this year's)
export function dayMonth(at, now = Date.now()) {
  const d = new Date(ms(at));
  if (!Number.isFinite(d.getTime())) return '';
  const y = new Date(now).getFullYear() === d.getFullYear() ? '' : ` ${d.getFullYear()}`;
  return `${d.getDate()} ${MONTHS[d.getMonth()]}${y}`;
}
// exact(at): the title of a relative time — "2026-12-07 09:30", local time
export function exact(at) {
  const d = new Date(ms(at));
  if (!Number.isFinite(d.getTime())) return '';
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
// clause(text): a server's sentence as the end of one of ours — no closing
// period, its first letter lowered unless the word is an acronym
export function clause(text) {
  const t = String(text || '').trim().replace(/[.\s]+$/, '');
  return /^[A-Z][a-z]/.test(t) ? t[0].toLowerCase() + t.slice(1) : t;
}

// hours(d): a Go duration ("0s", "24h", "72h0m0s", "1h30m") in hours; NaN when unreadable
export function hours(d) {
  const s = String(d ?? '').trim();
  if (!s) return NaN;
  if (s === '0') return 0;
  const re = /(\d+(?:\.\d+)?)(h|ms|m|s)/g;
  let h = 0, m, seen = 0;
  while ((m = re.exec(s))) {
    seen += m[0].length;
    h += Number(m[1]) / { h: 1, m: 60, s: 3600, ms: 3600000 }[m[2]];
  }
  return seen === s.length ? h : NaN;
}
// span(d): a duration in words — "none" for 0, "one day", "3 days", "12 hours", "30 minutes"
export function span(d) {
  const h = typeof d === 'number' ? d : hours(d);
  if (!Number.isFinite(h)) return String(d ?? '');
  if (h <= 0) return 'none';
  if (h % 24 === 0) return h === 24 ? 'one day' : `${h / 24} days`;
  if (h >= 1 && Number.isInteger(h)) return plural(h, 'hour', 'hours');
  return plural(Math.round(h * 60), 'minute', 'minutes');
}

// ---- the source ----

const KNOWN_HOSTS = new Set(['github.com', 'gitlab.com', 'codeberg.org', 'bitbucket.org']);
// repoText(rec): the repository without the folder — "github.com/acme/tiles"
export function repoText(rec) {
  const spec = String(rec?.spec || ''), folder = String(rec?.folder || '');
  if (folder && spec.endsWith(`//${folder}`)) return spec.slice(0, -folder.length - 2);
  if (folder && spec.endsWith(`/${folder}`) && !spec.includes('://')) return spec.slice(0, -folder.length - 1);
  if (!folder && spec && !spec.includes('//')) return spec;
  return String(rec?.url || spec).replace(/^[a-z+]+:\/\//, '').replace(/^[^@/]+@/, '').replace(':', '/').replace(/\.git$/, '');
}
// a repository that moved (D297): its words are web/import-moved.js's
import { movedOf, movedBox, movedFromParts, movedChip, movedSaid, MOVED } from './import-moved.js';
export * from './import-moved.js';
// repoLink(rec): the repository's web page where there is one — an https
// address, or an ssh one of a host whose pages are known; else ''
export function repoLink(rec) {
  const url = String(rec?.url || '');
  if (/^https:\/\/[^\s@]+$/.test(url)) return url.replace(/\.git$/, '');
  const m = /^(?:ssh:\/\/)?[^@/\s]+@([^:/\s]+)[:/](.+?)(?:\.git)?$/.exec(url);
  if (m && KNOWN_HOSTS.has(m[1])) return `https://${m[1]}/${m[2]}`;
  return '';
}

// followParts(follow, opts): what an import follows — "branch main",
// "version tags", "only v1.2.0 (pinned)"; opts.newest adds "(newest v1.3.0)".
// A tags follow's prefix (follow.name, "calendar-") shows as the tags' form,
// "version tags calendar-v…", from a tag of theirs (opts.newest, opts.sample)
export function followParts(f, opts = {}) {
  if (f?.kind === 'tags') {
    const form = tagsForm(f.name, opts.newest || opts.sample);
    return [...(form ? ['version tags ', { mono: form }] : ['version tags']), ...(opts.newest ? [' (newest ', { mono: opts.newest }, ')'] : [])];
  }
  if (f?.kind === 'pin') return ['only ', { mono: pinText(f.name) }, ' (pinned)'];
  return ['branch ', { mono: f?.name || 'main' }];
}
// tagsForm(prefix, tag): "calendar-v…" for the prefix calendar- whose tags
// read calendar-v1.2.0, "calendar@…" for calendar@1.2.0; '' without a prefix
export function tagsForm(prefix, tag) {
  const p = String(prefix || '');
  if (!p) return '';
  const rest = String(tag || '').startsWith(p) ? String(tag).slice(p.length) : 'v';
  return `${p}${/^v/i.test(rest) ? rest[0] : ''}…`;
}
const isHex = (s) => /^[0-9a-f]{7,40}$/i.test(String(s || ''));
const pinText = (name) => (isHex(name) && String(name).length > 12 ? short(name) : String(name || ''));
const VERSION_TAG = /^(?:.*\/)?v?\d+(?:\.\d+){0,2}$/;

// plain(parts): the words of a parts list, for tests, titles and aria labels
export const plain = (parts) => (Array.isArray(parts) ? parts.map((p) => (typeof p === 'string' ? p : p?.mono ?? p?.text ?? '')).join('') : String(parts ?? ''));

// ---- policy words ----

// DEFAULT_WAIT: xbind's own wait, where neither the tile nor the workspace
// sets one (D294): a version installs a day after xbind first saw it — time
// to notice a bad release. An import's first version never waits.
export const DEFAULT_WAIT = '24h';
// The words below say a wait only as xbind gave it: none is said for a
// wait that is missing or unreadable (an older xbind's answer), rather than
// guessing "at once".

// updatesSentence(eff): how updates install, as the Source section says it
export function updatesSentence(eff) {
  if (eff?.mode === 'notify') return 'A tile manager is told and installs them.';
  const h = hours(eff?.wait);
  if (h === 0) return 'Install by themselves when the repository changes.';
  if (!(h > 0)) return 'Install by themselves.';
  return `Install by themselves, ${span(h)} after a version is first seen.`;
}
// defaultWords(defaults): the workspace's setting, lower case, for the form's first choice
export function defaultWords(d) {
  if (d?.mode === 'notify') return 'tile managers are told and install them';
  const h = hours(d?.wait);
  return h > 0 ? `install by themselves, ${span(h)} after a version is first seen` : h === 0 ? 'install by themselves, no wait' : 'install by themselves';
}
// createSentence(defaults, follow): the create dialog's line about updates
// (the version it imports now installs at once, whatever the wait)
export function createSentence(d, follow) {
  const tail = ' Change this in the tile\'s Deploy panel.';
  if (follow?.kind === 'pin') return `It is pinned to ${pinText(follow.name)}: it doesn't update.${tail}`;
  if (!d) return 'How it updates is set in the tile\'s Deploy panel.';
  if (d.mode === 'notify') return `You are told about updates and install them yourself.${tail}`;
  const h = hours(d.wait);
  return h > 0 ? `Updates install by themselves, ${span(h)} after a version is first seen.${tail}`
    : h === 0 ? `Updates install by themselves when the repository changes.${tail}` : `Updates install by themselves.${tail}`;
}

// the waits a person picks from, and the check periods an admin picks from
export const WAITS = [['0s', 'none'], ['24h', '1 day'], ['72h', '3 days'], ['168h', '7 days']];
export const EVERY = [['6h', '6 hours'], ['12h', '12 hours'], ['24h', 'day'], ['72h', '3 days'], ['168h', 'week']];
// choices(list, value): the options of a select over `list`, with an
// unlisted value of the server's added in words, selected
export function choices(list, value) {
  const h = hours(value), at = list.findIndex(([v]) => hours(v) === h);
  const out = list.map(([v, label], i) => ({ value: v, label, selected: i === at }));
  if (at < 0 && value) out.push({ value: String(value), label: span(value), selected: true });
  if (!out.some((o) => o.selected) && out.length) out[0].selected = true;
  return out;
}

// policyForm(item, defaults): the Updates form — {choice: 'default'|'auto'|'notify', wait, options, waits}
export function policyForm(item, defaults) {
  const p = item?.import?.policy || {}, d = defaults || item?.effective || {};
  const choice = !p.mode ? 'default' : p.mode === 'notify' ? 'notify' : 'auto';
  // a tile's own wait, else the workspace's as the place to start from, else xbind's
  const wait = p.mode === 'auto' && p.wait ? p.wait : Number.isFinite(hours(d.wait)) ? String(d.wait) : DEFAULT_WAIT;
  return {
    choice, wait,
    options: [
      { value: 'default', label: `The workspace's setting: ${defaultWords(d)}` },
      { value: 'auto', label: 'Install by themselves' },
      { value: 'notify', label: 'Tell me, I install them' },
    ],
    waits: choices(WAITS, wait),
    hint: 'A version is installed once this workspace has seen it for that long, and only if the repository still publishes it.',
  };
}
// policyBody(choice, wait): the settings request's policy
export const policyBody = (choice, wait) => (choice === 'default' ? { mode: '', wait: '' } : choice === 'notify' ? { mode: 'notify', wait: '' } : { mode: 'auto', wait: wait || DEFAULT_WAIT });

// ---- the Source section ----

export const WORDS = Object.freeze({
  title: 'Source',
  notManager: 'A tile manager installs updates and changes these settings.',
  nothingHere: 'Nothing to show: this tile\'s code lives in its repository.',
  editable: 'Create an editable deployment',
  more: 'More',
  change: 'Change…',
  check: 'Check for updates',
  updateNow: 'Update now',
  whatChanges: 'What changes',
  review: 'Review and update',
  showLog: 'Show the log',
  retry: 'Try again',
  resume: 'Resume updates',
  hold: 'Hold updates',
  followTags: 'Follow version tags',
  detach: 'Stop following this repository…',
  available: 'An update is available',
  needsPerson: 'An update needs a person',
  failed: 'The update didn\'t go through',
  lookup: 'Looking it up',
  notAddress: 'That isn\'t a repository address. Try github.com/owner/repo, or github.com/owner/repo/folder.',
});

const seenOf = (item, commit) => (item?.state?.seen || []).find((v) => v.commit === commit) || null;
// the version a commit names, with what the item knows of it (its tag, its subject)
function versionOf(item, commit, tag) {
  const rec = item?.import || {}, s = seenOf(item, commit), f = item?.state?.failed;
  if (rec.current?.commit === commit) return rec.current;
  return { commit, tag: tag || s?.tag || (f?.commit === commit ? f.tag : '') || '', subject: s?.subject || '' };
}

// installsAt(item) → ms: when the version waiting installs by itself — its
// `next.installsAt`, or, while fetching for the tile fails (state.fetch,
// D293), not before xbind fetches again; NaN when it doesn't by itself
export function installsAt(item) {
  const a = ms(item?.next?.installsAt), f = ms(item?.state?.fetch?.next);
  return Number.isFinite(a) && Number.isFinite(f) ? Math.max(a, f) : a;
}

// stateOf(item, opts) → 'moved' | 'pinned' | 'held' | 'installing' | 'failed' | 'review' | 'available' | 'waiting' | 'checkFailed' | 'upToDate'.
// opts.installing: an update being installed now ({commit?, phase?}: the
// panel knows from the `imports` event and the primary's deploy); opts.now.
export function stateOf(item, opts = {}) {
  const rec = item?.import, st = item?.state || {}, next = item?.next, now = opts.now ?? Date.now();
  if (!rec) return 'upToDate';
  if (movedOf(item)) return 'moved'; // first: nothing installs from an address that redirects
  if (rec.follow?.kind === 'pin') return 'pinned';
  if (rec.hold) return 'held';
  // an install of the version main runs now is over (the item may say so a moment after its swap)
  const inst = opts.installing || (item.installing?.commit ? item.installing : null);
  if (inst && !(inst.commit && inst.commit === rec.current?.commit)) return 'installing';
  if (st.failed?.commit && (!next || next.commit === st.failed.commit) && st.failed.commit !== rec.current?.commit) return 'failed';
  if (st.review?.commit && st.review.commit !== rec.current?.commit) return 'review';
  if (next?.commit && next.commit !== rec.current?.commit) {
    if (item.effective?.mode === 'notify') return 'waiting';
    const t = installsAt(item);
    return Number.isFinite(t) && t > now ? 'available' : 'installing';
  }
  if (st.check?.error) return 'checkFailed';
  return 'upToDate';
}

// checkedParts(item, now): "3 hours ago. Next check around 02:40."
function checkedText(item, now) {
  const c = item?.state?.check || {}, pinned = item?.import?.follow?.kind === 'pin';
  const last = c.last ? `${cap(ago(c.last, now))}.` : 'Not checked yet.';
  if (pinned || !c.next) return last;
  const t = ms(c.next);
  const when = !Number.isFinite(t) ? '' : t - now <= 0 ? 'any moment now' : t - now < 20 * 3600000 ? `around ${clock(c.next)}` : `on ${dayMonth(c.next, now)} around ${clock(c.next)}`;
  return when ? `${last} Next check ${when}.` : last;
}

// sourceView(item, opts) → what the Source section draws:
//   {rows: [{id, label, parts, href?, subject?, sub? (a string, or parts), title?, action?, tone?, hint?, allow?}],
//    box: null | {kind, tone, title?, version?: {text, subject}, parts, sub?, phase?, hint?, allow?, actions: [{id, label, primary?, to?, commit?}]},
//    more: [{id, label, to?}], note, said?}
// opts: {now, installing, prev (the version the import ran before: {commit, tag?}), defaults,
// admin (the viewer is a workspace admin: under a refusal of a private host, `allow` is the host
// their one button allows — or, for a sentence of an xbind before D295, `hint` where they allow it)}.
// A button the viewer may not use is absent; a viewer who manages nothing
// reads `note` once instead.
export function sourceView(item, opts = {}) {
  const rec = item?.import;
  if (!rec) return null;
  const now = opts.now ?? Date.now(), can = item.can || {};
  const manage = may(can.update) || may(can.settings), set = may(can.settings), upd = may(can.update), chk = may(can.check);
  const cur = rec.current || {}, kind = stateOf(item, { ...opts, now });
  const rows = [];
  const href = repoLink(rec);
  rows.push({ id: 'repo', label: 'Repository', parts: [{ mono: repoText(rec) }], ...(href ? { href } : {}) });
  if (rec.folder) rows.push({ id: 'folder', label: 'Folder', parts: [{ mono: rec.folder }] });
  rows.push({ id: 'follows', label: 'Follows', parts: followParts(rec.follow, { sample: rec.current?.tag }), ...(set ? { action: { id: 'follow', label: WORDS.change } } : {}) });
  const by = who(cur.by);
  rows.push({ id: 'version', label: 'Version', parts: [{ mono: versionText(cur) }], subject: cur.subject || '',
    sub: cur.at ? `Installed ${ago(cur.at, now)}${by ? ` by ${by}` : ''}.` : '', title: cur.at ? exact(cur.at) : '' });
  if (rec.follow?.kind !== 'pin') {
    const own = !!(rec.policy?.mode || rec.policy?.wait);
    rows.push({ id: 'updates', label: 'Updates', parts: [updatesSentence(item.effective)], sub: own ? 'This tile\'s own setting.' : 'The workspace\'s setting.',
      ...(set ? { action: { id: 'policy', label: WORDS.change } } : {}) });
  }
  const c = item.state?.check || {};
  rows.push({ id: 'checked', label: 'Checked', parts: [checkedText(item, now)], title: c.last ? exact(c.last) : '',
    ...(chk ? { action: { id: 'check', label: WORDS.check } } : {}) });
  // fetching its versions fails (D293): xbind backs off until `next`; a fetch that goes through ends it
  const f = item.state?.fetch;
  if (f && (f.error || f.failures)) {
    rows.push({ id: 'fetch', label: 'Fetching', tone: 'warn', parts: [`xbind couldn't fetch this repository: ${clause(f.error) || 'it didn\'t answer'}.`],
      sub: f.next ? `It tries again ${inTime(f.next, now)}.` : '', title: f.next ? exact(f.next) : '', ...hintFor(f, opts) });
  }

  const box = boxOf(item, kind, { now, upd, set, chk, opts });
  const more = [];
  if (upd && opts.prev?.commit && opts.prev.commit !== cur.commit) {
    more.push({ id: 'rollback', label: `Roll back to ${versionText(opts.prev)}…`, to: opts.prev.commit, version: versionText(opts.prev) });
  }
  if (set && rec.follow?.kind !== 'pin') more.push(rec.hold ? { id: 'resume', label: WORDS.resume } : { id: 'hold', label: WORDS.hold });
  if (set) more.push({ id: 'detach', label: WORDS.detach, danger: true });
  return { kind, rows, box, more, note: manage ? '' : WORDS.notManager };
}

function boxOf(item, kind, { now, upd, set, chk, opts }) {
  const rec = item.import, st = item.state || {}, next = item.next || {}, cur = rec.current || {};
  const curV = { mono: versionText(cur) };
  switch (kind) {
    case 'moved': return movedBox(item, { set, now });
    case 'available': case 'waiting': {
      const v = versionOf(item, next.commit, next.tag), s = seenOf(item, next.commit);
      const first = s?.seen ? `First seen ${ago(s.seen, now)}.` : '';
      const then = kind === 'waiting' ? 'It waits for you.' : `It installs by itself ${inTime(installsAt(item), now)}.`;
      return { kind, tone: kind === 'waiting' ? 'warn' : 'info', title: WORDS.available, version: { text: versionText(v), subject: v.subject || '' },
        parts: [[first, then].filter(Boolean).join(' ')], title2: s?.seen ? exact(s.seen) : '',
        actions: [...(upd ? [{ id: 'update', label: WORDS.updateNow, primary: true, to: next.commit }] : []),
          ...(chk || upd ? [{ id: 'diff', label: WORDS.whatChanges, commit: next.commit, version: versionText(v) }] : [])] };
    }
    case 'installing': {
      const inst = opts.installing || item.installing || null;
      const c = inst?.commit || next.commit || '';
      const v = c ? versionOf(item, c, inst?.tag || next.tag) : null;
      return { kind, tone: 'info', parts: v ? ['Installing ', { mono: versionText(v) }, '…'] : ['Installing an update…'],
        phase: opts.installing?.phase || '', actions: [] };
    }
    case 'review': {
      const v = versionOf(item, st.review.commit, st.review.tag);
      return { kind, tone: 'warn', title: WORDS.needsPerson, parts: [{ mono: versionText(v) }, ` ${clause(st.review.why) || 'needs a person to decide'}.`],
        actions: upd ? [{ id: 'review', label: WORDS.review, primary: true, to: st.review.commit, commit: st.review.commit, version: versionText(v) }] : [] };
    }
    case 'failed': {
      const f = st.failed, v = versionOf(item, f.commit, f.tag);
      return { kind, tone: 'danger', title: WORDS.failed,
        parts: [{ mono: versionText(v) }, `: ${clause(f.error) || 'it didn\'t deploy'}. `, { mono: 'main' }, ' keeps running ', curV, '.'],
        actions: [...(chk || upd ? [{ id: 'log', label: WORDS.showLog }] : []), ...(upd ? [{ id: 'retry', label: WORDS.retry, primary: true, to: f.commit }] : [])] };
    }
    case 'held': {
      const h = rec.hold, v = versionOf(item, h.commit, h.commit === cur.commit ? cur.tag : '');
      const why = [clause(h.why), h.by ? `by ${who(h.by)}` : ''].filter(Boolean).join(' ');
      return { kind, tone: '', parts: ['Updates are held at ', { mono: versionText(v) }, h.at ? ` since ${dayMonth(h.at, now)}` : '', why ? ` (${why})` : '', '.'],
        title2: h.at ? exact(h.at) : '', actions: set ? [{ id: 'resume', label: WORDS.resume }] : [] };
    }
    case 'pinned': {
      const newer = newerTags(item);
      const tagged = VERSION_TAG.test(String(rec.follow.name || ''));
      return { kind, tone: '', parts: ['Pinned to ', { mono: pinText(rec.follow.name) }, ': it doesn\'t update.'],
        sub: newer.length ? ['Newer tags: ', ...newer.slice(0, 5).flatMap((t, i) => [i ? ', ' : '', { mono: t }]), newer.length > 5 ? `, and ${newer.length - 5} more` : '', '.'] : null,
        actions: set && (tagged || newer.length) ? [{ id: 'tags', label: WORDS.followTags }] : [] };
    }
    case 'checkFailed': {
      const c = st.check;
      return { kind, tone: 'warn', parts: [`The last check failed ${ago(c.last, now) || 'just now'}: ${clause(c.error)}.${c.next ? ` Next try ${inTime(c.next, now)}.` : ''}`], actions: [],
        ...hintFor(c, opts) };
    }
    default: return null;
  }
}
// newerTags(item): the version tags above a pinned one, newest first (what
// a person's check found; the item's `newerTags`, or its state's)
export const newerTags = (item) => (item?.newerTags || item?.state?.newerTags || []).map(String);

// prevVersion(entries, current, item): the version the import ran before the
// current one — the item's own `previous`, else the newest ok deploy-log
// entry of the primary that names another commit (`import: {commit, tag}`
// on an entry xbind wrote for an update)
export function prevVersion(entries, current, item) {
  if (item?.previous?.commit) return item.previous;
  for (const e of entries || []) {
    const v = e?.import || e?.version || null;
    if (e?.result === 'ok' && v?.commit && v.commit !== current?.commit) return { commit: v.commit, tag: v.tag || '' };
  }
  return null;
}

// checkedSaid(item, opts): the line after a person's check. The check may
// have started an install (the tile's policy: by themselves, no wait),
// which may even be over by the answer: opts.before is the commit main ran
// before the check, opts.deploy the install the answer names.
export function checkedSaid(item, opts = {}) {
  const kind = stateOf(item, opts);
  if (kind === 'checkFailed') return '';
  if (kind === 'moved') return movedSaid(item);
  if (kind === 'pinned') return newerTags(item).length ? 'Checked: newer tags exist.' : 'Checked: no newer tags.';
  const cur = item?.import?.current, inst = item?.installing || opts.installing;
  if (inst?.commit && inst.commit !== cur?.commit) return `Checked: ${versionText(versionOf(item, inst.commit, inst.tag))} is newer. Installing it.`;
  if (opts.before && cur?.commit && cur.commit !== opts.before) return `Checked: ${versionText(cur)} is newer, and installed.`;
  const n = item?.next?.commit && item.next.commit !== item.import?.current?.commit ? versionText(versionOf(item, item.next.commit, item.next.tag)) : '';
  return n ? `Checked: ${n} is newer.` : 'Checked: no newer version.';
}

// rollbackDialog(item, prev) / detachDialog(item): the confirmations, as
// <bx-dialog> specs — the plan, then the act as its verb
export function rollbackDialog(item, prev) {
  const v = versionText(prev);
  return { title: `Roll back to ${v}`,
    message: `${item?.tile || 'The tile'}'s main goes back to ${v}, a version this import ran before, and updates are held there until someone resumes them.`,
    buttons: [{ label: 'Cancel', value: null }, { label: 'Roll back', value: 'ok', primary: true }] };
}
export function detachDialog(item) {
  const v = versionText(item?.import?.current);
  return { title: 'Stop following this repository',
    message: `${item?.tile || 'The tile'} keeps running ${v} and stops updating. It becomes a tile you edit here. You can make it follow the repository again later with Follow a git repository in its Deploy panel.`,
    buttons: [{ label: 'Cancel', value: null }, { label: 'Stop following', value: 'ok', danger: true }] };
}

// importedRefusal(path, made): the editor's and the assistant's words for a
// file of an imported tile whose work tree was never filled (`readonly: "imported"`)
export const importedRefusal = (path, made = false) => `${path} ${made ? 'can\'t be made' : 'is read-only'}: this tile's code lives in its repository. Create an editable deployment to change it.`;

// ---- the status bar chip ----

// chipView(item, row, opts) → {icon, text, version, tone, title} | null: the
// tile window's chip — "Imported" and the version, or the update's state.
// row: the /components row's `import`, for before the item has loaded.
export function chipView(item, row, opts = {}) {
  if (!item?.import && !row?.spec) return null;
  if (!item?.import) {
    const v = row.version || '';
    if (row.held) return { icon: 'pause', text: 'Updates held', version: v, tone: '', title: `${row.spec} at ${v}: updates are held.` };
    if (row.update) return { icon: 'clock', text: 'Update available', version: v, tone: 'info', title: `${row.spec}: an update is available. Open the Deploy panel.` };
    return { icon: 'download', text: 'Imported', version: v, tone: '', title: `Imported from ${row.spec}, at ${v}.` };
  }
  const rec = item.import, kind = stateOf(item, opts), cur = versionText(rec.current), next = item.next;
  const inst = opts.installing || item.installing || null;
  const ic = inst?.commit && typeof inst.commit === 'string' ? inst.commit : '';
  const nv = ic ? versionText(versionOf(item, ic, inst.tag)) : next?.commit ? versionText(versionOf(item, next.commit, next.tag)) : '';
  const spec = rec.spec;
  switch (kind) {
    case 'moved': return movedChip(item, cur);
    case 'available': case 'installing':
      return { icon: 'clock', text: 'Update available', version: nv || cur, tone: 'info', title: `${spec}: ${nv || 'a newer version'} is available. Open the Deploy panel.` };
    case 'waiting':
      return { icon: 'warning', text: 'Update waiting for you', version: nv, tone: 'warn', title: `${spec}: ${nv} waits for a tile manager to install it.` };
    case 'review': {
      const v = versionText(versionOf(item, item.state.review.commit, item.state.review.tag));
      return { icon: 'warning', text: 'Update waiting for you', version: v, tone: 'warn', title: `${spec}: ${v} ${clause(item.state.review.why)}. A tile manager decides.` };
    }
    case 'failed': {
      const v = versionText(versionOf(item, item.state.failed.commit, item.state.failed.tag));
      return { icon: 'error', text: 'Update failed', version: v, tone: 'danger', title: `${spec}: ${v} didn't go through; main keeps running ${cur}.` };
    }
    case 'held':
      return { icon: 'pause', text: 'Updates held', version: cur, tone: '', title: `${spec}: updates are held at ${cur}.` };
    default:
      return { icon: 'download', text: 'Imported', version: cur, tone: '', title: `Imported from ${spec}, at ${cur}.` };
  }
}

// ---- the admin console's table ----

// adminState(item, now) → {text, tone}: one word or two for the table's State column
export function adminState(item, now = Date.now()) {
  const kind = stateOf(item, { now });
  switch (kind) {
    case 'moved': return { text: MOVED.admin, tone: 'warn' };
    case 'pinned': return { text: 'Pinned', tone: '' };
    case 'held': return { text: 'Held', tone: '' };
    case 'failed': return { text: 'Failed', tone: 'danger' };
    case 'review': case 'waiting': return { text: 'Waiting for a person', tone: 'warn' };
    case 'available': return { text: `Installs ${inTime(installsAt(item), now)}`, tone: 'info' };
    case 'installing': return { text: 'Installing', tone: 'info' };
    case 'checkFailed': return { text: 'Can\'t reach the repository', tone: 'warn' };
    default: return { text: 'Up to date', tone: 'ok' };
  }
}

// ---- the window: what an imported tile's code says ----

// readonlyParts(imp): the line above the code of an imported tile whose work
// tree was never filled — imp is the /components row's import ({spec, version})
export const readonlyParts = (imp) => (imp?.spec
  ? ['Read-only: this is ', { mono: imp.spec }, ...(imp.version ? [' at ', { mono: imp.version }] : []), '.']
  : ['Read-only: this tile\'s code lives in its repository.']);
// editableParts(version): what Create an editable deployment makes
export const editableParts = (version) => ['A copy of ', { mono: version || 'the import' }, ' you can change and run beside ', { mono: 'main' },
  '. To change ', { mono: 'main' }, ', get your change into the repository.'];
// editableName(names): the new deployment's name — dev, else dev2, dev3…
export function editableName(names = []) {
  const taken = new Set(names);
  if (!taken.has('dev')) return 'dev';
  for (let i = 2; ; i++) if (!taken.has(`dev${i}`)) return `dev${i}`;
}

// ---- the create dialog ----

// canonicalSource(text): the short form a source field shows for an address
// (D297; web/import-canonical.js) — shortLine(from, to) says so under the
// field, caretAfter(before, after, caret) keeps the caret where it was
export { canonicalSource, shortLine, caretAfter } from './import-canonical.js';

// addressProblem(text): the sentence for a text that can't be a repository
// address, without asking xbind ('' when it may be one: xbind decides)
export function addressProblem(text) {
  const t = String(text || '').trim();
  if (!t) return '';
  if (/\s/.test(t)) return WORDS.notAddress;
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(t) || /^[^@/\s]+@[^:/\s]+:/.test(t)) return '';
  const host = t.split('/')[0].replace(/@.*$/, '');
  return host.includes('.') && t.includes('/') ? '' : WORDS.notAddress;
}

// followValue(f) / followOf(v): a follow as a select's value and back —
// "branch:main", "tags" (the repository's own version tags, or those
// detected), "tags:calendar-" (the version tags of a prefix), "pin:v1.2.0"
export const followValue = (f) => (f?.kind === 'tags' ? (f.name ? `tags:${f.name}` : 'tags') : f?.kind === 'pin' ? `pin:${f.name}` : `branch:${f?.name || 'main'}`);
export function followOf(v) {
  const s = String(v || '');
  if (s === 'tags') return { kind: 'tags' };
  const [k, ...rest] = s.split(':'), name = rest.join(':');
  if (k === 'tags') return name ? { kind: 'tags', name } : { kind: 'tags' };
  return k === 'pin' ? { kind: 'pin', name } : { kind: 'branch', name: name || 'main' };
}
// refOf(value): the resolve route's ref for a follow — a branch's or a tag's
// name; version tags "latest", or "<prefix>*" for the tags of a prefix
export const refOf = (v) => { const f = followOf(v); return f.kind === 'tags' ? (f.name ? `${f.name}*` : 'latest') : f.name; };

// followOptions(answer, max): the Follows select — version tags first when
// the repository has them (their prefix shown: "version tags calendar-v…
// (newest calendar-v1.3.0)"), the default branch, the branch the address
// named, each version tag pinned (the newest `max`), and a pin the address
// named. It starts on what the answer follows: version tags when the
// address named nothing and the repository has them, else the branch.
export function followOptions(a, max = 10) {
  const src = a?.source || {}, tags = (a?.tags || []).map(String), out = [];
  const prefix = typeof a?.tagPrefix === 'string' ? a.tagPrefix : src.follow?.kind === 'tags' ? src.follow.name || '' : '';
  const f = src.follow?.kind === 'tags' ? { kind: 'tags', ...(src.follow.name || prefix ? { name: src.follow.name || prefix } : {}) } : src.follow || {};
  const add = (follow, parts) => { const value = followValue(follow); if (!out.some((o) => o.value === value)) out.push({ value, label: plain(parts) }); };
  if (tags.length || f.kind === 'tags') { const t = f.kind === 'tags' ? f : { kind: 'tags', ...(prefix ? { name: prefix } : {}) }; add(t, followParts(t, { newest: tags[0] })); }
  if (a?.defaultBranch) add({ kind: 'branch', name: a.defaultBranch }, followParts({ kind: 'branch', name: a.defaultBranch }));
  if (f.kind === 'branch' && f.name) add(f, followParts(f));
  for (const t of tags.slice(0, max)) add({ kind: 'pin', name: t }, followParts({ kind: 'pin', name: t }));
  if (f.kind === 'pin' && f.name) add(f, followParts(f));
  const value = followValue(f.kind ? f : { kind: 'branch', name: a?.defaultBranch });
  return { value: out.some((o) => o.value === value) ? value : out[0]?.value || '', options: out };
}

const RUNTIME = { go: 'Go', node: 'Node.js', python: 'Python', deno: 'Deno', bun: 'Bun', rust: 'Rust' };
// backendText(tile): the tile's backend in words
export function backendText(tile) {
  const r = String(tile?.runtime || '').toLowerCase();
  if (!r || r === 'static' || r === 'none') return 'none, pages only';
  return RUNTIME[r] || tile.runtime;
}
// asksText(tile): what its manifest asks for
export function asksText(tile) {
  const n = (tile?.uses || []).length;
  if (!n) return 'nothing';
  return n === 1 ? '1 grant. You approve it after the import.' : `${n} grants. You approve them after the import.`;
}

// slug(name): the blank tab's rule — "My Tile" → "my-tile"
export const slug = (name) => String(name || '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
const last = (p) => String(p || '').replace(/\/+$/, '').split('/').pop() || '';
// tileName(answer, taken): the name field's value — the suggested path's
// last part, made free of the paths taken (calendar, calendar-2, …)
export function tileName(a, taken = []) {
  const t = new Set(taken), base = parentOf(a?.suggestedPath), n = slug(last(a?.suggestedPath)) || slug(last(a?.source?.folder)) || slug(last(repoText(a?.source || {}))) || 'tile';
  if (!t.has(`${base}/${n}`)) return n;
  for (let i = 2; ; i++) if (!t.has(`${base}/${n}-${i}`)) return `${n}-${i}`;
}
const parentOf = (p) => { const s = String(p || ''); const i = s.lastIndexOf('/'); return i > 0 ? s.slice(0, i) : 'apps'; };
// pathFor(answer, name): where the tile goes — the suggested path's folder (apps/), and the name's slug
export const pathFor = (a, name) => (slug(name) ? `${parentOf(a?.suggestedPath)}/${slug(name)}` : '');

// foundView(answer) → the card: {title, rows: [{label, parts, subject?, sub?}], notes}; the
// Follows select is followOptions'; null when the answer names no tile
export function foundView(a) {
  if (!a?.tile) return null;
  const src = a.source || {}, t = a.tile, v = a.version || {};
  // what was typed redirects: the source is where the repository is now, and the line says from where
  const rows = [{ label: 'Repository', parts: [{ mono: repoText(src) }], ...(typeof a.movedFrom === 'string' && a.movedFrom ? { sub: movedFromParts(a.movedFrom, src.spec) } : {}) }];
  if (src.folder) rows.push({ label: 'Folder', parts: [{ mono: src.folder }] });
  rows.push({ label: 'Follows', select: true },
    { label: 'Version', parts: [{ mono: versionText(v) }], subject: v.subject || '' },
    { label: 'Backend', parts: [backendText(t)] },
    { label: 'Asks for', parts: [asksText(t)] });
  return { title: t.title || last(src.folder) || last(repoText(src)), rows, notes: (a.notes || []).map(String) };
}

// answerOf(r): a resolve answer ({status, body}) → {state: 'found', answer} | {state: 'error', error, lines}
export function answerOf(r) {
  const b = r?.body && typeof r.body === 'object' ? r.body : {};
  // a tile this host would refuse to import (a backend without isolation,
  // uses that exist nowhere here): said in place of the card, as a refusal
  if (r?.status === 200 && b.tile && b.refused?.error) return { state: 'error', error: b.refused.error, lines: String(b.refused.error).split('\n').filter(Boolean), refusal: b.refused.refusal || '' };
  if (r?.status === 200 && b.tile) return { state: 'found', answer: b };
  if (r?.status === 200) {
    const e = b.notATile || 'There is no tile there: it has no xbin.json or index.html.';
    return { state: 'error', error: e, lines: String(e).split('\n').filter(Boolean) };
  }
  const e = (typeof b.error === 'string' && b.error) || (r?.status ? `The look-up failed (error ${r.status}).` : 'No connection to xbind. Try again.');
  // a host refused (D295): its marker and the host, for the admin's one click (hostToAllow)
  const host = typeof b.marker === 'string' && b.marker ? { marker: b.marker, host: String(b.host || '') } : {};
  // what a sign-in would mend (D296, web/import-signin.js): one could open
  // it, the one sent was refused, the host key changed, the vault is sealed
  const sg = { ...(b.needsSignIn && typeof b.needsSignIn === 'object' ? { needsSignIn: b.needsSignIn } : {}),
    ...(b.signin && typeof b.signin === 'object' ? { signin: b.signin } : {}), ...(typeof b.refusal === 'string' && b.refusal ? { refusal: b.refusal } : {}) };
  return { state: 'error', error: e, lines: String(e).split('\n').filter(Boolean), ...host, ...sg };
}

// waitOf(r): the seconds a refusal asks a look-up to wait before it asks
// again — a 429 (xbind counts a person's look-ups) or a 503 (it talks to as
// many repositories as it does at once): its Retry-After, else its body's
// retryAfter, else a minute (a 503: ten seconds); 0 for any other answer
export function waitOf(r) {
  if (r?.status !== 429 && r?.status !== 503) return 0;
  if (r.body?.refusal === 'signin-unavailable') return 0; // the vault holds a sign-in back: no look-up opens it, an admin does (D296)
  const sec = Number(r.retryAfter ?? r.body?.retryAfter);
  return Number.isFinite(sec) && sec > 0 ? Math.ceil(sec) : r.status === 429 ? 60 : 10;
}
// retryLine(n): what a dialog says under such a refusal while it waits to ask again by itself
export const retryLine = (n) => `xbind looks again in ${Math.max(1, Math.ceil(n))} s.`;

// What typing may ask by itself (D293): half of what xbind lets a person
// ask (a burst of 12, one more every 5 s; docs/protocol/imports.md) — the
// rest stays for a person's own asks: Enter, a paste, a Follows change, the
// act itself.
const TYPED_BURST = 6, TYPED_EVERY = 5000;

// Lookup: a dialog's look-up of its Repository field (the create dialog,
// Follow a git repository). xbind counts the look-ups a person makes, so
// the field asks well inside that:
//  - input(text, {paste}) — a paste (or a drop) asks at once; typing asks
//    after `delay` ms of quiet, never per keystroke, and spends no more
//    than TYPED_BURST look-ups at once and one more every TYPED_EVERY ms:
//    past that typing waits its turn;
//  - now(text, ref) asks at once (Enter, a Follows change);
//  - each newer look-up cancels the one before it — its request aborted,
//    which ends it in xbind too — and that one's answer is never shown;
//  - a 429 or a 503 is said as xbind words it, and the field asks again by
//    itself once the time the answer names has passed, unless something
//    newer was asked meanwhile: the error's state carries retryIn
//    (seconds), sent again each second as it counts down.
// A text that can't be an address is answered without a request.
// onState({state: 'idle'|'busy'|'found'|'error', text, answer?, error?, lines?, retryIn?}).
// get(text, ref, signal) → {status, body, retryAfter?} (retryAfter: the
// Retry-After header's value).
// shape(text) → text (optional): what the field shows instead, asked on a
// paste at once and when typing pauses, before the look-up (the dialogs
// show the short form there, canonicalSource, D297); the look-up asks
// for what it answers.
export class Lookup {
  constructor({ get, onState, shape = null, delay = 700, timers = globalThis, now = () => Date.now() }) {
    this.get = get; this.onState = onState; this.shape = shape; this.delay = delay; this.timers = timers; this.clock = now;
    this.gen = 0; this.timer = null; this.ctl = null; this.text = ''; this.quietUntil = 0;
    this.tokens = TYPED_BURST; this.tokensAt = now();
  }
  _cancel() {
    this.gen++;
    if (this.timer) { this.timers.clearTimeout(this.timer); this.timer = null; }
    try { this.ctl?.abort(); } catch { /* gone */ }
    this.ctl = null;
  }
  // how long until typing may ask again: 0 while it has a look-up to spend
  _typedWait() {
    const t = this.clock();
    this.tokens = Math.min(TYPED_BURST, this.tokens + (t - this.tokensAt) / TYPED_EVERY);
    this.tokensAt = t;
    return this.tokens >= 1 ? 0 : Math.ceil((1 - this.tokens) * TYPED_EVERY);
  }
  input(text, { paste = false } = {}) {
    this._cancel();
    this.text = String(text || '').trim();
    if (!this.text) { this.onState({ state: 'idle', text: '' }); return; }
    if (paste) this.text = this._shaped(this.text);
    const g = this.gen, quiet = Math.max(0, this.quietUntil - this.clock());
    const wait = paste ? quiet : Math.max(this.delay, quiet, this._typedWait());
    this.timer = this.timers.setTimeout(() => {
      this.timer = null;
      if (g !== this.gen) return;
      if (!paste) this.text = this._shaped(this.text);
      this._ask(this.text, '', !paste);
    }, wait);
  }
  _shaped(t) {
    if (typeof this.shape !== 'function') return t;
    const s = String(this.shape(t) ?? '').trim();
    return s || t;
  }
  now(text, ref = '') { return this._ask(text, ref, false); }
  async _ask(text, ref, typed) {
    this._cancel();
    const t = this.text = String(text || '').trim(), g = this.gen;
    if (!t) { this.onState({ state: 'idle', text: '' }); return null; }
    const bad = addressProblem(t);
    if (bad) { const s = { state: 'error', text: t, error: bad, lines: [bad] }; this.onState(s); return s; }
    if (typed) { this._typedWait(); this.tokens--; }
    this.ctl = typeof AbortController === 'function' ? new AbortController() : null;
    this.onState({ state: 'busy', text: t });
    let r;
    try { r = await this.get(t, ref, this.ctl?.signal); } catch (e) {
      if (g !== this.gen) return null;
      r = { status: 0, body: null };
    }
    if (g !== this.gen) return null; // a newer look-up replaced this one
    this.ctl = null;
    const s = { ...answerOf(r), text: t }, wait = waitOf(r);
    if (wait) {
      this.quietUntil = this.clock() + wait * 1000;
      s.retryIn = wait;
      this._again(s, ref, wait);
    }
    this.onState(s);
    return s;
  }
  // _again(s, ref, n): the refused look-up asks again by itself in n s, the state counted down each second
  _again(s, ref, n) {
    const g = this.gen;
    const tick = () => {
      this.timer = null;
      if (g !== this.gen) return;
      if (--n <= 0) { this._ask(s.text, ref, false); return; }
      this.onState({ ...s, retryIn: n });
      this.timer = this.timers.setTimeout(tick, 1000);
    };
    this.timer = this.timers.setTimeout(tick, 1000);
  }
  stop() { this._cancel(); }
}

// ---- refusals a dialog says more about (D293, D295) ----

// privateHost(text): a refusal of a source whose host is this server itself
// or inside its own network, which a workspace admin may allow — told by
// its words, for a sentence xbind recorded (a check's, a fetch's); a
// route's answer says it with its marker (hostToAllow)
export function privateHost(text) {
  const t = String(text || '');
  return /\bimports\.(?:allowHosts|privateHosts)\b/.test(t) && /(?:is this server itself|inside this server's own network)/.test(t);
}
// where a workspace admin allows every private host: the line under such a
// refusal xbind recorded before D295 (it names no host), and the admin
// console's place (its tile, the fragment of its Imported tiles section)
export const PRIVATE_HOSTS = Object.freeze({
  line: 'You can allow private hosts in the admin console, under workspace → settings → Imported tiles.',
  open: 'Open the admin console there',
  tile: 'tiles/admin',
  at: 'settings/imports',
  switch: 'Allow every private host',
  says: 'When on, anyone who may import a tile can reach repositories on this server\'s own network (loopback, 10.x, 192.168.x and the like); it is off by default.',
});
// The hosts imports may reach whatever their addresses (imports.allowHosts,
// D295): the admin console's list, and the one button a workspace admin
// gets under a refusal of a private host.
export const ALLOW_HOSTS = Object.freeze({
  title: 'Private hosts imports may reach',
  says: 'Anyone who may import a tile can import from the hosts listed here, even when one is this server or inside its network, and over http or git:// too. An address or a range allows repositories typed with an address in it, never a name that resolves there: list a name by its name.',
  empty: 'None. Imports reach public hosts alone, over https or ssh.',
  field: 'Host to allow',
  placeholder: 'git.corp.example, *.corp.example, 10.0.0.0/8',
  add: 'Add',
  remove: 'Remove',
  button: (host) => `Allow imports from ${host}`,
  allowing: (host) => `Allowing imports from ${host}…`,
  failed: (why) => `The host wasn't allowed: ${why}`,
});
// allowsOneClick(marker): whether a refusal's marker gets the one button —
// only a private host the person typed ('private-host'); a host a far end
// named (a go-import page, a redirect: 'named-host') is allowed in the
// admin console by an admin who trusts it, never in one click
export const allowsOneClick = (marker) => marker === 'private-host';
// hostToAllow(s, admin): the host a workspace admin allows with one click
// under a refusal of a private host — read from the fields xbind answers
// and records beside the sentence ({marker: 'private-host', host}: a
// route's answer, a look-up's state, a recorded state.check / state.fetch)
// and from nothing else: never out of a sentence, whose quoted words a far
// end may have written (the review of 2026-12-07). '' for anyone else, any
// other refusal (http to a host that isn't allowed is answered with its
// https address, not a button), and a sentence alone.
export function hostToAllow(s, admin) {
  if (!admin || !s || typeof s !== 'object') return '';
  return allowsOneClick(s.marker) && typeof s.host === 'string' && s.host ? s.host : '';
}
// hostKey(h): a host as the list keeps it, to tell two spellings apart: lower case, no brackets, no trailing dot
export const hostKey = (h) => String(h || '').trim().replace(/^\[|\]$/g, '').replace(/\.$/, '').toLowerCase();
// hostsBody(list, {add, remove}): PUT /workspace-settings's body for the
// list — all of it, as the setting is written — each host once
export function hostsBody(list, { add = '', remove = '' } = {}) {
  const out = [], seen = new Set();
  for (const h of [...(Array.isArray(list) ? list : []), ...(add ? [add] : [])]) {
    const k = hostKey(h);
    if (!k || seen.has(k) || (remove && k === hostKey(remove))) continue;
    seen.add(k);
    out.push(String(h).trim());
  }
  return { imports: { allowHosts: out } };
}
// allowHost(host, f): the one click — the list read (GET /workspace-settings:
// an admin reads it) and written with host added (PUT) → {ok, error?}
export async function allowHost(host, f = globalThis.fetch) {
  const url = '/api/xbin/workspace-settings';
  try {
    const g = await f(url, { cache: 'no-store' });
    const cur = await g.json().catch(() => null);
    if (!g.ok) return { ok: false, error: cur?.error || `error ${g.status}` };
    const r = await f(url, { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify(hostsBody(cur?.imports?.allowHosts, { add: host })) });
    const b = await r.json().catch(() => null);
    return r.ok ? { ok: true } : { ok: false, error: b?.error || `error ${r.status}` };
  } catch (e) { return { ok: false, error: String(e?.message || e) }; }
}
// hintFor(rec, opts): under a refusal of a private host xbind recorded
// (rec: {error, marker?, host?}, or the sentence alone), for a workspace
// admin: {allow} (the host the one button allows, from the fields), or
// {hint} (the line of an xbind before D295, whose sentence named the
// setting imports.privateHosts and no host); else {}
const D293_REFUSAL = /\bimports\.privateHosts\b/;
const hintFor = (rec, opts) => {
  if (!opts?.admin || !rec) return {};
  const allow = hostToAllow(rec, true);
  if (allow) return { hint: '', allow };
  const text = typeof rec === 'string' ? rec : rec.error;
  return privateHost(text) && D293_REFUSAL.test(String(text)) ? { hint: PRIVATE_HOSTS.line } : {};
};
// adminLine(rec, admin): the line itself, '' for anyone else, any other refusal, or one the button answers
export const adminLine = (rec, admin) => hintFor(rec, { admin }).hint || '';

// ---- the work tree beside the import (D292: GET /imports?tile='s workTree) ----

const UPSTREAM = 'bx import upstream';
export const LINK_COMMANDS = ['git fetch xbin-deploy', 'git merge --allow-unrelated-histories import/main'];
export const MERGE_COMMANDS = ['git fetch xbin-deploy', 'git merge import/main'];
const atLeast = (n) => (n >= 100 ? '100 or more' : String(n)); // xbind counts to 100

// workTreeView(workTree) → null | {facts: [string], blocks: [{text, commands?, code?}]}:
// how the files an editable deployment runs stand to the import — the
// deployment's row says the facts ("2 commits not in the repository", "the
// import is 1 version ahead"), its page the sentences with the commands that
// act on them, run in the tile's terminal. null while there is nothing to
// say (never filled, or xbind couldn't tell: its `error`).
export function workTreeView(wt) {
  if (!wt?.seeded || wt.error || wt.linked === undefined) return null;
  const facts = [], blocks = [];
  if (wt.linked === false) {
    facts.push('not linked to the repository');
    blocks.push({ text: 'Your files here are not linked to the repository\'s history yet. Link them once, in the tile\'s terminal:', commands: LINK_COMMANDS });
  }
  const ahead = Number(wt.ahead) || 0, behind = Number(wt.behind) || 0;
  if (wt.linked !== false && ahead > 0) {
    facts.push(`${atLeast(ahead)} ${ahead === 1 ? 'commit' : 'commits'} not in the repository`);
    const it = ahead === 1 ? 'it' : 'them';
    blocks.push({ text: `${ahead === 1 ? 'One commit here is' : `${atLeast(ahead)} commits here are`} not in the repository. Send ${it} as a branch with`, code: UPSTREAM,
      after: ` in the tile's terminal. Once the repository has ${it}, main gets ${it} with an update.` });
  }
  if (wt.linked !== false && behind > 0) {
    facts.push(`the import is ${atLeast(behind)} ${behind === 1 ? 'version' : 'versions'} ahead`);
    blocks.push({ text: `The import is ${atLeast(behind)} ${behind === 1 ? 'version' : 'versions'} ahead of your files here. Bring ${behind === 1 ? 'it' : 'them'} in, in the tile's terminal:`, commands: MERGE_COMMANDS });
  }
  if (wt.dirty) facts.push('changes not committed');
  if (!facts.length) facts.push('in step with the import');
  return { facts, blocks };
}

// fillsSentence(fills): the add confirmation's line when xbind fills the
// tile's folder first (the dry run's impact.fills, "<spec>@<version>")
export const fillsSentence = (fills) => (fills ? `The tile's folder is filled from ${fills} first.` : '');

// ---- following a repository: an existing tile (D292, POST /imports/attach) ----

export const FOLLOW = Object.freeze({
  title: 'Follow a git repository',
  action: 'Follow a git repository…',
  act: 'Follow',
  showDiff: 'Show the difference',
  hideDiff: 'Hide the difference',
  heading: 'What changes',
  checking: 'Comparing it with what main runs…',
  // the act answered while a backend's deploy runs on (item null)
  deploying: 'xbind is deploying the repository\'s version to main. The tile follows the repository once that deploy goes through.',
});

// movedLine(was, now): Follow a git repository's line once the act was
// refused because the repository names another version than the one shown
// (409 moved, D293): the dialog looked again by itself, and says so above
// What changes for the version it names now
export const movedLine = (was, now) => `The repository moved on since you looked: it names ${now || 'another version'} now, not ${was || 'the one you saw'}. What changes below is for ${now || 'that version'}.`;

// attachChanges(dry) → {lines: [string], diff: bool}: the "What changes"
// block from the attach's dry run — what main runs from now on, whether the
// repository's version is what main runs, and that the files here stay
export function attachChanges(dry) {
  const lines = ['main runs the repository\'s code from now on, and updates with it.'];
  let diff = false;
  if (dry?.same === true) lines.push('The repository\'s version is identical to what main runs now.');
  else if (dry?.same === false) {
    const n = Number(dry.changed) || 0;
    lines.push(n ? `${n} ${n === 1 ? 'file differs' : 'files differ'} from what main runs now.` : 'Its files differ from what main runs now.');
    diff = !!dry.checkpoint;
  } else if (dry?.note) lines.push(String(dry.note));
  lines.push('Your files here stay as they are. You change main by getting changes into the repository.');
  return { lines, diff };
}

// detachedLine(version, attached): after Stop following, beside the act that
// makes main follow the work tree again — Resume live reload on main, or
// Attach live reload to main while live reload is on another deployment
export const detachedLine = (v, attached = false) => `main keeps running ${v || 'its version'}. ${attached ? 'Attach live reload to main' : 'Resume live reload'} to make this an ordinary tile again.`;
