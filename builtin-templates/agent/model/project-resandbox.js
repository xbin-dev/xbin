// model/project-resandbox.js — Settings → Recreate sandbox for both views
// (API-projects.md §Recreating the sandbox): a new sandbox for a project,
// its settings chosen first — the manager, image, size and egress. The form
// starts from the settings of the sandbox the project has (GET
// /projects/{pid}/status `sandbox` {provider, image, size, egress}: its
// manager's word while it has it, else what the project kept), so a bigger
// size is: open, change the size, Recreate. Its choices and their rules are
// the new-project wizard's (model/sandboxes.js projectSandbox and
// sandboxChoices over GET /sandboxes' managers). What the one Recreate says
// of the old sandbox depends on where it stands: gone (what was never
// pushed went with it), still there (left as it is, not deleted, its
// credentials removed — sent with force: the words said so), or none yet.
// The store (app.projects) keeps the open form, resbx; its methods
// openResandbox, setResandbox, submitResandbox are these. No lit, no DOM.
// (D283)
import { projectSandbox, sandboxChoices, splitRef, EGRESS, sizeChoice } from './sandboxes.js';
import { projectApi } from './project-api.js';

/** resandboxStart(status): the form's first values — the project's sandbox settings as the status says them. */
export function resandboxStart(st) {
  const sb = (st && st.sandbox) || {};
  return { provider: sb.provider || splitRef(sb.ref).provider || '', image: sb.image || '', size: sb.size || '', egress: sb.egress || '' };
}

// where the old sandbox stands: gone, there (or its manager can't say), none
function standing(st) {
  const sb = (st && st.sandbox) || {};
  if (!sb.ref) return 'none';
  return sb.gone ? 'gone' : 'there';
}

/** sandboxSettingsWords(spec, managers): the settings as separate words for a
 * person — [{key, label, text}] (the manager's title, the image's, the size
 * with what it is, the network); unknown ones left out. */
export function sandboxSettingsWords(spec, managers) {
  const s = spec || {};
  const m = (managers || []).find((x) => x.provider === s.provider) || null;
  const img = m && (m.images || []).find((i) => i.id === s.image);
  const size = m && (m.sizes || []).find((z) => z.id === s.size);
  return [
    s.provider && { key: 'provider', label: 'Manager', text: (m && m.title) || s.provider },
    s.image && { key: 'image', label: 'Image', text: (img && img.title) || s.image },
    s.size && { key: 'size', label: 'Size', text: size ? sizeChoice(size) : s.size },
    s.egress && { key: 'egress', label: 'Network', text: EGRESS[s.egress] || s.egress },
  ].filter(Boolean);
}

/**
 * resandboxForm(f, start, list, status, {force}): the form as a view draws it —
 *   sb       the choice resolved (projectSandbox): sb.new is the body's `new`
 *   choices  the pickers' options (sandboxChoices)
 *   changed  the keys that differ from the sandbox's settings (start)
 *   notes    what the form changed by itself (a manager or a setting no longer offered)
 *   standing 'gone' | 'there' | 'none'; force: sent with force (the words said the old one stays)
 *   title, lost (what the Recreate says), label (its button; short: in a toolbar), error ('' when it can go)
 * list is GET /sandboxes as the store keeps it ({managers, loaded}).
 */
export function resandboxForm(f, start, list, st, opts = {}) {
  const managers = (list && list.managers) || [];
  const sb = projectSandbox(f, managers);
  const st0 = start || {};
  const where = standing(st);
  const force = where === 'there' || !!opts.force;
  const name = (st && st.sandbox && (st.sandbox.name || st.sandbox.ref)) || 'the old sandbox';
  const notes = [];
  if (st0.provider && sb.provider && st0.provider !== sb.provider && f.provider === st0.provider) {
    notes.push(`Its manager, ${st0.provider}, isn't available now: another one is picked.`);
  } else if (sb.provider === st0.provider && sb.m) {
    for (const [k, word] of [['image', 'image'], ['size', 'size']]) {
      if (f[k] && f[k] === st0[k] && sb[k] !== f[k]) notes.push(`Its ${word}, ${f[k]}, isn't offered any more: the manager's default is picked.`);
    }
  }
  const now = { provider: sb.provider, image: sb.image, size: sb.size, egress: sb.egress };
  const changed = ['provider', 'image', 'size', 'egress'].filter((k) => (st0[k] || '') && now[k] !== st0[k]);
  const again = 'The repos are cloned again in the new one and open tasks prepared again from their pushed branches.';
  const lost = where === 'gone'
    ? `The project's sandbox is gone at its manager: what was never pushed went with it. ${again}`
    : where === 'there'
      ? `The current sandbox, ${name}, is left as it is — not deleted — and the project's credentials are removed from it. What was never pushed stays only there, not in the new one. ${again}`
      : 'The project has no sandbox: one is made with these settings, then its repos are cloned.';
  let error = '';
  if (list && list.loaded === false) error = 'Reading the sandbox managers…';
  else if (!sb.usable.length) error = managers.length ? 'No sandbox manager is available right now.' : 'No sandbox manager is bound — bind one to this agent\'s sandboxes slot.';
  return {
    sb, choices: sandboxChoices(sb), changed, notes, standing: where, force, lost, error,
    title: where === 'none' ? 'A sandbox for the project' : 'Recreate the sandbox',
    label: where === 'none' ? 'Make the sandbox' : 'Recreate sandbox',
    short: where === 'none' ? 'Create' : 'Recreate',
  };
}

// --- the store's form (app.projects.resbx {pid, f, start, force, busy, err}) ---------------------------

/** openResandbox(pj, pid): the form, from the sandbox's settings as the status says them (read first when it isn't yet). */
export async function openResandbox(pj, pid) {
  if (!pj.statusOf.get(pid)) await pj.status(pid).catch(() => {});
  const start = resandboxStart(pj.statusOf.get(pid));
  pj.resbx = { pid, f: { ...start }, start, force: false, busy: false, err: '' };
  pj.changed();
  return pj.resbx;
}

/** setResandbox(pj, key, value): one setting chosen (provider | image | size | egress). */
export function setResandbox(pj, k, v) {
  const r = pj.resbx;
  if (!r || r.busy) return;
  r.f = { ...r.f, [k]: v };
  r.err = '';
  pj.changed();
}

/**
 * submitResandbox(pj, list): the one Recreate — POST …/sandbox/recreate
 * with the settings chosen (new) and, where the form said the old sandbox
 * stays, force. Its sandbox there after all (the status was older): said,
 * the status read again, and the next Recreate starts over (force). true
 * once accepted (the form closes); a refusal stays in the form (r.err).
 */
export async function submitResandbox(pj, list) {
  const r = pj.resbx;
  if (!r || r.busy) return false;
  const form = resandboxForm(r.f, r.start, list, pj.statusOf.get(r.pid), { force: r.force });
  if (form.error || !form.sb.new) { r.err = form.error || 'No sandbox manager to make a sandbox with.'; pj.changed(); return false; }
  r.busy = true;
  r.err = '';
  pj.changed();
  try {
    await projectApi(pj.app, r.pid).recreateSandbox(form.force, form.sb.new);
    if (pj.resbx === r) pj.resbx = null;
    pj.flash = form.standing === 'none' ? 'The sandbox is being made.' : 'The sandbox is recreated: the new one is being made.';
    await pj.refresh(r.pid).catch(() => {});
    await pj.status(r.pid).catch(() => {});
    pj.changed();
    return true;
  } catch (e) {
    r.busy = false;
    if (e.refusal === 'exists' || e.refusal === 'unavailable') {
      r.force = true;
      r.err = e.refusal === 'exists' ? 'The sandbox is still there after all: Recreate again starts over in a new one and leaves it as it is.'
        : `${e.message.replace(/: send force.*$/, '')}. Recreate again starts over in a new one anyway.`;
      await pj.status(r.pid).catch(() => {});
    } else r.err = e.message;
    pj.changed();
    return false;
  }
}
