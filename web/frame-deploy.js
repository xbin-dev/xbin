/**
 * frame-deploy.js — the terminal window's live reload glue, beside bx-frame
 * (the frame is near its size budget): it loads the tile's deployments state
 * (GET /api/xbin/deployments?tile=, docs/protocol.md), follows the tile's
 * `deployments` events, and draws what web/deploy-state.js decides — the
 * title bar's live-reload chip and Reload now offer (the degraded bar's
 * compact chip in the title row), the zero state's one entry point, the
 * chip's menu and the launcher's banner (the tile window's head says what is
 * pinned: the shell's ⇈, never a chip over the page). Every operation confirms from a dry
 * run of the exact request, through the frame's own dialog (f._ask), and
 * sends the state's seq with it, so what the dialog showed is what happens.
 * Grey lines in the tile's open terminals (bx-terminal note()) say when the
 * tile-wide state changes. Assigned branches (D131): the chip's menu leads
 * with the offers to follow a branch switch, op branch prints its own grey
 * line (in place of the pause's), and a 409 because the work tree is on
 * another branch asks to use it this time.
 *
 * Tile deployments (M2): the layout switcher's ⇈ opens the Deployments panel
 * (<bx-deployments>, web/bx-deploy.js); the tile API select lists one target
 * per deployment the viewer may reach once the tile has more than an
 * unprotected main (today's two entries otherwise, byte for byte), shows the
 * session's echoed target, and restarts the session onto another; a frame
 * of a deployment (<bx-frame src="<tile>+<name>">, or a tile's window whose
 * `deployment` picks one) reloads and paints its build overlay from the
 * tile's `deployments` events.
 *
 * `f` is the BxFrame. Nothing here decides who may do what: the state's
 * `can`/`why` and the dry run's `impact` do, rendered by deploy-state.js.
 * A state of null — an xbind without tile deployments (a plain 404/405), a
 * route not built yet (501), any failure — draws nothing, exactly today's
 * window; the zero state draws only the entry point. The state is loaded when
 * the window opens, on every relist, after the events socket reconnects (it
 * may be another binary now), and on this tile's `deployments` events; a
 * pinned primary (the /components summary) loads it while the window is
 * closed, so the window opens current; a tile in the zero state costs no
 * request while its window is closed.
 */
import { html, css, nothing, live } from 'lit';
import * as events from '/vendor/events-socket.js';
import { infoFor, qualifiedSrc } from '/vendor/frame-info.js';
import {
  viewModel, chipItems, toMenu, confirmation, refusal, conflict, applyEvent, notice,
  apiOptions, apiTitle, sessionTarget, targetChange, noTarget, deploymentFrame, keepTargets, shared,
} from '/vendor/deploy-state.js';
import * as branch from '/vendor/deploy-branch.js';
import { importMount, importChipView } from '/vendor/frame-import.js';

export { keepTargets }; // bx-frame's listings keep each tab's target (deploy-state.js)

const SHEET = typeof matchMedia === 'function' ? matchMedia('(max-width: 820px)') : { matches: false };
const OP_PATH = { pause: 'live-reload/pause', resume: 'live-reload/resume', reloadNow: 'live-reload/now', attach: 'live-reload/attach' };
const TAKES_DEPLOYMENT = new Set(['resume', 'attach']);
// what makes a terminal line: a record change of these fields, a final deploy
const NOTED = ['liveReload', 'primary', 'protectedPrimary'];

// per frame: {state, loaded, gen, pinned (the /components summary said so),
// busy, timer, queue, bursts (the event bursts, one after another), newest
// (the latest load: an overtaken one answers it),
// seen (the state the terminals were last told about:
// set by the first load and by each event burst, never by an operation's own
// answer, which may land before its event)}
const per = new WeakMap();
const rec = (f) => { let r = per.get(f); if (!r) per.set(f, (r = { state: null, loaded: false, gen: 0, queue: [] })); return r; };

// a view-as session: the viewed user's name, for "<user> may do this" (whoami)
let viewing;
function learnViewing() {
  if (viewing !== undefined) return;
  viewing = '';
  fetch('/api/xbin/whoami').then((r) => (r.ok ? r.json() : null)).then((w) => {
    viewing = w?.readOnly ? String(w.id || '') : '';
    for (const f of events.mountedFrames) if (per.has(f)) f.requestUpdate?.();
  }).catch(() => { });
}

// A reconnected events socket may be another binary: every window that holds
// a state loads it again (and drops it if the feature is gone), when
// events-socket.js reports reconnects (onReconnect). Without it the state
// still reloads on open, on relist and when the page becomes visible again.
events.onReconnect?.(() => { for (const f of events.mountedFrames) if (per.get(f)?.loaded) loadDeploy(f); });

// a tab's echo, for the API select's entries (the tab owns it: its session's
// answer, never what it asked for)
const echo = (f, i = f._active) => { const t = f._sessions?.[i]; return t ? { api: t.api !== false, deployment: t.deployment || '' } : {}; };
const opts = (f) => ({ now: Date.now(), viewing: viewing || '', panel: false, session: echo(f) });
const vmOf = (f) => viewModel(per.get(f)?.state ?? null, opts(f));

// loadDeploy(f) → the state, fetched; null when this xbind can't answer it.
// A load a newer one overtook answers with the newer one's state, never with
// r.state as its own answer finds it: while the newer is still out that is
// the state from before both (an isolated xbind answers in a second or
// more), and an event burst comparing it with the state before the burst
// (onDeployEvent) saw no change and printed no line in the terminals.
export function loadDeploy(f) {
  const r = rec(f);
  const p = load(f, r, ++r.gen);
  r.newest = p;
  return p;
}
async function load(f, r, gen) {
  let s = null;
  try {
    // a deployment's frame (apps/crm+dev) keeps today's window, and its ref
    // never goes into a query (D127j)
    if (!(await qualifiedSrc(f.src))) {
      const res = await fetch(`/api/xbin/deployments?tile=${encodeURIComponent(f.src)}`, { cache: 'no-store' });
      const j = res.ok ? await res.json() : null;
      if (j && typeof j === 'object' && j.tile === f.src) s = j;
    }
  } catch { /* no state: today's window */ }
  if (gen !== r.gen) return r.newest;
  r.state = s;
  if (!r.loaded) r.seen = s;
  if (!s?.record) r.pinned = false; // the page's summary is older than this answer
  r.loaded = true;
  if (s?.caller?.readOnly) learnViewing();
  f.requestUpdate();
  return s;
}

// Called with the window's other tile state (frame-launcher.js loadTileState):
// while the window is open, or when the tile is out of the zero state (the
// chip over the tile follows it). A closed window on a zero-state tile costs
// nothing.
export function loadDeployIfShown(f) {
  const r = per.get(f);
  if (f._termOpen || r?.pinned || r?.state?.record) loadDeploy(f);
}

// deployMount(f): a frame connected. The /components summary (the tile's
// primary is pinned) is what starts a load while the window is closed.
export function deployMount(f) {
  importMount(f); // an imported tile's item (D290)
  infoFor(f.src).then((info) => {
    if (info?.path !== f.src || !info.deployments?.pinned || !f.isConnected) return;
    rec(f).pinned = true;
    loadDeploy(f);
  }).catch(() => { });
}

// onDeployEvent(f, e): a `deployments` event (the tile's bare path; the
// deployment is named inside data). op work-tree moves the count in place;
// record, deploy and data changes load the state again (debounced), then
// each open terminal gets its line.
// A frame of a non-primary deployment instead reloads on its deployment's op
// reload and sets or clears its build overlay on op build (deploymentFrame).
export function onDeployEvent(f, e) {
  const d = e?.data;
  const q = deploymentFrame(f._page ?? f.src, e); // the page's deployment (a window's pick, or a <tile>+<name> src)
  if (q) { if (q.reload) f._reload(); else if (q.phase) f._setBuild(q.phase); else f._setBuild(null, q.error); }
  if (e.component !== f.src || !d) return;
  const r = rec(f);
  if (r.state) {
    const a = applyEvent(r.state, d);
    if (a.state !== r.state) { r.state = a.state; f.requestUpdate(); }
    if (!a.refetch) return;
  } else if (d.op !== 'record' && d.op !== 'deploy' && d.op !== 'data') return;
  if ((d.op === 'record' && (d.what || []).some((w) => NOTED.includes(w))) || (d.op === 'deploy' && (d.result === 'ok' || d.result === 'failed')) || d.op === 'branch') r.queue.push(d);
  clearTimeout(r.timer);
  r.timer = setTimeout(() => {
    const evs = r.queue;
    r.timer = null; r.queue = [];
    // One burst at a time, each against the state the one before it left.
    // Two bursts out at once (an operation's events more than the debounce
    // apart — a pause's record, then its deploy; a node tile's resume, its
    // deploy, then the record — on a slow xbind) both awaited the same
    // newest state, and the one that finished second took the other's
    // "after" as its "before": no change, no line.
    r.bursts = (r.bursts || Promise.resolve()).then(async () => {
      const next = await loadDeploy(f);
      const prev = r.seen;
      r.seen = next;
      // a branch switch that paused live reload says so itself: its record change prints nothing more
      const switched = evs.some((ev) => ev.op === 'branch' && ev.paused);
      for (const ev of evs) if (!(switched && ev.op === 'record')) noteTerminals(f, prev, next, ev);
    }).catch(() => { });
  }, 250);
}

// A grey line in each of the window's open terminals, except the one whose
// own session acted (bx printed the result there already); each line knows
// what its terminal calls.
function noteTerminals(f, prev, next, ev) {
  for (const el of f.renderRoot?.querySelectorAll('bx-terminal') ?? []) {
    if (ev.session && el.getAttribute('session') === ev.session) continue;
    const target = el.getAttribute('api') === '0' ? 'off' : el.getAttribute('deployment') || 'primary';
    const line = ev.op === 'branch' ? branch.notice(ev, next, (n) => shared.cp(next, n)) : notice(prev, next, ev, { target, panel: true });
    if (line) el.note?.(line);
  }
}

// ---- operations ----

async function post(path, body) {
  try {
    const r = await fetch(`/api/xbin/deployments/${path}`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body) });
    const j = await r.json().catch(() => ({}));
    return r.ok ? { status: r.status, body: j } : { status: r.status, error: j.error || `${r.status} ${r.statusText}` };
  } catch (e) {
    return { status: 0, error: String(e?.message || e) };
  }
}

async function refused(f, op, error) {
  const r = refusal(op, error);
  await f._confirm(r.title, r.message, r.ok);
  loadDeploy(f);
}

// act(f, op, deployment, x): pause | resume | reloadNow | attach, as the chip's
// menu, the offer and the launcher's button start it. A dry run of the exact
// request renders the confirmation; the confirmed request carries the dry
// run's seq (and, for Reload now, the checkpoint it showed as expect). A 409
// because the record or the code moved loads the state and asks again with
// the new facts; one because the work tree is on another branch than the
// deployment requires asks to use it this time (x.other: confirm
// "other-branch", D131); any other refusal shows the server's text
// verbatim. op addFor (an offer: x.branch) opens the Deployments panel's add
// form for that branch.
export async function act(f, op, deployment, x = {}) {
  const r = rec(f);
  if (op === 'addFor') return addFor(f, x.branch);
  if (r.busy || !OP_PATH[op]) return;
  r.busy = true;
  let other = !!x.other;
  try {
    for (let attempt = 0; attempt < 3; attempt++) {
      const s = r.state;
      if (!s) return;
      const body = { tile: f.src };
      if (deployment && TAKES_DEPLOYMENT.has(op)) body.deployment = deployment;
      if (Number.isInteger(s.seq)) body.seq = s.seq;
      if (other) body.confirm = 'other-branch';
      const dry = await post(OP_PATH[op], { ...body, dryRun: true });
      if (dry.error) {
        if (conflict(dry.status, dry.error) && attempt < 2) { await loadDeploy(f); continue; }
        const m = !other && branch.mismatch(dry.error);
        if (m && attempt < 2) {
          if ((await f._ask(branch.mismatchDialog(m, dry.error)))?.button !== 'ok') return;
          other = true;
          continue;
        }
        await refused(f, op, dry.error);
        return;
      }
      const cur = dry.body.state?.tile === f.src ? dry.body.state : s;
      if (cur !== s) { r.state = cur; f.requestUpdate(); }
      const c = confirmation(op, { state: cur, impact: dry.body.impact, deployment }, { ...opts(f), panel: true });
      const answer = await f._ask(c.spec);
      if (answer?.button !== 'ok') return;
      if (Number.isInteger(cur.seq)) body.seq = cur.seq;
      if (c.expect) body.expect = c.expect;
      const res = await post(OP_PATH[op], body);
      if (res.error) {
        if (conflict(res.status, res.error) && attempt < 2) { await loadDeploy(f); continue; }
        await refused(f, op, res.error);
        return;
      }
      if (res.body.state?.tile === f.src) { r.state = res.body.state; f.requestUpdate(); } else loadDeploy(f);
      return;
    }
  } finally {
    r.busy = false;
  }
}

// addFor(f, branch): "Add a deployment for <branch>…" — the Deployments
// panel, its add form preset for that branch (D131).
async function addFor(f, b) {
  f._setLayout('deployments');
  await f.updateComplete;
  const el = f.renderRoot?.querySelector('bx-deployments');
  await el?.updateComplete;
  return el?.addFor?.(b);
}

// the chip's menu as <bx-menu> items: disabled items keep their reason as the
// hint, and every item its tooltip (the sentence is cut to the row's width)
function menuItems(f) {
  const items = chipItems(per.get(f)?.state ?? null, opts(f));
  const titled = (src, out) => out.map((m, i) => {
    const it = src[i];
    if (it.kind) return m;
    const t = it.title || (it.op || it.items ? '' : it.label);
    return { ...m, ...(t ? { title: t } : {}), ...(m.items ? { items: titled(it.items, m.items) } : {}) };
  });
  return titled(items, toMenu(items, (op, dep, it) => act(f, op, dep, it)));
}
function openMenu(f, e) {
  f._menu = { items: menuItems(f), anchor: e.currentTarget.getBoundingClientRect(), sheet: SHEET.matches };
}

// ---- the title bar ----

// labelled(text, icon): a view-model label (web/deploy-state.js) as drawn.
// A label with an `icon` (a /vendor/bx-icons.js name, D184) draws the glyph
// before its words; an older one starts with its glyph character, which is
// aria-hidden (the control's aria-label carries the words).
const labelled = (text, icon) => {
  if (icon) return html`<bx-icon name=${icon}></bx-icon>${text ? html`<span class="w">${text}</span>` : nothing}`;
  const sp = text.indexOf(' ');
  const g = sp < 0 ? text : text.slice(0, sp), rest = sp < 0 ? '' : text.slice(sp);
  return html`<span aria-hidden="true">${g}</span>${rest}`;
};
// words(text, icon): the label's words alone (an aria-label), whichever form it has.
const words = (text, icon) => (icon ? text : text.replace(/^\S+\s/, ''));

// chipButton: the full bar's chip draws its facts an element each (the
// state, the count or branch, a failed deploy in red); the degraded bar's its
// compact words and the failure's glyph.
function chipButton(f, c, compact) {
  const open = (e) => openMenu(f, e);
  if (compact) {
    return html`<button class="lr compact" title=${c.title} aria-label=${c.title} @click=${open}>${labelled(c.baseCompact, c.icon)}${c.failed
      ? html`<span class="bad"><bx-icon name="error" label="deploy failed"></bx-icon></span>` : nothing}</button>`;
  }
  return html`<button class="lr" title=${c.title} aria-label=${c.title} @click=${open}>${c.icon ? html`<bx-icon name=${c.icon}></bx-icon>` : nothing}<span class="w bx-facts">${(c.parts || [c.base]).map((p) => html`<span>${p}</span>`)}${c.failed
    ? html`<span class="bad">deploy failed</span>` : nothing}</span></button>`;
}

// barDeploy(f): the window's live reload controls among the settings — the
// zero state's entry point, or the chip and the Reload now offer (on the
// full bar; the degraded bar's chip is in the title row, titleChip).
export function barDeploy(f) {
  const vm = vmOf(f);
  if (!vm.feature) return nothing;
  if (vm.zero) {
    return html`<button class="dentry" title=${vm.entry.title} aria-label=${vm.entry.title}
        @click=${(e) => openMenu(f, e)}>${labelled(vm.entry.text, vm.entry.icon)}</button>`;
  }
  if (f._narrow || f._barFold) return nothing; // the folded bar has the chip in its compact form (frame-status.js folded)
  return html`${vm.chip ? chipButton(f, vm.chip, false) : nothing}${vm.offer ? html`<button class="offer" title=${vm.offer.title}
      aria-label=${words(vm.offer.label, vm.offer.icon)} @click=${() => act(f, 'reloadNow')}>${labelled(vm.offer.label, vm.offer.icon)}</button>` : nothing}`;
}

// titleChip(f): the degraded bar's compact chip, in the title row itself
// (between + and ⋯), so the state never hides behind ⋯.
export function titleChip(f) {
  const c = vmOf(f).chip;
  return c ? chipButton(f, c, true) : nothing;
}

// deployKey(f): what the bar's width depends on here (frame-titlebar barKey):
// the state's facts, and whether there is a state at all (the ⇈ button).
export const deployKey = (f) => { const vm = vmOf(f); return `${vm.feature ? 1 : 0}|${vm.barKey}`; };

// ---- the Deployments layout (⇈) ----

// hasLayout(f): the window offers the 'deployments' layout — on every tile
// of an xbind with tile deployments, once its state has loaded.
export const hasLayout = (f) => !!vmOf(f).entry;

// layoutButton(f): the layout switcher's sixth button, ⇈ (with the count of
// deployments once the viewer's state lists two or more), or nothing.
export function layoutButton(f) {
  const e = vmOf(f).entry;
  if (!e) return nothing;
  return html`<button class=${f._layout === 'deployments' ? 'on' : ''} title=${e.title} aria-pressed=${String(f._layout === 'deployments')}
      aria-label=${e.count ? `${e.title} (${e.count} deployments)` : e.title} @click=${() => f._setLayout('deployments')}>${labelled(e.text, e.icon)}</button>`;
}

// ---- the tile API select: a session's target ----

// targetSelect(f, restarts): the tile API select while the tile has
// targets to choose from — one entry per deployment the viewer may reach,
// never a protected primary, then "no API" — marked from the active tab's
// echo; null for a tile with no record or only an unprotected main, whose
// select stays today's (frame-titlebar.js).
export function targetSelect(f, restarts) {
  const a = apiOptions(per.get(f)?.state ?? null, echo(f));
  if (a.def === 'on') return null;
  return html`<select class="scope target" title=${apiTitle(a, f._isAgent ? 'agent' : 'shell', restarts)}
        @change=${async (e) => { if (!(await f._setApi(f._active, e.target.value))) e.target.value = a.value; }}>
      ${a.options.map((o) => html`<option value=${o.value} .selected=${live(o.value === a.value)}>${o.label}</option>`)}
    </select>`;
}

// targetChoices(f) → the same choices for a menu (the folded status bar,
// D202): {options:[{value,label}], value}, or null where the select is
// today's on/off one.
export function targetChoices(f) {
  const a = apiOptions(per.get(f)?.state ?? null, echo(f));
  return a.def === 'on' ? null : a;
}

// setTarget(f, i, value): tab i's session onto another target, restarted
// like every picker (the target is fixed for the session's life): a shell
// through f._respawn, whose confirmation names what it will call, an agent
// through restartAgent (its conversation resumes). Resolves false when it
// is what the session calls already, or the restart was declined.
export function setTarget(f, i, value) {
  const c = targetChange(per.get(f)?.state ?? null, f._sessions[i], value);
  return c ? f._respawn(i, c.patch, c.what, c.message) : Promise.resolve(false);
}

// sessionEcho(f, ev, key) → what a session's own answer (bx-terminal's
// session frame, bx-agent's create) says of its target, for its tab (`key`):
// api and deployment as the server echoed them. A shell that asked for a
// deployment and came back without the echo is checked against the state
// loaded afresh (the tab `refusing` meanwhile, which listings keep): an
// xbind without tile deployments, or a primary other than the name asked
// for, ends the session and says so (11-contract §7.4); a primary of that
// name is the answer (the session follows it). A session the server says
// has no tile API (api:false: the user holds no terminal tile-API grant)
// has no target to echo, and stays.
export function sessionEcho(f, ev, key) {
  const d = ev?.detail || {}, out = {};
  if (typeof d.api === 'boolean') out.api = d.api;
  if (typeof d.deployment === 'string') out.deployment = d.deployment;
  if (d.asked && !d.deployment && d.api !== false) {
    const el = ev.target;
    out.refusing = true;
    loadDeploy(f).then((s) => {
      const ok = (s?.features || []).includes('deployments/1') && s.primary === d.asked;
      if (!ok) el?.end?.(noTarget(d.asked));
      f._sessions = f._sessions.map((t) => (t.key !== key ? t : ok ? { ...t, refusing: false } : { ...t, refusing: false, ended: true, refused: true }));
    });
  }
  return out;
}

// targetQuery(want) and targetRefused(f, want, session): an agent's restart
// onto a target (frame-launcher.js restartAgent) — the query that requests
// it, and the refusal to show when the restarted session came back without
// the echo (that session is ended), or ''.
export const targetQuery = (want) => (want?.api !== false && want?.deployment ? `?deployment=${encodeURIComponent(want.deployment)}` : '');
export function targetRefused(f, want, s) {
  if (!targetQuery(want) || s?.deployment === want.deployment || s?.api === false) return ''; // no tile API: no target to echo
  const st = per.get(f)?.state;
  if ((st?.features || []).includes('deployments/1') && st.primary === want.deployment) return '';
  if (s?.id) fetch(`/api/xbin/term/sessions/${encodeURIComponent(s.id)}`, { method: 'DELETE' }).catch(() => { });
  return noTarget(want.deployment);
}

// ---- the launcher (the empty window) ----

export function launchBanner(f) {
  const l = vmOf(f).launcher;
  if (!l) return nothing;
  const b = l.banner;
  const icon = b?.icon || (b?.tone === 'paused' ? 'pause' : '');
  return html`${b ? html`<div class=${'ldep ' + b.tone}>${icon ? html`<bx-icon name=${icon}></bx-icon>` : nothing}<span>${b.text}</span>${b.reloadNow ? html`
      <button class="lreload" aria-label="Reload now" @click=${() => act(f, 'reloadNow')}><bx-icon name="reload"></bx-icon>Reload now</button>` : nothing}
    </div>` : nothing}${l.note ? html`<div class="ldepnote">${l.note}</div>` : nothing}`;
}

// launchTarget(f): what a new session calls, for the launcher's session
// cards ("· target: main", 10-ux §2.7), or '' (the zero state, a reader).
export const launchTarget = (f) => vmOf(f).launcher?.subtitle || '';

// ---- the frame's test names (frame-testapi.js `deploy`) ----

function plain(items) {
  return items.map((it) => (it.kind ? { kind: it.kind, label: it.label }
    : { label: it.label, enabled: !!it.enabled, hint: it.hint || '', ...(it.items ? { items: plain(it.items) } : {}) }));
}

export function deployTestApi(f) {
  const r = () => per.get(f);
  return {
    get state() { return r()?.state ?? null; },
    get loaded() { return !!r()?.loaded; },
    get changed() { return vmOf(f).changed; },
    get chip() { const c = vmOf(f).chip; return c ? { text: c.text, compact: c.compact, title: c.title, icon: c.icon || '' } : null; },
    get offer() { return !!vmOf(f).offer; },
    get entry() { const vm = vmOf(f); return vm.zero && vm.entry ? { ...vm.entry } : null; }, // drawn in the zero state only
    get banner() { const l = vmOf(f).launcher; return l?.banner ? { ...l.banner } : null; },
    chipItems() { return plain(vmOf(f).items); },
    // runs a chip-menu item ("Resume live reload on ▸/main" for a submenu's);
    // its confirmation shows as testApi().dialog. false: no such usable item.
    chipAction(label) {
      const [a, b] = String(label).split('/');
      let it = vmOf(f).items.find((x) => !x.kind && x.label === a);
      if (it && b !== undefined) it = (it.items || []).find((x) => x.label === b);
      if (!it?.enabled || !it.op) return false;
      act(f, it.op, it.deployment, it);
      return true;
    },
    // tab i's target from its session's echo: 'primary', a deployment's name or 'off'
    target(i = f._active) { return sessionTarget(f._sessions?.[i]); },
    apiOptions(i = f._active) { return apiOptions(r()?.state ?? null, echo(f, i)).options; },
    // switches tab i's target (an apiOptions value); asks through the dialog, like _setNet
    setTarget(i, value) { return f._setApi(i | 0, value); },
    // the Deployments layout's <bx-deployments> test surface, or null while it isn't mounted
    panel() { return f.renderRoot?.querySelector('bx-deployments')?.testApi?.() ?? null; },
    get importChip() { return importChipView(f); }, // an imported tile's chip (frame-import.js, D290)
    refresh: () => loadDeploy(f),
  };
}

// ---- styles (adopted by bx-frame beside the bar's and the launcher's) ----

export const deployCss = css`
  .titlebar button.lr, .toolsrow button.lr { color: var(--bx-text, #E9EAF0); }
  .titlebar button.lr.compact { max-width: 12ch; overflow: hidden; text-overflow: ellipsis; }
  button.lr .w { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  button.lr .bad { display: inline-flex; align-items: center; color: var(--bx-danger, #FF7A7A); font-weight: 600; }
  button.lr .bx-facts > .bad { display: block; } /* a fact of the full chip: one line that ellipsizes */
  /* Reload now: the window's one offer to act — a primary button */
  .titlebar button.offer, .toolsrow button.offer {
    height: 22px; margin: 0 2px; padding: 0 8px; border-radius: var(--bx-radius, 2px); font-weight: 600;
    color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF);
  }
  .titlebar button.offer:hover, .toolsrow button.offer:hover { color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent-hover, #A9B4FF); }
  .launcher .ldep { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: center; max-width: 460px;
    padding: 8px 12px; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730);
    color: var(--bx-text, #E9EAF0); font: var(--bx-font-ui, 450 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
  .launcher .ldep > bx-icon { color: var(--bx-muted, #A3A6B6); }
  .launcher .ldep.paused { border-color: var(--bx-warn, #F2994A); background: var(--bx-warn-bg, #382F2C); }
  .launcher .ldep.paused > bx-icon { color: var(--bx-warn, #F2994A); }
  .launcher .lreload { display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; height: var(--bx-control-h, 28px); padding: 0 10px;
    cursor: pointer; font-weight: 600; white-space: nowrap;
    color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF);
    border: 1px solid var(--bx-accent, #8C9BFF); border-radius: var(--bx-radius, 2px); }
  .launcher .lreload:hover { background: var(--bx-accent-hover, #A9B4FF); border-color: var(--bx-accent-hover, #A9B4FF); }
  .launcher .ldepnote { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); max-width: 460px; text-align: center; }
`;
