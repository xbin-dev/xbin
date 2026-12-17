/**
 * agent-signins.js — the saved coding-agent sign-ins as a client uses them
 * (D230; docs/agent-signins.md, docs/protocol/signins.md): the calls to
 * /api/xbin/agent/signins and the words for what they answer. No lit, no
 * DOM: <bx-agent-signin> draws with it, and node tests it
 * (hack/agent-signins.test.mjs).
 *
 * Nothing here ever holds a saved secret: a pasted key goes from the field
 * into one request body and is dropped; the guided sign-in's token never
 * leaves xbind.
 */

const BASE = '/api/xbin/agent/signins';

/** An API refusal: `status`, and `message` — the server's own words. */
export class SigninsError extends Error {
  constructor(status, message, data = null) { super(message); this.status = status; this.data = data; } // data: the refusal's body
}

async function call(fetchFn, method, path, body) {
  let res;
  try {
    res = await fetchFn(BASE + path, { method, headers: body ? { 'Content-Type': 'application/json' } : undefined, body: body ? JSON.stringify(body) : undefined });
  } catch (e) {
    throw new SigninsError(0, 'xbind could not be reached — check the connection and try again.');
  }
  let data = null;
  try { data = await res.json(); } catch { /* an empty body */ }
  if (!res.ok) throw new SigninsError(res.status, (data && data.error) || `the request failed (${res.status})`, data);
  return data || {};
}

/**
 * signinsApi(fetchFn?): the calls. Each resolves to the route's answer or
 * rejects with a SigninsError.
 */
export function signinsApi(fetchFn = (...a) => fetch(...a)) {
  const c = (m, p, b) => call(fetchFn, m, p, b);
  const id = (s) => encodeURIComponent(s);
  return {
    list: (tile) => c('GET', tile ? `?tile=${id(tile)}` : ''),
    paste: (harness, secret, name, makeDefault) => c('POST', '', { harness, secret, ...(name ? { name } : {}), ...(makeDefault ? { default: true } : {}) }),
    rename: (sid, name) => c('PUT', `/${id(sid)}`, { name }),
    makeDefault: (sid) => c('PUT', `/${id(sid)}`, { default: true }),
    remove: (sid) => c('DELETE', `/${id(sid)}`),
    dismissNotice: () => c('DELETE', '/notice'),
    uses: () => c('GET', '/uses'),
    guided: (harness, name, makeDefault) => c('POST', '/guided', { harness, ...(name ? { name } : {}), ...(makeDefault ? { default: true } : {}) }),
    code: (flow, code) => c('POST', `/guided/${id(flow)}`, { code }),
    cancel: (flow) => c('DELETE', `/guided/${id(flow)}`),
    people: () => c('GET', '/people'),
    revoke: (user, sid) => c('DELETE', `/people/${id(user)}/${id(sid)}`),
    setPolicy: (enabled) => c('PUT', '/policy', { enabled }),
    setTrustPolicy: (trust) => c('PUT', '/policy', { trust }),
    // basis: the question's own (here.trust.basis) — a tile that changed since is 409 {changed, trust}; shown: what this page's
    // card and dialog say trusting means (TRUST_SHOWN) — a page from before it meant the home too sends none, and is told to reload
    trust: (tile, basis) => c('POST', '/trust', { tile, basis, shown: TRUST_SHOWN }),
    untrust: (tid) => c('DELETE', `/trust/${id(tid)}`),
    forgetHome: (hid) => c('DELETE', `/homes/${id(hid)}`), // "forget this tile's home" (D245, D255) → {ok, tile, ended}
    // which home on a tile (D255): {home: {mode, ask?, choice?, trusted?, trust?, fresh?}} — ask: no answer yet, ask first
    home: (tile) => c('GET', `/home?tile=${id(tile)}`),
    // the answer: "fresh" — a fresh home here (withdraws a trust there) — or "trust", for the question as it was shown (its basis)
    chooseHome: (tile, choice, basis) => c('PUT', '/home', { tile, choice, ...(choice === 'trust' ? { basis, shown: TRUST_SHOWN } : {}) }),
    forgetKept: (user, hid) => c('DELETE', `/homes/${id(hid)}?of=${encodeURIComponent(user)}`), // admins: a copy kept from a deleted account
  };
}

/** harnessOf(view, id): one coding agent's row of GET /agent/signins. */
export const harnessOf = (view, id) => (view?.harnesses || []).find((h) => h.id === id) || null;

/**
 * whyNot(view): why nothing can be saved right now, as a sentence that says
 * what to do — or '' when it can.
 */
export function whyNot(view) {
  if (!view) return '';
  if (!view.available) return view.why || 'This workspace keeps no saved sign-ins.';
  if (view.policy && !view.policy.enabled) {
    return view.policy.locked ? 'Saving sign-ins is switched off for this workspace by its host.' : 'Saving sign-ins is switched off for this workspace — a workspace admin can switch it on.';
  }
  if (view.vault === 'sealed') return 'The workspace vault is sealed: saved sign-ins can be used and changed again once an admin unseals it.';
  if (view.vault === 'locked') return 'The workspace vault is not set up yet, and a sign-in is never kept unsealed — an admin sets the vault up first.';
  return '';
}

/** kindWords(kind): a sign-in's kind for people. */
export const kindWords = (kind) => ({ 'setup-token': 'subscription token', 'access-token': 'workspace access token' })[kind] || 'API key';

/** ACCESS_TOKEN_WHO: who can have a ChatGPT workspace access token (Codex's access-token kind), said where one is pasted. */
export const ACCESS_TOKEN_WHO = "An at-… token is a ChatGPT workspace access token, for ChatGPT Business and Enterprise: a member makes one on the workspace admin console's Access tokens page, once the workspace's owner allows them; it lasts as long as the owner's policy says. A Plus or Pro account signs in with ChatGPT instead.";

const DAY = 86400000;

/** dayWords(ms, now): "today", "yesterday", "12 days ago", or the date. */
export function dayWords(ms, now = Date.now()) {
  if (!ms) return 'never';
  const days = Math.floor((startOfDay(now) - startOfDay(ms)) / DAY);
  if (days <= 0) return 'today';
  if (days === 1) return 'yesterday';
  if (days < 60) return `${days} days ago`;
  return new Date(ms).toISOString().slice(0, 10);
}

function startOfDay(ms) { const d = new Date(ms); d.setHours(0, 0, 0, 0); return d.getTime(); }

/**
 * expiryWords(sg, now): what to say of a sign-in's expiry — '' while it is
 * far off or unknown, "expires in 12 days" from 30 days before, "expired".
 */
export function expiryWords(sg, now = Date.now()) {
  if (!sg?.expiresAt) return '';
  const left = sg.expiresAt - now;
  if (left <= 0) return 'expired — sign in again';
  const days = Math.ceil(left / DAY);
  if (days > 30) return '';
  return days === 1 ? 'expires tomorrow' : `expires in ${days} days`;
}

/**
 * signinChip(sn, provider): the header's word on what a session signs in
 * with, from its row's or its notice's `signin` ({source, name?, why?}) —
 * {text, title, tone} or null when there is nothing to say. tone: '' |
 * 'warn' (a saved sign-in that was left out).
 */
export function signinChip(sn, provider = 'the agent') {
  if (!sn || !sn.source) return null;
  const left = sn.why ? ` Your saved sign-in ${sn.name || ''} isn't used here: ${sn.why}.`.replace('  ', ' ') : '';
  if (sn.trust && sn.source !== 'saved') { // it waits for "I trust this tile's source": said as that, not as a fault
    return { text: 'saved sign-in waits for your trust', title: left.trim(), tone: 'warn' };
  }
  switch (sn.source) {
    case 'saved':
      // (a session the workspace agent started names none: it was ticked, and named, on that start's approval)
      return sn.name ? { text: `your saved sign-in: ${sn.name}`, title: `${provider} runs on the sign-in you saved with xbind (${sn.name}).`, tone: '' }
        : { text: 'your saved sign-in', title: `${provider} runs on the saved sign-in you ticked for this start.`, tone: '' };
    case 'home':
      return { text: "this tile's own login", title: `${provider} runs on the login it has in your home on this workspace.${left}`, tone: sn.why ? 'warn' : '' };
    case 'connector':
      return sn.why ? { text: 'saved sign-in not used', title: left.trim(), tone: 'warn' } : null; // the connector's own chip says the rest
    default:
      return sn.why ? { text: 'saved sign-in not used', title: left.trim(), tone: 'warn' } : null;
  }
}

/** namesWords(names, more): "bob", "bob and carol", "bob, carol and dave", "bob, carol, dave and 2 more". */
export function namesWords(names = [], more = 0) {
  const all = more > 0 ? [...names, `${more} more`] : [...names];
  if (all.length <= 1) return all[0] || '';
  return `${all.slice(0, -1).join(', ')} and ${all[all.length - 1]}`;
}

/**
 * trustWords(trust, harness, without, all): the words of "I trust this
 * tile's source" (D230) — xbind's question (a row's `trust`: {tile, name?,
 * basis, ownerKind, owner?, ownerName?, admin?, editors?, names?, past?,
 * pastUntil?, means, allowed, forbidden?}), for the tile's card and for the trust line of a start's
 * approval. People are named by their ACCOUNT ID — what xbind enforces —
 * with the display name beside it, never instead: a display name is its
 * bearer's to set.
 *
 *   title    "Use your Claude Code sign-in on this tile?"
 *   whose    whose tile it is, who can change it, and who could before
 *            and can't now (`past`, until `pastUntil`: what they left in
 *            it is still there — D245): three of each and "N more" —
 *            everyone with `all` (the person must be able to see everyone
 *            they trust: more > 0 means "show all" first)
 *   more     how many are not shown
 *   risk     what trusting means, in two sentences — two things: the
 *            sign-in is used here, and the tile's code can change the
 *            person's home (D245)
 *   trust, without   the two choices — of equal weight
 *   then     what the agent runs on without the sign-in ('own' |
 *            'connector' | anything else: signed out)
 *   line     the approval's trust line; unticked what leaving it means
 *   forbidden  why it can't be trusted here ('' when it can)
 */
export function trustWords(trust, harness = 'coding agent', without = '', all = false) {
  const t = trust || {};
  const beside = (id, name) => (name && name !== id ? `${id} (${name})` : `${id}`);
  const owner = beside(t.owner || '', t.ownerName);
  const whose = t.ownerKind === 'you' ? 'This tile is yours.' : t.ownerKind === 'person' ? `This tile belongs to ${owner}.`
    : t.ownerKind === 'org' ? `This tile belongs to the org ${owner}.` : t.admin ? 'This tile belongs to the workspace, which you administer.' : 'This tile belongs to the workspace.';
  const everyone = (t.editors || []).map((id) => beside(id, (t.names || {})[id]));
  const shown = all ? everyone : everyone.slice(0, 3);
  const eds = namesWords(shown, everyone.length - shown.length);
  // someone who can change it because they can write a tile it lies in is said so: "bob (through apps/crm)"
  const via = t.through || {};
  const everyoneVia = (t.editors || []).map((id) => `${beside(id, (t.names || {})[id])}${via[id] ? ` (through ${via[id]})` : ''}`);
  const edsVia = namesWords(all ? everyoneVia : everyoneVia.slice(0, 3), everyone.length - shown.length);
  const who = eds ? `${edsVia} can ${t.ownerKind === 'you' || t.admin ? '' : 'also '}change it.` : '';
  // who could before and can't now — a former workspace admin among them could change every tile; "and others": the record was full
  const wasAdmin = new Set(t.pastAdmins || []);
  const before = (t.past || []).map((id) => `${beside(id, (t.names || {})[id])}${wasAdmin.has(id) ? ' (was a workspace admin)' : ''}`);
  const beforeShown = all ? before : before.slice(0, 3);
  const until = t.pastUntil ? ` until ${new Date(t.pastUntil).toISOString().slice(0, 10)}` : ' before';
  const beforeNames = [namesWords(beforeShown, before.length - beforeShown.length), t.pastMore ? 'others' : ''].filter(Boolean).join(' and ');
  const was = before.length || t.pastMore ? `${beforeNames} could change this tile's code${until}; trusting it means you trust what is in it.` : '';
  return {
    title: `Use your ${harness} sign-in on this tile?`,
    whose: [whose, who, was].filter(Boolean).join(' '),
    more: everyone.length - shown.length + before.length - beforeShown.length,
    showAll: `Show all ${everyone.length + before.length}`,
    risk: `Trusting means your sign-in is used here and this tile's code can read and change your home. People who can change this tile could read it and use your ${harness} account.`,
    trust: 'Trust this tile — use my sign-in',
    without: 'Start without my sign-in',
    then: without === 'own' ? "Without it, the agent uses this tile's own login." : without === 'connector' ? "Without it, the agent runs on the workspace's model."
      : 'Without it, the agent starts signed out — you can sign in on this tile.',
    line: "I trust this tile's source",
    unticked: 'Tick both, or the session starts without your sign-in.',
    untrusted: 'Without it, the session starts without your sign-in.', // (D268: its Start accepts the sign-in, trust is this line)
    forbidden: t.allowed === false ? `${t.forbidden || "Trusting a tile's source is switched off for this workspace"}.` : '',
  };
}

/** CONFINED: what an admin is told about a session on a tile's fresh home (D245, D255): it is a member's. */
export const CONFINED = "This session is confined like a member's until you trust this tile: it sees the workspace read-only through the tiles you may read, can't mount or open new namespaces, and isn't given the host's network. Trusting the tile gives new sessions here an admin's sandbox again.";

/** TRUST_SHOWN: what this page's trust card and home question say trusting means — sent with the answer (signins.TrustShown). */
export const TRUST_SHOWN = 'signin+home';

/** HOME_DOCS: where the home rule is explained (D245, D255). */
export const HOME_DOCS = '/docs/agent-signins.md#your-home-on-a-tile-that-isnt-only-yours';

/** fmtBytes(n): "12 KB", "3.4 MB" — '' for an unknown size. */
export function fmtBytes(n) {
  if (!(n >= 0)) return '';
  if (n < 1024) return `${n} B`;
  const u = ['KB', 'MB', 'GB', 'TB'];
  let v = n / 1024, i = 0;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return `${v >= 10 || Number.isInteger(v) ? Math.round(v) : v.toFixed(1)} ${u[i]}`;
}

/** isFresh(home): a session's home is its tile's fresh home ("copy": what D245 called it, and what a past session recorded). */
export const isFresh = (home) => !!home && (home.mode === 'fresh' || home.mode === 'copy');

/**
 * homeLoginNote(home): what a sign-in offer on an agent tab says first
 * when the session is on the tile's fresh home (D255) — a login made on
 * this tile, in a terminal or by the coding agent's own CLI, is written to
 * that home, which the tile's code can read ('' otherwise: the real home
 * is the person's own, a sign-in xbind saves is in the vault).
 */
export function homeLoginNote(home) {
  return isFresh(home) ? "This session has this tile's fresh home: signing in here stores the login in it, where this tile's code can read it." : '';
}

/**
 * homeWords(home): the words for which home a session mounts (D255) — a
 * session row's `home`, or GET /agent/signins/home's ({mode: own | fresh,
 * why?, kept?, ask?, choice?, trusted?, confined?, unsandboxed?, trust?,
 * docs}). On a tile whose source isn't only the person's and that they
 * have not trusted, their sessions have a fresh home: one of its own for
 * that tile, nothing of the real one.
 *
 *   text     "home: yours" | "home: fresh here"
 *   short    the narrow bar's: "home: fresh"
 *   long     the dialog's title
 *   title    the tooltip: what it is, in a sentence or two
 *   tone     '' | 'warn' (a workspace without sandboxes)
 *   docs     the link to the explanation
 *   about    the dialog's paragraphs
 *   change   the dialog's choices: trust (warned, armed — '' when the
 *            person can't), toFresh ("Use a fresh home here" — a trusted
 *            tile's), forget ("Forget this tile's home")
 *   trusted  what to say once they trusted it
 */
export function homeWords(home) {
  const h = home || {};
  const docs = h.docs || HOME_DOCS;
  if (!isFresh(h)) {
    return {
      text: 'home: yours', short: 'home: yours', long: 'Your home on this tile: yours', tone: h.unsandboxed ? 'warn' : '', docs,
      title: h.unsandboxed ? 'This workspace runs without sandboxes: every session uses your real home, and nothing protects it from a tile\'s code.'
        : h.trusted ? 'You trust this tile: sessions here have your real home, read and written, and xbin uses your saved sign-in here.'
          : 'This session has your real home: what you write under ~ is in your home on every tile.',
      about: h.trusted ? ['You trust this tile: sessions here have your real home, read and written, and xbin uses your saved sign-in here.',
        'Use a fresh home here instead: nothing from your home is visible to this tile, and your sessions here that have your real home are ended — this one too.'] : [],
      change: { trust: '', toFresh: h.trusted ? 'Use a fresh home here' : '', forget: '' },
      trusted: '',
    };
  }
  const t = h.trust;
  const about = [
    'This session has a fresh home for this tile: nothing from your home is visible to this tile, and what you set up here stays here.',
    `Why: ${h.kept ? 'this session started on this tile\'s own home and stays on it — a new session is judged anew' : (h.why || 'this tile isn\'t only yours, and you haven\'t said you trust its source')}.`,
  ];
  if (h.confined) about.push(CONFINED + (h.netInstead ? ` This session asked for the host's network and runs on "${h.netInstead}" instead.` : ''));
  if (t && t.allowed) {
    about.push("Trusting this tile means two things: xbin uses your saved sign-in here, and this tile's code can read and change your home — your git identity, SSH keys, logins. New sessions on this tile then have your real home; this one stays on its fresh home.");
  } else if (t) {
    about.push(`${t.forbidden || "Trusting a tile's source is switched off for this workspace"}.`);
  }
  return {
    text: 'home: fresh here', short: 'home: fresh', long: 'Your home on this tile: fresh', tone: '', docs,
    title: `Nothing from your home is visible to this tile; what you set up here stays here.${h.confined ? ` ${CONFINED}` : ''}`.trim(),
    about,
    change: { trust: t && t.allowed ? 'Trust this tile' : '', toFresh: '', forget: "Forget this tile's home" },
    trusted: 'Trusted. New sessions on this tile have your real home; the ones already open stay on their fresh home until you start them again.',
  };
}

/**
 * encryptionWords(home): how a session's home is kept on the host's disk
 * (D254) — the row's `home.encryption` ("encrypted" | "not encrypted yet" |
 * "not encrypted": the root token's home) and `home.encryptionWhy`. Shown
 * as an element of its own beside the home's words, never joined to them.
 * Empty text when the row says nothing about it.
 *
 *   text   the words ("encrypted", "not encrypted yet", "not encrypted")
 *   icon   lock | unlock
 *   tone   '' | 'warn' (not encrypted)
 *   title  the tooltip: what it means, and why not when it is not
 */
export function encryptionWords(home) {
  const h = home || {};
  if (!h.encryption) return { text: '', icon: '', tone: '', title: '' };
  if (h.encryption === 'encrypted') {
    return { text: 'encrypted', icon: 'lock', tone: '',
      title: 'Your home is stored encrypted on this host, with the workspace\'s vault: it is mounted only inside your sessions.' };
  }
  return { text: h.encryption, icon: 'unlock', tone: 'warn',
    title: `Your home is stored unencrypted on this host${h.encryptionWhy ? `: ${h.encryptionWhy}` : ''}.` };
}

/**
 * homeChoiceWords(q, all): the question asked before a person's first
 * session on a tile that isn't only theirs (D255) — xbind's question (a
 * home's `trust`: {tile, name?, basis, ownerKind, owner?, ownerName?,
 * admin?, editors?, names?, through?, past?, pastUntil?, pastAdmins?,
 * pastMore?, allowed, forbidden?}). Each fact is its own row and each
 * person their own chip — account id, the display name beside it, never
 * instead. Three of each are shown until `all` (the trust choice waits
 * until everyone has been shown).
 *
 *   title, intro
 *   facts    [{key, label, chips: [text…]}]: tile, owner, can change, could before
 *   more     how many people are not shown yet; showAll its button
 *   fresh    {label, line}: the primary choice, never warned
 *   trust    {label, risk}: the warned, armed one ('' label when the
 *            workspace doesn't let people trust: forbidden says why)
 *   cancel
 */
export function homeChoiceWords(q, all = false) {
  const t = q || {};
  const beside = (id, name) => (name && name !== id ? `${id} (${name})` : `${id}`);
  const names = t.names || {}, via = t.through || {}, wasAdmin = new Set(t.pastAdmins || []);
  const owner = t.ownerKind === 'you' ? 'you' : t.ownerKind === 'person' ? beside(t.owner || '', t.ownerName)
    : t.ownerKind === 'org' ? `org ${beside(t.owner || '', t.ownerName)}` : t.admin ? 'the workspace (you administer it)' : 'the workspace';
  const editors = (t.editors || []).map((id) => `${beside(id, names[id])}${via[id] ? ` through ${via[id]}` : ''}`);
  const past = (t.past || []).map((id) => `${beside(id, names[id])}${wasAdmin.has(id) ? ' (was a workspace admin)' : ''}`);
  const cut = (xs) => (all ? xs : xs.slice(0, 3));
  const facts = [{ key: 'tile', label: 'Tile', chips: [t.name, t.tile].filter(Boolean) }, { key: 'owner', label: 'Owner', chips: [owner] }];
  if (editors.length) facts.push({ key: 'editors', label: 'Can change its code', chips: cut(editors) });
  if (past.length || t.pastMore) {
    facts.push({ key: 'past', label: 'Could change it before', chips: [...cut(past), ...(t.pastMore ? ['and others'] : []),
      ...(t.pastUntil ? [`until ${new Date(t.pastUntil).toISOString().slice(0, 10)}`] : [])] });
  }
  const more = editors.length - cut(editors).length + past.length - cut(past).length;
  return {
    title: 'Which home on this tile?',
    intro: past.length || t.pastMore ? "This tile isn't only yours: someone else could change its code before. Choose what its code may see of your home."
      : "This tile isn't only yours: someone else owns it or can change its code. Choose what its code may see of your home.",
    facts, more, showAll: `Show all ${editors.length + past.length}`,
    fresh: { label: 'Use a fresh home here', line: 'Nothing from your home is visible to this tile. What you set up here stays here.' },
    trust: {
      label: t.allowed === false ? '' : 'Trust this tile',
      risk: "Trusting means this tile's code can read and change your home — your git identity, SSH keys, logins — and xbin uses your saved sign-in here. People who can change this tile could read them.",
    },
    forbidden: t.allowed === false ? `${t.forbidden || "Trusting a tile's source is switched off for this workspace"}.` : '',
    cancel: 'Cancel',
  };
}

/**
 * homeAboutWords(home, was, tile, row): the home chip's dialog (D255) — the
 * tile's home for the person now (GET /agent/signins/home → home), this
 * session's own (`was`, fixed at its start), the tile, and its fresh home
 * row (forget). Laid out as the question's sheet is: labelled rows, each
 * value a chip (no "·"), then one short line per fact; a warning only on
 * the trust action.
 *
 *   title, facts (as homeChoiceWords'), lines [text…]
 *   trust    {label, risk, then} | null: the warned, armed action
 *   forbidden  why there is no trust action ('' none)
 *   toFresh  {label, line} | null: back from trust to a fresh home
 *   forget   the forget action's label ('' none); docs
 */
export function homeAboutWords(home, was, tile, row) {
  const h = home || {};
  const w = homeWords(h);
  const q = h.trust || null;
  const facts = q ? homeChoiceWords(q, true).facts : [{ key: 'tile', label: 'Tile', chips: [tile || ''] }];
  const lines = [];
  if (isFresh(h)) {
    lines.push('This session sees a fresh home for this tile: nothing from your home. What you set up here stays here.');
    if (h.kept) lines.push('It started on this tile\'s own home and stays on it: a new session is judged anew.');
    if (h.confined) lines.push("You're an admin: until you trust this tile, sessions here are confined like a member's — the workspace read-only, no mounts, not the host's network.");
    if (h.netInstead) lines.push(`It asked for the host's network and runs on "${h.netInstead}" instead.`);
  } else if (h.trusted) {
    lines.push('This session sees your real home, read and written: you trust this tile. xbin uses your saved sign-in here.');
  }
  if (was && isFresh(was) && !isFresh(h)) lines.push('This session started on the fresh home and stays on it; new sessions here have your real home.');
  if (was && !isFresh(was) && isFresh(h)) lines.push('This session has your real home: it started before. New sessions here have the fresh home.');
  const canTrust = isFresh(h) && q && q.allowed;
  return {
    title: w.long, facts, lines,
    trust: canTrust ? { label: 'Trust this tile', risk: homeChoiceWords(q).trust.risk, then: 'New sessions here then have your real home; this one stays on its fresh home.' } : null,
    forbidden: isFresh(h) && q && !q.allowed ? `${q.forbidden || "Trusting a tile's source is switched off for this workspace"}.` : '',
    toFresh: w.change.toFresh ? { label: w.change.toFresh, line: 'Nothing from your home is visible to this tile again; your sessions here with your real home are ended.' } : null,
    forget: row ? (w.change.forget || "Forget this tile's home") : '',
    docs: w.docs,
  };
}

/** homeOf(req): a workspace agent's start's home as xbind previewed it (preview.session.home: {mode, trust?}), or null (D255). */
export function homeOf(req) {
  const h = req && req.kind === 'session' && req.preview && req.preview.session && req.preview.session.home;
  return h && typeof h === 'object' ? h : null;
}

/** homeQuestion(req): the start's Home line's question — the tile isn't the person's and they haven't trusted it — or null. */
export function homeQuestion(req) {
  const h = homeOf(req);
  return h && (h.mode === 'fresh' || h.mode === 'copy') && h.trust && typeof h.trust === 'object' ? h.trust : null;
}

/**
 * homeBody(req, ticks, body): an approval's body with its Home line's
 * answer (D255) — home "fresh" (preselected) or "trust" (with what
 * trusting means as the sheet said it) — and the sign-in's trust tick only
 * with "Trust this tile". A start with no Home line: the body as it is.
 */
export function homeBody(req, ticks, body) {
  if (!homeQuestion(req)) return body;
  const trust = !!ticks && ticks.home === 'trust';
  const out = { ...body, home: trust ? 'trust' : 'fresh' };
  if (trust) out.shown = TRUST_SHOWN;
  else delete out.trust;
  return out;
}

/**
 * homeCopyWords(row): one of the person's homes on tiles in their list (GET
 * /agent/signins → homes: {id, tile, name?, created, bytes, sessions,
 * gone?, before?, unused}). `gone`: the tile it was kept for is not there
 * any more — deleted, or made again at its path. `before`: the row is the
 * copy of their home an earlier xbin (v0.3.82–85) kept for the tile — kept
 * as it was, never used (its id ends ".before"). xbind never removes one on
 * its own: it is kept until the person forgets it. A tile that is moved or
 * renamed keeps its home.
 * `encrypted`: kept inside the person's encrypted home (its size as last
 * measured at `bytesAt` when that is not now). `kept`: the tile's
 * UNENCRYPTED home from before the person's home was encrypted — kept as it
 * was, never used again (its id ends ".kept").
 */
export function homeCopyWords(copy) {
  const c = copy || {};
  const size = fmtBytes(c.bytes);
  const tile = c.tile || 'this tile';
  if (c.kept) {
    return {
      what: `Kept unencrypted${size ? ` — ${size}` : ''}`,
      state: c.gone ? 'its tile is gone — kept until you forget it' : 'kept as it was, not used',
      before: "Kept unencrypted: this tile's home from before your home was encrypted — not carried over; its files are on this host unencrypted, kept until you forget it. Your sessions on this tile have a new home, kept in your encrypted home.",
      forget: 'Forget this copy',
      confirm: `Delete the unencrypted copy of ${tile}'s home kept on this host${size ? ` (${size})` : ''}? It can't be brought back. Your real home, and this tile's home in your encrypted home, are not touched.`,
      enc: '', sizeAt: '',
    };
  }
  if (c.before) {
    return {
      what: `Kept from before${size ? ` — ${size}` : ''}`,
      state: c.gone ? 'its tile is gone — kept until you forget it' : 'kept as it was, not used',
      before: "Kept from before: this tile's copy of your home from an earlier version — it may hold copies of files from your real home that were changed here (keys, logins, history).",
      forget: 'Forget this copy',
      confirm: `Delete the copy of your home kept from before for ${tile}${size ? ` (${size})` : ''}? It can't be brought back. Your real home, and this tile's fresh home, are not touched.`,
      enc: '', sizeAt: '',
    };
  }
  const state = c.gone ? 'its tile is gone — kept until you forget it'
    : c.unused ? 'kept, not used while you trust this tile'
      : c.sessions > 0 ? `in use by ${c.sessions} session${c.sessions === 1 ? '' : 's'}` : 'used by your sessions on this tile';
  return {
    what: `${c.tile || 'This tile'}'s home for you${size ? ` — ${size}` : ''}`,
    state,
    before: '',
    forget: "Forget this tile's home",
    confirm: `Delete ${c.tile || 'this tile'}'s home for you${size ? ` (${size})` : ''} — what you set up there? Your real home is not touched.${c.sessions > 0 ? ` Your ${c.sessions} session${c.sessions === 1 ? '' : 's'} on it will be ended.` : ''}`,
    // kept in your encrypted home (D254): a chip of its own; a size as last
    // measured says when (the vault is sealed, or it was not measured now)
    enc: c.encrypted ? 'encrypted' : '',
    sizeAt: c.encrypted && c.bytesAt && size ? `as measured ${new Date(c.bytesAt).toISOString().slice(0, 16).replace('T', ' ')} UTC` : '',
  };
}

/**
 * offerWords(signin): a start's sign-in on xbin's approval (sessionRows'
 * signin: {offer, name, without}) — a session the workspace agent starts
 * has the person's saved sign-in only by their approval of that start:
 *
 *   runs      what the session runs on without the sign-in
 *   line      an older xbind's start: the line to tick (the sign-in's label is drawn after it)
 *   warn      …and why it is a warned line, in one sentence
 *
 * and where approving the start is accepting it (D268: signInWithStart) —
 * a red warning, no tick:
 *
 *   fact      what the session runs on, stated (the sign-in's name drawn after it, a chip of its own)
 *   risk      why that is a risk, in one sentence
 *   optOut    the sheet's one quiet control to start without it
 *   optedOut  what the sheet then says instead
 *   optIn     the control that takes the opt-out back
 */
export function offerWords(signin) {
  const name = (signin && signin.name) || 'coding agent';
  const w = signin && signin.without;
  const runs = w === 'connector' ? "Runs on the workspace's model." : w === 'own' ? `Runs on this tile's own ${name} login.`
    : w === 'needed' ? `Starts signed out: ${name} isn't served by the workspace's model here.` : "Runs without your saved sign-in.";
  return {
    runs,
    line: `Use my ${name} sign-in for this session`,
    warn: 'Your workspace agent directs this session: what it tells the coding agent could expose your sign-in.',
    fact: `This session runs on your ${name} sign-in.`,
    risk: 'Your workspace agent directs it and reads what it prints, so what it tells the coding agent could expose your sign-in.',
    optOut: 'Start without my sign-in',
    optedOut: `Starts without your sign-in. ${runs}`,
    optIn: 'Use my sign-in',
  };
}

/**
 * savedHint(prov): the launcher's words for a provider row's `saved` (GET
 * /agent/providers): what a session started now would sign in with — ''
 * when the person has no saved sign-in for it.
 */
export function savedHint(prov) {
  const s = prov?.saved;
  if (!s) return '';
  if (s.inject) return `your saved sign-in: ${s.name}`;
  return s.trust ? `saved sign-in ${s.name} — xbin asks first whether you trust this tile's source` : `saved sign-in ${s.name} not used here — ${s.why}`;
}

/**
 * startSignInWords(h): a brief's or a plan line's words for one harness of
 * GET /delegate/start-defaults ({name, signIn}) — {text, needs}
 * where needs is true when the person has to sign in first.
 */
export function startSignInWords(h) {
  const name = h?.name || 'the coding agent';
  switch (h?.signIn) {
    case 'saved': return { text: h.needsTicket === false ? `your saved ${name} sign-in` : `your saved ${name} sign-in, once you approve the start`, needs: false };
    case 'connector': return { text: "the workspace's model — no sign-in needed", needs: false };
    case 'own': return { text: `the ${name} login on this workspace`, needs: false };
    case 'needed': return { text: `needs your ${name} sign-in`, needs: true };
    default: return { text: '', needs: false };
  }
}

/**
 * nextStep(err): what to do about a refusal of the guided sign-in or a
 * paste, after the server's own words — '' when those say it all.
 */
export function nextStep(err) {
  switch (err?.status) {
    case 0: return '';
    case 409: return '';
    case 429: return 'Wait a minute, then start again.';
    case 502: return 'Start again; if it keeps failing, paste a key instead or sign in on the tile in a terminal.';
    case 503: return 'Ask a workspace admin to unseal the vault.';
    case 504: return 'Start again.';
    default: return '';
  }
}
