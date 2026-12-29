/**
 * home-several.js — which home a session on several tiles has, in words
 * (D255, D441; docs/agent-signins.md): the person's real one where each of its
 * tiles is theirs alone or one they trust, else the first tile's fresh one. So
 * it is some of the tiles that keep the real home out, and both the question
 * at a start and the home chip of a session list those, and trust them all
 * with one answer.
 *
 * Pure: no DOM, no lit, no fetch (hack/home-several.test.mjs).
 */
import { isFresh, homeSetWords, HOME_DOCS } from './agent-signins.js';
import { shortNames } from './several.js';

/** keepOut(homes, names) → the question of each tile that keeps the person's home out (GET /agent/signins/home's `trust`), by its short name (`at`). homes: the tiles' answers; names: several.js shortNames of them. */
export function keepOut(homes, names) {
  return (homes || []).filter((h) => isFresh(h) && h.trust).map((h) => ({ ...h.trust, at: names.get(h.trust.tile) }));
}

/** homeSetTip(home): the chip's tip and its name for a screen reader, of a session on several tiles ({} where homeWords' own do: all of them the person's). */
export function homeSetTip(home) {
  if (!isFresh(home)) return !home?.trusted ? {} : { long: 'Your home on these tiles: yours', tip: 'You trust these tiles: this session has your real home and your saved sign-in.' };
  return { long: 'Your home on these tiles: fresh',
    tip: `Nothing from your home is visible to these tiles; what you set up here stays here.${home.confined ? ' Sessions on them are confined like a member\'s until you trust them.' : ''}` };
}

/**
 * homeSetAboutWords(homes, was, tiles) → the chip's dialog for a session on
 * its fresh home (homeAboutWords' fields, for <bx-home-choice>'s about view):
 * homes are its tiles' homes now, in their order, `was` its own, fixed at its
 * start. Also `ask`: the questions its trust answers, `basis` what the button
 * is armed for, `row` the fresh home it runs on (forget), and `trusted`: what
 * to say once they are trusted.
 */
export function homeSetAboutWords(homes, was, tiles) {
  const h = was || {}, names = shortNames(tiles), ask = keepOut(homes, names), n = ask.length, all = tiles.length, w = homeSetWords(ask, true), row = homes[0]?.fresh || null;
  const out = {
    ask, basis: ask.map((q) => q.basis || '').join(' '), row,
    title: `Your home on these tiles: ${n ? 'fresh' : 'yours'}`,
    intro: '', facts: [{ key: 'tiles', label: 'Tiles', chips: [...names.values()] }],
    lines: ['This session keeps the fresh home; new ones have your real home'],
    trust: null, forbidden: '', toFresh: null, trusted: '',
    forget: row ? `Forget the home on ${names.get(tiles[0])}` : '', docs: h.docs || HOME_DOCS,
  };
  if (!n) return out;
  return { ...out,
    intro: `Others can change ${n === all ? `all ${all} tiles` : `${n} of the ${all} tiles`}`, facts: w.facts,
    lines: ['Fresh: nothing from your home is visible here',
      ...(h.kept ? ['It started on a fresh home and stays on it'] : []),
      ...(h.confined ? ["Until you trust these tiles, sessions on them are confined like a member's: the workspace read-only, no mounts, not the host's network."] : []),
      ...(h.netInstead ? [`It runs on "${h.netInstead}", not the host's network`] : [])],
    trust: w.trust.label ? { label: w.trust.label, risk: w.trust.risk, then: 'For new sessions; this one stays on its fresh home' } : null,
    forbidden: w.forbidden,
    trusted: `Trusted. New sessions on these ${all} tiles have your real home; open ones keep theirs`,
  };
}
