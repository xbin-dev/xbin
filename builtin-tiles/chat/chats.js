// chats.js — the person's chats as the app keeps them on the phone, for the
// native view and the card: the tile has no backend, and the web page's chats
// go with the page. The last 40, in the tile's own store, which the app
// empties when the person signs out or loses the tile.
import { native } from '/vendor/xb-native.js';
import { summary } from './model.js';

const MAX = 40, LONG = 20000;          // chats; of a tool's result in a kept one

export const all = async () => { try { return (await native.store.get('chats')) || []; } catch { return []; } };
export const read = async (id) => { try { return await native.store.get(`chat:${id}`); } catch { return null; } };

// write(list, id, dump) → the list with the chat in it, the newest first
export async function write(list, id, dump) {
  const s = summary(dump.history);
  if (!s) return list;
  const out = [{ id, ...s }, ...list.filter((c) => c.id !== id)].sort((a, b) => b.at - a.at);
  const cut = (x) => (typeof x === 'string' && x.length > LONG ? `${x.slice(0, LONG)}\n…` : x);
  const kept = { ...dump, history: dump.history.map((t) => (t.role === 'tool' ? { ...t, result: cut(t.result) } : t)),
    messages: dump.messages.map((m) => (m.role === 'tool' ? { ...m, content: cut(m.content) } : m)) };
  for (const c of out.splice(MAX)) await native.store.delete(`chat:${c.id}`).catch(() => {});
  for (;;) {                            // a full store: the oldest go
    try { await native.store.set(`chat:${id}`, kept); await native.store.set('chats', out); return out; } catch {
      const old = out.length > 1 ? out.pop() : null;
      if (!old || old.id === id) return out;
      await native.store.delete(`chat:${old.id}`).catch(() => {});
    }
  }
}
export async function remove(list, id) {
  const out = list.filter((c) => c.id !== id);
  try { await native.store.set('chats', out); } catch { /* it stays listed */ }
  return out;
}
export const forget = (id) => native.store.delete(`chat:${id}`).catch(() => {});   // its words: once it can't be taken back
