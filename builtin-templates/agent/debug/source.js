// debug/source.js — where this agent's context debugger reads a
// conversation's trajectory: this instance's own backend, through the
// page's own API client (xbin.fetch: the tile's identity, the reader's
// partition) — GET /runs/{id}/trace/<read>, POST /runs/{id}/trace/analyses
// (and …/analyses/{aid}/stop)
// (API.md §Diagnose context; the request and answer shapes are
// /docs/protocol/trace.md's). Yours to change: wrap a read to add fields
// from your own tables, or serve another node kind (ext.js says how it is
// drawn).
//
//   runSource(run) → {source, head, view, me}   rejects as refusal() words it
//   hostCtx(t, got, {close}) → the DbgCtx this page hands the kit
//   refusal(e) → [head, text]                   what the page says of a read that failed
//
// A backend from before the debugger has no trace routes: its head is a
// plain 404 (not a TraceError) — "this agent's backend predates the
// debugger: update the template" (git merge template/main, API.md §Updating).
import { traceHash } from '../model/router.js';

const enc = encodeURIComponent;
const self = () => globalThis.xbin?.self || ''; // this tile: the debugger is its own page, in debug mode
const tileFetch = (path, opts) => globalThis.xbin.fetch(`/api/${self()}${path}`, opts);

// a read's request object as its HTTP query (docs/protocol/trace.md §The read interface): arrays comma-separated, hashes as h
function queryOf(req, skip = []) {
  const q = [];
  for (const [k, v] of Object.entries(req || {})) {
    if (v == null || skip.includes(k)) continue;
    q.push(`${k === 'hashes' ? 'h' : k}=${Array.isArray(v) ? v.map(enc).join(',') : enc(String(v))}`);
  }
  return q.length ? `?${q.join('&')}` : '';
}
const pathOf = (read, req = {}) => (read === 'call' || read === 'body' ? `/${read}/${enc(req.n)}${queryOf(req, ['n'])}`
  : read === 'analysis' ? `/analyses/${enc(req.id)}` : read === 'analyse' ? '/analyses' : read === 'stop' ? `/analyses/${enc(req.id)}/stop` : `/${read}${queryOf(req)}`);

/** A refused read, as the kit types it: an Error whose body is the TraceError (null: not one — a route that isn't there). */
export class Refused extends Error {
  constructor(status, body) { super((body && body.error) || `HTTP ${status}`); this.status = status; this.body = body && body.code ? body : null; }
}

async function read(run, name, req) {
  const r = await tileFetch(`/runs/${enc(run)}/trace${pathOf(name, req)}`, name === 'analyse' || name === 'stop'
    ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(name === 'stop' ? {} : req || {}) } : undefined);
  const body = await r.json().catch(() => null);
  if (!r.ok) throw new Refused(r.status, body);
  return body;
}

/** source(run, head): the read interface over the backend's routes; watch reads the head again every 2 s while the run goes on */
export function source(run, head) {
  const s = {
    caps: head.caps,
    head: async () => { const h = await read(run, 'head'); s.caps = h.caps; return h; },
    watch(cb) {
      let rev = head.rev, stop = false;
      const tick = async () => {
        if (stop) return;
        if (document.visibilityState !== 'hidden') { try { const h = await s.head(); if (h.rev !== rev) { rev = h.rev; cb(h); } if (h.t1) stop = true; } catch { /* again next time */ } }
        if (!stop) setTimeout(tick, 2000);
      };
      setTimeout(tick, 2000);
      return () => { stop = true; };
    },
  };
  for (const name of ['calls', 'call', 'parts', 'body', 'steps', 'search', 'findings', 'analyses', 'analyse', 'analysis']) s[name] = (req) => read(run, name, req);
  s.stopAnalysis = (req) => read(run, 'stop', req); // POST /runs/{id}/trace/analyses/{aid}/stop
  return s;
}

/** runSource(run): the conversation's source, its head, its view (GET /runs/{id}: the title, your access) and who you are */
export async function runSource(run) {
  const [head, view, me] = await Promise.all([
    read(run, 'head'),
    tileFetch(`/runs/${enc(run)}`).then((r) => (r.ok ? r.json() : null), () => null),
    tileFetch('/me').then((r) => (r.ok ? r.json() : null), () => null),
  ]);
  return { source: source(run, head), head, view, me };
}

/** refusal(e): [head, text] — what the page says of a read that failed */
export function refusal(e) {
  const st = e && e.status, code = e && e.body && e.body.code;
  if (st === 404 && !code) return ['This agent\'s backend predates the debugger: update the template', 'Its trace routes aren\'t there. A manager merges the template\'s update (git merge template/main, API.md §Updating); the conversation is kept and opens here afterwards.'];
  if (code === 'forbidden' || st === 403) return ['You may not read this conversation\'s trace', 'Its trace is for whoever may read the conversation: ask its owner to share it with you.'];
  if (code === 'not_found' || code === 'gone' || st === 410) return ['This conversation is gone', 'It was deleted, or it isn\'t yours to see.'];
  return ['The debugger couldn\'t read this conversation', 'Try again in a moment.'];
}

// your part in the conversation (its view's access): owner | participant | viewer
const roleOf = (v) => (!v || !v.access || v.access === 'owner' || v.access === 'system' ? 'owner' : v.access === 'participant' ? 'participant' : 'viewer');

/**
 * hostCtx(t, got, {close}): the DbgCtx — who reads, and how the debugger
 * leaves for this agent's own places. A coding agent's session it started
 * (session:<id>) opens in its tile's window (xbin.openSession); a link is
 * the workspace's address of this conversation's debugger.
 */
export function hostCtx(t, got, own = {}) {
  const sessions = (got.head && got.head.sessions) || [];
  return {
    id: 'agtt',
    me: (got.me && got.me.user) || '',
    role: roleOf(got.view),
    openInHost: (ref) => {
      const m = /^session:(.+)$/.exec(ref || '');
      const s = m && sessions.find((x) => x.id === m[1]);
      if (s && s.tile && typeof globalThis.xbin?.openSession === 'function') globalThis.xbin.openSession({ tile: s.tile, session: s.id });
    },
    link: (ref) => {
      const c = /^call:(\d+)$/.exec(ref || ''), p = /^part:([0-9a-f]{64})$/.exec(ref || '');
      const hash = traceHash({ run: t.run, call: c ? +c[1] : null, part: p ? p[1] : null, at: !c && !p && ref ? ref : null }); // (the page then opens its debugger there)
      const ws = document.querySelector('meta[name="xbin-workspace-origin"]')?.content || location.origin;
      return `${ws}/c/root/?tile=${enc(self()).replace(/%2F/gi, '/')}&at=${enc(hash)}`;
    },
    copy: (text) => (typeof globalThis.xbin?.copy === 'function' ? globalThis.xbin.copy({ text }) : navigator.clipboard?.writeText(text)),
    close: own.close || (() => { }),
  };
}
