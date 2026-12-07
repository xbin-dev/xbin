// web/deploy-import.js — the Deployments panel of an imported tile (D290):
// what web/bx-deploy.js draws differently once the tile's code comes from a
// git repository. Nobody puts other code on an imported tile's primary
// (docs/protocol/imports.md: deploy, promote, roll back by the deployments
// route, reload now, live reload onto it, reassigning or protecting it are
// refused with `imported`), so the panel leaves those controls out rather
// than offering what xbind refuses; the primary's row says it runs the
// import; with no editable deployment the list ends with the one way to get
// one. Pure functions over the panel's view models (web/deploy-panel.js)
// and the deployments state: hack/deploy-import.test.mjs runs them under
// node. For a tile that isn't imported every function hands back what it
// was given, untouched.

export const WORDS = Object.freeze({
  runsImport: 'runs the import',
});

const P = (s) => s?.primary || 'main';
const onto = (id, p) => id.endsWith(`/${p}`);

// editables(state): the non-primary deployments that follow the work tree —
// an imported tile's editable deployments
export const editables = (s) => (s?.deployments || []).filter((d) => !d.primary && (d.liveReload || !d.checkpoint?.id));

// rows(rows, imported): the primary's row runs the import, with the import's glyph
export function rows(list, imported) {
  if (!imported) return list;
  return list.map((r) => (r.primary ? { ...r, code: WORDS.runsImport, icon: 'download' } : r));
}

// header(h, state, imported): the header without anything that would move
// code onto the primary; its sentence only while live reload reaches an
// editable deployment (the Source section says what the primary runs)
export function header(h, s, imported) {
  if (!imported || !h) return h;
  const p = P(s), last = s?.lastLiveReload || s?.liveReload || p, attached = s?.liveReload && s.liveReload !== p;
  const keep = (a) => {
    if (onto(a.id, p)) return null;
    if (a.items) {
      const items = a.items.filter((x) => !onto(x.id, p));
      return items.length ? { ...a, items } : null;
    }
    if (a.id === 'pause') return attached ? a : null;
    if (a.id === 'resume' || a.id === 'reloadNow' || a.id === 'undo') return last !== p ? a : null;
    return a;
  };
  return {
    ...h,
    text: attached ? h.text : '',
    actions: (h.actions || []).map(keep).filter(Boolean),
    offers: (h.offers || []).filter((o) => !onto(o.id, p)),
  };
}

// actions(acts, state, name, imported): a deployment's actions (name '': the
// tile-wide page's) without promote onto the primary, deploy or a branch on
// it, reassigning or protecting it
export function actions(acts, s, name, imported) {
  if (!imported) return acts;
  const p = P(s);
  if (!name) return acts.filter((a) => !['reassign', 'protect', 'unprotect'].includes(a.id));
  if (name === p) return acts.filter((a) => !['deploy', 'promote', 'branch', 'clearBranch', 'remove'].includes(a.id));
  return acts.filter((a) => !(a.id === 'promote' && (a.to || p) === p));
}

// logRows(rows, state, name, imported): the primary's deploy log, without
// Roll back (an import rolls back from its Source section, and holds there)
export function logRows(list, s, name, imported) {
  if (!imported || name !== P(s)) return list;
  return list.map((r) => (r.rollback ? { ...r, rollback: null } : r));
}

// IMPORT_OP: the panel's review of a version the import fetched (What
// changes, Review and update): its confirm is the import's update, never a deploy
export const IMPORT_OP = 'import';

// ---- a tile that isn't imported: Follow a git repository… (D292) ----

export const FOLLOW_LABEL = 'Follow a git repository…';
export const FOLLOW_TEXT = 'make main run a git repository\'s code, a folder of one, and update with it.';

// follows(state, imported): whether this viewer is offered Follow a git
// repository… — a tile manager in their own session, on a tile that
// doesn't follow one (xbind refuses the rest with its own sentence)
export const follows = (s, imported) => !imported && !s?.import && !!s?.caller?.manager && !!s.caller.humanSession && !s.caller.readOnly;

// tileWide(acts, state, imported): the tile-wide page's actions, and
// Follow a git repository… for a tile manager
export const tileWide = (acts, s, imported) => (follows(s, imported)
  ? [...acts, { id: 'followRepo', label: FOLLOW_LABEL, enabled: true, why: '', title: `Make ${s.primary || 'main'} run a git repository's code, and update with it.` }] : acts);

// zero(entries, state, imported): the zero state's entries, and the same
export const zero = (list, s, imported) => (follows(s, imported) ? [...list, { id: 'followRepo', lead: FOLLOW_LABEL, text: FOLLOW_TEXT, enabled: true }] : list);

// standing(state, name, imported, workTree): the facts of how the work tree
// an editable deployment runs stands to the import (import-model.js's
// workTreeView), for that deployment's row and page; null for any other
export function standing(s, name, imported, view) {
  if (!imported || !view || !name || !editables(s).some((d) => d.name === name)) return null;
  return view;
}
