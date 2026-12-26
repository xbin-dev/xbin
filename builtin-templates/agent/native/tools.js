// native/tools.js — the screens pushed over a conversation, by the kind of
// their entry in ui.stack ({kind, …}; what one loaded lives on its entry):
// each is a module of its own beside this one, and this one finds it. Here is
// the task (every request the conversation was given); the rest:
//
//   files, file, versions, version   native/files.js, native/file.js
//   render                           native/document.js
//   memory                           native/memory.js
//   skills, skill                    native/skills.js
//   call, hcall                      native/call.js
//   live, ports                      native/ports.js
//   media, shot, pic                 native/media.js
//   sandbox, sandboxes, …            native/sandboxes.js
//   tree; a workflow's               native/runs.js, native/flow.js
//   trace, why, settings, …          native/debug.js, native/why.js, native/settings.js
//
// The web shows the same in conv-panel.js, its settings, the run tree and
// the render pane; both make the same calls (model/actions.js).
import { html, repeat, nothing } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { ctx } from './ui.js';
import { again, failed, load, runTitle, waiting } from './screen-kit.js';
import { filesScreens } from './files.js';
import { fileScreens } from './file.js';
import { documentScreens } from './document.js';
import { memoryScreens } from './memory.js';
import { skillScreens } from './skills.js';
import { callScreens } from './call.js';
import { portScreens } from './ports.js';
import { settingsScreens } from './settings.js';
import { sandboxScreens } from './sandboxes.js';
import { traceScreens } from './debug.js'; // Diagnose context: the instance's debug page in a canvas (D355)
import { flowScreens } from './flow.js'; // a workflow's agents, one of them, its script (D411)
import { runsScreens } from './runs.js'; // the tree of runs below a conversation
import { whyScreens } from './why.js'; // an agent message's Why? (D356)
import { mediaScreens } from './media.js'; // the images its agents looked at (D398)

export { openRender } from './document.js'; // (an instance's own modules import them from here)
export { openLive } from './ports.js';

const SCREENS = Object.assign(Object.create(null), { task: taskTpl }, filesScreens, fileScreens, documentScreens, memoryScreens, skillScreens, callScreens, portScreens,
  settingsScreens, sandboxScreens, runsScreens, traceScreens, flowScreens, whyScreens, mediaScreens);

// toolScreen: a tool entry of the stack (native/nav.js) as its screen — over
// the conversation, a project, the list… (native/main.js draws the stack). opts:
// how it is shown — {close} when it sits beside its conversation (the render
// preview in halves, D208) rather than pushed.
export function toolScreen(s, opts = {}) {
  const tpl = SCREENS[s.kind];
  // a kind this file doesn't know is a seam's (ctx.ext.screen, native/ext.js)
  return tpl ? tpl(s, opts) : ctx.ext.screen(s) || html`<screen title="?"/>`;
}

// --- the task (D133) ------------------------------------------------------------------------

// taskTpl: every request the conversation was given, verbatim, oldest first —
// its task ledger, read-only (the agent sees it pinned at the top of its
// context). The web unfolds the same list under its head.
const mine = (a) => (a.source === 'human' || !a.source) && !!a.who && a.who === (ctx.app.me || {}).user;
function taskTpl(s) {
  load(s, async () => { s.asks = await actions.asks(s.run); });
  return html`<screen title="Task" subtitle=${runTitle(s.run)} style="form" refreshable @refresh=${again(s)}>
    ${failed(s, again(s))}
    ${!s.asks ? (s.err ? nothing : waiting(3)) : s.asks.length ? repeat(s.asks, (a) => a.id, (a) => html`
      <section>
        <row title=${mine(a) ? 'You' : ctx.app.rules.askFrom(a)} icon=${a.source === 'human' || !a.source ? 'person' : 'agent'} detailAt=${a.at * 1000} badge=${a.live ? nothing : 'summarised'} badgeTone="muted"/>
        <text selectable>${a.text}</text>
      </section>`) : html`<section><empty icon="list" title="No requests recorded"/></section>`}
    ${ctx.ext.task(s) || nothing}
  </screen>`;
}
