// settings-classes.js — Settings → Classes (D116), the managers': the classes
// a line each (its tools, who may use it, whether it can move internal data
// out), the one new chats start with, and one class in a form of its own.
// What it says and sends is model/classes.js.
//
// A class is saved whole, not field by field: its parts are checked together
// (a coding agent needs a sandbox with a network), it applies to the
// conversations that run in it at once, and one that can both read internal
// data and reach out is confirmed first. The form is kept as it is typed
// (ctx.drafts) until it is saved or cancelled. PUT /classes replaces the
// whole set, so it is read again right before each change: another window's
// stay.
import { html, render, nothing } from '/vendor/lit-all.min.js';
import * as C from './model/classes.js';
import * as actions from './model/actions.js';
import { docOf } from './model/settings.js';
import { LADDER as EFFORT_LADDER, word as effortWord } from './model/effort.js';
import { shortModel } from './model/model-name.js';
import { clsIcon } from './classes.js';
import { prettyBtn } from './pretty-open.js'; // Show Pretty (D364), on an xbind that serves it
import { pageTpl, markTpl } from './settings-ui.js';

const warnIcon = html`<bx-icon name="warning"></bx-icon>`;
const mixedTpl = html`<span class="badge clswarn" data-tip=${C.MIXED_WHY} data-tip-doc=${docOf('classes')}>${warnIcon}${C.MIXED}</span>`;
const toolsOf = (c) => (c.toolsets || []).map((id) => C.TOOLSETS.find((t) => t.id === id)?.label || id).join(', ') || 'Core tools only';

export async function pageClasses(box, ctx) {
  const { app } = ctx;
  let state = null, err = '', saved = '', savedT = 0;
  const draft = () => ctx.drafts.get('classes');
  const paint = () => { if (box.isConnected) render(draft() ? formTpl() : listTpl(), box); ctx.frame(); };
  const edit = (f) => { ctx.drafts.set('classes', { form: f, dirty: false, err: '' }); paint(); };
  const drop = () => { ctx.drafts.delete('classes'); paint(); };
  const mark = (what) => { saved = what; clearTimeout(savedT); savedT = setTimeout(() => { saved = ''; paint(); }, 2000); };

  // change(plan): plan(the classes as they are stored now) → the PUT's body. A 409 (a mixed class it did not know was
  // confirmed) asks, then sends it again confirmed.
  async function change(plan) {
    const body = plan(C.listOf(await actions.classes()));
    try { state = await app.saveClasses(body); } catch (e) {
      if (e.status !== 409 || !confirm(`${e.message}\n\nSave anyway?`)) throw e;
      state = await app.saveClasses({ ...body, confirmMixed: true });
    }
  }
  const run = async (what, plan) => {
    err = '';
    try { await change(plan); mark(what); } catch (e) { err = e.message; }
    paint();
  };

  async function save(e) {
    e.preventDefault();
    const d = draft(), f = d.form;
    d.err = C.check(f, state);
    if (d.err) return paint();
    const mixed = C.reach(C.classOf(f)).mixed;
    if (mixed && !confirm(C.confirmWords(f))) return undefined;
    try {
      await change((now) => {
        const p = C.savePlan(now, f.orig && !C.find(now, f.orig) ? { ...f, orig: '' } : f); // deleted meanwhile: it is made again
        return mixed ? { ...p.body, confirmMixed: true } : p.body;
      });
      if (draft() === d) ctx.drafts.delete('classes');
      mark(f.id.trim());
    } catch (x) { d.err = x.message; }
    return paint();
  }

  const listTpl = () => pageTpl('classes', html`${err || state.fallback ? html`<div class="err" role="alert" id="cl-err">${err || 'This agent’s backend lists no classes.'}</div>` : nothing}
    <div class="clslist">${C.editorRows(state).map((r) => {
      const c = state.classes.find((x) => x.id === r.id);
      return html`<div class="srow clsrow" data-cls=${r.id}><span class="nm" data-tip=${r.description || nothing}>${clsIcon(r)}${r.name}</span>
        ${r.id === state.default ? html`<span class="badge">default</span>` : nothing}${c.who === 'managers' ? html`<span class="badge">managers only</span>` : nothing}${c.mixed ? mixedTpl : nothing}
        <span class="grow tools" data-tip=${toolsOf(c)} data-tip-title="Tools">${toolsOf(c)}</span>${markTpl(saved === r.id ? { state: 'saved' } : null)}
        <button class="btn ghost btnsm" data-edit=${r.id} @click=${() => edit(C.formOf(c))}>Edit</button>
        ${r.del ? html`<button class="btn ghost btnsm dng" data-del=${r.id} @click=${() => { if (confirm(r.del.confirm)) run('', (now) => C.removePlan(now, r.id).body); }}>${c.builtin ? 'Reset' : 'Delete'}</button>` : nothing}</div>`;
    })}</div>`, {
    tip: 'Which tools a conversation gets. It is fixed when the conversation starts.',
    actions: html`${markTpl(saved === '=' ? { state: 'saved' } : null)}<label class="sdef" for="cl-default" data-tip="For a person who has picked none in the composer.">New chats start as</label>
      <select id="cl-default" @change=${(e) => run('=', (now) => C.defaultPlan(now, e.target.value).body)}>
        ${state.classes.map((c) => html`<option value=${c.id} .selected=${c.id === state.default}>${c.name || c.id}</option>`)}</select>
      <button class="btn ghost btnsm" id="cl-new" @click=${() => edit(C.blankForm())}><bx-icon name="plus"></bx-icon>New class</button>`,
  });

  function formTpl() {
    const d = draft(), f = d.form;
    const touch = () => { d.dirty = true; paint(); };
    const set = (k) => (e) => { f[k] = e.target.value; touch(); };
    const has = (t) => f.toolsets.includes(t);
    const field = (id, label, control, { tip = '', span = 1, extra = nothing } = {}) => html`<div class="field" style=${span > 1 ? `grid-column: span ${span}` : nothing}>
      <label for=${id} data-tip=${tip || nothing} data-tip-doc=${tip ? docOf('classes') : nothing}>${label}${extra}</label>${control}</div>`;
    const input = (k, ph = '', cls = '') => html`<input id=${`clf-${k}`} class=${cls || nothing} .value=${f[k]} @input=${set(k)} placeholder=${ph || nothing} autocomplete="off">`;
    const check = (on, change, label, tip, data) => html`<label class="chk" data-tip=${tip || nothing}><input type="checkbox" data-ts=${data.ts || nothing} data-eg=${data.eg || nothing} data-harness=${data.harness || nothing}
      .checked=${on} @change=${change}><span>${label}</span></label>`;
    // all of them, or only the ones ticked (or named)
    // tips: only()
    const only = (mode, label, tip, names) => html`${field(`clf-${mode}`, label, html`<select id=${`clf-${mode}`} @change=${set(mode)}>
        <option value="all" .selected=${f[mode] !== 'only'}>All</option><option value="only" .selected=${f[mode] === 'only'}>Only these</option></select>`, { tip })}
      ${f[mode] === 'only' ? html`<div class="field" style="grid-column: span 2; min-width: 0">${names()}</div>` : nothing}`;
    const named = (k, bound) => () => html`<div class="checks">${C.names(f[k], bound).map((x) => check(x.on, () => { f[k] = C.toggleName(f[k], x.name); touch(); }, html`<span class="mono">${x.name}</span>`, '', {}))}</div>
      <input id=${`clf-${k}`} class="mono" aria-label="Names" .value=${f[k]} @input=${set(k)} placeholder="names, comma-separated">`;
    const cat = app.catalog || {}, refs = (cat.data || []).map((m) => m.ref || m.id);
    const models = [...refs.map((v) => ({ v, l: shortModel(v, refs) })), ...(f.model && !refs.includes(f.model) ? [{ v: f.model, l: `${shortModel(f.model, refs)} (not listed)` }] : [])];
    const mixed = C.reach(C.classOf(f)).mixed;
    return pageTpl('classes', html`<form class="sform clsform" id="clsform" @submit=${save}>
      <div class="g3">${field('clf-name', 'Name', input('name', 'Research'))}
        ${field('clf-id', 'Id', html`<input id="clf-id" class="mono" .value=${f.id} ?disabled=${!!f.orig} @input=${set('id')} placeholder="research" autocomplete="off">`, { tip: 'What automations and the API call it. It can’t be changed later.' })}
        ${field('clf-icon', 'Icon', input('icon', 'one emoji or symbol'))}
        ${field('clf-who', 'Who may use it', html`<select id="clf-who" @change=${set('who')}><option value="everyone" .selected=${f.who !== 'managers'}>Everyone</option>
          <option value="managers" .selected=${f.who === 'managers'}>Managers</option></select>`, { tip: 'Managers are the people who may change this tile.' })}</div>
      ${field('clf-description', 'Description', input('description'), { tip: 'Shown in the composer’s class menu.' })}
      <div class="field"><label data-tip="Memory, notes, asking and notifying are in every class.">Tools</label>
        <div class="checks">${C.TOOLSETS.map((t) => check(has(t.id), (e) => { f.toolsets = C.toggle(f.toolsets, t.id, e.target.checked); touch(); }, t.label, t.hint, { ts: t.id }))}</div></div>
      ${mixed ? html`<div class="clsmixed" role="status" data-tip=${C.MIXED_WHY} data-tip-doc=${docOf('classes')}>${warnIcon}<span>This class ${C.MIXED}.</span></div>` : nothing}
      ${C.harnessWhy(f) ? html`<div class="clsmixed" role="status" id="clf-harness-why">${warnIcon}<span>${C.HARNESS_WHY}</span></div>` : nothing}
      ${has('sandbox') ? html`<div class="field"><label data-tip="The networks a sandbox bound to one of its conversations may have." data-tip-doc=${docOf('classes')}>Sandbox network</label>
          <div class="checks line">${C.EGRESS.map((x) => check(f.egress.includes(x.id), (ev) => { f.egress = C.toggle(f.egress, x.id, ev.target.checked); touch(); }, x.label, x.hint, { eg: x.id }))}</div></div>` : nothing}
      ${has('internal') || has('sandbox') || has('harness') ? html`<div class="g3">
        ${has('sandbox') ? only('managersMode', 'Sandbox managers', '', named('managers', C.ifaceNames(globalThis.xbin?.iface?.('sandboxes')))) : nothing}
        ${has('internal') ? only('mcpMode', 'MCP servers', '', named('mcp', C.ifaceNames(globalThis.xbin?.iface?.('mcp')))) : nothing}
        ${has('harness') ? only('harnessesMode', 'Coding agents', 'The ones it may start or hand work to.', () => html`<div class="checks">${C.harnessNames(f.harnesses, app.harness.catalog).map((x) =>
          check(x.on, () => { f.harnesses = C.toggleName(f.harnesses, x.id); touch(); }, x.name, '', { harness: x.id }))}</div>`) : nothing}</div>` : nothing}
      <div class="g3">${field('clf-model', 'Model', html`<select id="clf-model" @change=${set('model')}><option value="" .selected=${!f.model}>Agent’s default</option>
          ${models.map((o) => html`<option value=${o.v} .selected=${o.v === f.model}>${o.l}</option>`)}</select>`, { tip: 'A person’s pick in the composer comes first.' })}
        ${field('clf-effort', 'Reasoning effort', html`<select id="clf-effort" @change=${set('effort')}>${['', 'default', ...EFFORT_LADDER].map((w) =>
          html`<option value=${w} .selected=${w === (f.effort || '')}>${!w ? 'Agent’s default' : w === 'default' ? 'Model’s default' : effortWord(w)}</option>`)}</select>`, { tip: 'A person’s pick in the composer comes first. Only for a model that reasons.' })}</div>
      ${field('clf-system', 'Instructions', html`<textarea id="clf-system" rows="6" .value=${f.system} @input=${set('system')}></textarea>`, {
        tip: 'Added to the base system prompt. Not where a conversation has instructions of its own.', extra: html` ${prettyBtn(() => f.system, 'Class instructions')}` })}
    </form>`, { title: f.orig ? C.find(state, f.orig)?.name || f.orig : 'New class', back: drop, actions: html`
      ${d.err ? html`<span class="err" role="alert" id="clf-err">${d.err}</span>` : nothing}
      <button type="button" class="btn ghost btnsm" id="clf-cancel" @click=${drop}>Cancel</button><button class="btn btnsm" id="clf-save" form="clsform">Save class</button>` });
  }

  const [list] = await Promise.all([actions.classes(), app.harness.catalog.harnesses.length ? null : app.harness.load()]); // the coding agents' names
  app.setClasses(list);
  state = app.classes;
  ctx.onPaint(box, paint);
  paint();
}
