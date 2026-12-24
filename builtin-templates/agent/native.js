// native.js — the agent tile's native entry: what the xbin app loads to draw
// the tile with platform UI instead of its web page (API.md "The frontend").
// It only decides which view this instance has, as boot.js does for the web
// page, and loads that one — nothing of the other:
//
//   native/main.js  the template's own view (the conversation list, the
//                   chat, Automations, Projects, …) — every instance
//   native/ws.js    a person's workspace agent (API.md §Workspace mode;
//                   D233): the sealed component xbin/wsagent, whose backend
//                   says so (GET /ws/state → mode "workspace", model/mode.js)
//
// A normal instance is asked nothing: its path is not a sealed component's.
// On a sealed component's path the view is the workspace agent's until the
// backend says otherwise (D319, in the app D324): the starting screen at once
// (native/ws-start.js — its status, and a message box to type into, whose
// text the view takes over), and the backend asked patiently — again, at most
// 4 s apart, until a 404 or an answer decides — never the normal view because
// a first start is slow.
import { pageMode, askBoot } from './model/mode.js';
// the tile's card on the app's mobile screens (xbin.json "mobile"): booted
// alone for a card, and here so a runtime opened for the whole tile draws it
// too — it draws nothing for a sealed path or an app without the kit's
// cards. Loaded beside the view, never in its way: a card that can't load
// (an xbind before the kit's bx-kit) costs the card, not the view.
import('./native/card.js').catch(() => {});

const sealed = /^xbin\/[^/]+$/.test(globalThis.xbin?.self ?? '');

/** The view's model (the template's app; a workspace agent's store) — on a sealed path, once the backend decided. */
export let app = null;

if (!sealed) {
  // a normal instance: its view, as before — a module that fails to load fails this one (the app shows the web page)
  app = (await import('./native/main.js')).app;
} else {
  const start = await import('./native/ws-start.js');
  const loading = start.begin();
  const ask = (u) => { loading.asking(); return askBoot(globalThis.xbin.self, u); }; // the mode with all that native/ws.js opens with (D415)
  // (not awaited: the starting screen is this view until an answer decides — a first start can take a minute — and the
  // module is loaded meanwhile; what fails from here is said on that screen, with Reload)
  pageMode(ask, globalThis.xbin.self, (ms) => loading.wait(ms), { patient: true, onWait: (w) => loading.waiting(w) })
    .then(async (mode) => {
      if (mode !== 'workspace') start.end();
      app = (await import(mode === 'workspace' ? './native/ws.js' : './native/main.js')).app;
    })
    .catch((e) => loading.broken((e && e.message) || e));
}
