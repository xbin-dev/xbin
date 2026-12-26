// native/ui.js — what the view keeps of its own and the helpers its screens
// share: the calls (this tile's API, and the agent's for your own link), what
// is open, what is being done, what failed.
import { html, nothing, native } from '/vendor/xb-native.js';
import { selfApi, cachedApi, peekCached } from '/vendor/bx-kit.js';

export const s = {
  st: null, list: null, links: null,     // GET /status, /conversations; the agent's /adapter/links (yours)
  open: null, msgs: null,                // the conversation open {account, id} and its messages
  screen: '',                            // '' | 'connect' | 'log'
  filter: 'all', query: '', sheet: null, // the open sheet: {kind, …draft}
  draft: '', err: '', down: '', busy: '', refreshing: false,
};
export const view = { paint: () => {} };
export const set = (o) => { Object.assign(s, o); view.paint(); };

const has = (name, rev) => { try { return !!native.supports?.(name, rev); } catch { return false; } };
// can: what an older app lacks and would send it to the web page for.
export const can = {
  chips: () => has('picker', 4), fit: () => (has('sheet', 3) ? 'fit' : 'medium'), split: () => has('split', 2), day: () => has('transcript', 4),
  people: () => has('message', 4), notice: () => has('notice', 2), empty: () => has('empty', 2), toast: () => has('toast'),
};
export const wide = () => { try { return native.width === 'regular' && can.split(); } catch { return false; } };

export const post = (path, body, method = 'POST') => selfApi(path, { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body ?? {}) });

// agentCall: the agent, called from this view: xbind attributes YOU, which
// is what makes linking safe (the agent never takes a person from the bridge's word).
export async function agentCall(path, opt) {
  const base = xbin.iface?.('agent')?.url;
  if (!base) throw new Error('This bridge is not bound to an agent yet');
  const r = await xbin.fetch(base + path, opt);
  const b = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(b.error || r.statusText || `error ${r.status}`);
  return b;
}

const msgPath = (o) => `/messages?account=${encodeURIComponent(o.account)}&conversation=${encodeURIComponent(o.id)}`;

// mayWrite: changing the bridge takes write access to the tile (an older backend doesn't say: it refuses).
export const mayWrite = () => s.st?.write !== false;

// kept: what this phone has from before, drawn until the answers are there.
export async function kept() {
  const [a, b] = await Promise.all([peekCached('/status'), peekCached('/conversations')]);
  set({ st: s.st ?? a?.data ?? null, list: s.list ?? b?.data?.conversations ?? null });
}
export async function load() {
  const o = s.open;
  try {
    const [st, list, msgs] = await Promise.all([cachedApi('/status'), cachedApi('/conversations'), o ? cachedApi(msgPath(o)) : null]);
    Object.assign(s, { st: st.data, list: list.data.conversations, down: '' });
    if (o && s.open === o) s.msgs = msgs.data.messages;
  } catch (e) { s.down = String(e.message ?? e); }
  view.paint();
}
export async function openTalk(account, id) {
  set({ open: { account, id }, msgs: null, draft: '', err: '' });
  const p = await peekCached(msgPath(s.open)).catch(() => null);
  if (p && !s.msgs && s.open?.id === id) set({ msgs: p.data.messages });
  await load();
}
export async function loadLinks() {
  try { set({ links: (await agentCall('/adapter/links')).links || [] }); } catch { set({ links: null }); }
}

// act does one thing a control asked for; a refusal is a banner on the screen in front.
export async function act(key, fn) {
  set({ busy: key, err: '' });
  let ok = true;
  try { await fn(); } catch (e) { ok = false; s.err = String(e.message ?? e); native.haptic?.('error'); }
  set({ busy: '' });
  return ok;
}
export function said(text, icon, undo) {
  native.haptic?.('success');
  if (can.toast()) native.toast({ text, icon, ...(undo ? { undo } : {}) }).catch(() => {});
}

export const banner = () => (s.err ? html`<notice tone="danger" text=${s.err} @dismiss=${() => set({ err: '' })}/>` : nothing);
export const button = (label, tap, more = {}) => html`<button icon=${more.icon ?? nothing} copy=${more.copy ?? nothing} ?busy=${!!more.busy} @tap=${tap ?? nothing}>${label}</button>`;
export const blank = (icon, title, b = nothing) => html`<empty icon=${icon} title=${title}>${can.empty() ? b : nothing}</empty>`;
export const reconnect = () => act('reconnect', async () => { await post('/reconnect'); await load(); });
export { html, nothing, native };
