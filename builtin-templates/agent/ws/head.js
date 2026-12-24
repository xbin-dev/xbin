// ws/head.js — the page's part of the one row at the dock's top (D412): the
// session's name, its tile agents at work, and — at the row's other end —
// what the session uses: its scope, its model, its context, each a control
// with a tip and a pop-over of its own. The row's two ends are the chrome's
// (its icon; Approvals, ⋯, ×), drawn over this page: the row is inset by
// what the chrome says they take (ws/dock.js makeRoom, ws/css.js). Where it
// is short of room the model's name gives way first, then the numbers; the
// session's name last. The pop-overs of the scope and the model are
// ws/scope.js's; the context's is here.
import { html, nothing } from '/vendor/lit-all.min.js';
import { ring, bar } from '/vendor/chat/gauge.js';
import { DOCS, TIPS, scopeSaid, modelSaid, contextSaid } from './head-words.js';

const icon = (name) => (name ? html`<bx-icon name=${name} aria-hidden="true"></bx-icon>` : nothing);

/** sessionButton(name, open, act): the session in view and its switcher. */
export const sessionButton = (name, open, act) => html`<button class="wsp-sess ${open ? 'on' : ''}" aria-haspopup="dialog" aria-expanded=${open ? 'true' : 'false'} data-tip-title=${name || '…'} data-tip=${TIPS.sessions}
  data-tip-doc=${DOCS.sessions} @click=${act}><span class="nm">${name || '…'}</span>${icon('chevron-down')}</button>`;

/**
 * usesView(o, act): the three controls — o: {counts, model, models, private,
 * budget, open: '' | 'scope' | 'model' | 'context'}; act: {scope(e), model(e),
 * context(e)}.
 */
export function usesView(o, act) {
  const s = scopeSaid(o.counts), m = modelSaid(o.model, o.models, o.private), c = contextSaid(o.budget);
  const on = (k) => (o.open === k ? 'on' : '');
  const exp = (k) => (o.open === k ? 'true' : 'false');
  return html`<button class="wsp-use wsp-scopeb ${on('scope')}" data-use="scope" aria-haspopup="dialog" aria-expanded=${exp('scope')} aria-label=${s.label}
      data-tip-title=${s.title} data-tip=${s.tip} data-tip-doc=${DOCS.scope} @click=${act.scope}>${icon('plug')}<span class="n">${s.n}</span>${s.mark ? html`<span class="wsp-mk" data-mark></span>` : nothing}</button>
    <button class="wsp-use wsp-modelb ${on('model')}" data-use="model" aria-haspopup="dialog" aria-expanded=${exp('model')} aria-label=${m.label}
      data-tip-title=${m.title} data-tip=${m.tip} data-tip-doc=${DOCS.model} @click=${act.model}>${m.private ? html`<span class="lk" data-private>${icon('lock')}</span>` : html`<span class="cp">${icon('cpu')}</span>`}<span class="nm">${m.name}</span></button>
    ${c ? html`<button class="wsp-use wsp-ctxb ${on('context')}" data-use="context" data-state=${c.state || nothing} aria-haspopup="dialog" aria-expanded=${exp('context')} aria-label=${`Context: ${c.tip}`}
      data-tip-title="Context" data-tip=${c.tip} data-tip-doc=${DOCS.context} @click=${act.context}>${ring(c.gauge)}${c.state ? html`<span class="wsp-mk warn" data-mark></span>` : nothing}</button>` : nothing}`;
}

/** contextView(o, act): the context's pop-over — o: {budget, can (there is something to summarise), busy ('' | 'sending' | 'queued'), err}; act: {close(), key(e), summarise()}. */
export function contextView(o, act) {
  const c = contextSaid(o.budget);
  if (!c) return nothing;
  return html`<div class="wsp-pop wsp-context" role="dialog" aria-label="Context" @keydown=${(e) => act.key(e)}>
    <div class="wsp-pop-h"><b data-tip=${TIPS.context} data-tip-doc=${DOCS.context} tabindex="0">Context</b><button class="quiet" aria-label="close" @click=${() => act.close()}>${icon('xmark')}</button></div>
    <div class="wsp-bar" data-bar>${bar(c.gauge)}</div>
    <dl class="wsp-rows">${c.rows.map((r) => html`<dt data-row=${r.key}>${r.name}</dt><dd data-tip=${r.tip || nothing} class=${r.state ? 'warn' : ''} tabindex=${r.tip ? '0' : nothing}>${r.state ? icon('warning') : nothing}${r.value}</dd>`)}</dl>
    ${o.err ? html`<div class="wsc-err wsp-pad" role="alert">${o.err}</div>` : nothing}
    <div class="wsp-pop-f"><span class="grow"></span><button data-summarise ?disabled=${!o.can || !!o.busy} data-tip=${TIPS.summarise} @click=${() => act.summarise()}>${icon('compact')}${o.busy === 'queued' ? 'After this turn' : o.busy ? 'Summarising…' : 'Summarise now'}</button></div>
  </div>`;
}
