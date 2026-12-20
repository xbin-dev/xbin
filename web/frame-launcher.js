/**
 * frame-launcher.js — how you start a session in the terminal window,
 * extracted from bx-frame (markup, styles and the per-browser helpers: the
 * frame is at its size budget). One `+` menu and a first-open card chooser
 * both offer the same set — Bash, or one of the coding-agent providers — plus
 * the tile's RECENT agent sessions: the transcripts kept when a session
 * ended (GET /agent/history). Open one read-only, or resume it where the
 * agent can reopen its own session (`loadable`). `f` is the BxFrame; this
 * reads its state and calls its handlers. Picking a provider eager-creates
 * the agent session so its model/mode pickers load before the first prompt
 * (bx-agent). Where VM sandboxes can run, the chooser also sets whether new
 * sessions on the tile start in one — a per-user, per-tile choice
 * (wantVM) that the title bar's ⧉ VM toggle updates too. The tile-wide live
 * reload state (frame-deploy.js) loads with the rest of the tile state, and
 * the chooser leads with its banner while live reload is paused. A coding
 * agent the person hid (Shown to me off, D340: harness-hidden.js) is left
 * out of the cards and the menu, under one "Hidden by you" fold — which
 * still starts it, and leads to the setting. And how the tabs follow the
 * sessions: a listing (listed), a tab's element saying its session
 * (gotSession, restartAgent's answer: claimed, one tab per session).
 */
import { html, css, nothing } from 'lit';
import { prettyLink } from '/vendor/agent-pretty.js'; // Show Pretty (D364)
import { loadHold } from '/vendor/frame-hold.js';
import { uid, makeStore, tabsFrom, claimTab } from '/vendor/term-sessions.js';
import { llmHint } from '/vendor/agent-fold.js';
import { agentPrefs } from '/vendor/agent-prefs.js';
import { loadDeployIfShown, launchBanner, launchTarget, targetQuery, targetRefused, keepTargets, sessionEcho } from '/vendor/frame-deploy.js';
import { mountedFrames } from '/vendor/events-socket.js';
import { plainDraft, DRAFT_FROM } from '/vendor/agent-chrome-words.js';
import { splitHidden, openHarnessSettings, onPrefsChanged, HIDDEN } from '/vendor/harness-hidden.js';
import '/vendor/bx-agent-jobs.js'; // the start page's Scheduled table (D346)
import { recentMenu, openSessionTrace, TRACE_WORDS } from '/vendor/agent-trace.js'; // a recent session's Diagnose context (D355)

const prefs = makeStore();
// the person changed what they are offered (the settings window's Coding agents): every launcher draws again
onPrefsChanged(() => { for (const f of mountedFrames) f.requestUpdate?.(); });

// The agent providers offered in a tile's launcher (id,name,login,modes,…):
// the harnesses the tile's orgs and the workspace allow there (?cwd=, D229;
// an xbind before it answers the whole catalog), fetched once per tile and
// shared by its frames — again after the rules change (an `agents` event).
// The harnesses that can't start there come along (&all=1), each with the
// reason in `unavailable`: notOffered(cwd) has them, for the chooser to say.
const _providers = new Map(), _rows = new Map();
export function agentProviders(cwd = '') {
  if (!_providers.has(cwd)) {
    _providers.set(cwd, fetch(`/api/xbin/agent/providers${cwd ? `?cwd=${encodeURIComponent(cwd)}&all=1` : ''}`).then((r) => (r.ok ? r.json() : [])).catch(() => [])
      .then((rows) => { _rows.set(cwd, rows); return rows.filter((p) => !p.unavailable); }));
  }
  return _providers.get(cwd);
}
export const notOffered = (cwd) => (_rows.get(cwd) || []).filter((p) => p.unavailable);
export function reloadProviders(f) {
  _providers.delete(f.src);
  if (f._providers) agentProviders(f.src).then((p) => { if (f.isConnected) f._providers = p; });
}

// The tile's past agent sessions, newest first — per frame, refetched when
// the directory changes (a session that ended is history now).
export const agentHistory = (cwd) => fetch(`/api/xbin/agent/history?cwd=${encodeURIComponent(cwd)}`).then((r) => (r.ok ? r.json() : [])).catch(() => []);
export function loadHistory(f) { agentHistory(f.src).then((h) => { if (f.isConnected) f._history = h; }); }

// The tile's persistent terminal layer: f._envOld when it was built on an
// older base image — the chooser and the title bar offer the base update
// before any terminal is open (GET /ws/term/env); f._envAuto when the
// workspace's base auto-update is on, so the chooser says the next session
// moves to it instead (D175). With the history, the tile state the window
// refreshes on open and on every directory change; the layer's state alone
// again on a `workspace-settings` event (an admin turned it on or off).
export const envStatus = (cwd) => fetch(`/ws/term/env?cwd=${encodeURIComponent(cwd)}`).then((r) => (r.ok ? r.json() : {})).catch(() => ({}));
export function loadEnvStatus(f) {
  // vm: whether a VM terminal can open here, and why not (the title bar's toggle)
  envStatus(f.src).then((s) => {
    if (f.isConnected) { f._vmStatus = s.vm || null; f._envOld = !!s.baseOutdated; f._envAuto = !!s.baseAutoUpdate; f.requestUpdate(); }
  });
}
export function loadTileState(f) {
  loadHistory(f);
  loadEnvStatus(f);
  prefs.loadVM(f.src).then((on) => { if (f.isConnected) { f._vmPref = on; f.requestUpdate(); } });
  agentPrefs().load().then(() => { if (f.isConnected) f.requestUpdate(); }); // the launcher's "last" entry (D229)
  agentProviders().then((all) => { _catalog = all; });
  loadDeployIfShown(f); // the live reload state: the chip, the offer, the banner below
  loadHold(f); // saves held while a coding agent works: the status bar's chip (D344)
}

// wantVM: whether a new session on this tile starts in a VM sandbox — the
// user's remembered choice for the tile, while VMs can run here at all.
export const wantVM = (f) => !!(f._vmPref && f._vmStatus?.available);
// rememberVM records that choice (the launcher's switch, the title bar's toggle).
export function rememberVM(f, on) {
  f._vmPref = on;
  prefs.saveVM(f.src, on);
  f.requestUpdate();
}

// The launcher's remembered choice: the person's, kept on the server
// (agent-prefs.js, D229) — in this browser too, as before it, for an xbind
// that keeps none.
export const lastKind = () => agentPrefs().lastKind();
export const rememberKind = (k) => agentPrefs().rememberKind(k);

// ago: a short relative time for a listing ("now", "3m", "2h", "4d").
function ago(iso) {
  const s = Math.max(0, (Date.now() - Date.parse(iso)) / 1000);
  if (s < 60) return 'now';
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}
const rowTitle = (r) => r.name || r.preview || `${r.provider} session`;
// a harness's name: among the tile's, else in the whole catalog — a past
// session of one the tile no longer allows still reads by its name
let _catalog = [];
const provName = (f, id) => [...(f._providers || []), ..._catalog].find((p) => p.id === id)?.name || id;
// providerName(f, id): a coding agent's name as the window knows it ("xbin Agent"), else its id — an agent tab
// with no name of its own is called by it
export const providerName = provName;

// openHistory shows a past session read-only: a <bx-agent> in history mode
// (no process, no id — never absorbed into a live row, term-sessions.js).
export function openHistory(f, row) {
  f._sessions = [...f._sessions, { key: uid(), ref: uid(), id: null, kind: 'agent', history: row.id, name: row.name || '', ended: true }];
  f._setActive(f._sessions.length - 1);
}

// openSession(f, id) → Promise<boolean>: show one of the person's sessions
// on this tile in the window (open({session}), D229) — its tab when it is
// live, its transcript (read-only, as Recent sessions opens it) when it has
// ended; false when it is neither (not theirs, another tile's, gone). A
// frame still restoring its window waits for that first: the restore
// would otherwise put the pref's tab back in view.
const SESSION_ID = /^[A-Za-z0-9_-]{1,64}$/;
export async function openSession(f, id) {
  id = String(id ?? '');
  if (!SESSION_ID.test(id)) return false;
  await f._restoring?.catch(() => { });
  const live = () => f._sessions.findIndex((t) => t.id === id && !t.ended);
  if (live() < 0) await f._relist();
  let i = live();
  if (i < 0) i = f._sessions.findIndex((t) => t.id === id || t.history === id); // its tab stayed after it ended, or its transcript is open
  if (i < 0) {
    const row = (await agentHistory(f.src)).find((r) => r.id === id);
    if (!row || !f.isConnected) return false;
    openHistory(f, row);
    i = f._sessions.length - 1;
  }
  f._setActive(i);
  await f.updateComplete; // (the frame then brings its tab to the front of its pane: open())
  return true;
}

// A tile's page asked for a session of another tile (or its own) to be
// shown — xbin.openSession, the message xbin:open-session {tile, session}.
// The shell answers when it can (bx-open-session, cancelable: taking it
// says the shell has the request — it finds or opens the tile and calls
// open({session}), or sets detail.refused for a tile its viewer doesn't
// list). A shell that doesn't take it — an older scaffold — still gets
// the session when the tile is on the page,
// and otherwise the link, which it follows as a plain link to the tile:
// only on the click that asked, so a page can't navigate the workspace by
// itself. Only a well-formed tile path and session id go up; whoever opens
// the window lists the viewer's own sessions, so the request grants nothing.
export function askOpenSession(f, d, reply) {
  const tile = typeof d.tile === 'string' ? d.tile.replace(/^\/+|\/+$/g, '') : '';
  const session = String(d.session ?? '');
  // (a new session with a draft is the workspace agent's dock's to ask for, through the shell — never a tile page's)
  if (!tile || tile.length > 512 || tile.split('/').some((s) => !s || s === '.' || s === '..') || !SESSION_ID.test(session) || session === 'new') return reply(false);
  const ev = new CustomEvent('bx-open-session', { bubbles: true, composed: true, cancelable: true, detail: { from: f.src, tile, session } });
  if (!f.dispatchEvent(ev)) return reply(!ev.detail.refused); // the shell took it
  const there = [...mountedFrames].find((x) => x.src === tile && !x.deployment && typeof x.open === 'function');
  if (there) return Promise.resolve(there.open({ session })).then((ok) => reply(ok !== false), () => reply(false));
  if (!navigator.userActivation?.isActive) return reply(false);
  reply(true);
  location.assign(`${location.pathname}?tile=${encodeURIComponent(tile).replace(/%2F/gi, '/')}&session=${session}`);
}

// openNew(f, draft) → Promise<true>: open({session: "new", draft}) — the
// window shows a new session's launcher over its panes, the coding agents
// the tile allows, with the person's words (draft: plain text, at most
// 8000 characters — never interpreted) beside them. Nothing starts until
// the person picks a coding agent; its composer then holds the words,
// unsent, for them to edit and Send (the workspace agent's "Hand this to
// the tile's own agent", D235).
export async function openNew(f, draft) {
  await f._restoring?.catch(() => { });
  if (!f._providers) agentProviders(f.src).then((p) => { f._providers = p; });
  f._handoff = { draft: plainDraft(draft) };
  await f.updateComplete;
  return true;
}

// handoff(f): that launcher, while it is asked for (nothing otherwise).
export function handoff(f) {
  const h = f._handoff;
  if (!h) return nothing;
  const provs = f._providers || [];
  const { shown, hidden } = splitHidden(provs);
  const pick = (p) => { f._handoff = null; f._startKind('agent', p.id, { draft: h.draft }); };
  const cardOf = (p) => html`<button class="lcard" data-provider=${p.id} @click=${() => pick(p)}><span class="lname"><bx-icon name="agent"></bx-icon>${p.name}</span>${subFacts(['coding agent', llmHint(p)])}</button>`;
  return html`<div class="launcher lhandoff" role="dialog" aria-label=${`A new session of ${f.src}'s own agent`} data-handoff>
    <div class="lhead">A new session of ${f.src}’s own agent</div>
    ${h.draft ? html`<div class="ldraft"><div class="lsub" data-draft-from><b>${DRAFT_FROM.label}.</b> ${DRAFT_FROM.text}</div>
      <div class="ltext" data-draft>${h.draft}</div><div class="lsub">${prettyLink(() => h.draft, DRAFT_FROM.label, 'lpretty')}</div></div>` : html`<div class="lsub">Pick a coding agent: its session starts, and waits for your first message.</div>`}
    <div class="lcards">
      ${!f._providers ? html`<span class="lsub">loading agents…</span>` : provs.length
        ? shown.map(cardOf)
        : html`<span class="lsub">No coding agent is offered on this tile.</span>`}
    </div>
    ${hiddenFold(hidden, cardOf)}
    <button class="lresume" data-handoff-cancel @click=${() => { f._handoff = null; }}>Not now</button>
  </div>`;
}

// listed(f, rows): the tab list after a session listing (term-sessions.js
// tabsFrom; each tab keeps its target, keepTargets). The listing is kept
// (f._listedRows; how many, f._lists) for claimed() and the testApi.
export function listed(f, rows) {
  f._listedRows = rows; f._lists = (f._lists | 0) + 1;
  f._sessions = keepTargets(tabsFrom(rows, f._sessions), f._sessions, rows);
}

// claimed(f, key, id, fields): the element on tab `key` said its session is
// `id` — one tab per session (term-sessions.js claimTab). A listing already
// in flight can't know it (bx-frame _relist reads _idGen); a row the last
// listing left in no tab (whose it was, unknown then, or a guess that named
// another session) is placed by a listing now.
export function claimed(f, key, id, fields) {
  if (!f._sessions.some((t) => t.key === key)) return;
  f._sessions = claimTab(f._sessions, key, id, fields);
  f._idGen = (f._idGen | 0) + 1;
  f._reindex();
  if ((f._listedRows || []).some((r) => !f._sessions.some((t) => t.id === r.id))) f._relist();
}

// gotSession(f, key, ev): the element on tab `key` learned its session id
// (bx-session: bx-terminal's session frame, bx-agent's create).
export function gotSession(f, key, ev) {
  const d = ev.detail;
  claimed(f, key, d.id, (cur) => {
    // The one-shot `run` (a sign-in) is spent: bx-terminal typed it before
    // it said so, and a new element for this tab (the window reopened) must
    // not type it into the live shell again. (A draft, too: its <bx-agent>
    // holds it now.) The server reports the EFFECTIVE scope plus the scopes
    // this user may pick on this tile — the select renders that list (D54).
    const { run, draft, ...c } = cur;
    return { ...c, kind: d.kind || c.kind || 'shell', name: c.name || d.name || '', net: d.net || c.net || null, scopes: d.scopes || c.scopes || null,
      label: d.label || '', baseOutdated: !!d.baseOutdated, ...sessionEcho(f, ev, key) };
  });
}

// resumeHistory reopens a past session live (POST /term/sessions {resume}:
// the agent replays the earlier turns, then continues). replaceKey swaps the
// read-only tab it was being viewed in for the live one, in place.
export function resumeHistory(f, row, replaceKey) {
  const i = replaceKey ? f._sessions.findIndex((t) => t.key === replaceKey) : -1;
  // in place of the read-only tab it was viewed in: its ref, so it opens where that tab was (D202)
  const tab = { key: uid(), ref: i >= 0 ? f._sessions[i].ref || uid() : uid(), id: null, kind: 'agent', provider: row.provider, resume: row.id, name: row.name || '', vm: wantVM(f) };
  f._sessions = i >= 0 ? f._sessions.map((t, j) => (j === i ? tab : t)) : [...f._sessions, tab];
  f._setActive(i >= 0 ? i : f._sessions.length - 1);
}

// restartAgent: an agent tab's network / tile-API / GPU changed. They are
// fixed when its sandbox starts, so — like a shell — it restarts; unlike a
// shell it keeps its conversation: the server ends the session and opens a
// new one that resumes it where the agent can (POST …/restart). The tab
// turns PENDING (new key, no id) at once, so a listing arriving meanwhile
// pairs the new row with it, or holds the row (term-sessions.js tabsFrom),
// instead of a ghost tab;
// its <bx-agent> shows "restarting" and creates nothing (bx-frame withholds
// the provider). A tab whose target changed restarts onto it (?deployment=);
// one the server doesn't echo ends (targetRefused, 11-contract §7.4).
// Resolves false when declined (the picker snaps back). signin: the saved
// sign-in the person chose for this session on its own card (D267).
export async function restartAgent(f, i, patch, what, quiet, signin) {
  const cur = f._sessions[i];
  if (!cur?.id || cur.ended) return false;
  // quiet: the person just asked for what needs it (a sign-in they saved, D230)
  const ok = quiet || await f._confirm(`Restart this agent ${what}?`,
    'Its sandbox restarts with the new setting. The conversation continues where the agent can reopen its own session (Claude Code, OpenCode); otherwise it starts fresh, and this conversation stays under Recent sessions.',
    'Restart');
  if (!ok) return false;
  const key = uid();
  f._sessions = f._sessions.map((t, j) => (j === i ? { ...t, ...patch, key, id: null, restarting: true } : t));
  f._setActive(i);
  const want = { ...cur, ...patch };
  try {
    const r = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(cur.id)}/restart${targetQuery(want)}`, {
      method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ net: want.net || undefined, api: want.api !== false, gpu: want.gpu || 'none', vm: !!want.vm, signin: signin || undefined }),
    });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || `restart failed (${r.status})`);
    const s = j.session;
    const refused = targetRefused(f, want, s);
    if (refused) throw new Error(refused);
    // (a listing may already have shown the new row: one tab per session, this one)
    claimed(f, key, s.id, (t) => ({ ...t, restarting: false, net: t.net ?? s.net ?? null, scopes: s.scopes ?? t.scopes, label: s.label || '' }));
  } catch (e) {
    // refused before it ended (a sign-in switch the rule refused meanwhile, D361; a picker it can't have): the
    // session runs on — its tab back as it was; else ended, with its (now gone) id: a pending-looking tab would
    // absorb an unrelated row
    const live = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(cur.id)}`).then((r) => r.ok, () => false);
    f._sessions = f._sessions.map((t) => (t.key === key ? (live ? { ...cur, key: cur.key } : { ...t, id: cur.id, guess: null, restarting: false, ended: true }) : t));
    f._confirm('The agent could not restart', String(e.message || e), 'OK');
  }
  return true;
}

// the launcher menu items (used by the + button and the empty-state cards):
// last choice on top, then Bash and one entry per agent provider, then the
// recent sessions as a submenu.
export function launcherItems(f) {
  const provs = f._providers || [];
  const label = (k) => (k.kind === 'shell' ? 'Bash' : (provs.find((p) => p.id === k.provider)?.name || k.provider || 'Agent'));
  const start = (k) => (k.kind === 'shell' ? f._startKind('shell') : f._startKind('agent', k.provider));
  const items = [];
  const { shown, hidden } = splitHidden(provs);
  const last = lastKind();
  if (last && (last.kind === 'shell' || shown.some((p) => p.id === last.provider))) {
    items.push({ label: label(last), hint: 'last', icon: 'refresh', action: () => start(last) });
    items.push({ kind: 'sep' });
  }
  items.push({ label: 'Bash', icon: 'terminal', action: () => f._startKind('shell') });
  for (const p of shown) items.push({ label: p.name, icon: 'agent', action: () => f._startKind('agent', p.id) });
  if (hidden.length) {
    items.push({ label: HIDDEN.fold, icon: 'eye-slash', hint: `${hidden.length}`, items: [...hidden.map((p) => ({ label: p.name, icon: 'agent', action: () => f._startKind('agent', p.id) })),
      { kind: 'sep' }, { label: HIDDEN.settings, icon: 'settings', action: () => openHarnessSettings() }] });
  }
  const recent = (f._history || []).filter((r) => !r.job).slice(0, 8); // a scheduled job's runs are under its job (D346)
  if (recent.length) {
    items.push({ kind: 'sep' });
    items.push({ label: 'Recent sessions', items: recent.map((r) => ({ label: rowTitle(r), hint: `${provName(f, r.provider)}, ${ago(r.ended)}`, action: () => openHistory(f, r) })) });
  }
  return items;
}

// The empty-window launcher: a card per session kind (Bash + each agent
// provider) — the same set as the + menu — and the tile's recent sessions;
// where VMs can run, the switch for starting them in a VM sandbox.
export function launcher(f) {
  const provs = f._providers || [];
  const { shown, hidden } = splitHidden(provs);
  const vm = wantVM(f);
  const card = (label, sub, onClick, icon, id) => html`<button class="lcard" data-provider=${id || nothing} @click=${onClick}>
    <span class="lname">${icon ? html`<bx-icon name=${icon}></bx-icon>` : nothing}${label}</span>${subFacts(sub)}</button>`;
  const recent = (f._history || []).filter((r) => !r.job).slice(0, 8); // a scheduled job's runs are under its job (D346)
  const target = launchTarget(f); // what a new session calls (10-ux §2.7); '' in the zero state
  const agentCard = (p) => card(p.name, [vm ? 'coding agent, in a VM' : 'coding agent', target, llmHint(p)], () => f._startKind('agent', p.id), 'agent', p.id);
  return html`<div class="launcher">
    <div class="lhead">Start a session in ${f.src}</div>
    ${f._envOld && f._envAuto ? html`<div class="lbase auto">
      <span>A newer base image is installed: the next session here starts on it, and everything outside your files &amp; $HOME is reset (installed packages, /etc, /var, /opt…, a VM terminal's disk).</span>
    </div>` : f._envOld ? html`<div class="lbase">
      <bx-icon name="info" label="Info"></bx-icon>
      <span>This tile's terminals still run on an older base image.</span>
      <button class="lupdate" title="rebuild this tile's terminal layer on the newer base (installed packages are wiped; your files & $HOME are kept)"
              @click=${() => f._resetEnv(true)}><bx-icon name="upload"></bx-icon>base update</button>
    </div>` : nothing}
    ${launchBanner(f)}
    ${vmSwitch(f, vm)}
    <div class="lcards">
      ${card('Bash', [vm ? 'a shell in a VM sandbox' : 'a shell in the sandbox', target], () => f._startKind('shell'), 'terminal')}
      ${provs.length
        ? shown.map((p) => agentCard(p))
        : html`<span class="lsub">loading agents…</span>`}
    </div>
    ${hiddenFold(hidden, agentCard)}
    ${notOffered(f.src).length ? html`<div class="lnot" role="note">
      ${notOffered(f.src).map((p) => html`<div><b>${p.name}</b> isn’t offered here: ${p.unavailable}</div>`)}
    </div>` : nothing}
    <bx-agent-jobs class="ljobs" tile=${f.src} compact @bx-agent-jobs-open=${(e) => { f._jobOpen = e.detail?.id || ''; f.open({ layout: 'jobs' }); }}></bx-agent-jobs>
    ${recent.length ? html`<div class="lrecent">
      <div class="lhead">Recent sessions</div>
      ${recent.map((r) => html`<div class="lrow" @contextmenu=${(e) => recentMenu(f, e, r, { open: (x) => openHistory(f, x), resume: (x) => resumeHistory(f, x) })}>
        <button class="lopen" title="open the transcript (read-only)" @click=${() => openHistory(f, r)}>
          <span class="lname">${rowTitle(r)}</span>
          ${subFacts([provName(f, r.provider), `${r.turns} turn${r.turns === 1 ? '' : 's'}`, ago(r.ended), r.origin === 'agent' ? 'started by your agent' : ''])}</button>
        ${r.loadable && !r.resumeGone
          ? html`<button class="lresume" title="continue this conversation: the agent reopens it and replays the turns" @click=${() => resumeHistory(f, r)}>Resume</button>`
          : r.resumeGone // xbind says why its coding agent's own copy isn't where a session would run now (D271): no Resume that could only be refused
            ? html`<span class="lsub" data-resume-gone title=${r.resumeGone}>can’t be resumed</span>`
            : html`<span class="lsub" title="this agent cannot reopen a session">read-only</span>`}
        <button class="lresume ldiag" data-diagnose title=${TRACE_WORDS.itemTitle} aria-label=${TRACE_WORDS.item}
          @click=${() => openSessionTrace({ kind: 'history', id: r.id }, { title: rowTitle(r), show: (id) => { f.open({ session: id }); return true; } })}><bx-icon name="chart"></bx-icon></button>
      </div>`)}
    </div>` : nothing}
  </div>`;
}

// subFacts(facts): a card's or a row's sub line, its facts an element each
// (a fact that doesn't fit goes to the next line whole); empty ones are left
// out, and none at all draws nothing.
function subFacts(facts) {
  const list = (facts || []).filter(Boolean);
  return list.length ? html`<span class="lsub bx-facts wrap">${list.map((t) => html`<span>${t}</span>`)}</span>` : nothing;
}

// hiddenFold(hidden, cardOf): the coding agents the person hid (D340), folded under "Hidden by you": each
// still starts from its card, and the fold leads to the setting
function hiddenFold(hidden, cardOf) {
  if (!hidden.length) return nothing;
  return html`<details class="lhidden" data-hidden-by-you><summary title=${HIDDEN.title}><bx-icon name="eye-slash"></bx-icon>${HIDDEN.fold}<span class="lcount">${hidden.length}</span></summary>
    <div class="lcards">${hidden.map(cardOf)}</div>
    <button class="lresume" data-hidden-settings @click=${() => openHarnessSettings()}><bx-icon name="settings"></bx-icon>${HIDDEN.settings}</button></details>`;
}

// vmSwitch: the launcher's VM sandbox choice for the tile — offered only
// where VMs can run (the title bar's toggle says why not elsewhere).
function vmSwitch(f, on) {
  const st = f._vmStatus;
  if (!st?.available) return nothing;
  const size = st.memMiB ? `${st.memMiB} MiB, ${st.vcpus} vCPU` : '';
  return html`<button class=${'lvm' + (on ? ' on' : '')} role="switch" aria-checked=${on ? 'true' : 'false'}
      title="start this tile's new sessions — shells and agents — in a VM sandbox; remembered for this tile"
      @click=${() => rememberVM(f, !on)}>
    <span class="lname"><bx-icon name="vm"></bx-icon>VM sandbox: ${on ? 'on' : 'off'}</span>
    ${subFacts(['root in its own kernel', size, st.emulated ? 'emulated — several times slower' : ''])}</button>`;
}

export const launcherCss = css`
  .launcher { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 16px; padding: 20px; overflow: auto;
    color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028); font: var(--bx-font-ui, 450 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
  .launcher .lhead { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-code, 500 13px/18px ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
  .launcher .lrecent > .lhead { font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
  .launcher .lcards { display: flex; flex-wrap: wrap; gap: 8px; justify-content: center; max-width: 460px; }
  .launcher .lcard { display: flex; flex-direction: column; gap: 4px; align-items: flex-start; min-width: 140px;
    padding: 12px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
    background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); cursor: pointer; text-align: left; }
  .launcher .lcard:hover { background: var(--bx-hover, #2A2B34); }
  .launcher .lname { display: inline-flex; align-items: center; gap: 6px; font-weight: 600; }
  .launcher .lname bx-icon { color: var(--bx-muted, #A3A6B6); }
  .launcher .lsub { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .launcher .lpretty { border: 0; background: none; padding: 0; cursor: pointer; color: var(--bx-link, #8C9BFF); font: inherit; letter-spacing: inherit; }
  .launcher .lpretty:hover { text-decoration: underline; }
  .launcher .lnot { display: flex; flex-direction: column; gap: 4px; width: min(460px, 100%); color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .launcher .lnot b { color: var(--bx-text, #E9EAF0); font-weight: 600; }
  .launcher .lrecent { display: flex; flex-direction: column; gap: 6px; width: min(460px, 100%); }
  .launcher .ljobs { width: min(640px, 100%); }
  .launcher .lrow { display: flex; align-items: center; gap: 8px; }
  .launcher .lopen { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; align-items: flex-start; padding: 6px 10px;
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028);
    color: var(--bx-text, #E9EAF0); cursor: pointer; text-align: left; }
  .launcher .lopen:hover { background: var(--bx-hover, #2A2B34); }
  .launcher .lopen .lname { display: block; font-weight: 400; max-width: 100%; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .launcher .lresume { box-sizing: border-box; height: var(--bx-control-h, 28px); padding: 0 10px; cursor: pointer; font-weight: 600; white-space: nowrap;
    color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028);
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
  .launcher .lresume:hover { background: var(--bx-hover, #2A2B34); }
  .launcher .ldiag { display: inline-flex; align-items: center; padding: 0 6px; color: var(--bx-muted, #A3A6B6); }
  .launcher .lbase { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: center; max-width: 460px;
    padding: 8px 12px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
    background: var(--bx-info-bg, #30323B); color: var(--bx-text, #E9EAF0); }
  .launcher .lbase > bx-icon { color: var(--bx-info, #A9B4C6); }
  .launcher .lbase.auto { border-color: var(--bx-border, #33353F); background: var(--bx-panel-2, #262730); color: var(--bx-muted, #A3A6B6); }
  .launcher .lupdate { display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; height: var(--bx-control-h, 28px); padding: 0 10px;
    cursor: pointer; font-weight: 600; white-space: nowrap;
    color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF);
    border: 1px solid var(--bx-accent, #8C9BFF); border-radius: var(--bx-radius, 2px); }
  .launcher .lupdate:hover { background: var(--bx-accent-hover, #A9B4FF); border-color: var(--bx-accent-hover, #A9B4FF); }
  /* the VM sandbox choice: a switch; on, it is the selection */
  .launcher .lvm { display: flex; flex-direction: column; gap: 2px; align-items: center; padding: 6px 14px;
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028);
    color: var(--bx-text, #E9EAF0); cursor: pointer; }
  .launcher .lvm:hover { background: var(--bx-hover, #2A2B34); }
  /* a new session's launcher asked for over the window's panes (openNew), the person's words in it as plain text */
  .launcher.lhandoff { position: absolute; inset: 0; z-index: 25; }
  .launcher .ldraft { display: flex; flex-direction: column; gap: 6px; width: min(460px, 100%); }
  .launcher .ltext { max-height: 160px; overflow: auto; padding: 8px 10px; white-space: pre-wrap; overflow-wrap: anywhere;
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); color: var(--bx-text, #E9EAF0); }
  /* the coding agents the person hid (D340): one fold, its cards under it, and the way to the setting */
  .launcher .lhidden { display: flex; flex-direction: column; align-items: center; gap: 8px; width: min(460px, 100%); }
  .launcher .lhidden > summary { display: inline-flex; align-items: center; gap: 6px; cursor: pointer; color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); list-style: none; }
  .launcher .lhidden > summary::-webkit-details-marker { display: none; }
  .launcher .lhidden > summary:hover { color: var(--bx-text, #E9EAF0); }
  .launcher .lhidden .lcount { box-sizing: border-box; min-width: 20px; height: 20px; padding: 0 5px; display: inline-flex; align-items: center; justify-content: center;
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); font-variant-numeric: tabular-nums; }
  .launcher .lhidden .lresume { display: inline-flex; align-items: center; gap: 6px; }
  .launcher .lvm.on { border-color: var(--bx-accent, #8C9BFF); background: var(--bx-selection, #262C5C); color: var(--bx-selection-text, #E9EAF0); }
`;
