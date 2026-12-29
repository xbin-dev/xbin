// model/actions.js — what the views DO to this tile's backend: ask, send
// (with attachments), steer the run (retry/compact/learn, delete, stop the
// workflow), the halt switch, the class for new asks, the conversation
// list's row actions, sharing and joining, and the managers' settings (the
// classes among them), a run's memory and session files and the skill
// library (the web's ⚙ tabs, the native view's pushed screens). Plain calls
// over the kit's api() (xbin.fetch in a tile frame); no lit, no DOM, no
// dialogs — a view asks "are you sure?" itself, then calls these. The
// Session (session.js) keeps the calls that act on the open conversation's
// own state (send, stop, take back a queued message, approve). A call about
// a conversation goes to its home (model/homes.js: in a person's partition,
// a shared one is the global instance's).
import { jbody, sandboxed } from '/vendor/bx-kit.js';
import { at, homeOf, runOfPath, twoHomes } from './homes.js';
import { runApi as api, homeApi, homeFetch } from './home-api.js';
import { zipPath } from './report-links.js';
import { CONFIG } from './settings.js';

const until = (signal) => (signal ? { signal } : undefined);

// refusing: the kit's selfApi() with the refusal kept — e.status, and a
// sandbox manager's e.refusal (API.md "Coding sandboxes") beside e.message.
async function refusing(path, opts, home = homeOf(runOfPath(path))) {
  const x = globalThis.xbin;
  const f = sandboxed() && x && x.fetch ? x.fetch : fetch;
  const r = await f(`/api/${x?.self ?? ''}${path}`, at(home, opts));
  const text = await r.text();
  let data;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!r.ok) {
    const e = new Error((data && typeof data === 'object' && data.error) || `error ${r.status}`);
    e.status = r.status;
    if (data && typeof data === 'object' && data.refusal) e.refusal = data.refusal;
    throw e;
  }
  return data;
}

// --- asking --------------------------------------------------------------

// ask starts a conversation: {text, class, toolset, title?, system?, hold?,
// sandbox?} — class wins over the legacy toolset (the lane); hold creates it
// without a message or a drive (attachments upload into it first).
// {draft, files} sends the draft the app uploaded into at home instead
// (PUT /ask/upload?draft=<key>, API.md "Attachments"). A refusal carries
// e.status (and e.refusal when the sandbox's manager refused). With `share`
// ({visibility: 'team', teamRole} and/or {members: [{user, role}]}) it is
// shared at once — in a person's partition, made in the shared space.
export const ask = (body) => refusing('/ask', at(body && body.share && twoHomes() ? 'global' : '', jbody(body, 'POST')));

// draftKey names a new ask's draft: where the app uploads what is picked at
// home before there is a conversation (8–64 of A–Z a–z 0–9 _ -).
export function draftKey() {
  const c = globalThis.crypto;
  if (c && typeof c.randomUUID === 'function') return 'd' + c.randomUUID().replace(/-/g, '');
  return 'd' + Math.random().toString(36).slice(2) + Date.now().toString(36);
}

// message sends into a run: {text, files?, clientId?}.
export const message = (runId, body) => api(`/runs/${runId}/message`, jbody(body, 'POST'));

// returnedText is what Stop gives back to the composer: the text of the
// messages that were still queued.
export const returnedText = (back) => (back || []).map((q) => q.text).filter(Boolean).join('\n\n');

// --- a run ---------------------------------------------------------------

// control drives a run: resume (Retry) | compact | learn (Learn skill).
export const control = (runId, action) => api(`/runs/${runId}/${action}`, { method: 'POST' });
export const deleteRun = (runId) => api(`/runs/${runId}`, { method: 'DELETE' });
// dismissUnfinished takes the judge's "not finished" mark down, for everyone
// (D198; the row's `unfinished` goes on the stream).
/** continueUnfinished(id, at): a turn that stopped part-way goes on; at: the mark's own (`unfinished.at`). → false when that mark is down: a turn began since, or someone marked it finished. */
export async function continueUnfinished(runId, at) {
  const r = await homeFetch(`/api/${xbin.self}/runs/${runId}/unfinished/continue`, jbody(at ? { at } : {}, 'POST'));
  if (r.ok || r.status === 409) return r.ok;
  const data = await r.json().catch(() => null);
  throw new Error((data && data.error) || `error ${r.status}`);
}
export const dismissUnfinished = (runId) => api(`/runs/${runId}/unfinished/dismiss`, { method: 'POST' });

// asks is a run's task ledger (D133): every request it was given, verbatim,
// oldest first — read-only ([{seq, source, who, text, at, live}]).
export const asks = (runId) => api(`/runs/${runId}/asks`).then((r) => (r && r.asks) || []);

// Port-forward diagnostics (D135; participants): the conversation's live
// previews, each probed now — [{sandbox, name, port, path, run, at, ok,
// status, contentType, refusal, error, ms}] — and one probe of a port of a
// sandbox bound to the run (its id at the manager). Never the page's body.
export const ports = (runId) => api(`/runs/${runId}/ports`).then((r) => (r && r.previews) || []);
export const probePort = (runId, sbx, port, path = '/') =>
  api(`/runs/${runId}/ports/${encodeURIComponent(sbx)}/${Number(port)}?path=${encodeURIComponent(path || '/')}`);

// The tree of a conversation's runs (its subagents and theirs), and stopping
// a run with everything below it: the whole tree, or one workflow's (D411).
export const tree = (rootId) => api(`/runs/${rootId}/tree`);
export const cancelTree = (rootId) => api(`/runs/${rootId}/cancel`, jbody({ scope: 'subtree', reason: 'stopped from the tile' }, 'POST'));

// --- who you are, what needs you, the brake ---------------------------------

export const me = () => api('/me');
// needs: what waits for you — in a person's partition, in both homes.
export async function needs() {
  const own = (await api('/needs')).items || [];
  if (!twoHomes()) return own;
  return [...own, ...await homeApi('global', '/needs').then((r) => (r && r.items) || [], () => [])];
}
/** askedLately(): what you asked last to start a conversation, newest first, each once: [{text, run, ms}]. */
export const askedLately = async () => (await api('/asks/recent')).asks || [];
export const getHalt = () => api('/halt');
export const setHalt = (on) => api('/halt', jbody({ on }, 'PUT'));

// The class for NEW asks (D116, model/classes.js), kept per person by the
// platform's prefs API (a tile frame has no localStorage) like the model
// pick: loadClassPref answers the id or ''. The lane picked before classes
// ('private' = internal systems only, 'web' = web only) is the fallback:
// loadToolset answers 'web', 'private', or '' when there is none.
export async function loadClassPref() {
  const r = await xbin.fetch('/api/xbin/prefs/class');
  const v = r.ok ? await r.json() : '';
  return typeof v === 'string' ? v : '';
}
export const saveClassPref = (id) => xbin.fetch('/api/xbin/prefs/class', { method: 'PUT', body: JSON.stringify(id) });
export async function loadToolset() {
  const r = await xbin.fetch('/api/xbin/prefs/toolset');
  if (!r.ok) return '';
  const v = await r.json();
  return v === 'web' ? 'web' : v === 'private' ? 'private' : '';
}
export const saveToolset = (toolset) => xbin.fetch('/api/xbin/prefs/toolset', { method: 'PUT', body: JSON.stringify(toolset) });
// A conversation's files as one list instead of the tree of their directories: a person's pick, kept the same way.
export async function loadFilesFlat() {
  const r = await xbin.fetch('/api/xbin/prefs/files-flat');
  return r.ok ? (await r.json()) === true : false;
}
export const saveFilesFlat = (on) => xbin.fetch('/api/xbin/prefs/files-flat', { method: 'PUT', body: JSON.stringify(!!on) });

// classes: GET /classes — {classes, default}: the ones you may start a
// conversation in (a manager sees every one). saveClasses: PUT /classes
// (managers) — the whole set; a refusal carries its status, and a 409 the
// mixed classes it wants confirmed (e.mixed).
export const classes = () => api('/classes');
export async function saveClasses(body) {
  const r = await xbin.fetch(`/api/${xbin.self}/classes`, jbody(body, 'PUT'));
  const data = await r.json().catch(() => null);
  if (!r.ok) {
    const e = new Error((data && data.error) || `error ${r.status}`);
    e.status = r.status;
    e.mixed = (data && data.mixed) || [];
    throw e;
  }
  return data;
}

// The model a person picks for NEW asks ('' = the agent's default) — the
// last one they picked anywhere — kept per person like the tool mode.
export async function loadModelPref() {
  const r = await xbin.fetch('/api/xbin/prefs/model');
  const v = r.ok ? await r.json() : '';
  return typeof v === 'string' ? v : '';
}
export const saveModelPref = (model) => xbin.fetch('/api/xbin/prefs/model', { method: 'PUT', body: JSON.stringify(model) });

// --- the conversation list ----------------------------------------------------

export const pin = (convs, r) => convs.patch(r.id, { pinned: !r.pinnedAt });
export const archive = (convs, r) => convs.patch(r.id, { archived: !r.archivedAt });
// rename: a changed, non-empty title only (undefined when there was nothing to do).
export function rename(convs, id, title) {
  const t = String(title || '').trim();
  const r = convs.find(id);
  if (t && (!r || t !== r.title)) return convs.patch(id, { title: t });
  return Promise.resolve(undefined);
}
// leave: someone it was shared with steps out; the row goes.
export async function leave(convs, r, user) {
  await api(`/runs/${r.id}/members/${encodeURIComponent(user)}`, { method: 'DELETE' });
  convs.remove(r.id);
}

// --- sharing (D83) ---------------------------------------------------------------

export const members = (runId) => api(`/runs/${runId}/members`);
// setVisibility: 'private' | 'team-viewer' | 'team-participant'.
export const setVisibility = (runId, v) => api(`/runs/${runId}`, jbody(v === 'private' ? { visibility: 'private' }
  : { visibility: 'team', teamRole: v === 'team-participant' ? 'participant' : 'viewer' }, 'PATCH'));
export const setMember = (runId, user, role) => api(`/runs/${runId}/members`, jbody({ user, role }, 'POST'));
export const removeMember = (runId, user) => api(`/runs/${runId}/members/${user}`, { method: 'DELETE' });
export const createLink = (runId, role, expiresIn) => api(`/runs/${runId}/links`, jbody({ role, expiresIn }, 'POST'));
export const revokeLink = (runId, linkId) => api(`/runs/${runId}/links/${linkId}`, { method: 'DELETE' });

// joinFrom redeems a join link (a #join=… hash, or a pasted link) and
// returns the conversation it opens (null: no token in the text).
export async function joinFrom(text) {
  const m = /#join=([A-Za-z0-9_-]+)/.exec(text || '');
  if (!m) return null;
  return api('/join', jbody({ token: m[1] }, 'POST'));
}

// publish (a person's own conversation, in their partition): a copy goes to
// the shared space as a new conversation of theirs — {share, files?, keep?};
// the original is deleted unless keep. → {run: the shared copy, deleted, left}.
export const publish = (runId, body) => api(`/runs/${runId}/publish`, jbody(body, 'POST'));
// copyToMine: a private copy of a shared conversation, in your own space → the new run.
export const copyToMine = (runId, files = false) => homeApi('', '/copy', jbody({ from: runId, files }, 'POST'));

// --- settings (managers) ------------------------------------------------------------

// The tile-wide config: {models, system, tokenBudget, maxIters, toolTimeout,
// subagents, approve, features, mcp, …}. saveConfig sends the WHOLE config
// back — what a form did not touch rides along as it was.
export const getConfig = () => api('/config');
export const saveConfig = (c) => api('/config', jbody(c, 'PUT'));

// patchConfig changes a part of it (PATCH /config): what the part names goes
// into what is stored now, `models` and `features` by their keys, and the
// rest stays; it answers the whole config. A view changes one setting with
// this, never with saveConfig (config-store.js).
export const patchConfig = (part) => api('/config', jbody(part, 'PATCH'));

// WF_LIMITS, FEATURES: model/settings.js's limits and switches in the shape
// native/settings.js draws: [config key, label, default, what it bounds] and
// {feature key: [label, what it does]}.
export const WF_LIMITS = CONFIG.limits.slice(1).flatMap((g) => g.fields).map((f) => [f.key, f.full + (f.unit === 's' ? ' (s)' : ''), f.def, f.tip]);
export const FEATURES = Object.fromEntries(CONFIG.features.flatMap((g) => g.fields).filter((f) => f.key.startsWith('features.'))
  .map((f) => [f.key.slice(9), [f.full || f.label, f.tip]]));

// models: the model references the bound LLM providers list (GET /models) —
// what a tier or a pick stores; throws when it cannot say.
export const models = async () => ((await api('/models')).data || []).map((x) => x.ref || x.id).filter(Boolean);
// modelCatalog: the whole answer, for the pickers — {data: [{id, provider,
// ref}], providers: [{path, ok, error?}], error?} (D111).
export const modelCatalog = () => api('/models');
// setRunModel switches a conversation's model from its next turn
// ('' = back to the agent's default).
export const setRunModel = (id, model) => api(`/runs/${id}`, jbody({ model }, 'PATCH'));
// setRunEffort sets a conversation's reasoning effort from its next turn
// (D249): a ladder word, 'default' (the model's own), '' (its class's or the
// agent's default)
export const setRunEffort = (id, effort) => api(`/runs/${id}`, jbody({ effort }, 'PATCH'));

// features: {keys, features} — the switches there are and which are on.
// setFeature turns one, and answers the config as it then is.
export const features = () => api('/features');
export const setFeature = (key, on) => patchConfig({ features: { [key]: on } });

// --- coding sandboxes (D115, API.md "Coding sandboxes") -------------------------------

// A sandbox reference (<provider>[#inst]|<id>) in a route's path: its
// slashes as they are, the rest percent-encoded (# and | never go raw).
export const sbxPath = (ref) => '/sandboxes/' + String(ref).split('/').map(encodeURIComponent).join('/');
// The sandbox calls take `home` (model/homes.js; '' = this page's own
// backend): a shared conversation's sandboxes are the global instance's.
// sandboxes: {sandboxes, managers} — what you may see across the bound managers.
export const sandboxes = (fresh, home = '') => homeApi(home, '/sandboxes' + (fresh ? '?fresh=1' : ''));
// createSandbox: {name, provider?, image?, size?, egress?, visibility?,
// conversation?, bind?, cwd?, clientId?} → the sandbox (+ binding).
export const createSandbox = (body, home = '') => homeApi(home, '/sandboxes', jbody(body, 'POST'));
// getSandbox: one sandbox, fresh from its manager. patchSandbox: {name?,
// visibility?, members?, shares?, labels?, egress?, size?, autoStopMin?,
// version?} — with version, a change made since it was read is refused
// (e.status 412, e.refusal 'precondition') rather than overwritten.
export const getSandbox = (ref, home = '') => refusing(sbxPath(ref), undefined, home);
export const patchSandbox = (ref, body, home = '') => refusing(sbxPath(ref), jbody(body, 'PATCH'), home);
export const deleteSandbox = (ref, home = '') => homeApi(home, sbxPath(ref), { method: 'DELETE' });
// sandboxAction: start | stop | archive | thaw, waiting up to `wait` s for it
// to settle; `conversation`: acting as a participant of one it is bound to.
export const sandboxAction = (ref, action, { wait = 20, conversation, home = '' } = {}) =>
  homeApi(home, `${sbxPath(ref)}/${action}?wait=${wait}${conversation != null ? `&conversation=${conversation}` : ''}`, jbody({}, 'POST'));
// setRunSandbox: a conversation's binding — {sandbox: {ref, cwd?} | null, detach?: <ref>}.
export const setRunSandbox = (id, body) => api(`/runs/${id}`, jbody(body, 'PATCH'));
// endManagerExec: DELETE a sandbox manager's exec route (url: …/sbx/sandboxes/
// {id}/execs/{eid}, from model/sandboxes.js execSrc) — a terminal's shell,
// ended. Called by the page itself through xbind (its frame token), so the
// manager sees the verified person, as it does the terminal's socket.
export async function endManagerExec(url) {
  const x = globalThis.xbin;
  const r = await (sandboxed() && x && x.fetch ? x.fetch : fetch)(url, { method: 'DELETE' });
  if (!r.ok && r.status !== 404 && r.status !== 409) throw new Error(`ending the terminal: error ${r.status}`);
}
// runConfig: a conversation's stored config and class, re-read (its view's
// newest page of one message: cheap).
export async function runConfig(id) {
  const v = await api(`/runs/${id}/view?limit=1`);
  return { config: (v && v.config) || {}, class: v && v.class };
}

// --- a run's memory blocks and session files ----------------------------------------------

// memory: a run's memory blocks, {key: value}.
export const memory = async (runId) => (await api(`/runs/${runId}/view?limit=1`)).memory || {};
export const setMemory = (runId, key, value) => api(`/runs/${runId}/memory`, jbody({ key, value }, 'PUT'));
export const deleteMemory = (runId, key) => api(`/runs/${runId}/memory?key=${encodeURIComponent(key)}`, { method: 'DELETE' });

// files: a run's session files, metadata only ([{path, bytes, version, mime?,
// binary?}]); file: one text file with its content ({content, version}). A
// refusal carries e.status.
export const files = async (runId) => (await refusing(`/runs/${runId}/files`)) || [];
// (v: an earlier version still kept, 0 the current one; signal: who asked may give it up, here and below)
export const file = (runId, path, v = 0, signal) => refusing(`/runs/${runId}/file?path=${encodeURIComponent(path)}${v ? `&v=${v}` : ''}`, until(signal));
// What the page draws a file from (file-view.js): a workbook's or a table's
// sheets and some of its rows ({sheets, sheet, layout?, from, cells, styles}; o:
// v, sheet, from, cell), how large a PDF's pages are ({pages, sizes}) and one of
// them as a picture (a Blob), a Word document or a deck as one page ({html}). A
// refusal carries e.status: some are for good (a version that isn't kept any
// more), others not (model/file-views.js lasts). One that is given up (signal:
// model/asks.js) ends in the backend too: nobody else waits for it then.
export const sheet = (runId, path, o = {}, signal) => refusing(`/runs/${runId}/sheet?${new URLSearchParams({ path, ...o })}`, until(signal));
export const pdfPages = (runId, path, v = 0, signal) => refusing(`/runs/${runId}/pages?path=${encodeURIComponent(path)}${v ? `&v=${v}` : ''}`, until(signal));
export const pdfPage = (base, runId, path, v, o, signal) => bytes(`${base}/runs/${runId}/page?${new URLSearchParams({ path, ...(v ? { v } : {}), ...o })}`, signal);
export const drawn = (runId, path, v = 0, signal) => refusing(`/runs/${runId}/drawn?path=${encodeURIComponent(path)}${v ? `&v=${v}` : ''}`, until(signal));
// fileVersions: the versions kept of one file, the current one first:
// {path, version, versions: [{version, bytes, updated, mime?, binary?, w?, h?, sha256?, source?}]}
export const fileVersions = (runId, path) => api(`/runs/${runId}/file/versions?path=${encodeURIComponent(path)}`);
// saveFile writes {path, content, version}: the version you loaded (0: a new
// file) — a write the agent made in between comes back as a 409, not lost.
export const saveFile = (runId, body) => api(`/runs/${runId}/file`, jbody(body, 'PUT'));
export const deleteFile = (runId, path) => api(`/runs/${runId}/file?path=${encodeURIComponent(path)}`, { method: 'DELETE' });

// putAside deletes files so that they can come back: {deleted: [path],
// failed: [{path, error}], undo: [id]} — each id brings one back
// (bringBack) for fifteen minutes. A backend from before it deletes them
// for good and answers no id: undo is then shorter than deleted.
export async function putAside(runId, paths) {
  const out = { deleted: [], failed: [], undo: [] };
  for (const p of paths) {
    try {
      const r = await api(`/runs/${runId}/file?path=${encodeURIComponent(p)}&undo=1`, { method: 'DELETE' });
      out.deleted.push(p);
      if (r && r.undo) out.undo.push(r.undo);
    } catch (e) { out.failed.push({ path: p, error: e.message || String(e) }); }
  }
  return out;
}
// bringBack puts files that were put aside back where they were; throws the first refusal, the others back.
export async function bringBack(runId, undo) {
  let why = null;
  for (const id of undo) await api(`/runs/${runId}/file/restore`, jbody({ undo: id }, 'POST')).catch((e) => { why = why || e; });
  if (why) throw why;
}

// bytes: a route that answers bytes, as a Blob; a refusal in its own words,
// with e.status. Raw bytes go through xbin.fetch — the kit's api() parses JSON
// — so what asks for them takes this backend's prefix (base).
async function bytes(url, signal) {
  const r = await homeFetch(url, until(signal));
  if (r.ok) return r.blob();
  const e = new Error(`HTTP ${r.status}`);
  e.status = r.status;
  try { e.message = (await r.json()).error || e.message; } catch { /* not JSON */ }
  throw e;
}

// rawFile is a file's bytes (an attachment's preview, a download); v: an
// earlier version still kept, 0 the current one.
export const rawFile = (base, runId, path, v = 0, signal) => bytes(`${base}/runs/${runId}/raw?path=${encodeURIComponent(path)}${v ? `&v=${v}` : ''}`, signal);
// pictureFile is a picture as the backend draws it, as large as it makes one.
export const pictureFile = (base, runId, path, v = 0, signal) => bytes(`${base}/runs/${runId}/thumb?path=${encodeURIComponent(path)}${v ? `&v=${v}` : ''}&w=2048&fmt=auto`, signal);

// zipFiles is several session files as one zip Blob (GET /runs/{id}/zip,
// D207; paths empty: every file of the run).
export const zipFiles = (base, runId, paths) => bytes(base + zipPath(runId, paths));

// deleteFiles deletes several session files, one DELETE each (any backend
// answers those): {deleted: [path], failed: [{path, error}]}.
export async function deleteFiles(runId, paths) {
  const out = { deleted: [], failed: [] };
  for (const p of paths) {
    try { await deleteFile(runId, p); out.deleted.push(p); } catch (e) { out.failed.push({ path: p, error: e.message || String(e) }); }
  }
  return out;
}

// --- the skill library ---------------------------------------------------------------------

// skills: [{name, description, content, owner?, lane?, updated}].
export const skills = async () => (await api('/skills')) || [];
// saveSkill: {name, description, content} — adds or replaces by name.
export const saveSkill = (s) => api('/skills', jbody(s, 'PUT'));
export const deleteSkill = (name) => api(`/skills/${encodeURIComponent(name)}`, { method: 'DELETE' });

// --- attachments ------------------------------------------------------------------

// Attachments waiting to be sent. Each is uploaded into the run's session files
// (PUT /runs/{id}/upload) and then named in the message, so the model finds
// them with its file tools and sees images. `path` is set once an upload
// lands, so a retry after a failed message re-sends rather than re-uploads.
export const MAX_ATTACH = 128 * 1024 * 1024; // the backend's per-file cap

export const fmtBytes = (n) => n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(0)} KB` : `${(n / 1048576).toFixed(1)} MB`;

// A chip a native app uploaded belongs where it was picked (`at`: a run id,
// or 'home' for a new ask's draft) and shows and is sent only there; a
// picked File (the web) has no `at` and goes wherever it is sent.
export class Attachments {
  /** @param on {change()} — a chip changed (added, removed, uploading, failed, done) */
  constructor(on = {}) {
    this.on = on;
    this.items = []; // [{key, file, name, size, type, path?, state?, err?, at?}]; state: '' | up | done | bad
    this.seq = 0;
  }

  // here: the chips at a place (a run id | 'home'); undefined: all of them.
  here(place) { return place === undefined ? this.items : this.items.filter((a) => a.at == null || a.at === place); }

  changed() { this.on.change?.(); }

  // add takes Files (a FileList, a paste, a drop); one over the cap is marked.
  add(list) {
    for (const f of list || []) {
      const a = { key: ++this.seq, file: f, name: f.name || 'pasted', size: f.size, type: f.type };
      if (f.size > MAX_ATTACH) { a.state = 'bad'; a.err = `too large (max ${fmtBytes(MAX_ATTACH)})`; }
      this.items.push(a);
    }
    this.changed();
  }

  // uploaded takes a file a view already put into the run itself (a native
  // app uploads with its own frame token): {name, size, type, path, at?}.
  uploaded(f) {
    this.items.push({ key: ++this.seq, name: f.name, size: f.size, type: f.type, path: f.path, state: 'done', ...(f.at != null ? { at: f.at } : {}) });
    this.changed();
  }

  remove(key) {
    this.items = this.items.filter((a) => a.key !== key);
    this.changed();
  }

  tooBig(place) { return this.here(place).some((a) => a.size > MAX_ATTACH); }

  // clear and unupload are silent: the view repaints when the send settles.
  // clear(place) empties one place (its own chips and the unplaced ones).
  clear(place) { this.items = place === undefined ? [] : this.items.filter((a) => !(a.at == null || a.at === place)); }
  unupload() { this.items.forEach((a) => { delete a.path; if (a.state === 'done') a.state = ''; }); }

  // upload puts every not-yet-uploaded attachment into run `id` (base: this
  // backend's prefix), in order, and returns all their session-file paths.
  // Throws on the first failure with that chip marked; chips already
  // uploaded keep their path.
  async upload(base, id, place) {
    const items = this.here(place);
    for (const a of items) {
      if (a.path) continue;
      a.state = 'up'; a.err = ''; this.changed();
      const r = await homeFetch(`${base}/runs/${id}/upload?name=${encodeURIComponent(a.name)}`, {
        method: 'PUT', headers: { 'Content-Type': a.type || 'application/octet-stream' }, body: a.file,
      });
      const d = await r.json().catch(() => ({}));
      if (!r.ok) {
        a.state = 'bad'; a.err = d.error || `upload failed (${r.status})`; this.changed();
        throw new Error(`${a.name}: ${a.err}`);
      }
      a.path = d.path; a.state = 'done'; this.changed();
    }
    return items.map((a) => a.path);
  }
}
