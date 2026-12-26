// native/settings.js — the agent's settings in the app (D413, D414): a sheet
// over the page, as the web's dialog: the list of pages with their icons, a
// page pushed over it. All of it is the whole agent's; what is one
// conversation's (its files, its memory, its model) is on the conversation.
//
// The pages and every field of the config are model/settings.js's (PAGES,
// CONFIG), so a setting has the web's name, place and limits here. A change
// is saved as it is made (model/config-store.js: PATCH /config, a field at a
// time, so another window's change stays): a pick or a switch at once, a
// number or a text when it is left. "saved" stands by its group for a
// moment, why it was refused under the field. The other pages are classes.js,
// harness-catalog.js, tools.js (the skill library) and mcp-direct.js.
//
// The screens are entries of ui.stack as any other ({kind: 'settings'} and
// what was pushed over it); native/main.js draws them in the sheet
// (settingsAt). Someone who isn't a manager has one page: MCP.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { PAGES, CONFIG, FIELDS, featureGroups, effortLabel, docOf, pagesFor, placeholderOf } from '../model/settings.js';
import { ConfigStore } from '../model/config-store.js';
import { configOptions as effortOptions } from '../model/effort.js';
import { shortModel } from '../model/model-name.js';
import { ui, ctx, push, guard, fail } from './ui.js';
import { rev, waitingTpl } from './caps.js';
import { classScreens } from './classes.js';
import { partitionState, staticMcp, mcpNote } from '../model/partition.js';
import { directSectionTpl, loadDirect } from './mcp-direct.js'; // servers connected by URL

const errTpl = (e) => (e ? html`<section><notice tone="danger" text=${e}/></section>` : nothing);
const loadingTpl = (title) => html`<screen title=${title} style="form"><section>${waitingTpl(4)}</section></screen>`;

// the pages' kinds on the stack ('harnesses' is harness-catalog.js's, through the screen seam)
const KIND = { models: 'set-models', instructions: 'set-instructions', limits: 'set-limits', features: 'set-features',
  classes: 'classes', harnesses: 'harnesses', skills: 'skills', mcp: 'mcp' };

/** openSettings(): the settings, over whatever is showing; without the right to more, one's own MCP servers. */
export function openSettings() {
  const mine = pagesFor(ctx.app.me);
  push({ kind: mine.length > 1 ? 'settings' : 'mcp', sheet: true });
}
// what is typed in a field and not left yet (its key → the text): what the field shows meanwhile — a paint for something
// else (the conversation behind goes on) must not put the stored value back —, and saved when the sheet goes with it
const typing = new Map();
const type = (f) => (e) => { typing.set(f.key, e.value); };
const leave = (f) => (e) => { typing.delete(f.key); store.set(f, e.value); };
/** settle(): what was being typed, saved as when its field is left. */
export function settle() {
  for (const [key, v] of [...typing]) { typing.delete(key); store.set(FIELDS[key], v); }
}

/** openMcp(): the settings on their MCP page. */
export function openMcp() {
  openSettings();
  if (pagesFor(ctx.app.me).length > 1) push({ kind: 'mcp' });
}

/** settingsAt(): where the settings start on the stack (-1: closed): it and what is over it are the sheet's. */
export const settingsAt = () => ui.stack.findIndex((s) => s.kind === 'settings' || s.sheet);
/** closeBar(s): the sheet's Close, on its first screen; what is being typed is saved as when a field is left. */
export const closeBar = (s) => (s && (s.kind === 'settings' || s.sheet) ? html`<toolbar place="leading"><button icon="xmark" @tap=${closeSettings}>Close</button></toolbar>` : nothing);
/** unsaved(): the form on top has something typed in it that only its own button saves: the sheet holds (native/main.js). */
export function unsaved() {
  const s = settingsAt() < 0 ? null : ui.stack[ui.stack.length - 1];
  if (s && s.kind === 'mcp-add') return !!String(s.url || s.name || '').trim();
  if (!s || s.kind !== 'classForm') return false;
  s.was ||= JSON.stringify(s.form); // (as it was first drawn)
  return JSON.stringify(s.form) !== s.was;
}
/** leaveUnsaved(): the person tried to close the sheet over it: asked, then closed. */
export async function leaveUnsaved() {
  const what = rev('choose') ? await native.choose({ title: 'Leave without saving?', options: [{ id: 'drop', label: 'Discard', role: 'destructive' }, { id: 'keep', label: 'Go on editing' }] }).catch(() => null) : 'drop';
  if (what === 'drop') closeSettings();
}
export function closeSettings() {
  settle();
  const i = settingsAt();
  if (i >= 0) ui.stack.splice(i);
  ctx.paint();
}

// --- the list -------------------------------------------------------------------------------

function settingsTpl(s) {
  const app = ctx.app;
  const h = app.rules.halt(app.me, app.halted, app.convs.all());
  return html`<screen title="Settings" style="list" large=${false}>
    ${closeBar(s)}
    <section>${repeat(pagesFor(app.me), (p) => p.id, (p) => html`<row title=${p.title} icon=${p.native || p.icon} nav
      tone=${store && store.errors((CONFIG[p.id] || []).flatMap((g) => g.fields)) ? 'danger' : nothing} @tap=${() => push({ kind: KIND[p.id] })}/>`)}</section>
    ${h.shown ? html`<section>${brakeTpl(app)}</section>` : nothing}
  </screen>`;
}

/** brakeTpl(app): the brake as a button: every agent stopped now (confirmed), or let go on. */
export const brakeTpl = (app) => (app.halted ? html`<button icon="play" @tap=${guard(() => app.setHalt(false))}>Resume</button>`
  : html`<button icon="power" role="destructive" confirm=${{ title: 'Stop every running agent now?', message: 'Nothing starts until you resume.', label: 'Stop all', destructive: true }}
      @tap=${guard(() => app.setHalt(true))}>Stop all</button>`);

// --- the pages that are the config's -----------------------------------------------------------

let store = null;
// ensure: the config read when a page of it opens, and what else it shows
function ensure(s, more = () => null) {
  if (!store) {
    store = new ConfigStore(() => ctx.paint());
    store.refused = (f, text) => { if (settingsAt() < 0) fail(`Settings: ${f.full || f.label} was not saved. ${text}`); };
  }
  if (!s.loaded) {
    s.loaded = true;
    s.err = '';
    Promise.all([store.load(), more()]).catch((e) => { s.err = e.message; }).finally(() => ctx.paint());
  }
  return !!store.cfg;
}

// what stands by a group while one of its fields is saved, or was refused
const badgeOf = (g) => {
  const ms = g.fields.map((f) => store.mark(f)).filter(Boolean).map((m) => m.state);
  return ms.includes('error') ? 'not saved' : ms.includes('saved') ? 'saved' : ms.includes('saving') ? 'saving…' : nothing;
};
const whyOf = (f) => { const m = store.mark(f); return m && m.state === 'error' ? m.text : nothing; };
// what a field's name alone doesn't say is a tip; one it does say has none on a phone
const PLAIN = new Set(['toolTimeout', 'features.files', 'features.docs', 'features.repl', 'features.vision', 'features.skills', 'features.streaming', 'features.titles', 'features.parallelTools', 'subagents']);
const tipOf = (f, page) => (f.tip && !PLAIN.has(f.key) ? { text: f.tip, doc: docOf(page) } : nothing);
const grouped = (v) => (/^\d+$/.test(v) ? Number(v).toLocaleString('en-US') : v);

function pickTpl(f, options, page) {
  const cur = store.value(f);
  const opts = options.some((o) => o.value === cur) ? options : [...options, { value: cur, label: `${shortModel(cur)} (not listed)` }];
  // models are many, by provider: a list with a search; a level is a menu
  return html`<picker label=${f.label} style=${f.kind === 'model' && rev('picker', 4) ? 'sheet' : 'menu'} value=${cur} options=${opts} tip=${tipOf(f, page)} @change=${(e) => { store.set(f, e.value); }}/>
    ${whyOf(f) === nothing ? nothing : html`<text style="footnote" tone="danger">${whyOf(f)}</text>`}`;
}
const numberTpl = (f) => html`<field label=${f.label + (f.unit ? `, ${f.unit}` : '')} kind=${f.kind === 'number' ? 'number' : 'text'} inline submit="done" placeholder=${placeholderOf(f)}
  value=${typing.get(f.key) ?? grouped(store.value(f))} error=${whyOf(f)} tip=${tipOf(f, 'limits')} @input=${type(f)} @change=${leave(f)}/>`;
// a figure of a few: a step at a time, its default standing there; what it means is the group's tip (a stepper has none)
const few = (f) => f.kind === 'number' && typeof f.def === 'number' && f.max > 0 && f.max <= 32 && rev('stepper');
const stepTpl = (f) => html`<stepper label=${f.label} value=${Number(store.value(f)) || f.def} min=${1} max=${f.max} unit=${f.unit || nothing} @change=${(e) => { store.set(f, String(e.value)); }}/>
  ${whyOf(f) === nothing ? nothing : html`<text style="footnote" tone="danger">${whyOf(f)}</text>`}`;
const figureTpl = (f) => (few(f) ? stepTpl(f) : numberTpl(f));
function switchTpl(f) {
  const off = !!f.needs && !store.value(FIELDS[f.needs]);
  return html`<toggle label=${f.label} value=${store.value(f)} ?disabled=${off} tip=${tipOf(f, 'features')} @change=${(e) => { store.set(f, e.value); }}/>
    ${whyOf(f) === nothing ? nothing : html`<text style="footnote" tone="danger">${whyOf(f)}</text>`}`;
}

const pageTitle = (id) => PAGES.find((p) => p.id === id).title;
// configPage(id, body, more, ready): a page of the config, drawn once it is read
const configPage = (id, body, more, ready = () => true) => (s) => {
  if (!ensure(s, more) || !ready()) return s.err ? html`<screen title=${pageTitle(id)} style="form">${errTpl(s.err)}<section><button icon="refresh" @tap=${() => { s.loaded = false; ctx.paint(); }}>Retry</button></section></screen>` : loadingTpl(pageTitle(id));
  return html`<screen title=${pageTitle(id)} style="form">${errTpl(s.err)}${body(s)}</screen>`;
};

const provName = (path) => String(path || '').replace(/^apps\//, '');
function modelsBody() {
  const cat = ctx.app.catalog || {}, data = cat.data || [], provs = cat.providers || [];
  const refs = data.map((m) => m.ref || m.id);
  const many = new Set(data.map((m) => m.provider)).size > 1;
  // several providers: whose each is, said after its name (a phone's menu has no groups)
  const sheet = rev('picker', 4); // …or stands under its provider's name, in a list
  const listed = refs.map((r, i) => (sheet ? { value: r, label: shortModel(r, refs), ...(many ? { section: provName(data[i].provider) } : {}) }
    : { value: r, label: shortModel(r, refs) + (many && !/\)$/.test(shortModel(r, refs)) ? ` (${provName(data[i].provider)})` : '') }));
  // Conversations empty, the catalog's default is what runs: say which
  const general = store.cfg.models?.general || store.cfg.model || '';
  const dflt = (f) => (f.key === 'models.general' && !general && cat.defaultModel ? `Default (${shortModel(cat.defaultModel, refs)})`
    : general && (f.key === 'models.code' || f.key === 'models.memory') ? 'As conversations' : 'Provider’s default');
  const [tiers, reasoning] = CONFIG.models;
  return html`
    <section title=${tiers.title} badge=${badgeOf(tiers)}>
      ${data.length ? nothing : html`<notice tone="danger" title="No models" text="Bind an LLM provider to llm."/>`}
      ${repeat(tiers.fields, (f) => f.key, (f) => pickTpl(f, [{ value: '', label: dflt(f) }, ...listed], 'models'))}
    </section>
    <section title=${reasoning.title} badge=${badgeOf(reasoning)}>
      ${repeat(reasoning.fields, (f) => f.key, (f) => pickTpl(f, effortOptions(store.value(f)).map((w) => ({ value: w, label: effortLabel(w) })), 'models'))}
    </section>
    ${provs.length ? html`<section title="Providers">${repeat(provs, (p) => p.path, (p) => html`<row title=${p.path} mono="title" icon=${p.ok ? 'check' : 'error'} tone=${p.ok ? 'ok' : 'danger'}
      subtitle=${p.ok ? nothing : p.error || 'unreachable'} badge=${p.legacy ? 'not bound' : nothing}/>`)}</section>` : nothing}`;
}

function instructionsBody() {
  const f = FIELDS.system, g = CONFIG.instructions[0];
  return html`<section title=${g.title} badge=${badgeOf(g)} tip=${tipOf(f, 'instructions')}>
      <field kind="multiline" value=${typing.get(f.key) ?? store.value(f)} error=${whyOf(f)} @input=${type(f)} @change=${leave(f)}/>
    </section>
    ${store.undoable(f) ? html`<section><button icon="refresh" @tap=${() => { store.undo(f); }}>Back to the text before the last save</button></section>` : nothing}`;
}

let keys = null; // the switches this backend has (GET /features)
const groupsTpl = (gs, one) => repeat(gs, (g) => g.title, (g) => html`<section title=${g.title} badge=${badgeOf(g)} tip=${g.fields.some(few) ? tipOf(g.fields.find(few), 'limits') : nothing}>${repeat(g.fields, (f) => f.key, one)}</section>`);

// --- MCP --------------------------------------------------------------------------------------

// the bound MCP providers (the multi:true `mcp` http slot), read-only; in a partitioned instance also the config's
// static servers, the ones with headers marked as working in shared (global) conversations only (model/partition.js
// staticMcp); then the servers connected by URL (native/mcp-direct.js), which is what everyone has here
const BOUND = { text: 'MCP tiles of this workspace are listed here too: bind one to the mcp slot in this tile’s Interfaces.', doc: docOf('mcp') };
function mcpTpl(s = {}) {
  const eps = globalThis.xbin?.iface?.('mcp')?.endpoints || [];
  const state = partitionState();
  if (state !== 'legacy' && ctx.app.me.manager && !s.loaded) {
    s.loaded = true;
    actions.getConfig().then((c) => { s.static = staticMcp(c, state); }, () => {}).finally(() => ctx.paint());
  }
  const st = s.static || [];
  return html`<screen title="MCP" style="list" refreshable @refresh=${() => loadDirect(true)}>
    ${closeBar(s)}
    ${eps.length ? html`<section title="Bound tiles" tip=${BOUND}>
      ${repeat(eps, (e, i) => i, (e) => html`<row title=${e.provider || e.instance || e.service || ''} subtitle=${e.url || nothing} mono="subtitle" icon="plug"/>`)}
    </section>` : nothing}
    ${st.length ? html`<section title="Static servers" footer=${mcpNote(st) || nothing}>
      ${repeat(st, (x, i) => i, (x) => html`<row title=${x.name} subtitle=${x.url} mono="subtitle" icon="server" detail=${x.globalOnly ? 'shared only' : nothing}/>`)}
    </section>` : nothing}
    ${directSectionTpl(eps.length ? nothing : BOUND)}
  </screen>`;
}

export const settingsScreens = {
  settings: settingsTpl,
  'set-models': configPage('models', modelsBody, () => ctx.app.loadModels()),
  'set-instructions': configPage('instructions', instructionsBody),
  'set-limits': configPage('limits', () => groupsTpl(CONFIG.limits, figureTpl)),
  'set-features': configPage('features', () => groupsTpl(featureGroups(keys), switchTpl), async () => { keys = (await actions.features()).keys || []; }, () => !!keys),
  mcp: mcpTpl, ...classScreens,
};
