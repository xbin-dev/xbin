// native/home.js — the new chat screen (pushed from the conversation list's
// New chat, D190): the message box with the caret in it, and above it only
// what helps to start — who answers, where coding agents are set up; what to
// ask: an instance's own examples (HOME, model/home.js), else what the person
// asked before; what they left half-written. What a new chat can be told
// beside its words (a title, instructions, who sees it, its class, the
// sandbox) is a sheet opened from the box's own row (optionsSheet); it goes
// with the next message sent. What was typed is there when one comes back.
// An app from before the places gets the sheet it had, with a first message
// of its own (newChatSheet). The web draws the same model from home.js.
// And the ⋯ of the conversation list (mainMenu).
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ui, ctx, guard, push } from './ui.js';
import { modern } from './caps.js';
import { composerTpl } from './chat.js';
import { inComposer, modelPickerTpl } from './head.js';
import { openSettings, openMcp, brakeTpl } from './settings.js';
import { classPickerTpl, classSectionTpl, classTpl } from './classes.js';
import { classPicker } from '../model/classes.js';
import { sandboxPickerTpl } from './sandboxes.js';
import { homeSetupTpl, whoTpl } from './harness-start.js';
import { openAutos, compact, tabbed } from './nav.js';
import { newShareTpl, newShareBody } from './homes.js'; // a person's partition: who can see it
import { startersOf } from '../model/home.js';
import { drafted } from './drafts.js';

const mcpBound = () => { const m = globalThis.xbin?.iface?.('mcp'); return !!(m && (m.endpoints || []).length); };

/** newScreen(s): the new chat screen; s: its entry on the stack (none: a wide screen's empty second column). */
export function newScreen(s = null) {
  return modern() ? startScreen(s) : screenBefore();
}

function startScreen(s) {
  const app = ctx.app;
  const H = app.HOME;
  const cat = app.catalog;
  const answers = !cat || (cat.data || []).length || (cat.providers || []).length || app.harness.picked();
  if (!app.asked) app.loadAsked(); // what they asked before (read once)
  const starters = startersOf(H, app.asked);
  const left = drafted();
  const fill = (text) => () => { ui.draft = text; s && (s.fills = (s.fills || 0) + 1); ctx.paint(); };
  return html`<screen title="New chat" style="scroll">
    ${ui.err ? html`<notice tone="danger" text=${ui.err}/>` : nothing}
    ${app.halted ? html`<notice tone="warn" title="Stopped" text="Every agent is stopped until a manager resumes them."/>` : nothing}
    ${answers ? nothing : html`<notice tone="warn" title="No model connected">${app.me.manager ? html`<button @tap=${() => { openSettings(); push({ kind: 'set-models' }); }}>Models</button>` : nothing}</notice>`}
    ${whoTpl()}
    ${homeSetupTpl({ who: false })}
    <text style="title2">${H.hi}</text>
    ${H.sub ? html`<text tone="muted">${H.sub}</text>` : nothing}
    ${left.length ? html`<section title="Not sent">${repeat(left, (d) => String(d.id), (d) => html`<row title=${d.title} titleLines=${1} subtitle=${d.text} subtitleLines=${2} icon="pencil" nav
      @tap=${() => app.select(d.id)}/>`)}</section>` : nothing}
    ${starters.list.length ? html`<section title=${starters.asked ? 'Asked before' : nothing}>${repeat(starters.list, (e) => e, (e) => html`<row title=${e} titleLines=${2} icon=${starters.asked ? 'history' : 'chat'}
      @tap=${fill(e)}/>`)}</section>` : nothing}
    ${composerTpl(null, null, '', [optionsButton()], { focus: s ? `new-${s.id}${s.fills ? `-${s.fills}` : ''}` : nothing })}
  </screen>`;
}

// --- what a new chat is told beside its words ------------------------------------------------------

const optsOf = () => (ui.opts ||= { open: false, title: '', system: '', agent: null });
// set: how many of them differ from a plain new chat
const setCount = (f) => [f.title.trim(), f.system.trim(), f.vis && f.vis !== 'mine'].filter(Boolean).length;

function optionsButton() {
  const app = ctx.app;
  const n = ui.opts ? setCount(ui.opts) : 0;
  // what it may reach is said on the button, where there is a choice of it: a chat with the web is not one with your tiles
  const p = app.harness.picked() ? null : classPicker(null, app.classes, app.classId);
  const cls = p && p.shown ? (p.rows.find((r) => r.value === p.value) || {}).name : '';
  return html`<button icon="sliders" tone=${n ? 'accent' : nothing} spoken=${['Options', cls && `class ${cls}`, n && `${n} set`].filter(Boolean).join(', ')} @tap=${() => {
    optsOf().open = true;
    ctx.paint();
  }}>${cls || 'Options'}</button>`;
}

// part: what they add to the next new chat's ask (model/app.js next), read when it is sent.
function part() {
  const f = ui.opts;
  if (!f) return {};
  const app = ctx.app;
  const coding = !!app.harness.picked();
  const more = coding ? (ctx.ext.newChat(f) || []) : []; // the seams' part: a coding agent's sandbox (native/harness-start.js)
  const share = newShareBody(f) || {};
  return Object.assign({ ...(f.title.trim() ? { title: f.title.trim() } : {}), ...(f.system.trim() && !coding ? { system: f.system.trim() } : {}) }, ...more.map((x) => (x.body ? x.body() : {})), share);
}
/** wireNext(app): the options go with the next new chat, once (native/main.js). */
export function wireNext(app) {
  app.next = { part, sent: () => { ui.opts = null; } };
}

/** optionsSheet(): the options, as tall as they are. */
export function optionsSheet() {
  const f = ui.opts;
  if (!f || !f.open) return nothing;
  const app = ctx.app;
  const coding = !!app.harness.picked();
  const done = () => {
    if (newShareBody(f) === null) return ctx.paint(); // people chosen, none named: the section says so
    f.open = false;
    if (!setCount(f)) ui.opts = null;
    ctx.paint();
  };
  const more = coding ? (ctx.ext.newChat(f) || []) : [];
  return html`<sheet open title="Options" detents="fit" @dismiss=${done}>
    <screen title="Options" style="form">
      <toolbar><button role="primary" @tap=${done}>Done</button></toolbar>
      ${classTpl()}
      ${more.map((x) => (x.tpl ? x.tpl() : nothing))}
      ${newShareTpl(f)}
      <section>
        <field label="Title" placeholder="From the first message" value=${f.title} capitalize="sentences" submit="done" @input=${(e) => { f.title = e.value; }} @submit=${done}/>
        ${coding ? nothing : html`<field label="Instructions" kind="multiline" minLines=${2} value=${f.system} @input=${(e) => { f.system = e.value; }}/>`}
      </section>
      ${mcpBound() ? nothing : html`<section><row title="Add an MCP server" icon="plug" nav @tap=${() => { f.open = false; openMcp(); }}/></section>`}
    </screen>
  </sheet>`;
}

// --- the ⋯ of the conversation list ----------------------------------------------------------------

// mainMenu: what the web's side bar and top bar hold beyond conversations and
// the places: settings (managers), the seams' items (ext.main) and the brake
// (model/rules.js halt) — for an app from before the places, those too.
export function mainMenu() {
  const app = ctx.app;
  const h = app.rules.halt(app.me, app.halted, app.convs.all());
  const n = app.autos.summary ? (app.autos.summary.unread || 0) + (app.autos.summary.attention || 0) : 0;
  return html`
    ${tabbed() ? nothing : html`<button icon="clock" @tap=${() => openAutos()}>${n ? `Automations, ${n} new` : 'Automations'}</button>`}
    ${ctx.ext.main(() => {}) || nothing}
    <button icon=${app.me.manager ? 'gear' : 'plug'} @tap=${openSettings}>${app.me.manager ? 'Settings' : 'MCP servers'}</button>
    ${h.shown ? html`<divider/>${brakeTpl(app)}` : nothing}`;
}

// --- an app from before the places -------------------------------------------------------------------

function screenBefore() {
  const app = ctx.app;
  const H = app.HOME;
  const fold = compact(); // a phone's bar: the pickers go into ⋯ (native/pick.js)
  const more = () => { ui.newChat = { text: ui.draft || '', title: '', system: '', class: app.classId }; ctx.paint(); };
  // an app whose composer holds no controls has them in its bar
  const old = inComposer() ? null : [classPickerTpl(fold), app.harness.picked() ? nothing : modelPickerTpl(null, fold), sandboxPickerTpl(fold)].filter((x) => x && x !== nothing);
  return html`<screen title="New chat" style="scroll">
    <toolbar>
      ${old && !fold ? old : nothing}
      ${old && fold ? html`<menu icon="ellipsis" label="More">${old}<divider/><button icon="pencil" @tap=${more}>New chat with options…</button></menu>`
        : html`<button icon="filter" @tap=${more}>New chat with options…</button>`}
    </toolbar>
    ${ui.err ? html`<notice tone="danger" text=${ui.err}/>` : nothing}
    ${app.halted ? html`<notice tone="warn" title="Halted" text="Every agent is stopped until a manager resumes them."/>` : nothing}
    ${homeSetupTpl()}
    <text style="title2">${H.hi}</text>
    ${H.sub ? html`<text tone="muted">${H.sub}</text>` : nothing}
    <section>${repeat(H.examples, (e) => e, (e) => html`<row title=${e} icon="chat"
      @tap=${() => { ui.draft = e; ctx.paint(); }}/>`)}</section>
    ${mcpBound() ? nothing : html`<button role="plain" icon="plug" @tap=${openMcp}>Add an MCP server</button>`}
    ${composerTpl(null, null, '', [classPickerTpl()])}
  </screen>`;
}

export function newChatSheet() {
  const f = ui.newChat;
  if (!f) return nothing;
  const app = ctx.app;
  const done = () => { ui.newChat = null; ctx.paint(); };
  const set = (k) => (e) => { f[k] = e.value; };
  const more = ctx.ext.newChat(f) || []; // the seams' sections (native/ext.js)
  // a coding agent answering it (f.agent, native/harness-start.js) keeps its own instructions
  const coding = !!(f.agent && f.agent !== 'agent' && app.harness.find(f.agent)?.available);
  const start = guard(async () => {
    const text = f.text.trim();
    if (!text) return;
    const share = newShareBody(f); // null: people chosen, none named (the section says so; the sheet stays)
    if (!share) return;
    await app.ask(Object.assign({ text, title: f.title.trim(), system: f.system.trim(), class: f.class }, ...more.map((x) => (x.body ? x.body() : {})), share));
    ui.newChat = null;
  });
  return html`<sheet open title="New chat" @dismiss=${done}>
    <screen title="New chat" style="form">
      <toolbar><button role="primary" @tap=${start}>Start</button></toolbar>
      ${ui.err ? html`<section><notice tone="danger" text=${ui.err}/></section>` : nothing}
      <section title="First message">
        <field kind="multiline" placeholder="What should it do?" value=${f.text} @input=${set('text')}/>
      </section>
      ${newShareTpl(f)}
      ${classSectionTpl(f)}
      ${more.map((x) => (x.tpl ? x.tpl() : nothing))}
      <section title="Optional">
        <field label="Title" placeholder="from the first message" value=${f.title} @input=${set('title')}/>
        ${coding ? nothing : html`<field label="Instructions" kind="multiline" value=${f.system} @input=${set('system')}/>`}
      </section>
    </screen>
  </sheet>`;
}
