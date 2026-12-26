// native/drafts.js — what was typed and not sent, kept on the device: each
// conversation's message box and the new chat's (native/ui.js drafts) come
// back after the app let the view go. Kept in the app's store for the tile,
// a moment after the typing pauses; the person's own words, never sent
// anywhere. drafted() are those left in conversations, for the new chat
// screen (native/home.js), which offers them again.
import { native } from '/vendor/xb-native.js';
import { ui, ctx } from './ui.js';

const KEY = 'drafts';
const MAX = 20, LONG = 20000; // the most kept, and the most of one
let kept = '{}', timer = null, read = false;

const now = () => Object.fromEntries([...ui.drafts].slice(-MAX).map(([k, v]) => [String(k), String(v).slice(0, LONG)]));

/** readDrafts(): what was left the last time — a box typed in meanwhile keeps what is in it (native/main.js, at the start). */
export async function readDrafts() {
  try {
    const d = await native.store.get(KEY);
    if (d && typeof d === 'object') {
      for (const [k, v] of Object.entries(d)) {
        const key = k === 'new' ? 'new' : Number(k);
        if (key && typeof v === 'string' && v && !ui.drafts.has(key)) ui.drafts.set(key, v);
      }
      kept = JSON.stringify(now());
    }
  } catch { /* an app without a store */ }
  read = true;
}

/** keepDrafts(): a draft changed: they are kept a moment later. */
export function keepDrafts() {
  if (!read || timer || JSON.stringify(now()) === kept) return;
  timer = setTimeout(() => {
    timer = null;
    const d = now();
    kept = JSON.stringify(d);
    try { native.store.set(KEY, d).catch(() => {}); } catch { /* no store */ }
  }, 800);
  timer.unref?.();
}

/** drafted(): the drafts left in conversations — {id, title, text}, the newest three. */
export function drafted() {
  const app = ctx.app;
  return [...ui.drafts].filter(([k, v]) => k !== 'new' && k !== app.sel && v.trim()).slice(-3).reverse()
    .map(([id, text]) => ({ id, title: (app.convs.find(id) || {}).title || '', text: text.replace(/\s+/g, ' ').trim() })).filter((d) => d.title);
}
