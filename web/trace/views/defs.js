/**
 * trace/views/defs.js — the kit's own views (D355; kit revision 2), each a
 * ViewDef whose module loads when the view is first shown. A builder's
 * view with the same id (or `replaces` one) stands in for it.
 *
 * `pane`: where it sits until the person moves it — `main` (the wide one)
 * or `side` (beside it). `key`: the key that brings it to the front.
 */
export const KIT_VIEWS = Object.freeze([
  { id: 'graph', title: 'Graph', icon: 'chart', order: 10, pane: 'main', key: 'g', load: () => import('./graph.js') },
  { id: 'prompts', title: 'Prompts', icon: 'doc', order: 20, pane: 'main', key: 'p', load: () => import('./prompts.js') },
  { id: 'inspector', title: 'Request', icon: 'code', order: 30, pane: 'side', key: 'i', load: () => import('./inspector.js') },
  { id: 'findings', title: 'Findings', icon: 'warning', order: 40, pane: 'side', key: 'f', load: () => import('./findings.js') },
  { id: 'analyses', title: 'Analyses', icon: 'thought', order: 50, pane: 'side', key: 'a', load: () => import('./analyses.js') },
]);
