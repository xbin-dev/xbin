/**
 * agent-signin-own.js — a coding agent's own login in your home, as
 * Settings → You → Coding agents shows it (GET /agent/signins `ownLogin`):
 * its words, and its Sign out — the CLI's own logout line (codex logout),
 * run in a shell session of yours on a tile whose sessions mount that home,
 * one no tab shows (purpose signin) that ends with it. Never a file xbind
 * deletes.
 */
import { SIGNIN_PURPOSE } from '/vendor/term-sessions.js';

/** ownWords(own, name): {text, title} — what the Sign-in column and the row say of it. */
export function ownWords(own, name = 'The agent') {
  const text = own && own.via === 'chatgpt' ? 'ChatGPT, signed in in your home' : 'Signed in in your home';
  return { text, title: `${name}'s own login in your home on this workspace: your sessions on your own tiles and on the tiles you trust use it.${own && own.wins ? ' It comes before a saved sign-in there.' : ''}` };
}

/**
 * signOutOwn(tile, line): runs line in a shell session of the person's on
 * tile that no tab shows, and resolves with its last printed line once the
 * shell is gone (rejects: the session didn't open, or a minute passed).
 */
export function signOutOwn(tile, line, { timeout = 60000 } = {}) {
  return new Promise((resolve, reject) => {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    let ws, text = '', done = false;
    const end = (fn, v) => { if (done) return; done = true; clearTimeout(t); try { ws.onclose = null; ws.close(); } catch { /* gone */ } fn(v); };
    const t = setTimeout(() => end(reject, new Error('the sign-out did not finish in a minute')), timeout);
    try { ws = new WebSocket(`${proto}//${location.host}/ws/term?cwd=${encodeURIComponent(tile)}&gpu=none&api=0&purpose=${SIGNIN_PURPOSE}`); } catch (e) { end(reject, e); return; }
    ws.binaryType = 'arraybuffer';
    ws.onmessage = (m) => {
      if (typeof m.data !== 'string') { text += new TextDecoder().decode(new Uint8Array(m.data)); return; }
      let c; try { c = JSON.parse(m.data); } catch { return; }
      if (c.op === 'session') ws.send(new TextEncoder().encode(`${line}; exit\r`));
      else if (c.op === 'exit') end(resolve, lastLine(text));
    };
    ws.onclose = () => end(reject, new Error('the shell for the sign-out closed before it finished'));
  });
}

const lastLine = (s) => s.replace(/\x1b\[[0-9;?]*[A-Za-z]/g, '').split(/\r?\n/).map((l) => l.trim()).filter(Boolean).pop() || '';
