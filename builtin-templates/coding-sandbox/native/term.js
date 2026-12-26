// native/term.js — a terminal in one of your sandboxes: a shell this view
// starts and the app's `terminal` attaches to (so a reconnect is the same
// shell), on a screen of its own; leaving it ends the shell.
import { html } from '/vendor/xb-native.js';
import { ui, ctx, act, push, back } from './ui.js';

// openTerminal starts a shell (a stopped sandbox starts for it) and shows it.
export function openTerminal(r) {
  return act(`term:${r.id}`, async () => {
    const t = await ctx.app.startShell(r.id, r.workdir);
    push({ kind: 'term', id: r.id, name: r.name, eid: t.eid, src: t.src });
    ctx.app.load().catch(() => {});
  });
}

export const termScreen = (s) => html`<screen title=${s.name} subtitle="Terminal" style="scroll">
  <toolbar><button icon="stop" role="destructive" @tap=${() => { leave(s); back(); }}>End</button></toolbar>
  <terminal src=${s.src} title=${s.name}/>
</screen>`;

// leave ends a terminal's shell: one left behind would run on unseen.
export function leave(s) {
  if (s && s.kind === 'term' && !s.ended) { s.ended = true; ctx.app.endShell(s.id, s.eid).catch(() => {}); }
}
export const leaveAll = () => Object.values(ui.stacks).flat().forEach(leave);
