/**
 * frame-assist.js — the Assistant in the tile window (D287): what the
 * window hands the assistant's panel (<bx-assist>, web/assist/panel.js) and
 * the editor's inline edit, kept apart from the panel so the window loads
 * the panel only when its tab is first shown.
 *
 *   assistHost(tile)   the panel's host: the tile's editor buffers
 *                      (code-buffers.js) with its file list — one object a
 *                      tile a page, so the loop keeps track of what it
 *                      proposed whichever element shows it
 *   registerInline()   the editor's Ctrl/Cmd+K asks the workspace's LLM
 *                      connector (assist/inline.js) for the tile, with the
 *                      model the person picked for that tile in the panel
 *                      (else their last pick, else the workspace's default);
 *                      once a page, when the first file tab opens
 *   realInline()       the provider registerInline put in (null before),
 *                      for the test surface (frame-testapi.js)
 *
 * The layout half (the tab beside the pane in focus, the ways in) is
 * frame-ide-view.js's openAssist.
 */
import { buffersFor, setInlineProvider, inlineProvider } from '/vendor/code-buffers.js';
import { hostFor } from '/vendor/assist/host.js';

const hosts = new Map();
/** assistHost(tile): the assistant's host over the tile's buffers, one a tile on the page. */
export function assistHost(tile) {
  let h = hosts.get(tile);
  if (!h) { h = hostFor(buffersFor(tile), tile); hosts.set(tile, h); }
  return h;
}

const store = (k) => { try { return globalThis[k] || null; } catch { return null; } };
let loading = null, real = null;
/** registerInline(): the connector's inline edit as the editor's provider (once; a provider already there stays). */
export function registerInline() {
  loading ??= Promise.all([import('/vendor/assist/inline.js'), import('/vendor/assist/store.js')]).then(([inl, st]) => {
    real = inl.inlineProvider({ model: (tile) => st.modelFor(tile, { session: store('sessionStorage'), local: store('localStorage') }) });
    if (!inlineProvider()) setInlineProvider(real);
  }).catch(() => { loading = null; }); // not loaded: asked again with the next file
  return loading;
}
export const realInline = () => real;
