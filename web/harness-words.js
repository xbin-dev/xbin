/**
 * harness-words.js — what the settings window's two Coding agents sections
 * say (D340; docs/harnesses.md): the workspace's (<bx-harness-admin>, over
 * GET /api/xbin/agent/harnesses — docs/protocol/harnesses.md) and a
 * person's own (<bx-harness-prefs>, over GET /agent/providers, /agent/prefs,
 * /agent/signins and the workspace's bound, GET /agents/policy). Plain
 * functions over the answers: no lit, no DOM, no import, so node tests them
 * (hack/harness-words.test.mjs).
 *
 * A harness's packages are an adapter, then its CLI (or the CLI alone):
 * people know a coding agent by its CLI's version, so that is the version
 * every row shows; the details show each package.
 */

// ---- versions and times ----

/** cliOf(packages): the CLI's package (the last; the adapter comes first), or null. */
export const cliOf = (pkgs) => (Array.isArray(pkgs) && pkgs.length ? pkgs[pkgs.length - 1] : null);
/** verOf(packages): the CLI's version, '' unknown. */
export const verOf = (pkgs) => (cliOf(pkgs) && cliOf(pkgs).version) || '';

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const pad = (n) => String(n).padStart(2, '0');
const msOf = (t) => (typeof t === 'number' ? t : Date.parse(t || '')) || 0;
const dayStart = (ms) => { const d = new Date(ms); d.setHours(0, 0, 0, 0); return d.getTime(); };

/**
 * when(t, now): a time as people read it, in this browser's zone — "today
 * 14:02", "yesterday 14:02", "Dec 12" this year, "2025-12-12" before; ''
 * for none. t: RFC 3339 or milliseconds.
 */
export function when(t, now = Date.now()) {
  const ms = msOf(t);
  if (!ms) return '';
  const d = new Date(ms), days = Math.round((dayStart(now) - dayStart(ms)) / 86400000);
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  if (days === 0) return `today ${hm}`;
  if (days === 1) return `yesterday ${hm}`;
  if (d.getFullYear() === new Date(now).getFullYear()) return `${MONTHS[d.getMonth()]} ${d.getDate()}`;
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** day(t, now): the day alone — "today", "yesterday", "Dec 12", "2025-12-12". */
export const day = (t, now = Date.now()) => when(t, now).replace(/ \d\d:\d\d$/, '');

/** full(t): the exact time, for a title: "2026-12-16 17:05". */
export function full(t) {
  const ms = msOf(t);
  if (!ms) return '';
  const d = new Date(ms);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** checkedWords(view, now): the first row's "Checked 14:00" — when every coding agent's latest was last looked up. */
export function checkedWords(v, now = Date.now()) {
  if (!v || !v.available) return '';
  return v.checkedAt ? `Checked ${when(v.checkedAt, now)}` : 'Never checked';
}

// ---- the workspace's section: one row a coding agent ----

/** AUTO: the first row's words. */
export const AUTO = {
  name: 'Updates',
  about: 'Auto-update installs each new version of the coding agents shown here once a day, after its check in a sandbox. Off, xbin asks the registries only when an admin opens this section (6 hours after the last check) or presses Check now.',
  label: 'Auto-update',
  check: 'Check now',
  checking: 'Checking',
};

/**
 * stateOf(h, view): a row's state, as ONE element —
 *   {kind: 'update', action}           a button: Update
 *   {kind: 'older', text, action}      this image runs the latest: "Up to date here", and a button
 *                                      for the sandboxes on older images ("Update 2 older images")
 *   {kind: 'ok', text}                 Up to date
 *   {kind: 'working', text}            the working mark: Installing 2.1.350, Checking 2.1.350, Checking for updates
 *   {kind: 'failed', text, action}     Failed, Try again (its reason is a note under the row)
 *   {kind: 'idle', text}               Not checked yet, Couldn't check
 *   {kind: 'none'}                     the section is unavailable
 */
export function stateOf(h, v) {
  if (h && h.partOf) return { kind: 'ok', text: PART_OF.state }; // xbin Agent: its version is xbind's own (D342)
  if (!v || !v.available) return { kind: 'none' };
  const latest = (h.latest && h.latest.packages) || [], ver = verOf(latest);
  switch (h.state) {
    case 'installing': return { kind: 'working', text: ver ? `Installing ${ver}` : 'Installing' };
    case 'verifying': return { kind: 'working', text: ver ? `Checking ${ver}` : 'Checking the release', title: 'Every program it holds must answer --version, and the adapter ACP initialize, in a sandbox with no network, before a session uses it.' };
    case 'checking': return { kind: 'working', text: 'Checking for updates' };
    case 'failed': return { kind: 'failed', text: 'Failed', action: 'Try again' };
    default:
  }
  if (h.updateScope === 'olderImages') {
    const n = Number(h.olderImages) || 0;
    return { kind: 'older', text: 'Up to date here', action: n ? `Update ${n} older ${n === 1 ? 'image' : 'images'}` : 'Update older images' };
  }
  if (h.update) return { kind: 'update', action: 'Update' };
  if (!latest.length) return { kind: 'idle', text: h.latest && h.latest.error ? 'Couldn\'t check' : 'Not checked yet' };
  return { kind: 'ok', text: 'Up to date' };
}

/** working(h): an install or a check runs for it. */
export const working = (h) => h.state === 'installing' || h.state === 'verifying' || h.state === 'checking';

/**
 * inUse(h, now): what a new session runs — {ver, chip, title}: the CLI's
 * version ('' unknown) and the chip, "Built in" or "Updated Dec 16".
 */
export function inUse(h, now = Date.now()) {
  const a = h.active || {};
  const ver = verOf(a.packages);
  if (h.partOf) return { ver, chip: PART_OF.chip, managed: false, title: PART_OF.title };
  if (a.source === 'managed') return { ver, chip: `Updated ${day(a.installedAt, now)}`.trim(), managed: true, title: `Installed here ${full(a.installedAt)} (release ${a.release})` };
  return { ver, chip: 'Built in', managed: false, title: ver ? 'The base image\'s own version' : 'The base image doesn\'t say its versions (an image from before its version list): every newer version reads as an update' };
}

/** latestOf(h): the Latest column — {ver, text}: the version, or "unknown" (the state beside it says why). */
export function latestOf(h) {
  if (h.partOf) return { ver: '', text: PART_OF.latest };
  const l = h.latest || {}, ver = verOf(l.packages);
  return ver ? { ver, text: '' } : { ver: '', text: 'unknown' };
}

/**
 * notesOf(h, view): the lines under a row — [{tone: 'bad' | 'warn', text}]:
 * what is that row's alone, a failed install's reason and a check that
 * couldn't read the registry. (An update for older images is the table's
 * one line: olderWords.)
 */
export function notesOf(h, v) {
  const out = [];
  if (!v || !v.available) return out;
  const name = h.name || h.id, cur = verOf(h.active && h.active.packages), latest = verOf(h.latest && h.latest.packages);
  const kept = cur ? `${name} ${cur}` : h.active && h.active.source === 'managed' ? 'the release they run' : 'the built-in version';
  if (h.state === 'failed' && h.error) out.push({ tone: 'bad', text: `The update failed, so new sessions keep ${kept}. ${sentence(h.error)}` });
  if (h.latest && h.latest.error) out.push({ tone: 'warn', text: `The last check couldn't read the latest version${latest ? ` (the last known is ${latest})` : ''}. ${sentence(h.latest.error)}` });
  return out;
}

/**
 * olderWords(view): the table's one line while any row's update is for
 * older images alone (updateScope "olderImages") — what an older image is
 * and what Update does for it, said once for every such row, with the
 * count when they share one; '' when no row is.
 */
export function olderWords(v) {
  const rows = (v && v.available && v.harnesses || []).filter((h) => h.updateScope === 'olderImages');
  if (!rows.length) return '';
  const ns = [...new Set(rows.map((h) => Number(h.olderImages) || 0))];
  const on = ns.length === 1 && ns[0] ? (ns[0] === 1 ? 'an older image' : `${ns[0]} older images`) : 'older images';
  return `Up to date here: the current base image already runs the latest. Sandboxes still on ${on} (tile sandboxes and terminals not yet moved to the current one) run ${ns.length === 1 && ns[0] === 1 ? 'that image\'s' : 'their image\'s'} own version; Update installs the latest for them.`;
}

const sentence = (s) => { const t = String(s || '').trim(); return !t ? '' : /[.!?]$/.test(t) ? t : `${t}.`; };

/** busyWords(view): why Update waits — another coding agent is being installed ('' none). */
export function busyWords(v, h) {
  if (!v || !v.busy || v.busy === h.id) return '';
  const b = (v.harnesses || []).find((x) => x.id === v.busy);
  return `One install runs at a time: ${(b && b.name) || v.busy} is being installed.`;
}

/**
 * sources(h, now): the details' table — the image's own versions, each kept
 * release, and the latest, one row each:
 *   [{key, label, mono, pkgs: {name: version}, installed, retired, active, act: {release, label} | null, latest}]
 */
export function sources(h, now = Date.now()) {
  const of = (pkgs) => Object.fromEntries((pkgs || []).map((p) => [p.name, p.version || '']));
  const builtinActive = !h.active || h.active.source !== 'managed';
  const rows = [{ key: 'builtin', label: 'Built in', mono: false, pkgs: of(h.builtin && h.builtin.packages), installed: 'with the image', retired: '',
    active: builtinActive, act: builtinActive ? null : { release: 'builtin', label: 'Use built-in' } }];
  // (a release active while this image runs its own: kept for sandboxes on older images — forOlder, said in words)
  for (const r of h.releases || []) {
    // active while this image runs its own: the release stays in force for sandboxes on older images (D339)
    const forOlder = !!r.active && builtinActive;
    rows.push({ key: r.id, label: r.id, mono: true, pkgs: of(r.packages), installed: when(r.installedAt, now), installedTitle: full(r.installedAt),
      retired: r.active ? '' : when(r.retiredAt, now), retiredTitle: full(r.retiredAt), active: !!r.active && !forOlder, forOlder,
      act: r.active ? null : { release: r.id, label: r.previous ? 'Use previous' : 'Use' } });
  }
  const l = h.latest || {};
  if ((l.packages || []).length) rows.push({ key: 'latest', label: 'Latest', mono: false, pkgs: of(l.packages), installed: l.checkedAt ? `checked ${when(l.checkedAt, now)}` : '', retired: '', active: false, act: null, latest: true });
  return rows;
}

/**
 * PART_OF: a coding agent whose version is xbind's own (`partOf: "xbin"`,
 * xbin Agent, D342): one package, xbind; nothing to look up, install or go
 * back to — the row's words and its details' one line.
 */
export const PART_OF = {
  chip: 'Part of xbin',
  title: 'xbind\'s own version: it is part of xbin',
  latest: 'with xbin',
  state: 'Updates with xbin',
  details: 'xbin Agent is part of xbin: it runs xbind\'s own build, so its version is xbind\'s and it updates when xbin does. There is nothing to install or go back to here; Shown still decides whether people in this workspace are offered it.',
};

/** SIZE: what one release takes on disk, measured 2026-12-15 (docs/harnesses.md): the details say it. */
export const SIZE = { claude: '1.3 GiB', codex: '0.4 GiB', gemini: '0.1 GiB', opencode: '0.26 GiB' };

/**
 * keptWords(h): the details' line under the releases — what runs where, and
 * what is kept. A release in force for older images while this image runs
 * its own version is said so, never left to look like a contradiction.
 */
export function keptWords(h) {
  const older = (h.releases || []).find((r) => r.active) && (!h.active || h.active.source !== 'managed');
  const size = SIZE[h.id] ? ` A release of ${h.name || h.id} takes about ${SIZE[h.id]} on disk.` : '';
  const head = older
    ? `This image carries ${verOf(h.active && h.active.packages) || 'the version in use'} itself, so its new sessions run the built-in one; the active release stays in force for sandboxes on older images, until none needs it.`
    : 'New sessions run the version in use; sessions already running keep theirs.';
  return `${head} xbind keeps the release in use and the one before it, so going back is one click; others are removed 72 hours after they stopped being used.${size}`;
}

/** pkgCols(h): the details' package columns, the CLI first — [{name, role}]. */
export function pkgCols(h) {
  const pkgs = (h.builtin && h.builtin.packages && h.builtin.packages.length ? h.builtin.packages : (h.active && h.active.packages) || []).map((p) => p.name);
  if (!pkgs.length) return [];
  const cli = pkgs[pkgs.length - 1];
  return [{ name: cli, role: 'CLI' }, ...pkgs.slice(0, -1).reverse().map((n) => ({ name: n, role: 'Adapter' }))];
}

/** badgeOf(view): the navigation's count chip — the coding agents with an update; a failed one marks it as needing you. */
export function badgeOf(v) {
  if (!v || !v.available) return null;
  const hs = v.harnesses || [];
  const n = hs.filter((h) => h.update && !working(h) && h.state !== 'failed').length;
  const failed = hs.filter((h) => h.state === 'failed').length;
  if (!n && !failed) return null;
  const note = [n ? `${n} ${n === 1 ? 'update' : 'updates'} available` : '', failed ? `${failed} failed` : ''].filter(Boolean).join(', ');
  return { count: n + failed, needs: failed > 0, note };
}

// ---- "shown workspace-wide": the workspace's bound on harnesses (GET/PUT /agents/policy) ----

/**
 * shownValue(policy, ids, id, on): the bound's next value with `id` shown or
 * not — "any" (every coding agent, those to come too) or a list — or
 * undefined when nothing changes. Turning the last one on that was left out
 * gives "any" back.
 */
export function shownValue(policy, ids, id, on) {
  const known = (policy && Array.isArray(policy.knownHarnesses) && policy.knownHarnesses.length) ? policy.knownHarnesses : ids;
  const cur = policy ? policy.harnesses : 'any';
  const list = Array.isArray(cur) ? cur.slice() : known.slice();
  if (on === list.includes(id)) return undefined;
  const next = on ? [...list, id] : list.filter((x) => x !== id);
  if (on && known.every((k) => next.includes(k))) return 'any';
  return [...new Set(next)].sort();
}

/** isShown(policy, id): the workspace's bound lets people have it. */
export const isShown = (policy, id) => !policy || !Array.isArray(policy.harnesses) || policy.harnesses.includes(id);

/** NONE_SHOWN: what it means when no coding agent is shown. */
export const NONE_SHOWN = 'No coding agent is shown: nobody in this workspace is offered one, and new agent sessions are refused until you show one again. Sessions already running go on.';

// ---- a person's section ----

/**
 * signinChip(row, signins, now): the Sign-in column — {text, tone: '' | 'ok' | 'warn', needs, title}:
 *   a saved sign-in (its name), one that must be signed in again, the
 *   workspace's LLM connector, a sign-in needed, or none saved — what
 *   GET /agent/providers (llm, saved) and GET /agent/signins say.
 */
export function signinChip(row, signins, now = Date.now()) {
  // xbin Agent (D342): no sign-in of any kind — the workspace's models, or not at all
  if (row && row.connectorOnly) {
    return row.unavailable ? { text: 'Not available', tone: 'warn', needs: false, title: row.unavailable }
      : { text: 'Workspace models', tone: '', needs: false, title: 'It runs on the workspace\'s LLM connector, metered to you: no sign-in' };
  }
  const h = signins && (signins.harnesses || []).find((x) => x.id === row.id);
  const saved = h ? (h.signins || []) : [];
  const def = saved.find((s) => s.default) || saved[0] || null;
  if (def && (def.refusedAt || (def.expiresAt && def.expiresAt <= now))) {
    return { text: 'Sign in again', tone: 'warn', needs: true, title: def.refusedAt ? `${def.name} was refused${def.refused ? `: ${def.refused}` : ''}` : `${def.name} expired` };
  }
  const own = h && h.ownLogin; // the CLI's own login in the person's home (Codex's ChatGPT one): it outranks a saved key where it wins
  if (own && own.wins) return ownChip(own, row.name);
  if (def) return { text: `Saved: ${def.name}`, tone: 'ok', needs: false, title: `New sessions use your saved sign-in ${def.name}, on your own tiles and on those you trust` };
  if (own) return ownChip(own, row.name);
  const l = row.llm;
  if (l && l.use === 'connector') return { text: 'LLM connector', tone: '', needs: false, title: l.forced ? 'The workspace\'s LLM connector serves its model calls, metered to you' : 'Offered the workspace\'s LLM connector, metered to you' };
  if (l && l.use === 'own-first') return { text: 'LLM connector', tone: '', needs: false, title: 'Your own sign-in where a session has one, else the workspace\'s LLM connector, metered to you' };
  if (l && l.use === 'signin') return { text: 'Needs a sign-in', tone: 'warn', needs: true, title: l.reason || 'A session needs your sign-in: save one here, or sign in on the tile' };
  if (l && l.use === 'unavailable') return { text: 'Can\'t run here', tone: '', needs: false, title: l.reason || '' };
  if (!h) return { text: 'Signs in on each tile', tone: '', needs: false, title: row.login ? `xbind keeps no sign-in for it: ${row.login} in a terminal on the tile` : 'xbind keeps no sign-in for it' };
  return { text: 'No saved sign-in', tone: '', needs: false, title: 'Save one here, or sign in on each tile' };
}

// ownChip: the column's word on a CLI's own login in the person's home (agent-signin-own.js words)
const ownChip = (own, name) => ({ text: own.via === 'chatgpt' ? 'ChatGPT, signed in in your home' : 'Signed in in your home', tone: 'ok', needs: false,
  title: `${name || 'The agent'}'s own login in your home on this workspace: your sessions on your own tiles and on the tiles you trust use it` });

/**
 * personRows({providers, prefs, signins, policy}): one row a coding agent —
 * {id, name, version, hidden, isDefault, picked, off, row} — the ones the
 * workspace shows first, in the catalog's order, then those it switched
 * off (off). isDefault: what a new session starts — the person's pick
 * (picked), else the row xbind says is the default.
 */
export function personRows({ providers, prefs, policy }) {
  const ps = Array.isArray(providers) ? providers.filter((p) => p && p.id) : [];
  const hs = (prefs && prefs.harnesses) || {};
  // the default: the person's own pick, else xbind's answer (GET /agent/providers' `default`, D342) — never decided here
  const rows = ps.map((p) => ({ id: p.id, name: p.name || p.id, version: p.version || '', row: p,
    hidden: prefs ? !!(hs[p.id] && hs[p.id].hidden) : !!p.hidden, isDefault: !!prefs && (prefs.harness ? prefs.harness === p.id : !!p.default),
    picked: !!prefs && prefs.harness === p.id, off: !isShown(policy, p.id) }));
  return [...rows.filter((r) => !r.off), ...rows.filter((r) => r.off)];
}

/** OFF_WORDS: a coding agent the workspace's admins switched off. */
export const OFF_WORDS = 'Switched off for this workspace by its admins';

/**
 * modeChoice(row, saved): the mode a new session starts in — {value,
 * options: [{value, name}], never: [name]}. The first option ('') is the
 * coding agent's own default; a bypass (explicit) mode is never a default
 * (the launcher's rule: agent-prefs.js startWith), so it is named in
 * `never` instead.
 */
export function modeChoice(row, saved) {
  const ms = ((row && row.modes) || []).filter((m) => m && m.id);
  const def = ms.find((m) => m.id === (row && row.defaultMode));
  const options = [{ value: '', name: `The agent's own default${def ? ` (${def.name || def.id})` : ''}` }, ...ms.filter((m) => !m.explicit).map((m) => ({ value: m.id, name: m.name || m.id }))];
  const cur = saved && typeof saved.mode === 'string' ? saved.mode : '';
  return { value: options.some((o) => o.value === cur) ? cur : '', options, never: ms.filter((m) => m.explicit).map((m) => m.name || m.id) };
}

/** neverWords(names, agent): why a bypass mode isn't offered as a default. */
export const neverWords = (names, agent) => `Not offered as a default: ${names.join(', ')}. ${names.length === 1 ? 'It skips' : 'They skip'} every check ${agent} has of its own; pick ${names.length === 1 ? 'it' : 'one'} in a session when you want it.`;
