/**
 * agent-result-words.js — a change-set line's outcome in words
 * (/vendor/agent-result-words.js): agent-chrome-words.js's resultOf, split
 * from it for the size budget (D219) and re-exported there, so the
 * elements, the vectors (native/tools/delegation-words.mjs) and the app's
 * port (DelegationWords.swift) read it as part of the chrome's words. Pure:
 * no DOM, no lit, no imports. Said from xbind's own fields only.
 */

const RESULT = {
  applied: { word: 'applied', icon: 'ok', tone: 'ok' }, failed: { word: 'failed', icon: 'error', tone: 'bad' }, skipped: { word: 'skipped', icon: 'minus', tone: '' },
  stale: { word: 'out of date', icon: 'refresh', tone: 'warn', text: 'Someone changed this after the agent proposed it. What you ticked no longer matches, so xbin left it alone.' },
  rejected: { word: 'left out by you', icon: 'minus', tone: '' }, blocked: { word: "couldn't be applied", icon: 'lock', tone: 'warn' },
  asked: { word: 'sent to an admin', icon: 'clock', tone: '' },
  // a plan's line that waits (item.wait): approved, applied by xbin once its tile declares what was approved — or never
  waiting: { word: 'waiting', icon: 'clock', tone: 'warn' }, lapsed: { word: 'lapsed — never applied', icon: 'clock', tone: '' }, cancelled: { word: 'cancelled — never applied', icon: 'minus', tone: '' },
};
/**
 * waitWhat(wait): what a waiting line waits for, from xbind's fields — "apps/dice provides mcp", for a slot wait
 * (wait.on 'slot', D279) "apps/bot declares the slot crm", for a both-ends wait (wait.on 'both', D336) "apps/bot
 * declares the slot crm and apps/crm provides crm". An `on` this page doesn't know reads as a provide wait: what the
 * line waits for, never that it applied.
 */
export function waitWhat(w) {
  if (w && w.on === 'slot') return `${w.component} declares the slot ${w.slot}`;
  if (w && w.on === 'both') return `${w.component} declares the slot ${w.slot} and ${w.tile} provides ${w.service}`;
  return `${w && w.tile} provides ${w && w.service}`;
}
/** waitText(item): where a waiting line stands, from xbind's fields — what it waits for, or why it is held ('' for a line that doesn't wait). */
export function waitText(item) {
  const w = item && item.wait;
  if (!w || item.result !== 'waiting') return '';
  const what = waitWhat(w);
  return w.held ? `Not bound — ${w.held}. xbin applies it once ${what} as you approved it.` : `xbin applies it by itself once ${what}; nothing is bound until then.`;
}
/**
 * builtinText(item): what an applied builtin.update line made (D248), from
 * xbind's out — updated, installed, or filed as a proposal on its tile
 * because it conflicts with the tile's own changes ('' for any other line).
 */
export function builtinText(item) {
  const o = (item && item.kind === 'builtin.update' && item.result === 'applied' && item.out) || null;
  if (!o || typeof o !== 'object') return '';
  const tile = String(o.tile || 'its tile'), files = Number(o.files) || 0, f = `${files} file${files === 1 ? '' : 's'}`;
  switch (o.update) {
    case 'proposed': return `It conflicts with changes made in ${tile}, so xbin filed it there as change proposal #${Number(o.proposal) || 0} instead: nothing in the tile changed. The tile's coding agent applies it in the tile — your agent can start one on xbin's brief — and its changes show in the tile's Agent tab and history.`;
    case 'installed': return `Installed in ${tile}: ${f}.`;
    case 'updated': return `Updated ${tile}: ${f}, keeping its own changes.`;
  }
  return '';
}
const andList = (xs) => (xs.length < 2 ? xs.join('') : `${xs.slice(0, -1).join(', ')} and ${xs[xs.length - 1]}`);
/**
 * importText(item): what an applied imported tile's line made (D291), from
 * xbind's out — tile.import {path, pendingGrants?}: the new tile, and what
 * its code asks for that waits for an approval; import.update {tile,
 * deploy, version, held?}: the version installing, or the roll back that
 * holds updates there; import.settings {tile}; import.attach {tile, deploy}:
 * the repository's version deploying to main; import.detach {tile}. '' for
 * any other line.
 */
export function importText(item) {
  const o = (item && item.result === 'applied' && item.out) || null;
  if (!o || typeof o !== 'object') return '';
  const dep = Number(o.deploy) > 0 ? ` (deploy ${Number(o.deploy)})` : '';
  switch (item.kind) {
    case 'tile.import': {
      if (!o.path) return '';
      const gs = (Array.isArray(o.pendingGrants) ? o.pendingGrants : []).filter((g) => g && g.target).map((g) => (g.role ? `${g.target} as ${g.role}` : String(g.target)));
      const waits = gs.length ? ` What its code asks for waits for ${gs.length === 1 ? 'an approval' : `${gs.length} approvals`}: ${andList(gs)}.` : '';
      return `Imported as ${o.path}.${waits}`;
    }
    case 'import.update':
      if (!o.tile || !o.version) return '';
      return o.held ? `Rolling ${o.tile} back to ${o.version}${dep}; updates are held there.` : `Installing ${o.version} in ${o.tile}${dep}: main moves to it once it is healthy.`;
    case 'import.settings':
      return o.tile ? `Changed how ${o.tile} is updated.` : '';
    case 'import.attach':
      if (!o.tile) return '';
      return dep ? `${o.tile} follows the repository now: its version is deploying to main${dep}, and ${o.tile} stays as it was if that deploy doesn't go through.` : `${o.tile} follows the repository now.`;
    case 'import.detach':
      return o.tile ? `${o.tile} stopped following its repository: it keeps running the version it ran.` : '';
  }
  return '';
}
/** resultOf(item): an item's result as {word, icon, tone, text} ("xbin said: …" for a failure). */
export function resultOf(item) {
  const r = RESULT[item.result] || (item.needsAdmin && !item.result ? { word: 'needs an admin', icon: 'lock', tone: '' } : { word: item.result || '', icon: '', tone: '' });
  const text = item.result === 'failed' ? `xbin said: “${item.error || 'it failed'}”` : item.result === 'blocked' ? String(item.blocked || item.error || '')
    : item.result === 'waiting' ? waitText(item) : ['lapsed', 'cancelled'].includes(item.result) ? String(item.error || '') : builtinText(item) || importText(item) || r.text || '';
  return { ...r, text };
}
