// native/places.js — the four places at the root of the app's view (D424;
// model/places.js: which there are, their badges): on a phone a bar of tabs
// that is the tile's whole view (native/main.js layout), on a wide screen a
// line of chips atop its first column. A place's first screen puts
// ${placesTpl()} first in itself — nothing on a phone, nor in an older app.
import { html, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx } from './ui.js';
import { placesOf, hasAgents } from '../model/places.js';
import { go, tabbed } from './nav.js';
import { wideNow } from './caps.js';

// agents: whether coding agents had a place when the view last ran (kept in the app's saved state: main.js), so the
// bar has its tabs before the catalog answers.
const kept = { sure: false }; // the catalog has answered: what was kept is no longer gone by
let agents = !!(native.state && typeof native.state === 'object' && native.state.agents);
/** keptPlaces(): what of the places the saved state holds. */
export const keptPlaces = () => (agents ? { agents: true } : {});

/** places(): the places as they are now — {key, title, icon, badge}. */
export function places() {
  const app = ctx.app;
  app.harness.ensure();
  agents ||= hasAgents(app); // (once there it stays: a tab doesn't go while one looks at the bar)
  if (app.harness.loaded && ui.tab !== 'agents' && !kept.sure) { kept.sure = true; agents = hasAgents(app); }
  return placesOf(app, { agents, at: ui.tab });
}

/** placesTpl(): the places as chips, first in a place's own first screen — on a wide screen alone. */
export function placesTpl() {
  if (!tabbed() || !wideNow()) return nothing;
  return html`<picker style="chips" value=${ui.tab} options=${places().map((p) => ({ value: p.key, label: p.title, icon: p.icon, ...(p.badge ? { badge: p.badge } : {}) }))}
    @change=${(e) => go(String(e.value))}/>`;
}
