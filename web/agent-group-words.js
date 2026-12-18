/**
 * agent-group-words.js — several of the workspace agent's requests that
 * wait at once as ONE approval in xbin's chrome (/vendor/agent-group-words.js;
 * drawn by bx-agent-group.js in the dock's foot and on /xbin/agent). Pure:
 * node tests and a native port load it.
 *
 * The rules are the chat kit's (/vendor/chat/permgroup.js groupState: what
 * is armed and when, a late arrival, the ticks), fed lines read from xbind's
 * requests (GET /delegate/requests), never from the agent's page. Where the
 * workspace agent's sheet asks more than a coding agent's card, so does the
 * group:
 *   - only a tile call goes in (kind call, pending, on a tile): a tile
 *     agent's start, a message, a new tile, a web page, an MCP tool's call
 *     and an end of sessions keep their own sheet (their picks, their
 *     text read whole, their once-only), and so does a body nobody can read
 *     (its own "unseen"); a call asked in a conversation that read the web
 *     goes in under the sheet's READ_WEB banner, its line marked, and a
 *     standing choice that covers it is sent through it (xbind sweeps such
 *     a request only for a decision made where that banner showed);
 *   - a call whose body is more than a line is HELD — unticked, its tick
 *     off — until its line is opened and the whole body is on screen:
 *     xbind allows a text only once all of it was shown (seen.textLen);
 *   - a call whose words hold a hidden character starts unticked, warned;
 *   - the standing choices are the sheet's: "Always, this exact action" for
 *     two or more lines that are the same call, and "Always, every change to
 *     <tile>" for two or more lines of a tile — the wider one through the
 *     sheet's own second step. Each is sent as the approval of the first
 *     line it covers that was read; xbind's standing approval then allows
 *     the rest it covers (docs/protocol/delegation.md §Standing approvals).
 */
import { tile as tileOf, reveal, approveBody, CHOICES } from './agent-chrome-words.js';
import { boundText, sheetBody } from './agent-start-words.js';
import { groupState, ARM_MS } from './chat/permgroup.js';

/** INLINE_MAX: a body this short, on one line, is shown whole on the line itself. */
export const INLINE_MAX = 120;

/** groupable(req): a request one plain Allow decides as its sheet would — a pending tile call whose body is text, that reads no web page. */
export function groupable(req) {
  const p = (req && req.preview) || {};
  return !!req && req.state === 'pending' && req.kind === 'call' && !!req.tile && !req.bodyBinary && !(p.body && p.body.binary);
}

/** readsWeb(req): asked in a conversation that read the web or an outside server — the group shows the sheet's READ_WEB banner, the line its mark. */
export const readsWeb = (req) => !!(req && req.preview && req.preview.readWeb);

/** callKey(req): the call a standing "this exact action" is for — its method on its path, of its tile. */
const callKey = (req) => `${req.tile}|${req.method} ${String(req.target || '').split('?')[0]}`;

/**
 * lineOf(req, opened): a request as a line of the group — the block
 * permgroup.js reads, carrying the request (`req`), its tile, whether its
 * body shows on the line itself (`inline`) and why it is held ('' none).
 */
export function lineOf(req, opened = false) {
  const t = tileOf(req), text = boundText(req);
  const inline = text.length <= INLINE_MAX && !text.includes('\n');
  const hidden = reveal(`${req.summary || ''}\n${text}`).hidden;
  return {
    kind: 'perm', k: req.id, pid: req.id, req, tile: t, inline, text,
    tool: { kind: 'other', title: `${req.method} ${req.target}` },
    // "Always, this exact action": a rule two lines share is the same call
    options: [{ optionId: 'once', kind: 'allow_once' }, { optionId: 'call', name: 'Always, this exact action', kind: 'allow_always' }],
    rule: { kind: 'call', title: callKey(req) },
    defaultToNo: !!hidden, description: hidden ? 'Its words hold hidden characters: open it and read them before you allow it.' : '',
    hold: inline || opened ? '' : 'open it to read what it sends',
  };
}

/** groupOf(requests): the requests one approval holds, oldest first — two or more groupable ones, else none. */
export function groupOf(requests) {
  const g = (requests || []).filter(groupable);
  return g.length > 1 ? g : [];
}

/**
 * groupView(requests, st, now): the group as drawn — permgroup.js
 * groupState over the lines (st.open: the lines opened), and the tile
 * choices: one per tile with two or more lines, via the first read line,
 * armed as the other standing choices are (st.standing under 'tile:…').
 */
export function groupView(requests, st, now) {
  st.open ||= {};
  const lines = groupOf(requests).map((r) => lineOf(r, !!st.open[r.id]));
  const s = groupState(lines, st, now);
  // a standing choice that covers a line which read the web goes through such a line (read, not held): xbind sweeps
  // those only for a decision made where the banner showed (docs/protocol/delegation.md §Standing approvals) —
  // none read yet, the choice waits to be offered
  const viaOf = (rs) => (rs.some((r) => readsWeb(r.b.req)) ? rs.find((r) => readsWeb(r.b.req) && !r.held) : rs.find((r) => !r.held));
  s.standing = s.standing.flatMap((a) => {
    const via = viaOf(s.rows.filter((r) => a.pids.includes(r.pid)));
    return via ? [{ ...a, via: { ...a.via, pid: via.pid } }] : [];
  });
  const byTile = new Map();
  for (const r of s.rows) {
    const k = r.b.req.tile;
    if (!byTile.has(k)) byTile.set(k, []);
    byTile.get(k).push(r);
  }
  const tiles = [];
  for (const [k, rs] of byTile) {
    const via = viaOf(rs);
    if (rs.length < 2 || !via) continue;
    const key = `tile:${k}`, ids = rs.map((r) => r.pid).join(',');
    if (!st.standing[key] || st.standing[key].pids !== ids) st.standing[key] = { pids: ids, at: now };
    const from = Math.max(st.standing[key].at, st.settledAt || 0) + ARM_MS;
    if (from > now && (s.armsAt == null || from < s.armsAt)) s.armsAt = from;
    tiles.push({ key, tile: k, name: via.b.tile.name || k, ids: rs.map((r) => r.pid), count: rs.length, via: via.pid, armed: now >= from && rs.every((r) => r.armed) });
  }
  return { ...s, lines, tiles, readWeb: lines.some((l) => readsWeb(l.req)) };
}

/** onceBody(req): what the group's Allow sends for a line — the sheet's own once, with all of its text seen (a line is allowed only so). */
export const onceBody = (req) => sheetBody(req, null, boundText(req), approveBody(req, 'once'));

/** standingBody(req, scope, duration): a standing choice, sent as the sheet sends it for that line — scope 'call' or 'tile'. */
export const standingBody = (req, scope, duration = '') => sheetBody(req, null, boundText(req), approveBody(req, scope, duration || CHOICES.duration[scope]));

/** GROUP: the group's words. */
export const GROUP = Object.freeze({
  heading: (n, tiles) => `Your agent asks for ${n} changes${tiles > 1 ? ` in ${tiles} tiles` : ''}`,
  allow: (n) => (n ? `Allow ${n}` : 'Tick one to allow'),
  deny: (n, all) => (all || !n ? 'Deny all' : `Deny ${n}`),
  unticked: (n) => `${n === 1 ? 'One request' : `${n} requests`} not ticked ${n === 1 ? 'stays' : 'stay'} waiting: ${n === 1 ? 'it is' : 'they are'} not allowed or denied.`,
  held: 'Open it to read what it sends — then it can be allowed',
  call: (n) => `Always, this exact action (${n})`,
  tile: (name, n) => `Always, every change to ${name} (${n})`,
  late: 'new',
  lateTitle: 'arrived after this approval was shown',
});
