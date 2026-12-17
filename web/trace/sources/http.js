/**
 * trace/sources/http.js — the read interface over HTTP
 * (/vendor/trace/sources/http.js, D355; kit revision 2): any of the three
 * transports' HTTP form (docs/protocol/trace.md §Transports) — an agent
 * template instance's `/runs/{id}/trace`, xbind's
 * `/api/xbin/term/sessions/<id>/trace` and `/api/xbin/agent/history/<id>/trace`.
 *
 *   const src = HttpSource('/api/xbin/term/sessions/s1/trace', fetch.bind(window), {poll: 4000});
 *   await src.head();  await src.calls({from: 1, fields: ['in', 'g.sys']});
 *
 * `fetch` is anything shaped like the browser's: (url, init) → a Response —
 * or, for a page that wraps its own, a function that resolves to the
 * parsed answer and throws an Error with `status` (and `body`, the
 * TraceError) on a refusal, as `/vendor/bx-kit.js` `api` and `selfApi` do.
 *
 * A request object becomes the query its read's row names: arrays
 * comma-separated, `hashes` as `h`; `call` and `body` take `n` in the path,
 * `analysis` its `id`; `analyse` is a POST of its JSON, `stopAnalysis` a POST
 * to `…/analyses/<id>/stop` (rev. 3). A refusal rejects
 * with a TraceFail: `body` the TraceError, `status` the HTTP status, `code`
 * — the protocol's codes, and the kit's own `unreachable` (no answer at
 * all) and `old` (a 404 that is no TraceError on `head`: the agent's
 * backend predates the debugger).
 */
import { pollWatch } from './watch.js';

/** A refused read: what a view shows, with what to do. */
export class TraceFail extends Error {
  constructor(body, status = 0) {
    super(body?.error || 'the read failed');
    this.body = { error: body?.error || 'the read failed', code: body?.code || 'unreachable', ...(body?.docs ? { docs: body.docs } : {}) };
    this.status = status;
  }
  get code() { return this.body.code; }
}

const CODE_OF = { 400: 'bad_request', 403: 'forbidden', 404: 'not_found', 410: 'gone', 413: 'too_large', 501: 'unsupported', 503: 'unavailable' };

/** A read's request object as a query string (docs/protocol/trace.md: arrays comma-separated, `hashes` as `h`). */
export function queryOf(req = {}, skip = []) {
  const q = [];
  for (const [k, v] of Object.entries(req || {})) {
    if (v === undefined || v === null || skip.includes(k)) continue;
    const key = k === 'hashes' ? 'h' : k;
    const val = Array.isArray(v) ? v.join(',') : typeof v === 'object' ? JSON.stringify(v) : String(v);
    q.push(`${encodeURIComponent(key)}=${encodeURIComponent(val).replace(/%2C/g, ',')}`);
  }
  return q.length ? `?${q.join('&')}` : '';
}

/**
 * @param {string} base   the trace routes' root, no trailing slash: `…/trace`
 * @param {function} [fetchFn]
 * @param {{poll?: number, headers?: object}} [opts]  poll: ms between heads while it runs (watch); headers on every request
 */
export function HttpSource(base, fetchFn = globalThis.fetch?.bind(globalThis), opts = {}) {
  const root = String(base).replace(/\/+$/, '');
  if (typeof fetchFn !== 'function') throw new Error('HttpSource: a fetch function');

  async function send(path, init, read) {
    const url = root + path;
    let res;
    try {
      res = await fetchFn(url, { credentials: 'same-origin', ...init, headers: { Accept: 'application/json', ...(opts.headers || {}), ...(init?.headers || {}) } });
    } catch (e) {
      if (e instanceof TraceFail) throw e;
      if (e && typeof e.status === 'number' && e.status > 0) throw failOf(e.status, e.body ?? { error: e.message }, read);
      throw new TraceFail({ error: `could not reach ${url}: ${e?.message || e}`, code: 'unreachable' }, 0);
    }
    if (!res || typeof res.json !== 'function') return res; // an api-style fetch: the answer itself
    if (res.ok) return res.json();
    let body = null;
    try { body = await res.json(); } catch { /* not JSON */ }
    throw failOf(res.status, body, read);
  }
  function failOf(status, body, read) {
    const isTrace = body && typeof body === 'object' && typeof body.error === 'string' && typeof body.code === 'string';
    if (isTrace) return new TraceFail(body, status);
    if (status === 404 && read === 'head') {
      return new TraceFail({ error: 'this agent\'s backend has no trace routes: it predates the debugger — update its template', code: 'old' }, 404);
    }
    return new TraceFail({ error: (body && (body.error || body.message)) || `the server answered ${status}`, code: CODE_OF[status] || 'unreachable' }, status);
  }
  const get = (path, req, read, skip) => send(path + queryOf(req, skip), { method: 'GET' }, read);

  const src = {
    // what it serves, until the head says: the reads a source of this transport answers
    caps: opts.caps || { exact: false, body: true, search: true, findings: true, analyse: false, watch: false },
    async head() { const h = await get('/head', null, 'head'); if (h?.caps) src.caps = h.caps; return h; },
    calls: (req = {}) => get('/calls', req, 'calls'),
    call: (req) => get(`/call/${encodeURIComponent(req.n)}`, req, 'call', ['n']),
    parts: (req) => get('/parts', req, 'parts'),
    body: (req) => get(`/body/${encodeURIComponent(req.n)}`, req, 'body', ['n']),
    steps: (req = {}) => get('/steps', req, 'steps'),
    search: (req) => get('/search', req, 'search'),
    findings: (req = {}) => get('/findings', req, 'findings'),
    analyses: (req = {}) => get('/analyses', req, 'analyses'),
    analyse: (req) => send('/analyses', { method: 'POST', body: JSON.stringify(req), headers: { 'Content-Type': 'application/json' } }, 'analyse'),
    analysis: (req) => get(`/analyses/${encodeURIComponent(req.id)}`, null, 'analysis'),
    /** (rev. 3) stop a running analysis: its AnalysisSummary as it stands */
    stopAnalysis: (req) => send(`/analyses/${encodeURIComponent(req.id)}/stop`, { method: 'POST' }, 'stop'),
    base: root,
  };
  if (opts.poll > 0) src.watch = (cb) => pollWatch(() => src.head(), opts.poll, cb);
  return src;
}
