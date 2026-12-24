// model/mode.js — is this instance a person's workspace agent? Asked by both
// entries before they load a view: boot.js (the page: ws/page.js or
// agent.js) and native.js (the app's view: native/ws.js or native/main.js).
// Pure but for the one read; no lit, no DOM (API.md §Workspace mode; D231,
// D233, D235).

/** SEALED: a sealed component's path, xbin/<name> (docs/protocol/sealed.md) — the only place a workspace agent lives. */
export const SEALED = /^xbin\/[^/]+$/;

/** modeDelay(i, cap): the wait after the i-th try that didn't decide — 250 ms, ×3 each time, at most cap. */
export const modeDelay = (i, cap = 4000) => Math.min(250 * 3 ** i, cap);

/**
 * pageMode(fetch, self, wait, opts): 'workspace' when this page is a sealed
 * component's (self xbin/<name>) and its backend says it is a workspace
 * agent, else 'normal' — any other path (nothing is asked), a 404, an
 * answer without the mode.
 *
 * Anything else decides nothing: xbind holds the request while it builds
 * and starts the backend (a first start: seconds), and answers an error
 * when the start failed or was refused (a 502, a 503) or a connection
 * drops. What then:
 *   - by default (native.js), asked again a few times — 250 ms, 750 ms,
 *     2.25 s, 6.75 s apart — and then 'normal', as before;
 *   - opts.patient (boot.js, the page): asked again until an answer
 *     decides, modeDelay(i, opts.cap) apart (at most 4 s). Each try that
 *     didn't is told to opts.onWait({kind, attempt, status?, error?}):
 *     kind 'offline' (no answer: no connection to xbind) or 'refused'
 *     (an answer that isn't the mode: its status and xbind's `error`).
 */
export async function pageMode(fetchFn = (u) => globalThis.xbin.fetch(u), self = globalThis.xbin?.self ?? '', wait = (ms) => new Promise((r) => setTimeout(r, ms)), { patient = false, onWait = null, cap = 4000 } = {}) {
  if (!SEALED.test(self)) return 'normal';
  for (let i = 0; patient || i < 4; i++) {
    let why;
    try {
      const r = await fetchFn(`/api/${self}/ws/state`);
      if (r.status === 404) return 'normal';
      if (r.ok) {
        let d = null;
        try { d = JSON.parse(await r.text()); } catch { d = null; }
        return d && d.mode === 'workspace' ? 'workspace' : 'normal';
      }
      why = { kind: 'refused', status: r.status, error: await errorOf(r) };
    } catch (e) {
      why = { kind: 'offline', error: String((e && e.message) || e || '') };
    }
    if (typeof onWait === 'function') { try { onWait({ ...why, attempt: i + 1 }); } catch { /* the caller's words: never the decision */ } }
    await wait(patient ? modeDelay(i, cap) : 250 * 3 ** i);
  }
  return 'normal';
}

/**
 * askBoot(self, u, fetchFn): one try for pageMode, which asks u (GET
 * /ws/state): POST /ws/boot in its place, whose `state` is that answer; the
 * whole of it stays in globalThis.wsBooted for ws/store.js. An answer that
 * is no 200 is the try's; without the route, or the state, u itself is asked.
 */
export async function askBoot(self, u, fetchFn = (...a) => globalThis.xbin.fetch(...a)) {
  const r = await fetchFn(`/api/${self}/ws/boot`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
  if (r.status === 404 || r.status === 405) return fetchFn(u);
  if (!r.ok) return r;
  let d = null;
  try { d = JSON.parse(await r.text()); } catch { d = null; }
  if (!d || !d.state) return fetchFn(u);
  globalThis.wsBooted = d;
  return { ok: true, status: 200, text: async () => JSON.stringify(d.state) };
}

// xbind's words on a refusal (its JSON {error}), '' when it has none
async function errorOf(r) {
  try {
    const t = typeof r.text === 'function' ? await r.text() : '';
    const d = t ? JSON.parse(t) : null;
    return d && typeof d.error === 'string' ? d.error.slice(0, 300) : '';
  } catch { return ''; }
}
