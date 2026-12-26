// model/edit.js — the operators' forms as a phone fills them: figures with
// steppers in GiB (the config keeps MiB), an id made from a title, whether a
// draft differs from what is kept, what a quota says in words. The native
// view's (native/images.js, native/settings.js); model/ops.js applies them.
// Pure functions: no lit, no DOM, no calls.
import * as O from './ops.js';

const isObject = (v) => v && typeof v === 'object' && !Array.isArray(v);
// same: two drafts hold the same (arrays by content, a missing field as '').
export function same(a, b) {
  if (Array.isArray(a) || Array.isArray(b)) return JSON.stringify(a || []) === JSON.stringify(b || []);
  if (isObject(a) || isObject(b)) return [...new Set([...Object.keys(a || {}), ...Object.keys(b || {})])].every((k) => same((a || {})[k], (b || {})[k]));
  return String(a ?? '') === String(b ?? '');
}
export const dirty = (draft, first) => !same(draft, first);

// slug: a title as an id (letters, digits, "-"; at most 32), one no other has.
export function slug(title, taken = []) {
  const base = String(title || '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 28).replace(/-+$/, '') || 'new';
  for (let i = 1; ; i++) { const id = i === 1 ? base : `${base}-${i}`; if (!taken.includes(id)) return id; }
}

// --- sizes --------------------------------------------------------------------

export const sizeDraft = (s = null) => (s ? { was: s.id, title: s.title || s.id, mem: s.memMiB / 1024, vcpus: s.vcpus, disk: s.diskGiB, default: !!s.default }
  : { was: '', title: '', mem: 2, vcpus: 2, disk: 20, default: false });

// saveSize: config.sizes with the draft in it (remove: without it), or the error.
export function saveSize(sizes, d, remove = false) {
  const list = sizes || [];
  if (remove) return O.applySizes(list.filter((s) => s.id !== d.was));
  if (!String(d.title).trim()) return { error: 'A size needs a name' };
  const s = { id: d.was || slug(d.title, list.map((x) => x.id)), title: String(d.title).trim(), memMiB: Math.round(d.mem * 1024), vcpus: d.vcpus, diskGiB: d.disk, default: !!d.default };
  let next = d.was ? list.map((x) => (x.id === d.was ? s : x)) : [...list, s];
  if (s.default) next = next.map((x) => (x === s ? x : { ...x, default: false }));
  return O.applySizes(next);
}

// sizeBounds: what a stepper may reach: the substrate's caps for one sandbox.
export function sizeBounds(limits) {
  const p = (limits && limits.perSandbox) || {};
  return { mem: p.maxMemMiB ? p.maxMemMiB / 1024 : 256, vcpus: p.maxVCPUs || 128, disk: p.maxDiskGiB || 4096 };
}

// --- quotas -------------------------------------------------------------------

export const quotaDraft = (row, fresh = false) => ({ kind: row.kind, key: row.key, fresh, sandboxes: row.values.sandboxes, running: row.values.running,
  mem: row.values.memMiB / 1024, vcpus: row.values.vcpus, disk: row.values.diskGiB });
export const quotaValues = (d) => ({ sandboxes: d.sandboxes, running: d.running, memMiB: Math.round((d.mem || 0) * 1024), vcpus: d.vcpus, diskGiB: d.disk });

// quotaWords: a quota's limits in words ("20 sandboxes, 8 running"), or that it has none.
export function quotaWords(v) {
  const w = [v.sandboxes && `${v.sandboxes} ${v.sandboxes === 1 ? 'sandbox' : 'sandboxes'}`, v.running && `${v.running} running`, v.memMiB && `${+(v.memMiB / 1024).toFixed(1)} GiB memory`,
    v.vcpus && `${v.vcpus} ${v.vcpus === 1 ? 'core' : 'cores'}`, v.diskGiB && `${v.diskGiB} GiB disk`].filter(Boolean);
  return w.join(', ') || 'No limit';
}
export const quotaTitle = (row) => (row.key || (row.kind === 'consumer' ? 'Every tile' : 'Every person'));

// saveQuota: config.quotas with the draft in it (remove: the default again), or the error.
export function saveQuota(quotas, d, remove = false) {
  const key = String(d.key || '').trim();
  if (d.fresh && !key) return { error: d.kind === 'person' ? 'Whose quota?' : 'Which tile\'s quota?' };
  return { quotas: O.setQuota(quotas, d.kind, key, remove ? null : quotaValues(d)) };
}

// --- images -------------------------------------------------------------------

export const imageDraft = (im = null) => ({ ...O.imageForm(im || {}), tools: (im && im.tools) || [], tool: '' });
export function saveImage(images, d) {
  if (!String(d.title).trim()) return { error: 'An image needs a name' };
  return O.applyImage(images || [], { ...d, id: d.was || slug(d.title, (images || []).map((x) => x.id)), tools: d.tools.join(',') });
}
export function makeDefault(images, id) { return images.map((im) => ({ ...im, default: im.id === id })); }

// buildWord: an image's build in a few words: said on its row, and its tone.
export function buildWord(im) {
  const b = im.built;
  if (!im.setup) return { text: 'The base, ready', tone: 'ok', live: '' };
  if (!b) return { text: 'Built when first used', tone: 'muted', live: '' };
  if (b.state === 'building') return { text: b.previous ? 'Building again' : 'Building', tone: 'muted', live: 'work' };
  if (b.state === 'ready') return { text: 'Built', tone: 'ok', live: '' };
  return { text: b.previous ? 'The last build failed; the one before is used' : 'The build failed', tone: b.previous ? 'warn' : 'danger', live: '' };
}

// --- the rest -----------------------------------------------------------------

// IDLE: when an idle sandbox stops; 0 is the substrate's own.
export const IDLE = [[0, 'As the host does'], [15, '15 minutes'], [30, '30 minutes'], [60, '1 hour'], [120, '2 hours'], [240, '4 hours'], [480, '8 hours'], [1440, '1 day']];
export function idleOptions(now) {
  const rows = IDLE.some(([v]) => v === now) ? IDLE : [...IDLE, [now, `${now} minutes`]].sort((a, b) => a[0] - b[0]);
  return rows.map(([value, label]) => ({ value, label }));
}
export const layoutDraft = (cfg) => ({ ...cfg.layout, uid: String(cfg.layout.uid), gid: String(cfg.layout.gid) });
export const layoutOf = (d) => ({ workdir: d.workdir, home: d.home, user: d.user, uid: Number(d.uid), gid: Number(d.gid), shell: d.shell });
export function layoutError(d) {
  if (![d.workdir, d.home, d.shell].every((p) => String(p || '').startsWith('/'))) return 'Directories and the shell are absolute paths';
  if (![d.uid, d.gid].every((n) => /^\d+$/.test(String(n)))) return 'The ids are numbers';
  return String(d.user || '').trim() ? '' : 'The user needs a name';
}
