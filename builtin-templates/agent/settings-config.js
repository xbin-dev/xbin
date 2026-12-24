// settings-config.js — the settings' pages that are the config's (D413):
// Models, Instructions, Limits, Features. What they hold is model/
// settings.js; every change is saved as it is made by ctx.store
// (model/config-store.js), whose marks stand beside the fields.
import { html, render, nothing } from '/vendor/lit-all.min.js';
import * as actions from './model/actions.js';
import { CONFIG, FIELDS, featureGroups, effortLabel, docOf } from './model/settings.js';
import { configOptions as effortOptions } from './model/effort.js';
import { shortModel, loadNames } from './model/model-name.js';
import { prettyBtn } from './pretty-open.js'; // Show Pretty (D364), on an xbind that serves it
import { pageTpl, groupTpl, inputTpl, selectTpl, switchTpl, markTpl } from './settings-ui.js';

/** configErrors(store, page): does a page hold a change that was refused? */
export const configErrors = (store, page) => store.errors((CONFIG[page] || []).flatMap((g) => g.fields));

// configPage(tpl, more, ready): a page of the config: drawn at once from what is held, again from what is read (more(ctx,
// paint): what else it shows), and whenever the store has something new; never before the config, and what ready() asks
// for, are here
const configPage = (tpl, more = () => {}, ready = () => true) => async (box, ctx) => {
  const paint = () => { if (box.isConnected && ctx.store.cfg && ready()) render(tpl(ctx), box); };
  const read = Promise.all([ctx.store.load(), more(ctx, paint)]);
  ctx.onPaint(box, paint);
  paint();
  await read;
  paint();
};

// --- Models ---------------------------------------------------------------------------

const provName = (path) => String(path || '').replace(/^apps\//, '');
// what a reference is written as in a tip: its provider, then its id
const whole = (ref) => String(ref || '').replace('|', ' | ');

function modelsTpl({ app, store }) {
  const cat = app.catalog || {}, data = cat.data || [], provs = cat.providers || [];
  const refs = data.map((m) => m.ref || m.id);
  const many = new Set(data.map((m) => m.provider)).size > 1;
  const listed = data.map((m, i) => ({ value: refs[i], label: shortModel(refs[i], many ? refs.filter((_, j) => data[j].provider === m.provider) : refs), group: many ? provName(m.provider) : '' }));
  // General empty, the catalog's default is what runs: say which
  const general = store.cfg.models?.general || store.cfg.model || '';
  const dflt = (f) => (f.key === 'models.general' && !general && cat.defaultModel ? `Default (${shortModel(cat.defaultModel, refs)})`
    : general && (f.key === 'models.code' || f.key === 'models.memory') ? 'As conversations' : 'Provider’s default');
  const tier = (f) => selectTpl(store, f, [{ value: '', label: dflt(f) }, ...listed], 'models', store.value(f) ? whole(store.value(f)) : '');
  const [tiers, reasoning] = CONFIG.models;
  return pageTpl('models', html`
    ${groupTpl(tiers.title, html`${data.length ? nothing : html`<div class="snone err" id="models-none"><bx-icon name="warning"></bx-icon> No models. Bind an LLM provider to <span class="mono">llm</span>.</div>`}
      <div class="sgrid">${tiers.fields.map(tier)}</div>`)}
    ${groupTpl(reasoning.title, html`<div class="sgrid">${reasoning.fields.map((f) => selectTpl(store, f, effortOptions(store.value(f)).map((w) => ({ value: w, label: effortLabel(w) })), 'models'))}</div>`)}
    ${provs.length ? groupTpl('Providers', html`<div class="sprov">${provs.map((p) => html`<span data-provider=${p.path} data-ok=${p.ok ? '1' : '0'}>
      <bx-icon class=${p.ok ? 'ok' : 'err'} name=${p.ok ? 'ok' : 'error'} label=${p.ok ? 'reachable' : 'not reachable'}></bx-icon><span class="mono">${p.path}</span>${
        p.ok ? nothing : html`<span class="err">${p.error || 'unreachable'}</span>`}${
        p.legacy ? html`<span class="badge" data-tip="Found by its name. Bind it to the llm interface to choose who may use it." data-tip-doc=${docOf('models')}>not bound</span>` : nothing}</span>`)}</div>`) : nothing}`);
}
export const pageModels = configPage(modelsTpl, async ({ app }, paint) => { loadNames().then(paint); await app.loadModels(); });

// --- Instructions ---------------------------------------------------------------------

function instructionsTpl({ store }) {
  const f = FIELDS.system, m = store.mark(f);
  return pageTpl('instructions', html`<div class="sprompt ${m?.state === 'error' ? 'bad' : ''}" data-key="system">
      <textarea id="sf-system" aria-label=${f.label} spellcheck="false" .value=${store.value(f)} @change=${(e) => store.set(f, e.target.value)}></textarea>
      ${m?.state === 'error' ? html`<span class="sferr" role="alert">${m.text}</span>` : nothing}</div>`, {
    tip: f.tip,
    actions: html`${markTpl(m)}${prettyBtn(() => document.getElementById('sf-system')?.value ?? store.value(f), f.label)}
      <button class="btn ghost btnsm" id="system-undo" ?disabled=${!store.undoable(f)} data-tip="Back to the text before the last save." @click=${() => store.undo(f)}>Undo</button>`,
  });
}
export const pageInstructions = configPage(instructionsTpl);

// --- Limits ---------------------------------------------------------------------------

export const pageLimits = configPage(({ store }) => pageTpl('limits', CONFIG.limits.map((g) =>
  groupTpl(g.title, html`<div class="sgrid">${g.fields.map((f) => inputTpl(store, f, 'limits'))}</div>`))));

// --- Features -------------------------------------------------------------------------

let keys = null; // the switches this backend has (GET /features)
export const pageFeatures = configPage(({ store }) => pageTpl('features', featureGroups(keys).map((g) =>
  groupTpl(g.title, html`<div class="sgrid sws">${g.fields.map((f) => switchTpl(store, f, 'features', !!f.needs && !store.value(FIELDS[f.needs])))}</div>`))),
async () => { keys = (await actions.features()).keys || []; }, () => !!keys);
