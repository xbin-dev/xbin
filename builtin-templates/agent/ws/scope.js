// ws/scope.js — the pop-overs of the scope and the model on the workspace
// agent's page (docs/workspace-agent.md §The agent's page; the controls that open
// them are ws/head.js): what each org and tile is to this session and why,
// the person's ticks staged and applied with one button; the models with
// what a change would connect and disconnect before anything changes, and a
// refused change that offers a new session. The reasons are xbind's (its
// full view); the model is in ws/scope-model.js.
import { html, nothing } from '/vendor/lit-all.min.js';
import { modelName } from '/vendor/chat/model-name.js';
import { DOCS, TIPS, scopeFacts, reachFacts, windowSaid } from './head-words.js';
import { STATES, tree, staged } from './scope-model.js';
import { tileIcon } from './tile-icon.js'; // a tile row named with its icon (D369)

const icon = (name) => (name ? html`<bx-icon name=${name} aria-hidden="true"></bx-icon>` : nothing);

/**
 * scopeView(s, act): the scope's pop-over — s: {full (xbind's view), err,
 * counts, reach, filter, ticks, expanded, busy}: the filters with their
 * counts, what is left out and why as facts, the web and MCP tools, the tree
 * and Apply.
 */
export function scopeView(s, act) {
  const c = s.counts || {};
  const rows = s.full ? tree(s.full, s.ticks, s.filter) : [];
  const st = s.full ? staged(s.full, s.ticks) : { any: false };
  const filters = [['all', 'All', (c.tiles || 0) + (c.notConnected || 0)], ['connected', 'Connected', c.tiles || 0], ['not', 'Not connected', c.notConnected || 0]];
  const facts = scopeFacts(c), reach = reachFacts(s.reach);
  return html`<div class="wsp-pop wsp-scope" role="dialog" aria-label="Scope" @keydown=${(e) => act.key(e)}>
    <div class="wsp-pop-h"><b data-tip=${TIPS.scope} data-tip-doc=${DOCS.scope} tabindex="0">Scope</b><button class="quiet" aria-label="close" @click=${() => act.close()}>${icon('xmark')}</button></div>
    ${s.err ? html`<div class="wsc-err wsp-pad" role="alert">${s.err}</div>` : nothing}
    <div class="wsp-filter" role="group" aria-label="show">
      ${filters.map(([k, w, n]) => html`<button class=${s.filter === k ? 'on' : ''} data-filter=${k} aria-pressed=${s.filter === k ? 'true' : 'false'} @click=${() => act.filter(k)}>${w} <span class="n">${n}</span></button>`)}
      <span class="grow"></span>${s.full ? html`<button class="quiet" data-all @click=${() => act.selectAll()}>Select all allowed</button>` : nothing}
    </div>
    ${facts.length || reach.length ? html`<div class="wsp-facts">${facts.map((f) => html`<span data-fact=${f.key}>${icon(f.icon)}${f.text}</span>`)}${reach.map((r) => html`<span data-fact=${r.key}>${icon(r.icon)}${r.name} <b>${r.value}</b></span>`)}</div>` : nothing}
    ${s.full ? html`<div class="wsp-tree" role="tree" aria-label="orgs and tiles" aria-multiselectable="true" @keydown=${(e) => act.treeKey(e)} @focusin=${(e) => act.treeFocus(e)}>
        ${rows.map((o, i) => orgRow(o, i, s, act))}
      </div>` : s.err ? nothing : html`<div class="wsc-muted wsp-pad" role="status">Loading…</div>`}
    <div class="wsp-pop-f"><span class="grow"></span>
      <button @click=${() => act.close()}>Cancel</button>
      <button class="primary" ?disabled=${!st.any || s.busy} @click=${() => act.apply()}>Apply</button></div>
  </div>`;
}

const boxOf = (state) => (state === 'mixed' ? 'mixed' : state === 'on' ? 'true' : 'false');
function box(state) {
  return html`<span class="wsp-box ${state}" aria-hidden="true">${state === 'on' ? icon('check') : state === 'mixed' ? icon('minus') : nothing}</span>`;
}

function orgRow(o, i, s, act) {
  const open = s.expanded.has(o.id);
  const word = o.state && STATES[o.state] ? STATES[o.state] : null;
  const label = `${o.name}, ${o.ticked} of ${o.of} connected${o.box === 'mixed' ? ', partly selected' : ''}${o.state === 'blocked' ? `, blocked: ${o.reason}` : ''}, ${open ? 'expanded' : 'collapsed'}`;
  return html`<div class="wsp-org" data-org=${o.id}>
    <div class="wsp-ti org" role="treeitem" aria-level="1" aria-expanded=${open ? 'true' : 'false'} aria-checked=${boxOf(o.box)} aria-disabled=${o.box === 'disabled' ? 'true' : 'false'}
        aria-label=${label} tabindex=${i === 0 ? '0' : '-1'} data-key=${'o:' + o.id}
        @click=${(e) => (e.target.closest('.wsp-box,.wsp-tick') ? act.tickOrg(o.id) : act.expand(o.id))}>
      <span class="wsp-tick" @click=${(e) => { e.stopPropagation(); if (o.box !== 'disabled') act.tickOrg(o.id); }}>${box(o.box)}</span>
      ${icon(open ? 'caret-down' : 'caret-right')}${icon(o.kind === 'workspace' ? 'grid' : 'org')}
      <b>${o.name}</b>${o.kind === 'workspace' && !/\borg\b/i.test(o.name) ? html`<span class="wsc-muted"> tiles in no org</span>` : nothing}
      <span class="grow"></span><span class="wsc-muted">${o.ticked} of ${o.of}</span>
      ${word && word.word ? html`<span class="wsp-state ${word.tone}">${icon(word.icon)}${word.word}</span>` : nothing}
    </div>
    ${open ? html`<div role="group">
      ${o.reason && o.tiles.some((t) => t.state === 'blocked') ? html`<div class="wsp-reason">${icon('lock')}<div><span>${o.reason}${o.pinned && !/pinned/.test(o.reason) ? ' (pinned by a workspace admin)' : ''}</span>
        ${o.rule === 'models' ? html` <button @click=${() => act.models({ private: true })}>See what a private model would connect…</button>` : nothing}</div></div>` : nothing}
      ${o.tiles.map((t) => tileRow(t, act))}
    </div>` : nothing}
  </div>`;
}

function tileRow(t, act) {
  const w = STATES[t.state] || { icon: '', word: t.state, tone: '' };
  const label = `${t.name}, ${w.word}${t.state === 'blocked' && t.reason ? `: ${t.reason}` : ''}${t.tickable ? '' : ', dimmed'}`;
  return html`<div class="wsp-ti tile ${t.tickable ? '' : 'dim'}" role="treeitem" aria-level="2" aria-checked=${t.ticked ? 'true' : 'false'} aria-disabled=${t.tickable ? 'false' : 'true'}
      aria-label=${label} tabindex="-1" data-key=${'t:' + t.tile} data-tile=${t.tile} @click=${() => act.tickTile(t.tile)}>
    ${box(t.tickable ? (t.ticked ? 'on' : 'off') : 'disabled')}${tileIcon(t.tile)}<span class="wsp-tname">${t.name}</span>
    <span class="grow"></span><span class="wsp-state ${w.tone}">${icon(w.icon)}${w.word}</span>
    ${t.via ? html`<div class="wsp-via wsc-muted" data-tip=${`In ${t.by || 'this org'} by a share, not by ownership`}>share <span class="wsc-mono">${t.via}</span></div>` : nothing}
  </div>`;
}

// ---- the model -----------------------------------------------------------------------------

/** modelView(s, act): the model's pop-over — s: {view: 'models' | 'whatif' | 'refused', models, model, pick, what, refused, err, busy}. */
export function modelView(s, act) {
  if (s.view === 'refused' && s.refused) return refusedView(s.refused, act);
  const list = s.models || [], ids = list.map((m) => m.id);
  const w = s.what;
  return html`<div class="wsp-pop wsp-models" role="dialog" aria-label="Model" @keydown=${(e) => act.key(e)}>
    <div class="wsp-pop-h"><b data-tip=${TIPS.model} data-tip-doc=${DOCS.model} tabindex="0">Model</b><button class="quiet" aria-label="close" @click=${() => act.close()}>${icon('xmark')}</button></div>
    <div class="wsp-mlist" role="radiogroup" aria-label="models">${list.map((m) => {
      const win = windowSaid(m), name = m.name && m.name !== m.id ? m.name : modelName(m.id, ids);
      return html`<label class="wsp-model ${s.pick === m.id ? 'on' : ''}" data-model=${m.id}>
      <input type="radio" name="wsp-model" .checked=${(s.pick || s.model) === m.id} @change=${() => act.pick(m.id)}>
      <span><b data-tip=${m.id}>${name}</b>${m.id === s.model ? html` <span class="wsc-muted">current</span>` : nothing}
        ${m.private ? html` <span class="wsp-tag ok" data-tip=${TIPS.private}>${icon('lock')}private</span>` : nothing}
        ${m.where || m.upstream ? html`<span class="wsc-muted wsp-where">${m.where || m.upstream}</span>` : nothing}</span>
      ${win ? html`<span class="wsp-win ${win.state}" data-window=${m.windowFrom} data-tip=${`Window. ${win.tip}`}>${win.state ? icon('warning') : nothing}${win.text}</span>` : nothing}</label>`; })}
      ${list.length ? nothing : html`<div class="wsc-muted wsp-pad">No other model is open to you</div>`}</div>
    ${s.pick && s.pick !== s.model ? (w ? html`<div class="wsp-whatif" role="status">
        <div class="wsp-wh">${icon('plug')}If you switch to ${modelName(w.model || s.pick, ids)}${w.private ? html` <span class="wsp-tag ok">${icon('lock')}private</span>` : nothing}</div>
        <div class="wsp-conn">${icon('plus')}${w.connectsWords}</div>
        ${w.connects.length ? html`<div class="wsp-names">${w.connects.map((n) => html`<span class="wsp-name">${icon('grid')}${n}</span>`)}</div>` : nothing}
        <div class="wsp-disc">${icon('xmark')}${w.disconnectsWords}</div>
        ${w.disconnects.length ? html`<ul class="wsp-dlist">${w.disconnects.map((d) => html`<li><b>${d.name}</b>${d.reason ? html` <span class="wsc-muted">${d.reason}</span>` : nothing}</li>`)}</ul>` : nothing}
        ${w.summary ? html`<div class="wsp-sum"><b>${w.summary}</b></div>` : nothing}
      </div>` : html`<div class="wsc-muted wsp-pad" role="status">${s.err || 'Asking xbin what would change…'}</div>`) : nothing}
    <div class="wsp-pop-f"><span class="grow"></span>
      <button @click=${() => act.close()}>Cancel</button>
      <button class="primary" ?disabled=${!w || !s.pick || s.pick === s.model || s.busy} @click=${() => act.switchModel()}>${w && w.allowed ? w.button : 'Switch model'}</button></div>
  </div>`;
}

function refusedView(r, act) {
  return html`<div class="wsp-pop wsp-refused" role="alertdialog" aria-labelledby="wsp-refused-h" @keydown=${(e) => act.key(e)}>
    <div class="wsp-pop-h">${icon('lock')}<b id="wsp-refused-h">${r.title}</b></div>
    <div class="wsp-pad"><p>${r.body}</p><p>${r.after}</p></div>
    <div class="wsp-pop-f col">
      <button class="primary" @click=${() => act.newOn(r.model)}>${r.start}</button>
      <button @click=${() => act.close()}>${r.stay}</button></div>
  </div>`;
}
