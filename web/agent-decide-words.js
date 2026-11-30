/**
 * agent-decide-words.js — two ways of deciding what waits that the owner
 * asked for after a real task (/vendor/agent-decide-words.js, D269). Pure:
 * no DOM, no lit — the sheet (bx-agent-approve.js), the list
 * (bx-agent-panels.js) and a plan's review (bx-agent-changes.js) draw what
 * these return; node tests hold them (hack/agent-decide-words.test.mjs).
 *
 *   - Deny with words: "Ask for changes…" beside Deny opens one small field,
 *     "What should change?", and **Deny and tell my agent** (quiet, like
 *     Deny) sends the denial with the person's words — xbind keeps them
 *     with the decision and the agent hears them as its person's. Enter in
 *     the field never decides anything.
 *   - Group decisions: in Waiting for you every row that decides has a
 *     select box; with two or more selected a bar offers **Allow selected
 *     (n)** — only where every one selected offers its own Allow, and each
 *     is decided exactly as its row's Allow would — and **Deny selected
 *     (n)**. xbind sees n ordinary decisions, one at a time; what it
 *     refuses as changed is said by name and the rest are decided.
 *
 * A fact is never joined to another with "·": lists of parts, each drawn
 * as an element of its own.
 */

/** NOTE_MAX: the most a note may be, in UTF-8 bytes — xbind's bound (internal/server delegatenote.go). */
export const NOTE_MAX = 2000;

/** NOTE: the words of "Deny and tell my agent", on the sheet, a row and a plan's review. */
export const NOTE = Object.freeze({
  ask: 'Ask for changes…',
  label: 'What should change?',
  hint: 'Your agent gets these words with the denial, as yours, and nothing is allowed. It can ask again with the change.',
  deny: 'Deny and tell my agent',
  reject: 'Reject and tell my agent',
  long: (n) => `${n.toLocaleString('en-US')} of ${NOTE_MAX.toLocaleString('en-US')} bytes: make it shorter to send it`,
});

const bytes = (s) => new TextEncoder().encode(String(s ?? '')).length;
// eslint-disable-next-line no-control-regex
const CONTROL = /[\u0000-\u0008\u000B-\u001F\u007F-\u009F]/;

/**
 * noteOf(text): the note a denial sends — {note} — or null where it can't
 * go: nothing but blanks, more than NOTE_MAX bytes, or a control character
 * (but a line break or a tab) xbind refuses. too: its byte count when it is
 * too long, for the field to say (0 otherwise).
 */
export function noteOf(text) {
  const n = String(text ?? '').trim();
  const size = bytes(n);
  if (!n || size > NOTE_MAX || CONTROL.test(n)) return { body: null, too: size > NOTE_MAX ? size : 0 };
  return { body: { note: n }, too: 0 };
}

// ---- group decisions --------------------------------------------------------------------------------

/** GROUP: the words of a selection and its bar. */
export const GROUP = Object.freeze({
  select: 'Select',
  selectAll: (n) => `Select all that can be allowed (${n})`,
  from: (n) => `${n} from one conversation`,
  selectThese: 'Select these',
  allow: (n) => `Allow selected (${n})`,
  deny: (n) => `Deny selected (${n})`,
  clear: 'Clear selection',
  // why Allow selected isn't offered for what is selected
  notAll: (k) => `${k === 1 ? 'One selected is' : `${k} selected are`} not allowed from the list: Deny, or Review…`,
  // the outcome, each fact an element of its own
  allowed: (n) => `${n} allowed`,
  denied: (n) => `${n} denied`,
  changed: (title, why) => `Not decided: ${title}${why ? ` — ${why}` : ''}`,
  stopped: (n) => `${n} not decided: your agent is stopped`,
  gone: (n) => `${n} already decided elsewhere or withdrawn`,
});

/**
 * pickable(row, state): whether a row of the list (agent-row-words.js rows)
 * may be selected, and for what — 'allow' where it offers its Allow now and
 * all of its text is on screen (state: the row's own 'send', as its Allow
 * is held), 'deny' where it decides but offers no Allow (a plan, admin
 * changes, a start the sheet must decide); '' for a row that decides
 * nothing (a waiting session, a Try again, a waiting line) and for one
 * whose text still needs Show all or a scroll to its end (it can be
 * selected once shown whole).
 */
export function pickable(row, state) {
  if (!row || !row.deny) return '';
  const d = !row.stopped && (row.inline || row.allow);
  if (!d) return 'deny';
  return state === 'send' ? 'allow' : '';
}

/**
 * pickSig(row): what a selection of row is held to — the decision its own
 * Allow (or Deny) would send as the list shows it now. A row whose
 * signature changed under its tick (it lost its Allow, its body or text
 * changed) drops out of the selection.
 */
export function pickSig(row) {
  const d = row && !row.stopped && (row.inline || row.allow);
  return d ? `allow\n${JSON.stringify(d.body)}\n${d.text || ''}` : 'deny';
}

/**
 * barFor(rows, selected): the bar over a selection — {count, allow, deny,
 * why} — selected: the ids selected (their rows' pickable among rows).
 * allow: the Allow selected label, only where two or more are selected and
 * every one offers its own Allow ('' otherwise, why says so); deny: Deny
 * selected, for any two or more. null below two.
 */
export function barFor(rows, selected, kinds) {
  const ids = [...selected].filter((id) => rows.some((r) => r.id === id));
  if (ids.length < 2) return null;
  const notAllow = ids.filter((id) => kinds.get(id) !== 'allow').length;
  return { count: ids.length, allow: notAllow ? '' : GROUP.allow(ids.length), deny: GROUP.deny(ids.length), why: notAllow ? GROUP.notAll(notAllow) : '' };
}

/**
 * groupsOf(rows): consecutive requests filed under one conversation of the
 * agent's (xbind's request.session: the conversation's handle) — [{start,
 * count, ids}] for each run of two or more, start: the first's index.
 * xbind records no turn, so a group says only that its requests come from
 * one conversation (a conversation whose handle was renewed between two
 * requests shows as two).
 */
export function groupsOf(rows, sessionOf) {
  const out = [];
  let run = null;
  rows.forEach((r, i) => {
    const s = r.kind === 'request' ? sessionOf(r.id) : '';
    if (s && run && run.session === s && run.start + run.count === i) {
      run.count++; run.ids.push(r.id);
      return;
    }
    if (run && run.count > 1) out.push(run);
    run = s ? { session: s, start: i, count: 1, ids: [r.id] } : null;
  });
  if (run && run.count > 1) out.push(run);
  return out.map(({ start, count, ids }) => ({ start, count, ids }));
}

/**
 * outcome(results): a group decision's outcome as its parts — results:
 * [{verb: 'allow' | 'deny', title, ok, changed?, stopped?, gone?, error?}]
 * in the order they were sent.
 */
export function outcome(results) {
  const n = (f) => results.filter(f).length;
  const allowed = n((r) => r.ok && r.verb === 'allow'), denied = n((r) => r.ok && r.verb === 'deny');
  const stopped = n((r) => r.stopped), gone = n((r) => r.gone && !r.ok);
  return [
    allowed ? GROUP.allowed(allowed) : '', denied ? GROUP.denied(denied) : '',
    ...results.filter((r) => !r.ok && !r.stopped && !r.gone).map((r) => GROUP.changed(r.title, r.error || '')),
    stopped ? GROUP.stopped(stopped) : '', gone ? GROUP.gone(gone) : '',
  ].filter(Boolean);
}
