// native/state.js — what the view shows and what a tap does. One object of
// state, `paint()` after every change; everything read comes from the
// person's own partition (GET /api/inbox, /api/pull, …: API.md §10) and is
// drawn from what this phone kept, then brought up to date.
import { native } from '/vendor/xb-native.js';
import { api, jbody, cachedApi, peekCached } from '/vendor/bx-kit.js';
import { itemKey, itemRoute, parseRoute } from '../model/inbox.js';

export const mine = (xbin.partition || '').startsWith('user:'); // a person's own partition: their GitHub is here
export const call = (path, opts = {}) => api(`/api/${xbin.self}${path}`, opts);
export const callGlobal = (path, opts = {}) => call(path, mine ? { ...opts, partition: 'global' } : opts);
const post = (path, body, method = 'POST') => call(path, jbody(body, method));

export const s = {
  inbox: null, failed: '', loading: false,       // GET /api/inbox, why the last read of it didn't work
  filter: 'all', query: '', repos: [],           // what of it is listed
  stack: [],                                     // what is open over the list: {kind: pull|issue|files|check, …}
  views: {},                                     // itemKey → GET /api/pull or /api/issue
  files: {}, logs: {}, errs: {},                 // itemKey → GET /api/pull/files; a check's log; what couldn't be read
  open: {},                                      // folds a person opened or shut
  write: null,                                   // the sheet to write in (native/write.js)
  sheet: '',                                     // settings | files
  page: null, signin: null, note: '', busy: '',  // GET /api/page (the App's half from global), the sign-in, an act under way
  tell: null, offer: false,                      // what the person is told of; whether the list offers it
};
let paintNow = () => {};
export const onPaint = (fn) => { paintNow = fn; };
export const paint = () => paintNow();
export const set = (o) => { Object.assign(s, o); paint(); };
const words = (e) => String(e?.message ?? e);

// --- reading ---------------------------------------------------------------------------
export async function loadInbox(fresh = false) {
  s.loading = true;
  try {
    if (fresh) {
      s.inbox = await call('/api/inbox?fresh=1');
      native.store?.set('api:/api/inbox', { etag: null, body: s.inbox }).catch(() => {});
    } else s.inbox = (await cachedApi('/api/inbox')).data;
    s.failed = s.inbox.error ?? '';
  } catch (e) { s.failed = words(e); }
  s.loading = false;
  badge();
  paint();
  if (!s.inbox) return;
  if (s.inbox.signin !== 'done') loadSignin(); else loadTell();
}
const badge = () => native.meta({ badge: s.inbox?.waiting ? String(s.inbox.waiting) : null });

const viewPath = (it) => `/api/${it.kind === 'issue' ? 'issue' : 'pull'}?repo=${encodeURIComponent(it.repo)}&n=${it.number}`;
let timer = 0;
export async function loadView(it, quiet = false) {
  const k = itemKey(it), path = viewPath(it);
  if (!s.views[k]) { const kept = await peekCached(path); if (kept && !s.views[k]) { s.views[k] = kept.data; paint(); } }
  try { s.views[k] = (await cachedApi(path)).data; delete s.errs[k]; read(it, true); } catch (e) { if (!quiet || !s.views[k]) s.errs[k] = words(e); }
  paint();
  // while GitHub works something out, or checks run and the person looks at it
  clearTimeout(timer);
  const wait = s.views[k]?.retryAfterMs;
  if (wait) timer = setTimeout(() => { if (s.stack[0] && itemKey(s.stack[0]) === k && document.visibilityState !== 'hidden') loadView(it, true); }, Math.max(3000, wait));
}
export async function loadFiles(it) {
  const k = itemKey(it);
  try { s.files[k] = await call(`/api/pull/files?repo=${encodeURIComponent(it.repo)}&n=${it.number}`); delete s.errs[`${k} files`]; } catch (e) { s.errs[`${k} files`] = words(e); }
  paint();
}
export async function loadCheck(it, c) {
  const at = `${itemKey(it)} ${c.id}`, q = `repo=${encodeURIComponent(it.repo)}`;
  const out = { notes: null, log: null, err: '' };
  s.logs[at] = out;
  try {
    if (c.annotations) out.notes = (await call(`/api/checks/annotations?${q}&check=${c.id}`)).items;
    paint();
    if (c.job && (c.state === 'failed' || c.state === 'ok' || c.state === 'cancelled')) out.log = await call(`/api/checks/log?${q}&job=${c.job}`);
  } catch (e) { out.err = words(e); }
  out.done = true;
  paint();
}

// --- moving ----------------------------------------------------------------------------
const remember = () => {
  const top = s.stack[0];
  const r = top ? itemRoute({ ...top, kind: top.kind }) : '';
  native.saveState({ route: r });
  try { history.replaceState(null, '', r ? `#${r}` : location.pathname + location.search); } catch { /* the runtime's own document */ }
};
export function open(it) {
  s.stack = [{ kind: it.kind, repo: it.repo, number: it.number }];
  s.write = null; s.sheet = '';
  remember();
  paint();
  loadView(it);
  if (it.kind === 'pull') loadFiles(it);
}
export function push(entry) { s.stack = [...s.stack, entry]; paint(); }
export function back(to = 0) { s.stack = s.stack.slice(0, to); remember(); paint(); }
export function go(hash) {
  if (!mine) return;
  const r = parseRoute(hash);
  if (r.repo) open(r);
  else { s.stack = []; if (r.kind === 'signin' && s.inbox?.signin === 'done') s.sheet = 'settings'; paint(); }
}

// --- the inbox's own marks ---------------------------------------------------------------
const listed = (it) => s.inbox?.items.find((x) => x.repo === it.repo && x.number === it.number);
function read(it, seen) { const l = listed(it); if (l) l.unread = !seen; }
export async function mark(it, unread) {
  read(it, !unread); paint();
  try { await post('/api/seen', { repo: it.repo, number: it.number, unread }, 'PUT'); } catch (e) { read(it, unread); s.failed = words(e); paint(); }
}

// --- acting ------------------------------------------------------------------------------
export const toast = (t) => { if (native.supports('toast')) native.toast(t).catch(() => {}); };
// act(name, it, fn, said, undo): one act at a time; what it did shows at once, and the item is read again.
export async function act(name, it, fn, said, undo) {
  if (s.busy) return false;
  s.busy = name; delete s.errs[itemKey(it)]; paint();
  let ok = true;
  try { await fn(); } catch (e) { ok = false; s.errs[itemKey(it)] = words(e); native.haptic('error'); }
  s.busy = '';
  if (ok) {
    native.haptic('success');
    toast({ text: said, ...(undo ? { undo } : {}) });
  }
  paint();
  await Promise.all([loadView(it, true), loadInbox(true)]);
  return ok;
}
const target = (it) => ({ repo: it.repo, number: it.number });
export const comment = (it, body, replyTo) => post('/api/comment', { ...target(it), body, ...(replyTo ? { replyTo } : {}) });
export const review = (it, event, body = '') => post('/api/pull/review', { ...target(it), event, body, sha: s.views[itemKey(it)].head.sha });
export const merge = (it, method) => act('merge', it, () => post('/api/pull/merge', { ...target(it), method, sha: s.views[itemKey(it)].head.sha }), `Merged #${it.number}`);
export const rerun = (it) => act('rerun', it, () => post('/api/pull/rerun', { ...target(it), sha: s.views[itemKey(it)].head.sha }), 'Running again');
// (what takes it back has no way back of its own: the button is there again)
export const draft = (it, on, back = true) => act('ready', it, () => post('/api/pull/draft', { ...target(it), draft: on }), on ? 'A draft again' : 'Ready for review', back && (() => draft(it, !on, false)));
export const setState = (it, state, reason, back = true) => act('state', it, () => post('/api/state', { ...target(it), state, ...(reason ? { reason } : {}) }),
  state === 'closed' ? `Closed #${it.number}` : `Reopened #${it.number}`, back && (() => setState(it, state === 'closed' ? 'open' : 'closed', undefined, false)));
export async function leave(url) { try { await native.open(url); } catch (e) { toast({ text: words(e), tone: 'danger' }); } }

// --- the sign-in (the device flow in the person's own partition), what they are told of -----
let poll = 0;
export async function loadSignin() {
  try {
    [s.signin, s.page] = await Promise.all([mine ? call('/scm/signin') : null, callGlobal('/api/page')]);
    s.failed = '';
    if (s.signin?.state === 'pending') wait(s.signin.signin);
  } catch (e) { s.failed = words(e); }
  paint();
}
function wait(si) {
  clearTimeout(poll);
  poll = setTimeout(async () => {
    try {
      const r = await call(`/scm/signin/${encodeURIComponent(si.pollId)}`);
      if (r.state === 'pending') { s.signin = r; wait(r.signin || si); paint(); return; }
      s.note = { done: '', denied: 'You declined on GitHub', expired: 'The code ran out' }[r.state] ?? r.error ?? '';
      if (r.state === 'done') native.haptic('success');
      s.signin = r.state === 'done' ? r : { state: 'none' };
      await loadInbox(true);
    } catch (e) { s.failed = words(e); paint(); }
  }, Math.max(1000, si.intervalMs || 5000));
}
export async function signIn() {
  set({ busy: 'signin', note: '' });
  try { s.signin = await call('/scm/signin', { method: 'POST' }); if (s.signin.state === 'pending') wait(s.signin.signin); else await loadInbox(true); } catch (e) { s.note = words(e); }
  set({ busy: '' });
}
export async function forget() {
  set({ busy: 'forget' });
  try { await call('/scm/signin', { method: 'DELETE' }); s.sheet = ''; s.views = {}; s.files = {}; s.tell = null; } catch (e) { s.note = words(e); }
  s.busy = '';
  await loadInbox(true);
}
async function loadTell() {
  if (s.tell || !mine) return;
  try {
    [s.tell, s.page] = await Promise.all([call('/api/tell'), callGlobal('/api/page')]);
    s.offer = s.page?.events?.webhooks === 'active' && !Object.values(s.tell).some(Boolean) && !(await native.store?.get('told-of-telling'));
  } catch { /* the settings say it */ }
  paint();
}
export async function setTell(o) {
  const was = s.tell;
  s.tell = { ...was, ...o }; s.offer = false; paint();
  try { s.tell = await post('/api/tell', s.tell, 'PUT'); } catch (e) { s.tell = was; s.note = words(e); }
  paint();
}
export function noOffer() { set({ offer: false }); native.store?.set('told-of-telling', true).catch(() => {}); }

export async function start() {
  if (!mine) { paint(); loadSignin(); return; }
  const kept = await peekCached('/api/inbox');
  if (kept && !s.inbox) { s.inbox = kept.data; badge(); }
  const at = location.hash.replace(/^#/, '') || native.state?.route;
  if (at) go(at); else paint();
  await loadInbox();
}
