/**
 * agent-danger-words.js — the words and rules of a plan's lines that
 * disable or delete a tile (/vendor/agent-danger-words.js; D353;
 * docs/protocol/delegation.md §Lines that disable or delete a tile). Pure
 * functions over xbind's answer, beside agent-plan-words.js: the chrome's
 * review (bx-agent-changes.js, agent-danger.js) draws from these, and the
 * app's port (DelegationDangerWords.swift) is held to them by the vectors
 * native/tools/delegation-words.mjs --danger-words generates.
 *
 * Such a line is never preticked and never covered by Apply: it is chosen
 * only by its own confirmation — the tile's path typed (a delete), an
 * explicit tick that names the tile (a disable) — and the approve carries
 * that path for each (dangerBody), which xbind checks. Everything said of
 * what it does is xbind's (the line's effects); the agent's reason is the
 * agent's, labelled so. Nothing here imports another module: the plan's
 * words import these.
 */

/** DANGER_KINDS: the kinds of a line that disables or deletes a tile. */
export const DANGER_KINDS = Object.freeze(['tile.disable', 'tile.delete']);

/** isDanger(item): the line disables or deletes a tile. */
export const isDanger = (item) => !!item && DANGER_KINDS.includes(item.kind);

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/** dangerTile(item): the tile the line names — its argument, as xbind keeps it ('' none). */
export function dangerTile(item) {
  const t = item && item.args && typeof item.args.tile === 'string' ? item.args.tile : '';
  return t.trim().replace(/^\/+|\/+$/g, '');
}

/**
 * dangerOf(cs): the set's lines that disable or delete a tile and are not
 * decided yet, a delete first — what the frame of the review stands for.
 * None on a request from another person (xbind never makes one) or a set
 * no longer waiting.
 */
export function dangerOf(cs) {
  if (!cs || cs.from || cs.state !== 'proposed') return [];
  const out = ((cs.items) || []).filter((it) => isDanger(it) && !it.result);
  return [...out.filter((it) => it.kind === 'tile.delete'), ...out.filter((it) => it.kind !== 'tile.delete')];
}

/** dangerConfirmed(item, given): what the person gave for line `item` — typed, or ticked — is its tile's path, exactly. */
export function dangerConfirmed(item, given) {
  const tile = dangerTile(item);
  return isDanger(item) && !item.blocked && tile !== '' && given === tile;
}

/**
 * dangerChosen(cs, ticks, given): the lines an approve names — the ticked
 * lines that aren't danger lines, and each danger line its person
 * confirmed (given: {n: what they typed or ticked}), in order.
 */
export function dangerChosen(cs, ticks, given = {}) {
  const items = (cs && cs.items) || [];
  const plain = (ticks || []).filter((n) => !isDanger(items[n - 1]));
  const danger = dangerOf(cs).filter((it) => dangerConfirmed(it, given[it.n])).map((it) => it.n);
  return [...new Set([...plain, ...danger])].sort((a, b) => a - b);
}

/** dangerBody(cs, given): the approve's confirm — {"<n>": "<tile>"} of each danger line its person confirmed ({} none). */
export function dangerBody(cs, given = {}) {
  return Object.fromEntries(dangerOf(cs).filter((it) => dangerConfirmed(it, given[it.n])).map((it) => [String(it.n), dangerTile(it)]));
}

/** dangerArmed(cs, given): the red button may be pressed — a danger line is confirmed, and no path typed is half-right (a typo never goes ahead without its line). */
export function dangerArmed(cs, given = {}) {
  const lines = dangerOf(cs);
  const typedWrong = lines.some((it) => it.kind === 'tile.delete' && typeof given[it.n] === 'string' && given[it.n] !== '' && !dangerConfirmed(it, given[it.n]));
  return !typedWrong && lines.some((it) => dangerConfirmed(it, given[it.n]));
}

const VERB = { 'tile.delete': 'delete', 'tile.disable': 'disable' };

/**
 * DANGER: the review's words. heading(cs) — the plain headline ("The
 * workspace agent wants to DELETE the tile apps/x"); band — the word the
 * hazard bands repeat; type(item) / tick(item) — the confirmation of a
 * delete (typed) and a disable (ticked); button(cs, given, others) — the red
 * button, by what is confirmed; others(n) — the quiet Apply of the other
 * ticked lines, which never takes a danger line; decline — the default.
 */
export const DANGER = Object.freeze({
  band: 'DANGER',
  facts: 'What xbin says this does',
  reason: 'The agent’s reason — not checked by xbin',
  decline: 'Decline',
  enter: 'Enter declines. Nothing is deleted or switched off until you confirm the line and press its red button.',
  heading(cs) {
    const lines = dangerOf(cs);
    if (!lines.length) return '';
    const first = lines[0], more = lines.length - 1;
    return `The workspace agent wants to ${VERB[first.kind].toUpperCase()} the tile ${dangerTile(first) || '(unnamed)'}${more ? ` — and ${plural(more, 'more tile')}` : ''}`;
  },
  verb: (item) => (VERB[item && item.kind] || '').toUpperCase(),
  type: (item) => `Type ${dangerTile(item)} to delete it`,
  tick: (item) => `Yes, disable ${dangerTile(item)}`,
  stays: (item) => (item && item.kind === 'tile.delete'
    ? 'It is held for 7 days after you delete it: until then its managers restore it from Deleted tiles (/xbin/deleted), a workspace admin also from the admin console, or with bx tile restore.'
    : 'Nothing is deleted or unbound: a workspace admin turns it back on in the admin console.'),
  button(cs, given = {}, others = 0) {
    const done = dangerOf(cs).filter((it) => dangerConfirmed(it, given[it.n]));
    const pick = done.length ? done : dangerOf(cs).slice(0, 1);
    if (!pick.length) return '';
    const list = (ts) => (ts.length > 2 ? `${ts[0]}, ${ts[1]} and ${plural(ts.length - 2, 'more')}` : ts.join(' and '));
    const del = pick.filter((it) => it.kind === 'tile.delete').map(dangerTile), off = pick.filter((it) => it.kind !== 'tile.delete').map(dangerTile);
    const head = [del.length ? `Delete ${list(del)}` : '', off.length ? `${del.length ? 'disable' : 'Disable'} ${list(off)}` : ''].filter(Boolean).join(' and ');
    return others ? `${head}, and apply ${plural(others, 'other change')}` : head;
  },
  others: (n) => `Apply ${plural(n, 'other change')} — not this`,
  stale: 'What this line does changed since your agent proposed it: xbin shows it as it is now. Read it again, and confirm it again.',
  need: (cs) => {
    const lines = dangerOf(cs);
    return lines.length ? `Your agent wants to ${VERB[lines[0].kind]} the tile ${dangerTile(lines[0])}${lines.length > 1 ? ` (and ${plural(lines.length - 1, 'more tile')})` : ''}` : '';
  },
});

/**
 * dangerText(item): an applied delete's outcome in words — where it is held
 * and how it comes back ('' for another line, or one not applied).
 */
export function dangerText(item) {
  if (!item || item.result !== 'applied' || !isDanger(item)) return '';
  if (item.kind === 'tile.disable') return 'Switched off: a workspace admin turns it back on in the admin console.';
  const o = item.out || {};
  const at = typeof o.wipesAt === 'string' && !Number.isNaN(Date.parse(o.wipesAt)) ? new Date(o.wipesAt) : null;
  const when = at ? `until ${at.toISOString().slice(0, 16).replace('T', ' ')} UTC` : 'for 7 days';
  // (a place every reader can open: the deleted tiles page; the console is an admin's alone — nx-fix-b B2)
  return `Deleted. It is held ${when}; until then its managers restore it from Deleted tiles (/xbin/deleted), a workspace admin also from the admin console, or with bx tile restore${o.id ? ` ${o.id}` : ''}.`;
}
