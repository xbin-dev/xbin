// auto-triggers.js — event triggers on the Automations page (D87), as the web
// draws them (the state: model/auto-triggers.js): an
// automation that starts work when something happens — an event on a bus
// this agent may read, or a push from a tile bound to it (the webhooks tile).
// Its card and detail (what it takes, where each event goes, whether it is
// wired up — the grant or binding it still needs — and its recent events),
// the form, test fire, and pushes no trigger took yet ("create one").
import { html, nothing } from '/vendor/lit-all.min.js';
import { prettyBtn } from './pretty-open.js'; // Show Pretty (D364), on an xbind that serves it
import { extendKind, KINDS, ago } from './model/auto.js';
import { st, self, startForm as openForm, closeForm, firewall, save, toggle, test, reset, del as remove, triggerCan, status,
  wiring as needs, REASONS, MODES } from './model/auto-triggers.js';
import { choices, ofAutomation } from './model/classes.js';
import { classFieldTpl, clsBadgeTpl } from './classes.js';
import { moreBtn } from './automations.js';
import { SEP } from './menu.js';
import { facts } from './facts.js'; // facts side by side, each its own element

// The trigger's state and actions are model/auto-triggers.js (shared with the
// native view); what is drawn here, and the "are you sure?" before a delete.
const startForm = (page, it, preset = {}) => openForm(page, it, preset, formTpl);
async function del(it, page) {
  if (!confirm(`Delete "${it.name}"? Its runs stay.`)) return;
  await remove(it, page);
}

// --- views ------------------------------------------------------------------------

function statusBadge(it) {
  const s = it.lastStatus || '';
  const k = status(it);
  if (k === 'grant') return html`<span class="badge error" data-tip=${s}>needs a grant</span>`;
  if (k === 'error') return html`<span class="badge error" data-tip=${s}>error</span>`;
  return nothing;
}

function card(p, it) {
  return html`<div class="acard2 ${it.enabled ? '' : 'off'}" data-auto=${'trigger:' + it.id} @click=${() => p.show('trigger', it.id)}>
    <div class="ah"><span class="nm">${it.name}</span>${statusBadge(it)}
      ${it.unread ? html`<span class="badge unread">${it.unread} new</span>` : nothing}
      ${it.enabled ? nothing : html`<span class="badge">off</span>`}
      <span style="flex:1"></span>
      ${it.access === 'oversee' ? html`<span class="muted small">${it.owner}'s</span>` : it.access !== 'owner' && it.owner ? html`<span class="muted small">by ${it.owner}</span>` : nothing}
    </div>
    <div class="as muted small">${facts([it.config ? clsBadgeTpl(ofAutomation(p.classes(), it.config)) : '', `when ${it.summary}`, it.lastRunAt ? `last ${ago(it.lastRunAt)}` : '', it.runs ? `${it.runs} run${it.runs === 1 ? '' : 's'}` : ''])}</div>
  </div>`;
}

function head(it, p) {
  const can = triggerCan(it);
  return html`${can.test ? html`<button class="btn ghost btnsm" @click=${() => test(it, p)}>Test</button>` : nothing}
    ${can.toggle ? html`<label class="chk small"><input type="checkbox" .checked=${it.enabled} @change=${() => toggle(it, p)}> On</label>` : nothing}
    ${moreBtn([
      can.edit && { label: 'Edit', icon: 'pencil', action: 'edit', run: () => startForm(p, it) },
      can.reset && { label: 'Start afresh', icon: 'refresh', action: 'reset', tip: 'Its next event starts a new thread.', run: () => reset(it, p) },
      SEP,
      can.del && { label: 'Delete', icon: 'trash', action: 'delete', danger: true, run: () => del(it, p) },
    ])}`;
}

const DOC = '/docs/agent-automations.md#triggers';

// wiring says what the trigger still needs from outside the agent.
function wiring(it) {
  const c = it.config || {};
  const w = needs(it);
  if (w === 'grant') {
    return html`<div class="note small"><div data-tip=${it.lastStatus || nothing}>No grant to read <code>${c.sourceRef}</code></div>
      <div>Add it to <code>uses</code> in its <code>xbin.json</code>, then approve it:</div><div class="mono">{ "target": "${c.sourceRef}", "role": "reader" }</div></div>`;
  }
  if (w === 'push') {
    return html`<div class="muted small" data-tip="Its pushes arrive once it is bound to this agent." data-tip-doc=${DOC}>Needs <code>bx bind ${c.sourceRef} agents=${self()}</code></div>`;
  }
  return nothing;
}

function detail(it, p) {
  const c = it.config || {};
  if (triggerCan(it).oversee) return html`<div class="muted small">${it.summary}</div>`;
  return html`<div class="muted small">${facts([`when ${it.summary}`, clsBadgeTpl(ofAutomation(p.classes(), c)), `takes ${c.dataClass} data`,
      c.deliver ? html`announces to <code>${c.deliver}</code>` : '',
      c.mode === 'conversation' && c.targetRun ? html`<a @click=${() => p.on.select(c.targetRun)}>its conversation</a>` : ''])}</div>
    ${st.note ? html`<div class="note small said">${st.note}</div>` : nothing}
    ${wiring(it)}
    <div class="agoal">${c.goal}</div>${c.goal ? prettyBtn(() => c.goal, 'The goal each run gets') : nothing}
    <h5>Recent events</h5>
    ${st.events.length ? st.events.map((e) => html`<div class="chrow">
        <span class="muted small">${ago(e.at)}</span><span class="small mono">${e.topic || e.eventId}</span><span style="flex:1"></span>
        ${e.accepted ? (e.runId ? html`<a class="small" @click=${() => p.on.select(e.runId)}>ran #${e.runId}</a>` : html`<span class="small">ran</span>`)
          : html`<span class="small muted">${REASONS[e.reason] || e.reason || 'seen'}</span>`}</div>`)
      : st.read ? html`<div class="muted small empty-line">None yet</div>` : nothing}`;
}

// pushes nobody took: make a trigger from one
function listExtra(p) {
  if (!st.unmatched.length) return nothing;
  return html`${st.unmatched.map((u) => html`<div class="chrow small">
    <span><code>${u.from}</code> sent <b>${u.name}</b>${u.count > 1 ? ` ×${u.count}` : ''}, not taken</span><span style="flex:1"></span>
    <button class="btn ghost btnsm" @click=${() => startForm(p, null, { name: u.name, source: 'push', sourceRef: u.from, match: u.name })}>Create a trigger</button>
  </div>`)}`;
}

function formTpl(p) {
  const f = st.form;
  const set = (k) => (e) => { f[k] = e.target.type === 'checkbox' ? e.target.checked : e.target.value; p.changed(); };
  const opt = (k, v, label, dis = false) => html`<option value=${v} ?selected=${f[k] === v} ?disabled=${dis}>${label}</option>`;
  const { clash, why } = firewall(f, p.classes());
  return html`<div class="autos-page">
    <div class="ahd"><a class="crumb" @click=${() => closeForm(p)}>Automations</a> ›
      <b>${f.id ? 'Edit trigger' : 'New trigger'}</b></div>
    ${p.err ? html`<div class="err">${p.err}</div>` : nothing}
    <div class="row2">
      <div class="field"><label>Name</label><input .value=${f.name} @input=${set('name')} placeholder="deploys"></div>
      <div class="field"><label>When</label><select @change=${set('source')}>
        ${opt('source', 'push', 'a bound tile pushes')}${opt('source', 'bus', 'an event appears on a bus')}</select></div>
    </div>
    <div class="row2">
      <div class="field"><label>${f.source === 'bus' ? 'The bus' : 'The tile'}</label>
        <input class="mono" .value=${f.sourceRef} @input=${set('sourceRef')} placeholder=${f.source === 'bus' ? 'res:apps/calendar/bus' : 'apps/webhooks'}></div>
      <div class="field"><label>Topics starting with</label><input class="mono" .value=${f.match} @input=${set('match')} placeholder="all"></div>
    </div>
    <div class="field"><label data-tip="{{topic}} and {{text}} stand for the event's. Its data comes after, marked as data." data-tip-doc=${DOC}>What to do with each event</label>
      <textarea rows="3" .value=${f.goal} @input=${set('goal')} placeholder="Check the {{topic}} deploy and summarise what changed"></textarea></div>
    <div class="row2">
      <div class="field"><label>Where each event goes</label><select @change=${set('mode')}>
        ${opt('mode', 'isolated', MODES.isolated)}${opt('mode', 'persistent', MODES.persistent)}
        ${f.mode === 'conversation' ? opt('mode', 'conversation', MODES.conversation) : nothing}</select></div>
      <div class="field"><label>At most, per hour</label><input type="number" min="1" .value=${String(f.maxPerHour)} @input=${set('maxPerHour')}></div>
    </div>
    <div class="row2">
      ${classFieldTpl('Class', choices(p.classes(), f.class), (v) => { f.class = v; p.changed(); })}
      <div class="field"><label data-tip="Data from outside may not steer a class that can move internal data out. A bus event is always private." data-tip-doc=${DOC}>The data it takes</label><select @change=${set('dataClass')} ?disabled=${f.source === 'bus'}>
        ${opt('dataClass', 'private', 'private, from this workspace')}${opt('dataClass', 'public', 'public, from outside', f.source === 'bus')}</select></div>
    </div>
    <div class="row2">
      <div class="field"><label>Announce its answers to</label><select @change=${set('deliver')}>
        <option value="" ?selected=${!f.deliver}>nobody</option>
        ${st.sessions.map((s) => html`<option value=${s.key} ?selected=${f.deliver === s.key}>${s.label}</option>`)}
        ${f.deliver && !st.sessions.some((s) => s.key === f.deliver) ? html`<option value=${f.deliver} selected>${f.deliver}</option>` : nothing}</select></div>
      <div class="field"><label>Who can see its runs</label><select @change=${set('visibility')}>
        ${opt('visibility', 'private', 'only you')}${opt('visibility', 'team', 'everyone who can open this agent')}</select></div>
    </div>
    ${clash ? html`<div class="err small">${why}</div>` : nothing}
    <div><button class="btn" ?disabled=${clash} @click=${() => save(p)}>${f.id ? 'Save' : 'Create'}</button></div>
  </div>`;
}

extendKind('trigger', { card, head, detail, listExtra, create: { ...KINDS.get('trigger').create, start: (p) => startForm(p, null) } });
