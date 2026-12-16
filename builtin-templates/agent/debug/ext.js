// debug/ext.js — what this agent adds to its context debugger: the
// builder's extension list ("shared codebase, still modifiable", D355). The
// kit is xbind's and stays as it is; what you add here is data, and it
// lives in this instance's tree, so a template update (git merge
// template/main) keeps it. The extension points are typed in
// /vendor/trace/kit.js (TraceExt, ViewDef, DetectorDef, KindDef, ProvDef,
// MenuDef); the kit checks each extension (checkExt) and refuses one that is
// malformed, saying why in the browser's console.
//
// The worked example below adds one of each kind of thing; copy one to start
// your own, or empty the list:
//
//   a view      "Tool time" — every tool call of the conversation by how long
//               it ran, longest first; a row selects that call everywhere
//               (ext-view.js: a module exporting mount(el, api))
//   a detector  x.slow-tool — a tool call that ran over a minute (pure: it
//               reads the trajectory and emits findings, never the network)
//   a node kind x.render — a page this agent rendered (its render tool),
//               drawn in the events lane in the theme's cyan, once your
//               backend serves it as an event of that kind (debug/source.js
//               may add it from your own tables)
//
// Rules the kit holds you to: an extension's own detectors and node kinds
// are named `x.<name>`; colours are theme tokens (--bx-…), never literals; a
// view replaces one of the kit's only by naming it (`replaces`).

const SLOW_MS = 60_000;

/** Your extensions: the kit draws with these beside its own. */
export const EXTENSIONS = [
  {
    id: 'agent-template',
    views: [
      { id: 'x.tool-time', title: 'Tool time', icon: 'clock', order: 90, load: () => import('./ext-view.js') },
    ],
    detectors: [
      {
        id: 'x.slow-tool',
        title: 'A tool call ran over a minute',
        severity: 'warn',
        needs: ['steps'],
        // traj: the kit's trajectory model — its steps are the protocol's (StepBase: seq, at, run, kind; a ToolCall's id, name, ms)
        run(traj, emit) {
          for (const s of traj.steps || []) {
            if (s.kind !== 'tool' || !(s.ms > SLOW_MS)) continue;
            emit({ refs: [`tool:${s.id}`], text: `${s.name} ran for ${Math.round(s.ms / 1000)} s`, data: { ms: s.ms, name: s.name } });
          }
        },
      },
    ],
    kinds: [
      {
        kind: 'x.render',
        label: 'Rendered a page',
        icon: 'photo',
        lane: 'events',
        token: '--bx-term-cyan',
        // (node, lit's html) → the inspector's body for one
        detail: (node, html) => html`<p>${node.text || 'a page'}${node.ref ? html` — <code>${node.ref}</code>` : ''}</p>`,
      },
    ],
  },
];
