// native/why.js — "Why?" on an agent message in the app (D355, D356): an
// analysis of kind `why` about that message, asked of this instance's own
// analyst (POST /runs/{id}/trace/analyses) on a screen pushed over the
// conversation — the question, the model the server's offer names first
// and the budget it may spend, said before it starts; then its progress
// with the one working mark and Stop; then the answer's claims, each
// verified citation a block quote and a claim without one "not supported by
// the request". The words and shapes are model/why.js; both native views
// draw the item (native/blocks.js `assistantTpl` with {why}) and the screen
// (native/tools.js's stack, native/ws.js's screens).
//
//   whyItem(b)      the message's ⋯ item, or nothing (no message id, the entry is off, no open conversation)
//   whyTpl(s)       the screen of a stack entry {kind: 'why', run, msg, text}
//   whyScreens      {why: whyTpl}, for native/tools.js's stack
//   wsWhyScreens()  the ws view's screens of those entries, each {key, tpl, back}
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx, push } from './ui.js';
import { ENTRIES } from '../model/debug-menu.js';
import * as W from '../model/why.js';

const has = (name, rev = 1) => { try { return !!native.supports?.(name, rev); } catch { return false; } };
const enc = encodeURIComponent;
const POLL_MS = 1500;

async function call(run, path, body) {
  const r = await globalThis.xbin.fetch(`/api/${globalThis.xbin.self}/runs/${enc(run)}/trace${path}`, body === undefined ? undefined
    : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const j = await r.json().catch(() => null);
  return { status: r.status, ok: r.ok, body: j };
}

/** whyItem(b): "Why?" in an agent message's ⋯ — about this message of the conversation on screen. */
export function whyItem(b) {
  const msg = W.msgIdOf(b);
  const run = ctx.app && ctx.app.sel;
  if (!msg || run == null || !ENTRIES.message) return nothing;
  return html`<button icon="question" @tap=${() => push({ kind: 'why', run, msg, text: W.aboutText(b.text) })}>${W.WHY_WORDS.item}</button>`;
}

// load(s): the head (may this reader start one?), the analyses (the offer; one asked before about this message)
async function load(s) {
  s.loading = true;
  try {
    const h = await call(s.run, '/head');
    if (!h.ok) { s.refused = W.refusalWords(h.status, h.body, null); return; }
    const a = await call(s.run, '/analyses?from=0&limit=20');
    s.refused = !a.ok ? W.refusalWords(a.status, a.body, null) : W.refusalWords(200, null, h.body);
    s.offer = (a.ok && a.body && a.body.offer) || null;
    if (!s.refused && !s.offer) s.refused = REFUSED_NONE;
    const before = a.ok ? W.priorWhy(a.body && a.body.items, s.msg) : null;
    if (before) { s.question = before.question || s.question; await read(s, before.id); }
  } catch (e) {
    s.refused = String((e && e.message) || e);
  } finally {
    s.loading = false;
    ctx.paint();
  }
}
// (a head that may start one, with no offer: the source says nothing of models or budgets — nothing is started blind)
const REFUSED_NONE = W.refusedWords('unsupported', '');

// read(s, id): one analysis — followed while it runs, its answer once done
async function read(s, id) {
  const r = await call(s.run, `/analyses/${enc(id)}`);
  if (!r.ok || !r.body) return;
  if (W.running(r.body)) { s.asking = r.body; follow(s, id); } else { s.asking = null; s.answer = r.body; s.problem = W.endWords(r.body); }
}

function follow(s, id) {
  if (s.timer) return;
  const tick = async () => {
    s.timer = null;
    if (!ui.stack.includes(s) || !s.asking || s.asking.id !== id) return; // (the screen went: nothing polls for it)
    try { await read(s, id); } catch { /* again next time */ }
    if (s.asking && s.asking.id === id && ui.stack.includes(s)) s.timer = setTimeout(tick, POLL_MS);
    ctx.paint();
  };
  s.timer = setTimeout(tick, POLL_MS);
}

// (Ask is never disabled: the field repaints nothing per keystroke, so an empty question is said on the tap)
async function ask(s) {
  if (s.asking || !s.offer) return;
  const q = String(s.question || '').trim();
  if (!q) { s.problem = W.WHY_WORDS.empty; ctx.paint(); return; }
  s.problem = ''; s.answer = null; s.budget = s.offer.why || null; s.starting = true;
  ctx.paint();
  try {
    const r = await call(s.run, '/analyses', W.whyRequest({ question: q, model: W.pickModel(s.offer), msg: s.msg }));
    if (!r.ok || !r.body || !r.body.id) { s.problem = r.ok ? W.WHY_WORDS.notStarted : W.refusalWords(r.status, r.body, null); return; }
    s.budget = r.body.budget || s.budget;
    s.asking = { id: r.body.id, kind: 'why', status: r.body.status || 'queued' };
    follow(s, r.body.id);
  } catch (e) {
    s.problem = String((e && e.message) || e);
  } finally {
    s.starting = false;
    ctx.paint();
  }
}

async function stop(s) {
  const id = s.asking && s.asking.id;
  if (!id) return;
  try {
    const r = await call(s.run, `/analyses/${enc(id)}/stop`, {});
    if (!r.ok) s.problem = `Could not stop it: ${(r.body && r.body.error) || `HTTP ${r.status}`}`;
  } catch (e) { s.problem = `Could not stop it: ${(e && e.message) || e}`; }
  ctx.paint();
}

// a citation: its words as a block quote, its mark beneath (verified, verified and moved, not supported, why rejected)
const citeTpl = (quote, mark, ok) => html`<markdown source=${W.quoteMd(quote)}/><text style="caption" tone=${ok ? 'muted' : 'danger'}>${mark}</text>`;
const claimTpl = (c, i) => html`<section title=${i === 0 ? W.WHY_WORDS.answer : nothing}>
  <text selectable>${c.text}</text>
  ${c.supported ? nothing : html`<badge tone="danger" text=${W.WHY_WORDS.notSupported}/>`}
  ${repeat(c.cites, (x, j) => j, (x) => citeTpl(x.quote, x.mark, x.ok))}
</section>`;

// the line while it runs: the one working mark where the app draws it (card rev 2, D324), a moving status line else
function workingTpl(s) {
  const words = W.progressWords(s.asking, s.budget);
  const stopBtn = html`<button role="destructive" size=${has('button', 3) ? 's' : nothing} @tap=${() => stop(s)}>${W.WHY_WORDS.stop}</button>`;
  return has('card', 2) ? html`<card live="work"><text style="footnote">${words}</text>${stopBtn}</card>`
    : html`<activity text=${words} live/>${stopBtn}`;
}

/** whyTpl(s): the screen. */
export function whyTpl(s) {
  if (s.question === undefined) s.question = W.WHY_WORDS.question;
  if (!s.loaded) { s.loaded = true; load(s); }
  const o = W.offerWords(s.offer);
  const claims = s.answer && s.answer.status === 'done' ? W.claimsOf(s.answer) : [];
  const rejected = s.answer && s.answer.status === 'done' ? W.rejectedOf(s.answer) : [];
  return html`<screen title=${W.WHY_WORDS.title} subtitle=${`run ${s.run}`} style="form">
    <section title=${W.WHY_WORDS.about}><text style="footnote" tone="muted" lines=${4}>${s.text || `message ${s.msg}`}</text></section>
    <section>
      ${s.loading ? html`<progress label=${W.WHY_WORDS.loading}/>`
        : s.refused ? html`<text style="footnote" tone="muted">${s.refused}</text>`
        : s.asking ? workingTpl(s)
        : html`<field label=${W.WHY_WORDS.label} kind="multiline" value=${s.question} ?disabled=${!!s.starting}
              @input=${(e) => { s.question = String(e.value ?? ''); }}/>
            ${o.model ? html`<text style="caption" tone="muted" mono>${o.model}</text>` : nothing}
            ${o.budget ? html`<text style="caption" tone="muted">${o.budget}</text>` : nothing}
            <button role="primary" ?busy=${!!s.starting} @tap=${() => ask(s)}>${W.WHY_WORDS.ask}</button>`}
      ${s.problem ? html`<notice tone="danger" text=${s.problem}/>` : nothing}
    </section>
    ${claims.length ? repeat(claims, (c, i) => i, claimTpl)
      : s.answer && s.answer.status === 'done' ? html`<section><text tone="muted">${W.WHY_WORDS.nothing}</text></section>` : nothing}
    ${rejected.length ? html`<section title=${W.WHY_WORDS.rejected}>${repeat(rejected, (x, j) => j, (x) => citeTpl(x.quote, x.why, false))}</section>` : nothing}
  </screen>`;
}

export const whyScreens = { why: whyTpl };

/** wsWhyScreens(): the ws view's screens of the entries (native/ws.js), each {key, tpl, back}. */
export function wsWhyScreens() {
  return ui.stack.filter((s) => s.kind === 'why').map((s, i) => ({
    key: `why:${i}:${s.msg}`,
    back: () => { const j = ui.stack.indexOf(s); if (j >= 0) ui.stack.splice(j, 1); },
    tpl: () => whyTpl(s),
  }));
}
