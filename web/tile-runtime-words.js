// web/tile-runtime-words.js — every word the Runtime tool says (D388): a
// start's, a stop's and a wake-up's cause, the peers, the tile's state, the
// sandboxes and processes, the confirmations of an end, a kill, a restart
// and a stop, and what went wrong. Pure (no DOM), so
// hack/tile-runtime-words.test.mjs runs it under node. Plain words, no
// separator glyphs: facts side by side are separate elements of the view.
import { isSeveral, tilesWord, listWords } from './several.js';

export const RANGE_WORDS = { '1h': '1h', '24h': '24h', '30d': '30d' };
export const RANGE_TITLE = { '1h': 'the last hour, 10 s a bucket', '24h': 'the last 24 hours, 5 min a bucket', '30d': 'the last 30 days, 2 h a bucket' };
export const UNIT_WORDS = { 'per-s': 'per second', 'per-min': 'per minute', 'per-h': 'per hour' };

// ---- peers: a tile, or one of xbind's own callers ----
const PEER = {
  people: { label: 'People', icon: 'people', title: "people's browsers and apps" },
  agents: { label: 'Agents', icon: 'agent', title: "people's agents" },
  cron: { label: 'Cron', icon: 'clock', title: "xbind's cron deliveries" },
  bus: { label: 'Bus', icon: 'signal', title: "xbind's bus deliveries" },
  xbind: { label: 'xbind', icon: 'server', title: "xbind's health checks and its own calls" },
  internet: { label: 'Internet', icon: 'globe', title: "the tile's own network, through its relay" },
  other: { label: 'All others', icon: 'ellipsis', title: 'every peer past the ten largest, together' },
};
export const HIDDEN_PEER = "a tile you can't see";

// peerWords(row) → {label, icon, tile?, title}: a tile's row names it (its
// name, else its path's last part; tile is the path, for its icon); a peer
// the caller may not see by name is said so.
export function peerWords(row) {
  if (!row || row.hidden || !row.peer) return { label: HIDDEN_PEER, icon: 'eye-slash', title: `${HIDDEN_PEER}: its numbers count, its name is not yours to read` };
  const k = PEER[row.peer];
  if (k) return { ...k };
  const p = String(row.peer);
  return { label: row.name || p.slice(p.lastIndexOf('/') + 1) || p, icon: 'window', tile: p, title: p };
}

// whoWords(key) → a peer key as the object of a sentence ("a request from …")
function whoWords(key, nameOf) {
  if (!key) return 'a caller';
  if (key === 'people') return 'a person';
  if (key === 'agents') return 'an agent';
  if (key === 'cron') return 'cron';
  if (key === 'bus') return 'the bus';
  if (key === 'xbind') return 'xbind';
  if (key === 'hidden') return HIDDEN_PEER;
  return (nameOf && nameOf(key)) || key;
}

// causeWords(mark, nameOf) → a mark's words: what happened and why. nameOf
// (a tile path → its name) is the peers' names where they are known.
export function causeWords(m, nameOf) {
  const kind = m?.kind, c = m?.cause, by = m?.by;
  if (kind === 'wake') {
    if (c === 'request') return `woke by a request from ${whoWords(by, nameOf)}`;
    if (c === 'cron') return 'woke by cron';
    if (c === 'bus') return 'woke by a bus message';
    return c ? `woke: ${c}` : 'woke';
  }
  if (kind === 'stop') {
    if (c === 'idle') return 'stopped: idle';
    if (c === 'crash') return 'stopped: it crashed';
    if (c === 'oom') return 'stopped: out of memory';
    if (c === 'stop') return by ? `stopped by ${by}` : 'stopped by hand';
    if (c === 'reload') return 'stopped for a reload';
    if (c === 'deploy') return 'stopped for a deploy';
    return c ? `stopped: ${c}` : 'stopped';
  }
  if (c === 'request') return `started by a request from ${whoWords(by, nameOf)}`;
  if (c === 'cron') return 'started by cron';
  if (c === 'bus') return 'started by a bus message';
  if (c === 'always-on') return 'started: always on';
  if (c === 'deploy') return 'restarted by a deploy';
  if (c === 'reload') return 'restarted by a reload';
  if (c === 'retry') return 'restarted after it stopped';
  if (c === 'manual') return by ? `started by ${by}` : 'started by hand';
  return c ? `started: ${c}` : 'started';
}

// ---- times and amounts ----
const p2 = (n) => String(n).padStart(2, '0');
const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
// clock(t, now) → "14:02" today, "3 Dec 14:02" another day (local time)
export function clock(t, now) {
  const d = new Date(t * 1000), n = new Date((now ?? t) * 1000);
  const hm = `${p2(d.getHours())}:${p2(d.getMinutes())}`;
  return d.toDateString() === n.toDateString() ? hm : `${d.getDate()} ${MON[d.getMonth()]} ${hm}`;
}
// span(s) → "45 s", "12 min", "3 h 5 min", "4 d 2 h"
export function span(s) {
  if (typeof s !== 'number' || !Number.isFinite(s)) return '—';
  s = Math.max(0, Math.round(s));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  if (s < 86400) { const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60); return m ? `${h} h ${m} min` : `${h} h`; }
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600);
  return h ? `${d} d ${h} h` : `${d} d`;
}
// ago(t, now) → "just now", "4 s ago", "12 min ago"
export function ago(t, now) {
  if (typeof t !== 'number' || typeof now !== 'number') return '—';
  const s = now - t;
  return s < 2 ? 'just now' : `${span(s)} ago`;
}
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;
// count(n) → "12", "1.2k", "3.4M" (the tier of the rounded number: never "1000k")
export function count(n) {
  if (typeof n !== 'number' || !Number.isFinite(n)) return '—';
  const a = Math.abs(n);
  if (a < 999.5) return String(Math.round(n));
  if (a < 999500) return `${(n / 1e3).toFixed(a < 9950 ? 1 : 0)}k`;
  return `${(n / 1e6).toFixed(a < 9.95e6 ? 1 : 0)}M`;
}
// cores(v) → a process's or a sandbox's CPU, in cores: "0.48", "0.01", "<0.01", "0"
export function cores(v) {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—';
  if (v === 0) return '0';
  if (v < 0.01) return '<0.01';
  return v < 10 ? v.toFixed(2) : v.toFixed(1);
}
// bytes(v) → "12 MB", "1.5 GB" (1024s), "—" for null
export function bytes(v) {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let x = v, i = 0;
  while (Math.abs(x) >= 1024 && i < u.length - 1) { x /= 1024; i++; }
  return `${i === 0 ? Math.round(x) : x < 10 ? x.toFixed(1) : Math.round(x)} ${u[i]}`;
}
export const dash = (v) => (typeof v === 'number' && Number.isFinite(v) ? String(v) : '—');

// ---- the tile's state now: the bar's facts, each its own element ----
// stateFacts(state, now, {wakes, since, t0}) → [{text, title?, tone?}]
export function stateFacts(st, now, x = {}) {
  const out = [];
  if (st && typeof st.running === 'boolean') {
    const at = typeof st.since === 'number' ? ` since ${clock(st.since, now)}` : '';
    out.push({ text: `${st.running ? 'Running' : 'Stopped'}${at}`, tone: st.running ? 'ok' : '', title: typeof st.since === 'number' ? `${st.running ? 'running' : 'stopped'} for ${span(now - st.since)}` : undefined });
  }
  if (typeof st?.restarts === 'number') out.push({ text: st.restarts ? plural(st.restarts, 'restart', 'restarts') : 'no restarts', title: 'restarts xbind counted since it started' });
  if (typeof st?.lastRequest === 'number') out.push({ text: `last request ${ago(st.lastRequest, now)}`, title: clock(st.lastRequest, now) });
  if (typeof x.wakes === 'number') out.push({ text: x.wakes ? `${plural(x.wakes, 'wake-up', 'wake-ups')} in range` : 'no wake-ups in range' });
  if (typeof x.since === 'number' && typeof x.t0 === 'number' && x.since > x.t0) out.push({ text: `kept since ${clock(x.since, now)}`, title: "xbind keeps a tile's use from when it first saw it run" });
  return out;
}

// ---- the sandboxes ----
export const KIND = {
  backend: { icon: 'server', word: 'backend' },
  terminal: { icon: 'terminal', word: 'terminal' },
  agent: { icon: 'agent', word: 'agent session' },
  tile: { icon: 'box', word: 'tile sandbox' },
};
export const MODE_WORDS = { namespace: 'namespace', vm: 'VM', host: 'host' };
export const MODE_TITLE = { namespace: 'the rootless namespace sandbox', vm: 'a VM: its own kernel', host: 'no sandbox: xbind runs without isolation' };

// sandboxName(sb) → its words: its name (a deployment's or a partition's
// said beside it), or for one whose name is withheld whose it is
export function sandboxName(sb) {
  const k = KIND[sb?.kind] || { word: 'sandbox' };
  if (sb?.name) return sb.name;
  if (sb?.kind === 'backend') return 'backend';
  return sb?.mine ? `your ${k.word}` : `another person's ${k.word}`;
}
// sandboxFacts(sb) → [{text, title?}]: whose, how isolated, what it is, how many processes
export function sandboxFacts(sb) {
  const out = [];
  if (sb?.deployment) out.push({ text: sb.deployment, title: `the ${sb.deployment} deployment` });
  if (sb?.partition) out.push({ text: sb.partition, title: `the partition ${sb.partition}` });
  if (isSeveral(sb)) out.push({ text: tilesWord(sb.tiles.length), title: listWords(sb.tiles) });
  if (sb?.owner) out.push({ text: sb.mine ? `${sb.owner} (you)` : sb.owner, title: sb.kind === 'tile' ? `driven by ${sb.owner}` : `${sb.owner}'s` });
  if (sb?.mode) out.push({ text: MODE_WORDS[sb.mode] || sb.mode, title: MODE_TITLE[sb.mode] || sb.mode });
  if (sb?.status && sb.status !== 'running') out.push({ text: sb.status });
  if (typeof sb?.usage?.pids === 'number') out.push({ text: plural(sb.usage.pids, 'process', 'processes'), title: 'processes and threads in its cgroup' });
  return out;
}
// what a session on several tiles uses is on none of them alone (D441): its
// row has no cores, no memory and no processes, and this is why
export const SEVERAL_TITLE = 'counted for the session, for none of its tiles';
export function othersWords(n) {
  return n === 1 ? "1 other person's sandbox isn't listed" : `${n} other people's sandboxes aren't listed`;
}
export const OTHERS_TITLE = "A sandbox someone else drives is counted, not described: only an admin sees it.";
export const STATE_WORDS = { R: 'running', S: 'sleeping', D: 'waiting on a disk', Z: 'a zombie', T: 'stopped', t: 'stopped by a debugger', I: 'idle' };
export const procName = (p) => p?.name || (p?.pid != null ? `pid ${p.pid}` : 'a process');

// ---- the confirmations: what the button will do, before it does it ----
export function endAsk(p) { return `End ${procName(p)} (pid ${p.pid})? It gets TERM and may save its work.`; }
export function killAsk(p) { return `Kill ${procName(p)} (pid ${p.pid})? It gets KILL and stops at once, saving nothing.`; }
export function restartAsk(sb) { return `Restart ${backendOf(sb)}? It stops, then starts again; requests wait for it meanwhile.`; }
export function stopAsk(sb) { return `Stop ${backendOf(sb)}? It stays stopped until a request, cron or a deploy starts it again.`; }
// stopInsteadAsk(sb) → a refused kill's offer (a sandbox without a cgroup
// of its own, a VM): the sandbox's own stop, its first process named
export function stopInsteadAsk(sb) {
  const name = sandboxName(sb);
  if (sb?.kind === 'backend') return `Stop ${backendOf(sb)} instead? It stays stopped until a request, cron or a deploy starts it again.`;
  if (sb?.kind === 'terminal') return `End ${name} instead? The terminal's session ends, and every process in it.`;
  if (sb?.kind === 'agent') return `End ${name} instead? The agent session ends, and every process in it.`;
  return `Stop ${name} instead? The sandbox stops, and every process in it.`;
}
export const stopInsteadButton = (sb) => (sb?.kind === 'terminal' || sb?.kind === 'agent' ? 'End it' : 'Stop it');
const backendOf = (sb) => (sb?.deployment ? `the ${sb.deployment} backend` : sb?.partition ? `the backend of ${sb.partition}` : 'the backend');
export const ACT = {
  end: { button: 'End', title: 'End: send it TERM (Shift: Kill, KILL)', sent: 'TERM sent' },
  kill: { button: 'Kill', title: 'Kill: send it KILL', sent: 'KILL sent' },
  restart: { button: 'Restart', title: 'Restart the backend', sent: 'restarting' },
  stop: { button: 'Stop', title: 'Stop the backend', sent: 'stopping' },
};
export const FIRST_TITLE = "the sandbox's first process: ending it is the sandbox's stop";

// ---- what went wrong ----
export const DENIED = "Only people who can open this tile's terminal see its runtime.";
export const PART_WORDS = { hist: 'The charts', procs: 'The processes', peers: 'The peers' };
// failWords(part, err) → "The charts didn't load: xbind answered 404 (not found)."
export function failWords(part, err) {
  return `${PART_WORDS[part] || 'This part'} didn't load: ${why(err)}.`;
}
// actFail(err) → the words of a refused act: the server's own, else the status
export const actFail = (err) => `Not done: ${why(err)}.`;
function why(err) {
  if (err?.message && err.status == null) return err.message === 'Failed to fetch' ? 'no answer from xbind' : err.message;
  if (err?.said) return String(err.said).replace(/[.\s]+$/, '');
  if (err?.status === 404) return 'xbind answered 404 (not found)';
  if (err?.status === 403) return 'xbind answered 403 (not allowed)';
  if (err?.status) return `xbind answered ${err.status}`;
  return 'no answer from xbind';
}
export const EMPTY = {
  procs: 'Nothing of this tile is running.',
  in: 'Nothing called this tile in this range.',
  out: 'This tile called nothing in this range.',
};
