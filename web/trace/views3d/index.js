/**
 * trace/views3d/index.js — the debugger's creative views as ViewDefs
 * (/vendor/trace/views3d/index.js, D355): the context volume, the influence
 * map and the state path. This module is all a debugger imports up front —
 * a few hundred bytes; each view's code, and the WebGL2 renderer under
 * /vendor/trace/gl/, loads only when its tab is first opened.
 *
 *   import { VIEWS3D } from '/vendor/trace/views3d/index.js';
 *   createDebugger({ …, extensions: [{ id: 'views3d', views: VIEWS3D }] });
 */

/** @type {import('../kit.js').ViewDef[]} */
export const VIEWS3D = Object.freeze([
  Object.freeze({ id: 'volume', title: 'Context volume', icon: 'box', order: 60, load: () => import('./volume.js') }),
  Object.freeze({ id: 'influence', title: 'Influence', icon: 'network', order: 70, load: () => import('./influence.js') }),
  Object.freeze({ id: 'state', title: 'State path', icon: 'signal', order: 80, load: () => import('./state.js') }),
]);
