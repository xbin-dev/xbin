/**
 * agent-jobs.js — scheduled tile-agent jobs (D346; docs/agent-jobs.md,
 * docs/protocol/agent-jobs.md): the routes, and the words every surface
 * says about a job — its outcome, its times, its live mark. No lit here:
 * <bx-agent-jobs> (the tile's Scheduled table, Settings › Coding agents)
 * and <bx-agent-job-card> (the proposal in a transcript) draw with it.
 *
 * The cadence's words (`every`) and the next due time (`next`) are
 * xbind's: nothing here reads a cron expression.
 */

const API = '/api/xbin/agent/jobs';
const plainFetch = (u, o) => fetch(u, { credentials: 'same-origin', ...o });

/** browserZone(): the browser's IANA zone ("" when it says none). */
export function browserZone() {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ''; } catch { return ''; }
}

/**
 * jobsApi(fetcher?) → the routes, each resolving to {ok, status, data,
 * error}: a refusal's sentence in error, never thrown.
 */
export function jobsApi(fetcher) {
  const f = fetcher || plainFetch;
  const call = async (path, method = 'GET', body) => {
    try {
      const r = await f(API + path, body === undefined ? { method } : { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
      const data = await r.json().catch(() => ({}));
      return { ok: r.ok, status: r.status, data, error: r.ok ? '' : (data && data.error) || `${r.status} ${r.statusText || ''}`.trim() };
    } catch (e) {
      return { ok: false, status: 0, data: null, error: String((e && e.message) || e) };
    }
  };
  const id = (x) => `/${encodeURIComponent(x)}`;
  return {
    list: (tile) => call(tile ? `?tile=${encodeURIComponent(tile)}` : ''),
    get: (x) => call(id(x)),
    create: (body) => call('', 'POST', { timezone: browserZone() || undefined, ...body }),
    update: (x, patch) => call(id(x), 'PATCH', patch),
    on: (x) => call(`${id(x)}/on`, 'POST', { timezone: browserZone() || undefined }),
    off: (x) => call(`${id(x)}/off`, 'POST'),
    run: (x) => call(`${id(x)}/run`, 'POST'),
    remove: (x) => call(id(x), 'DELETE'),
  };
}

/** The outcomes, in words, and the tone of their chip. */
export const OUTCOME = Object.freeze({
  running: { word: 'Running', tone: '' },
  'needs-you': { word: 'Needs you', tone: 'warn' },
  finished: { word: 'Finished', tone: 'ok' },
  failed: { word: 'Failed', tone: 'bad' },
  stopped: { word: 'Stopped', tone: 'warn' },
  skipped: { word: 'Skipped', tone: '' },
});
export const outcomeOf = (o) => OUTCOME[o] || { word: o || '', tone: '' };

/** The states, in words. */
export const STATE = Object.freeze({ proposed: 'Proposed', on: 'On', off: 'Off' });

/** WHO_RUNS: what a job does once it is on, in one line (the form's and the card's); WHO_TIP: the rest, on demand (docs/agent-jobs.md). */
export const WHO_RUNS = 'Runs unattended, as a session of yours; its changes build';
export const WHO_TIP = 'A new xbin Agent session each time, on the workspace’s models and never a saved sign-in. Its changes build when its turn ends.';
export const JOBS_DOC = '/docs/agent-jobs.md';

/** liveOf(job): the job's live mark — 'needs' (it waits for its person), 'agent' (a run works), '' none. */
export function liveOf(j) {
  if (!j) return '';
  if (j.needsYou || j.state === 'proposed' || (j.running && j.running.outcome === 'needs-you')) return 'needs';
  if (j.running || j.queued) return 'agent';
  return '';
}
/** liveClass(job): the class the mark wears (theme.css, bx-live.js). */
export const liveClass = (j) => ({ needs: 'bx-needs-you', agent: 'bx-working agent' })[liveOf(j)] || '';

const pad = (n) => String(n).padStart(2, '0');
const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

/**
 * when(iso, now?) → a short local time: "09:00" today, "Tomorrow 09:00",
 * "Mon 09:00" within a week, "2026-12-24 09:00" beyond; "" for none.
 */
export function when(iso, now = new Date()) {
  if (!iso) return '';
  const t = new Date(iso);
  if (Number.isNaN(t.getTime())) return '';
  const hm = `${pad(t.getHours())}:${pad(t.getMinutes())}`;
  const day = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((day(t) - day(now)) / 86400000);
  if (days === 0) return `Today ${hm}`;
  if (days === 1) return `Tomorrow ${hm}`;
  if (days === -1) return `Yesterday ${hm}`;
  if (Math.abs(days) < 7) return `${DAYS[t.getDay()]} ${hm}`;
  return `${t.getFullYear()}-${pad(t.getMonth() + 1)}-${pad(t.getDate())} ${hm}`;
}

/** full(iso): the whole local time, for a title. */
export const full = (iso) => (iso ? new Date(iso).toLocaleString() : '');

/** lastOf(job) → the run the Last column shows: the running one, else the newest. */
export const lastOf = (j) => (j && (j.running || (j.runs || [])[0])) || null;

/** firstLines(text, n): a prompt's first n lines (the card's preview). */
export function firstLines(text, n = 3) {
  const lines = String(text || '').split('\n');
  return lines.length > n ? `${lines.slice(0, n).join('\n')}\n…` : lines.join('\n');
}

/**
 * proposalOf(block) → the job id a tool call of the door's
 * schedule_propose names in its answer ("xbin-job:<id>"), or "" — read
 * from the call's name and its answer, whichever coding agent made it.
 */
export function proposalOf(b) {
  if (!b || b.kind !== 'tool' || !b.rec) return '';
  const rec = b.rec;
  const named = [rec.title, rec.name, rec.label, b.name].filter(Boolean).join(' ');
  if (!/schedule_propose/.test(named)) return '';
  let said = `${typeof rec.text === 'string' ? rec.text : ''}\n${typeof rec.output === 'string' ? rec.output : ''}`; // the kit's record: its content's text, its output
  try { said += JSON.stringify(rec.content || '') + JSON.stringify(rec.rawOutput || ''); } catch { /* (circular: nothing more to read) */ }
  if (b.result) said += String(b.result);
  const m = said.match(/xbin-job:([a-f0-9]{8,32})/);
  return m ? m[1] : '';
}

/** openSessionHref(tile, session): the workspace link that opens a session (live, or in history) in its tile's window. */
export const openSessionHref = (tile, session) => `/?tile=${encodeURIComponent(tile).replace(/%2F/gi, '/')}&session=${encodeURIComponent(session)}`;
