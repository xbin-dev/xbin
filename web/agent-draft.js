// agent-draft.js — what a person typed into a tile agent's message box and
// has not sent (the Agent tab, bx-agent.js), kept in this browser per
// session. The shell unmounts the windows of a screen that is not shown, so
// the box's element — and the words in it — went with a switch to another
// screen and back; a reload lost them too. Kept here they come back in the
// box, as typed, until they are sent or the box is emptied.
//
// Text only: files staged for a message are not kept. One entry per agent
// session (`s:<session id>`), and one per tile for a session not started yet
// (`new:<tile>`), in localStorage under PREFIX; bounded: MAX_CHARS a draft,
// MAX_KEPT drafts (the oldest go), none older than MAX_AGE. Storage that
// refuses (private mode, a full quota) costs only the keeping.
//
//   draftKey(session, tile)        → the entry's key ('' when there is none to keep under)
//   loadDraft(key[, storage, now]) → the text ('' when none)
//   saveDraft(key, text[, storage, now])   '' removes the entry

export const PREFIX = 'xbin-agent-draft:';
export const MAX_CHARS = 64 * 1024;
export const MAX_KEPT = 40;
export const MAX_AGE = 30 * 24 * 3600 * 1000;

const store = () => { try { return globalThis.localStorage || null; } catch { return null; } };

export function draftKey(session, tile) {
  if (session) return 's:' + session;
  return tile ? 'new:' + tile : '';
}

function read(storage, name) {
  try {
    const o = JSON.parse(storage.getItem(name) || 'null');
    return o && typeof o.t === 'string' && typeof o.at === 'number' ? o : null;
  } catch { return null; }
}

export function loadDraft(key, storage = store(), now = Date.now()) {
  if (!key || !storage) return '';
  const o = read(storage, PREFIX + key);
  return o && now - o.at <= MAX_AGE ? o.t : '';
}

export function saveDraft(key, text, storage = store(), now = Date.now()) {
  if (!key || !storage) return;
  try {
    if (!text) { storage.removeItem(PREFIX + key); return; }
    storage.setItem(PREFIX + key, JSON.stringify({ t: String(text).slice(0, MAX_CHARS), at: now }));
    prune(storage, now);
  } catch { /* not kept: the box still holds it while it is on screen */ }
}

// prune drops drafts past MAX_AGE, entries that are no draft, and the
// oldest beyond MAX_KEPT — over this module's own keys only.
function prune(storage, now) {
  const kept = [];
  for (let i = 0; i < storage.length; i++) {
    const name = storage.key(i);
    if (!name || !name.startsWith(PREFIX)) continue;
    const o = read(storage, name);
    kept.push({ name, at: o && now - o.at <= MAX_AGE ? o.at : -1 });
  }
  kept.sort((a, b) => b.at - a.at);
  kept.forEach((k, i) => { if (k.at < 0 || i >= MAX_KEPT) storage.removeItem(k.name); });
}
