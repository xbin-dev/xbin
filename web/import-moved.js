// web/import-moved.js — the words of a repository that moved (D297, as the
// review of 2026-12-07 left it): xbind follows a redirect to look, never to
// install unseen, and a record never keeps an address that redirects
// (docs/protocol/imports.md). Pure, as web/import-model.js is, which
// re-exports all of it and calls it where an item's state.moved, or a
// look-up's movedFrom, changes what people read; hack/import-model.test.mjs
// runs it under node.
//
// The inputs:
//   an item's state.moved — {to, url, since, from, again?}: `to` the
//     canonical spec the repository answers at now (what Follow it there
//     sends), `url` that address, `since` when a check first found it,
//     `again` the old address answers by itself again (the move was never
//     followed: someone else may hold that name now);
//   a look-up's movedFrom — the canonical spec of what was typed, when it
//     redirects and `source` is where the repository is now;
//   POST /imports/moved's refusal 409 `moved` {to} (it answers somewhere
//     else again), and POST /imports' 409 `moved` {commit} (the repository
//     names another commit than the look-up showed).
//
// (dayMonth and exact are import-model.js's, which imports this module in
// turn: neither side uses the other's bindings before a call.)
import { dayMonth, exact } from './import-model.js';

export const MOVED = Object.freeze({
  title: 'The repository moved',
  againTitle: 'Its old address answers again',
  follow: 'Follow it there',
  followTo: (to) => `Follow ${to}`,
  stayWith: (old) => `Stay with ${old}`,
  chip: 'Repository moved',
  admin: 'Moved',
});

// movedOf(item): the item's state.moved, or null (an older xbind has none)
export function movedOf(item) {
  const m = item?.state?.moved;
  return m && typeof m === 'object' && typeof m.to === 'string' && m.to ? m : null;
}

// movedBox(item, {set, now}) → the Source section's box while the item's
// address redirects, or null. set: the viewer may change the tile's import
// settings (can.settings) — the buttons are theirs alone.
export function movedBox(item, { set = false, now = Date.now() } = {}) {
  const m = movedOf(item);
  if (!m) return null;
  const old = String(item?.import?.spec || ''), to = String(m.to);
  if (!m.again) {
    // (the title says it moved: the words start at the address, not with "The repository moved:" again)
    return { kind: 'moved', tone: 'warn', title: MOVED.title,
      parts: [{ mono: old }, ' answers at ', { mono: to },
        ` now. Updates wait until ${set ? 'you follow' : 'a tile manager follows'} it there.`],
      actions: set ? [{ id: 'followMoved', label: MOVED.follow, primary: true, to }] : [] };
  }
  const since = dayMonth(m.since, now);
  return { kind: 'moved', tone: 'warn', title: MOVED.againTitle,
    parts: [{ mono: old }, ' redirected to ', { mono: to }, since ? ` since ${since}` : '',
      ' and now answers by itself again: someone else may hold that name now. Look at the repository before updates resume.'],
    title2: m.since ? exact(m.since) : '',
    actions: set ? [{ id: 'followMoved', label: MOVED.followTo(to), to }, { id: 'stayMoved', label: MOVED.stayWith(old) }] : [] };
}

// movedFromParts(from, to): the dialogs' line under Repository when what
// was typed redirects — "<typed> answers at <where it is> now." ([] when
// nothing moved)
export const movedFromParts = (from, to) => (from ? [{ mono: String(from) }, ' answers at ', { mono: String(to || '') }, ' now.'] : []);

// movedChip(item, version): the status bar chip while the address redirects:
// it waits for a person
export function movedChip(item, version) {
  const m = movedOf(item), spec = item?.import?.spec || '';
  return { icon: 'warning', text: MOVED.chip, version, tone: 'warn',
    title: m?.again ? `${spec} answers by itself again: a tile manager looks at it before updates resume.`
      : `${spec} answers at ${m?.to || 'another address'} now: updates wait until a tile manager follows it there.` };
}

// movedSaid(item): the line after a person's check that found the move
export function movedSaid(item) {
  const m = movedOf(item);
  return m?.again ? `Checked: ${item?.import?.spec || 'the old address'} answers by itself again.` : `Checked: it answers at ${m?.to || 'another address'} now.`;
}

// the lines after Follow it there and Stay with <old> (a note of xbind's —
// a sign-in for the old host dropped — after them), and after either was
// refused because the repository answers somewhere else again (409 moved:
// the item is read again, its box names where)
export const followedLine = (to) => `Updates come from ${to || 'the new address'} now.`;
export const stayedLine = (old) => `Staying with ${old || 'the old address'}: updates resume.`;
export const movedAgainLine = (to) => `It answers at ${to || 'another address'} now: look at it again.`;

// createMovedLine(): the create dialog's line once POST /imports answered
// 409 moved (the repository names another commit than the one shown): the
// dialog looked again by itself, and the person imports once more
export const createMovedLine = () => 'The repository changed since you looked: the card shows what it names now. Import it again to import that.';
