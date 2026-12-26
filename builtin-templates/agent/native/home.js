// native/home.js — the new chat screen (pushed from the conversation list's
// New chat, D190): the greeting and example asks an instance customises
// (HOME, model/home.js), who answers, the brake while it is on, and the
// composer (a new ask starts a conversation of its own, which takes this
// screen's place) with the new chat's class, model and sandbox in its own
// row (an app whose composer has none: in the bar). What needs you heads the
// list (native/convs.js). The web draws the same from home.js. And the main
// menu — the list's ⋯.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ui, ctx } from './ui.js';
import { composerTpl } from './chat.js';
import { inComposer, modelPickerTpl } from './head.js';
import { openSettings, openMcp, brakeTpl } from './settings.js';
import { classPickerTpl } from './classes.js';
import { sandboxPickerTpl } from './sandboxes.js';
import { homeSetupTpl } from './harness-start.js';
import { openAutos, compact, tabbed } from './nav.js';

export function newScreen() {
  const app = ctx.app;
  const H = app.HOME;
  const mcp = globalThis.xbin?.iface?.('mcp');
  const mcpBound = !!(mcp && (mcp.endpoints || []).length);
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
    ${mcpBound ? nothing : html`<button role="plain" icon="plug" @tap=${openMcp}>Add an MCP server</button>`}
    ${composerTpl(null, null, '', [classPickerTpl()])}
  </screen>`;
}

// mainMenu: what the web's side bar and top bar hold beyond conversations —
// the Automations page, settings (managers), the seams' items (ext.main:
// Projects, Coding agents, …) and the brake (model/rules.js halt). In the
// list's bar.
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
