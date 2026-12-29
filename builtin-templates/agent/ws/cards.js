// ws/cards.js — the workspace agent's own cards in its transcript, drawn
// inside the chat kit's `host` frame (docs/frontend-kit.md: the kit frames a
// host block, the host draws it): a tile agent the agent started, a request
// that waits for the person's approval and what came of it, an admin
// change set, the editable brief, a refusal of xbin's, quick replies.
//
// What waits for the person and a tile agent at work wear the workspace's
// live marks on the kit's frame (D313): the host block says its state
// (ws/place.js liveOf), the kit draws it.
//
// None of them grants anything. ONE item a pending act (D250): a request
// that waits is a quiet marker line — "Waiting for your approval", Show it
// — at the end of the turn that filed it (D302), which asks xbin's chrome to
// show it by id (ws/dock.js); the chrome draws the grant from xbind's own
// reading of the request where the input is (or in its sheet), and the call
// itself is the chrome's (its Details). A start that has a brief is the brief's card
// alone, carrying its request (ws/place.js): the brief's button is the
// backend's — "Review and start…" opens xbind's approval of the start, and
// only where the person's own preference lets tile agents start without
// asking (the backend decides) is it "Start".
import { html, nothing } from '/vendor/lit-all.min.js';
import { agentCard, requestCard, briefCard, refusalCard, possessive, failureLines, W } from './words.js';
import { planTable } from './plan-table.js';
import { DOCS } from './head-words.js';
import { tileIcon } from './tile-icon.js'; // the plate in place of the grid glyph (D369)

const icon = (name, label) => (name ? html`<bx-icon name=${name} aria-hidden=${label ? nothing : 'true'} label=${label || nothing}></bx-icon>` : nothing);

/**
 * hostCard(b, act): the inside of a host block — b.type: wsession,
 * request, brief, refusal, redirect, cant, replies, notice. act is the page's:
 * {now(), tileName(path), offline, bag(k), openSession(a), review(q),
 * dismiss(q) (a decided request's card goes quiet: '' or the error),
 * send(text), fill(text), handTo(tile, draft), briefSave(b, vals), briefStart(b),
 * startDefaults(b) (the brief's start-defaults, read once), signIn(harness)
 * (ask xbin's chrome for a coding agent's sign-in), openScope(o),
 * whatCan(), repaint(), cards()}.
 */
export function hostCard(b, act) {
  switch (b.type) {
    case 'wsession': return sessionCard(b.data, act);
    case 'request': return requestView(b.data, act, b.k);
    case 'brief': return briefView(b, act);
    case 'refusal': return refusalView(b.data, act);
    case 'redirect': return redirectView(b.data, act);
    case 'cant': return cantView(b.data, act);
    case 'replies': return repliesView(b.data, act);
    case 'notice': return noticeCard(b.data);
  }
  return null;
}

// ---- a tile agent the agent started ---------------------------------------------------------

function sessionCard(a, act) {
  const w = agentCard(a, act.now(), act.tileName);
  return html`<div class="wsc wsc-agent ${w.waits ? 'wsc-waits' : ''}" data-agent=${a.id} data-status=${a.status || ''} data-tile=${a.tile || ''}>
    <div class="wsc-row">
      <span class="wsc-name"><span class="wsc-ttl">${tileIcon(a.tile, icon('grid'))}<b>${w.title}</b></span>${w.on ? html`<span class="wsc-chip" data-on data-tip=${w.onTip}>${w.on}</span>` : nothing}<span class="wsc-chip wsc-harness">${w.harness}</span></span>
      <span class="wsc-st ${w.tone ? 'wsc-' + w.tone : ''}">${icon(w.glyph)}${w.word}</span>
      <button class="wsc-open ${w.waits ? 'primary' : ''}" ?disabled=${!a.session} data-tip=${!a.session ? W.notOpenYet : w.waits ? w.note : `Show this session in ${w.tile}`}
        @click=${() => act.openSession(a)}>${w.button}${icon('external')}</button>
      ${a.session && act.diagnoseSession ? html`<button class="wsc-open quiet" data-diagnose aria-label="Diagnose context" data-tip="Diagnose this session’s context" @click=${() => act.diagnoseSession(a)}>${icon('chart')}</button>` : nothing}
    </div>
    ${w.line ? html`<div class="wsc-line"><span class="wsc-last">${w.line}</span></div>` : nothing}
    ${failuresView(failureLines(a, act.now()))}
  </div>`;
}

// its failures under its state (D334): when, the error as it was, and the mark — Resolved (when, how) or Not resolved
function failuresView(lines) {
  if (!lines.length) return nothing;
  return html`<ul class="wsc-fails" data-failures aria-label="earlier failures">${lines.map((l) => html`<li data-failure=${l.id}>
    <span class="wsc-when">${l.when}</span><span class="wsc-ferr">${l.error}</span>${failureMarkView(l.mark)}</li>`)}</ul>`;
}

/** failureMarkView(m): a failure's mark (words.js failureMark) as an element of its own — its word, time and how apart. */
export function failureMarkView(m) {
  if (!m) return nothing;
  return html`<span class="wsc-mark wsc-${m.tone}" data-mark=${m.resolved ? 'resolved' : 'open'}>${icon(m.resolved ? 'check' : 'error')}<b>${m.word}</b>${m.at ? html`<span>${m.at}</span>` : nothing}${m.how ? html`<span>${m.how}</span>` : nothing}</span>`;
}

// ---- a request for the person's approval -------------------------------------------------------

// marker: the compact control that opens the one item in xbin's chrome — a link, never a filled button, never an Allow
const marker = (act, label, open, off, data = 'approval') => html`<button class="link wsc-marker" ?disabled=${off}
  data-marker=${data} data-tip=${off ? W.needsConnection : 'Opens in Approvals'} @click=${open}>${icon('shield')}<span>${label}</span></button>`;
// what waits, said quietly where the turn that filed it ends (D302), and one button that asks xbin to show it — where
// the input is, or in its sheet; never an Allow of its own. While the turn that filed it runs (busy) the words alone:
// xbin's chrome already shows it in the foot, held until the turn ends (D381) — a button would only point at it
const waitingLine = (act, open, off, busy = false) => html`<span class="wsc-name wsc-waiting">${icon('shield')}<b>${W.marker}</b></span>
  ${busy ? nothing : html`<button class="link wsc-marker" ?disabled=${off} data-marker="approval" data-tip=${off ? W.needsConnection : 'xbin shows it in a panel of its own'} data-tip-doc=${DOCS.approvals} @click=${open}>${W.markerShow}</button>`}`;
const parts = (list) => (list && list.length ? html`<span class="wsc-parts">${list.map((p) => html`<span>${p}</span>`)}</span>` : nothing);

function requestView(q, act, k = 'ws:req:' + q.id) {
  const w = requestCard(q, act.now(), act.tileName);
  const local = w.local && w.waits; // a start the brief's own button confirms (the person's preference)
  const head = local ? 'Ready to start' : w.head;
  const btn = local ? '' : w.button;
  const off = act.offline && btn === W.review;
  if (btn === W.review) { // waiting: the quiet marker line, the what, when — the call is xbin's (D250, D302)
    return html`<div class="wsc wsc-req wsc-waits" data-req=${q.id} data-ref=${q.ref || ''} data-state=${q.state || ''} data-kind=${w.kind}>
      <div class="wsc-row">${waitingLine(act, () => act.review(q), off, !!q.busy)}</div>
      ${w.parts.length ? html`<div class="wsc-row">${parts(w.parts)}</div>` : nothing}
      <div class="wsc-what"><span class="wsc-quote" data-tip="Your agent’s words">${w.what}</span>${w.tile && !w.what.includes(w.tile) ? html` <b>${w.tile}</b>` : nothing}</div></div>`;
  }
  const opens = btn === W.open; // of a decided plan, xbin's results
  // Dismiss: a decided plan's failure mark goes quiet — one click, the person's own, kept by the backend; the agent isn't told
  const bag = act.bag(k);
  const dismiss = async () => {
    bag.busy = true; bag.err = ''; act.repaint();
    bag.err = (await act.dismiss(q)) || '';
    bag.busy = false; act.repaint();
  };
  const quiet = w.dismissed ? html`<span class="wsc-muted wsc-dismissed" data-dismissed><span>${w.dismissed}</span>${w.dismissedAt ? html` <span>${w.dismissedAt}</span>` : nothing}</span>` : nothing;
  const dismissBtn = w.dismiss ? html`<button class="quiet" data-dismiss ?disabled=${bag.busy || act.offline} data-tip="The red mark goes. The card stays, and your agent isn’t told."
    @click=${dismiss}>${W.dismiss}</button>` : nothing;
  return html`<div class="wsc wsc-req ${w.waits ? 'wsc-waits' : ''} ${w.todo ? 'wsc-open-fail' : ''}" data-req=${q.id} data-ref=${q.ref || ''} data-state=${q.state || ''} data-kind=${w.kind}
    data-dismissed=${w.dismissed ? 'true' : nothing}>
    <div class="wsc-row"><span class="wsc-name">${icon(w.waits ? 'shield' : w.glyph)}<b>${head}</b></span>${w.parts.length ? parts(w.parts) : w.line ? html`<span class="wsc-muted">${w.line}</span>` : nothing}</div>
    <div class="wsc-what"><span class="wsc-quote" data-tip="Your agent’s words">${w.what}</span>${w.tile && !w.what.includes(w.tile) ? html` <b>${w.tile}</b>` : nothing}</div>
    ${w.result ? html`<div class="wsc-line">${w.result}</div>` : nothing}
    ${w.lines && w.lines.length ? planTable(q) : nothing}
    ${w.todo ? html`<div class="wsc-line wsc-wrap" data-todo>${w.todo}</div>` : nothing}
    ${local ? html`<div class="wsc-line">${W.startFromBrief}</div>` : nothing}
    ${btn === W.retryMarker ? html`<div class="wsc-btns">${marker(act, btn, () => act.openNeeds(), act.offline, 'retry')}</div>`
      : btn || w.dismiss || w.dismissed ? html`<div class="wsc-btns">${btn ? html`<button ?disabled=${off} data-tip=${btn === W.open ? 'Each line’s result' : nothing}
      @click=${() => (opens ? act.review(q) : act.send(`Please ask again: ${q.title || w.what}`))}>${btn}</button>` : nothing}${dismissBtn}${quiet}</div>` : nothing}
    ${bag.err ? html`<div class="wsc-err" role="alert">${bag.err}</div>` : nothing}
  </div>`;
}

// ---- the brief ("scope, then hand off") ----------------------------------------------------------

function briefView(blk, act) {
  const b = blk.data;
  const w = briefCard(b, act.tileName, act.startDefaults(b));
  const bag = act.bag(blk.k);
  const editing = !!bag.editing && w.editable;
  const vals = bag.vals || (bag.vals = Object.fromEntries(w.fields.map((f) => [f.key, f.value])));
  const save = async () => {
    bag.busy = true; bag.err = ''; act.repaint();
    const err = await act.briefSave(b, vals);
    bag.busy = false; bag.err = err || '';
    if (!err) { bag.editing = false; bag.vals = null; }
    act.repaint();
  };
  const start = async () => {
    bag.busy = true; bag.err = ''; act.repaint();
    bag.err = (await act.briefStart(b)) || '';
    bag.busy = false; act.repaint();
  };
  const id = `brief-${b.id}`;
  return html`<div class="wsc wsc-brief" data-brief=${b.id} data-state=${w.state} aria-labelledby=${id + '-h'}>
    <div class="wsc-row"><span class="wsc-name">${icon('doc')}<b id=${id + '-h'} data-tip="What the tile agent is told first">${w.title}</b></span>
      ${w.status ? html`<span class="wsc-st">${w.status}</span>` : nothing}
      ${w.editable && !editing ? html`<button class="quiet wsc-edit" @click=${() => { bag.editing = true; act.repaint(); }} aria-label="Edit the brief">${icon('pencil')}Edit</button>` : nothing}</div>
    <div class="wsc-muted wsc-by" data-brief-by>${w.by}</div>
    <dl class="wsc-fields">${w.tiles.length ? html`<div class="wsc-field" data-field="tiles"><dt>Tiles</dt><dd>${w.tiles.map((t) => html`<div class="wsc-tline" data-tile=${t.tile}>${tileIcon(t.tile)}<b data-tip=${t.tile}>${t.name}</b><span class="wsc-muted">${t.why}</span></div>`)}</dd></div>` : nothing}${w.fields.map((f) => html`<div class="wsc-field" data-field=${f.key}>
      <dt id=${`${id}-${f.key}`}>${f.label}</dt>
      <dd>${editing ? html`<textarea rows="2" aria-labelledby=${`${id}-${f.key}`} .value=${vals[f.key] || ''} @input=${(e) => { vals[f.key] = e.target.value; }}></textarea>`
        : f.value || html`<span class="wsc-muted">—</span>`}</dd></div>`)}</dl>
    ${bag.err ? html`<div class="wsc-err" role="alert">${bag.err}</div>` : nothing}
    <div class="wsc-btns">
      ${editing ? html`<button class="primary" ?disabled=${bag.busy} @click=${save}>Save</button>
        <button ?disabled=${bag.busy} @click=${() => { bag.editing = false; bag.vals = null; act.repaint(); }}>Cancel</button>`
        : w.button ? html`<button class="primary wsc-start" ?disabled=${bag.busy || w.none || (act.offline && w.button !== W.start)} @click=${start}
          data-tip=${w.button === W.start ? 'Starts it now. Your preferences let tile agents start without asking.' : 'Shows the start as it will be sent. You allow it there.'}>${icon(w.button === W.start ? 'play' : 'shield')}${w.button}</button>` : nothing}
      ${w.waiting && !editing ? waitingLine(act, () => act.review(w.request), act.offline, !!b.busy) : nothing}
      ${w.retry && !editing ? marker(act, W.retryMarker, () => act.openNeeds(), act.offline, 'retry') : nothing}
      ${w.waiting && !editing ? parts(w.parts) : nothing}
    </div>
    ${w.chips.length && w.editable ? html`<div class="wsc-row wsc-runs" data-runs-on><span class="wsc-muted" data-tip=${w.pickNote || nothing}>Runs on</span>
      <span class="wsc-chips">${w.chips.map((c) => html`<span class="wsc-chip ${c.tone ? 'wsc-' + c.tone : ''}">${c.text}</span>`)}</span></div>` : nothing}
    ${w.outcome ? html`<div class="wsc-line wsc-wrap" data-outcome>${w.outcome}</div>` : nothing}
    ${w.signin ? html`<div class="wsc-line wsc-wrap wsc-signin" data-signin=${w.signin.harness}>${icon('warning')}<span data-tip="Without it the tile agent starts signed out. Your agent never sees the sign-in." tabindex="0">Needs your ${w.signin.name} sign-in</span>
      <button class="wsc-signin-go" ?disabled=${act.offline} @click=${() => act.signIn(w.signin.harness)}>${w.signin.button}</button></div>` : nothing}
  </div>`;
}

// ---- refusals (cards.refusals) -------------------------------------------------------------------

const WAYS = {
  scope: (act, p) => html`<button class=${p ? 'primary' : ''} @click=${() => act.openScope({})}>Open scope</button>`,
  model: (act, p) => html`<button class=${p ? 'primary' : ''} @click=${() => act.openScope({ models: true })}>Change the model…</button>`,
  whatCan: (act, p) => html`<button class=${p ? 'primary' : ''} @click=${() => act.whatCan()}>${W.whatCanItDo}</button>`,
};
function refusalView(f, act) {
  const r = refusalCard(f, act.tileName);
  if (r.quiet) return html`<div class="wsc wsc-quiet" role="status" data-refusal=${r.kind}>${icon(r.icon)}${r.text}</div>`;
  return html`<div class="wsc wsc-refusal ${r.kind === 'policy' || r.kind === 'taint' ? 'wsc-policy' : ''}" data-refusal=${r.kind}>
    <div class="wsc-row"><span class="wsc-name">${icon(r.icon)}<b>${r.title}</b></span></div>
    ${r.text ? html`<p class="wsc-p">${r.text}</p>` : nothing}
    ${r.note ? html`<p class="wsc-p wsc-muted">${r.note}</p>` : nothing}
    ${r.ways.length ? html`<div class="wsc-btns">${r.ways.map((w, i) => WAYS[w](act, i === 0))}</div>` : nothing}</div>`;
}

// ---- the agent's question, when it is a redirect or a "can't" ----------------------------------------

// a request about code: the tile's own agent takes it as written, or the person says the outcome
function redirectView(d, act) {
  const tile = d.tile ? act.tileName(d.tile) || d.tile : '';
  return html`<div class="wsc wsc-redirect" data-ask="redirect">
    <div class="wsc-row"><span class="wsc-name">${icon('code')}<b>Your agent doesn’t edit code</b></span></div>
    ${d.question ? html`<p class="wsc-p wsc-quote">${d.question}</p>` : nothing}
    ${d.waits ? html`<div class="wsc-ways">
      ${tile ? html`<button class="wsc-way" data-tip="Opens there with your message, unsent" @click=${() => act.handTo(d.tile, d.draft)}>${icon('external')}<span><b>Hand this to ${possessive(tile)} own agent</b></span></button>` : nothing}
      <button class="wsc-way" data-tip="Say what should be true when it’s done. Your agent briefs the tile’s." @click=${() => act.fill('The outcome I want: ')}>${icon('pencil')}<span><b>Tell me the outcome instead</b></span></button></div>`
      : html`<div class="wsc-line">${d.answer != null ? 'You answered in the conversation.' : d.stale ? W.staleQuestion : 'A newer question replaced this one.'}</div>`}
  </div>`;
}

// what it can't do, and the nearest things it can (each a reply)
function cantView(d, act) {
  return html`<div class="wsc wsc-refusal" data-ask="cant">
    <div class="wsc-row"><span class="wsc-name">${icon('info')}<b>Can’t do this</b></span></div>
    ${d.question ? html`<p class="wsc-p">${d.question}</p>` : nothing}
    ${d.waits && d.choices.length ? html`<div class="wsc-ways">${d.choices.map((c) => html`<button class="wsc-way" @click=${() => act.send(c)}>${icon('caret-right')}<span>${c}</span></button>`)}</div>` : nothing}
    ${d.answer != null ? html`<div class="wsc-line">You answered: ${d.answer}</div>` : d.stale ? html`<div class="wsc-line">${W.staleQuestion}</div>` : nothing}
    <div class="wsc-btns">${WAYS.whatCan(act)}</div></div>`;
}

// ---- quick replies ------------------------------------------------------------------------
// The agent's suggestions: a click fills the composer, to edit or send —
// never a message by itself (xbin D241).

function repliesView(d, act) {
  return html`<div class="wsc wsc-replies" role="group" aria-label="quick replies">${(d.choices || []).map((c) => html`<button class=${c.primary ? 'primary' : ''} data-tip=${c.tip || nothing}
    @click=${() => act.fill(c.send || c.fill || c.label)}>${c.label}</button>`)}</div>`;
}

function noticeCard(d) {
  return html`<div class="wsc wsc-quiet" role="status">${icon(d.icon || 'info')}<span>${d.bold ? html`<b>${d.bold}</b> ` : nothing}${d.text || ''}</span></div>`;
}
