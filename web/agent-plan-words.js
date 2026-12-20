/**
 * agent-plan-words.js — the words and rules of a plan's review
 * (/vendor/agent-plan-words.js; docs/protocol/delegation.md §Plans): a
 * change set whose lines may create tiles and start tile agents, are the
 * person's own to apply or an admin's, and may need earlier lines. Pure
 * functions over xbind's answer, like agent-chrome-words.js beside it —
 * the chrome's dialog (bx-agent-changes.js) draws from these, and the
 * app's port (DelegationPlanWords.swift) is held to them by the vectors
 * native/tools/delegation-words.mjs generates.
 *
 * Nothing here trusts the agent: every sentence is built from xbind's
 * fields, and a kind this chrome doesn't know is never one that can be
 * ticked.
 */
import { CHOICES, sessionRows } from './agent-chrome-words.js';
import { isDanger, dangerOf, DANGER } from './agent-danger-words.js';

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const items = (cs) => (cs && cs.items) || [];

/** PLAN_KINDS: the kinds this chrome knows how to show. A line of any other kind is shown, and can't be ticked. */
export const PLAN_KINDS = Object.freeze(['grant.add', 'grant.revoke', 'binding.set', 'binding.remove', 'org.share', 'limits.set', 'tile.create', 'agent.start', 'access.set', 'builtin.update',
  'tile.import', 'import.update', 'import.settings', 'import.attach', 'import.detach', 'tile.disable', 'tile.delete', 'screen.new', 'screen.layout', 'screen.set']);
export const knownKind = (kind) => PLAN_KINDS.includes(kind);
/**
 * NEWER_KINDS: the kinds newer than the eight every client knows that this
 * chrome draws for what they are — an Apply names them (`knows`), and xbind
 * applies a line of one only then (D246, D248; imported tiles D291; screens D362).
 */
export const NEWER_KINDS = Object.freeze(['access.set', 'builtin.update', 'tile.import', 'import.update', 'import.settings', 'import.attach', 'import.detach', 'tile.disable', 'tile.delete',
  'screen.new', 'screen.layout', 'screen.set']);

/**
 * lineState(item): what stands between a line and its tick — 'ok'
 * nothing; 'blocked' xbind can't apply it; 'needs-admin' it is an admin's
 * and the person is none; 'decided' it has a result already (applied
 * before, or sent to an admin); 'unknown' a kind this chrome doesn't know.
 * An admin's line of an admin's own plan is 'ok': their tick and their
 * Apply (on a recent sign-in, xbind's rule) are the consent for that line.
 */
export function lineState(item) {
  if (!knownKind(item.kind)) return 'unknown';
  if (item.result) return 'decided';
  if (item.blocked) return 'blocked';
  if (item.needsAdmin) return 'needs-admin';
  return 'ok';
}

/** neededBy(cs, n): the lines that need line n, directly or through another. */
export function neededBy(cs, n) {
  const out = new Set();
  let grew = true;
  while (grew) {
    grew = false;
    for (const it of items(cs)) {
      if (out.has(it.n) || !(it.needs || []).some((d) => d === n || out.has(d))) continue;
      out.add(it.n); grew = true;
    }
  }
  return [...out].sort((a, b) => a - b);
}

/** canTick(cs, ticks, item): the person may tick it now — nothing stands in its way, and every line it needs is ticked or applied. */
export function canTick(cs, ticks, item) {
  if (lineState(item) !== 'ok') return false;
  return (item.needs || []).every((d) => ticks.includes(d) || (items(cs)[d - 1] || {}).result === 'applied');
}

/**
 * planTicks(cs): the lines ticked when the review opens — never one with a
 * warning, one that can't be ticked, or one whose needed line isn't ticked
 * (a line's notes — an import's "CODE: …", D294 — untick nothing);
 * and never an admin's line of the person's own plan but a binding
 * (binding.set, binding.remove — ADMIN_TICKED): ticking a grant, a share, a
 * limit, an access or a builtin's update is how an admin consents to it,
 * while a binding without a warning is what the plan is for and starts
 * ticked like any line — Apply's recent sign-in is the consent (D279: the
 * least manual interaction). (A request from another person is all admin
 * lines, and an admin opened it to apply them: those start as any line does.) A
 * start line that names the person's saved sign-in starts ticked like any
 * line without a warning: the sign-in is a fact on the line, with its
 * warning, accepted by Apply (D268 as amended — "accepting 6 times is not
 * great"; the footer says how many: signinCount) — unless the line asks for
 * the tile's trust, a separate answer of its own: that one starts unticked.
 */
/** ADMIN_TICKED: the kinds of an admin's line that start ticked on the person's own plan when they carry no warning (D279). */
export const ADMIN_TICKED = Object.freeze(['binding.set', 'binding.remove']);
// (An import and a follow of a repository start ticked like any line: the
// owner's "preselect, one click is sacred" (D294). That they run outside
// code is xbind's note on the line, which the review shows; until D294
// they never started ticked.)
export function planTicks(cs) {
  const ticks = [], asked = !!(cs && cs.from);
  for (const it of items(cs)) {
    if (isDanger(it)) continue; // never preticked: chosen only by its own confirmation (D353, agent-danger-words.js)
    if (CHOICES.warnedStartUnticked && it.warnings && it.warnings.length) continue;
    if (namesSignin(it) && it.start.signInTrust) continue; // trusting the tile is its own lasting answer: theirs to give
    if (it.admin && !asked && !ADMIN_TICKED.includes(it.kind)) continue;
    if (canTick(cs, ticks, it)) ticks.push(it.n);
  }
  return ticks;
}

/** setTick(cs, ticks, n, on): the ticks after line n is ticked or unticked — unticking a line unticks the lines that need it. */
export function setTick(cs, ticks, n, on) {
  if (on) return [...new Set([...ticks, n])].sort((a, b) => a - b);
  const gone = new Set([n, ...neededBy(cs, n)]);
  return ticks.filter((x) => !gone.has(x));
}

/** keepTicks(cs, ticks): ticks that still stand (kept across a sign-in), in order. */
export function keepTicks(cs, ticks) {
  const out = [];
  for (const it of items(cs)) if (ticks.includes(it.n) && canTick(cs, out, it)) out.push(it.n);
  return out;
}

const list = (ns) => (ns.length < 2 ? ns.join('') : `${ns.slice(0, -1).join(', ')} and ${ns[ns.length - 1]}`);

/**
 * lineNotes(cs, item): what the review says under a line, beside xbind's
 * own words — {tag, needs, neededBy, why}: tag 'admin' | 'needs an admin'
 * | ''; needs "Needs line 1 and 2"; neededBy "Needed by line 5 —
 * unticking this unticks it"; why: why it can't be ticked now — or, of an
 * admin's line, whose rights it is applied with.
 */
export function lineNotes(cs, item) {
  const st = lineState(item);
  const by = neededBy(cs, item.n);
  const needs = item.needs || [];
  return {
    tag: item.needsAdmin ? 'needs an admin' : item.admin ? 'admin' : '',
    needs: needs.length ? `Needs line ${list(needs)}${item.deferred ? ' — checked again once that exists' : ''}` : '',
    neededBy: by.length ? `Needed by line ${list(by)} — unticking this unticks ${by.length === 1 ? 'it' : 'them'}` : '',
    why: st === 'unknown' ? 'This page is older than this xbin and does not know this kind of change. Reload the page to review it.'
      : st === 'needs-admin' ? 'Not yours to apply: it takes an admin’s rights. xbin shows what it would change to an admin.'
        : st === 'ok' && item.admin ? 'An admin change — applied as you.' : '',
  };
}

/**
 * planWords(cs, ticks): the review's bar, heading, intro, footer, Apply
 * button, and ask — the Ask an admin row ({text, button, can, why}) for
 * lines that take an admin the person is not.
 */
export function planWords(cs, ticks) {
  const all = items(cs), total = all.length, n = ticks.length;
  const asked = !!(cs && cs.from);
  const waits = all.filter((it) => it.needsAdmin && !it.result);
  const blockedBy = waits.flatMap((it) => (it.needs || []).filter((d) => (all[d - 1] || {}).result !== 'applied'));
  const undo = !!(cs && cs.undoOf);
  return {
    bar: asked ? `xbin · request from ${cs.from}` : 'xbin · plan', // theme-ok: mirrored in the app, swept with it
    heading: asked ? `${cs.from} asks for ${plural(total, 'admin change')}` : undo ? `Undo: ${plural(total, 'change')}` : `Your agent proposes ${plural(total, 'change')}`,
    intro: asked
      ? `${cs.from}'s workspace agent proposed ${total === 1 ? 'this' : 'these'}, and ${cs.from} asked the workspace's admins to apply ${total === 1 ? 'it' : 'them'}. Each line, its before and after and its warnings are written by xbin from the change itself, as you would apply it. Nothing has been applied.`
      : 'Each line, its before and after and its warnings are written by xbin from the change itself. Nothing has been applied.',
    footer: `${n} of ${total} ticked · applied in order as you. If one fails, later ones are skipped and earlier ones stay.`, // theme-ok: mirrored in the app, swept with it
    apply: n ? `Apply ${plural(n, 'change')}…` : 'Apply none',
    reject: asked ? 'Decline' : 'Reject all',
    ask: waits.length ? {
      text: `${plural(waits.length, 'line')} ${waits.length === 1 ? 'needs' : 'need'} an admin.`,
      button: 'Ask an admin',
      can: !blockedBy.length,
      why: blockedBy.length ? `Apply line ${list([...new Set(blockedBy)].sort((a, b) => a - b))} first: what waits for an admin needs it.`
        : 'The workspace’s admins get it as a request from you, in xbin’s words. They apply it with their own rights; you can apply the rest now.',
    } : null,
    byHand: (cs && cs.byHand) || [],
  };
}

/** PLAN_CLOSE_MS: how long a plan's results stay up before its review closes itself (closesItself). */
export const PLAN_CLOSE_MS = 1800;

/**
 * closesItself(cs, chosen): after Apply the review needs no click to end —
 * it is the person's own plan (the conversation's card keeps each line's
 * outcome), every line they chose was applied, and nothing is left for
 * them to do here (a line still to send to an admin). Anything else —
 * a line that failed, went stale or was skipped — keeps the results open
 * until the person closes them.
 */
export function closesItself(cs, chosen) {
  if (!cs || !cs.plan || cs.from || cs.undoOf || !(chosen || []).length) return false;
  const all = items(cs);
  if (all.some((it) => it.needsAdmin && !it.result)) return false;
  // (a line that waits was approved and is xbin's to apply: nothing is left for the person to do here)
  return chosen.every((n) => ['applied', 'waiting'].includes((all[n - 1] || {}).result));
}

/**
 * waitingWords(cs): the results' line about lines that wait for xbin ('' none) — "once the tile declares", or where a
 * line waits for both its ends (wait.on 'both', D336) "once both its tiles declare" / "once their tiles declare".
 */
export function waitingWords(cs) {
  const waiting = items(cs).filter((it) => it.result === 'waiting'), n = waiting.length;
  return n ? `${plural(n, 'line')} ${n === 1 ? 'waits' : 'wait'}: xbin applies ${n === 1 ? 'it' : 'them'} by itself once ${tilesDeclare(waiting)} what you approved. Rejecting the plan from here cancels ${n === 1 ? 'it' : 'them'}.` : '';
}
const tilesDeclare = (waiting) => (!waiting.some((it) => it.wait && it.wait.on === 'both') ? 'the tile declares' : waiting.length === 1 ? 'both its tiles declare' : 'their tiles declare');

/** closingWords: what the results say while they close themselves. */
export const closingWords = 'Applied. This closes by itself — each line’s outcome stays in the conversation.';

/**
 * namesSignin(item): an agent.start line that names the person's saved
 * sign-in its session runs on (D268: xbind's start.signInWithStart and
 * start.signInId) — warned on the line, no tick of its own: applying the
 * line accepts it (unless its person starts it without), and the footer
 * says so once more with the count.
 */
export function namesSignin(item) {
  const s = item && item.kind === 'agent.start' && item.start;
  return !!(s && s.signInWithStart === true && typeof s.signInId === 'string' && s.signInId);
}

/**
 * signinLines(cs, ticks, lines): what an Apply sends of the start lines'
 * sign-ins — {signin: [n…], trust: [n…], seen: {n: {signInId}}} among the
 * lines ticked. A line that names its sign-in (namesSignin) is accepted by
 * Apply unless its person chose to start it without (lines[n].without); a
 * line an older xbind proposed only where its own line was ticked
 * (lines[n].signin). The trust line goes only with the sign-in
 * (lines[n].trust). seen: the sign-in each of them showed on the review —
 * xbind refuses the apply as changed where a line names another (plan-seen).
 */
export function signinLines(cs, ticks, lines = {}) {
  const on = (n) => {
    const it = items(cs)[n - 1], l = lines[n] || {};
    return namesSignin(it) ? !l.without : !!l.signin;
  };
  const signin = ticks.filter(on);
  const seen = Object.fromEntries(signin.map((n) => [n, { signInId: String(((items(cs)[n - 1] || {}).start || {}).signInId || '') }]));
  return { signin, trust: signin.filter((n) => !!(lines[n] && lines[n].trust)), seen };
}

/**
 * signinCount(cs, ticks, lines): how many of the ticked lines run on the
 * person's saved sign-in once applied — those signinLines sends, but a line
 * that asks for the tile's trust only with its trust line ticked (without
 * it the session starts without the sign-in). The review's footer says it
 * beside Apply (SIGNIN_FOOT), and Apply waits again whenever it moves.
 */
export function signinCount(cs, ticks, lines = {}) {
  const asks = (n) => !!(((items(cs)[n - 1] || {}).start || {}).signInTrust);
  return signinLines(cs, ticks, lines).signin.filter((n) => !asks(n) || !!(lines[n] && lines[n].trust)).length;
}

/** SIGNIN_FOOT(n): the footer's words, beside Apply, for n ticked lines that run on the person's sign-in. */
export const SIGNIN_FOOT = (n) => `${n} of the ticked lines ${n === 1 ? 'runs' : 'run'} on your sign-in`;

/** startRows(item): an agent.start line as a single start's sheet draws it (sessionRows) — from xbind's `start`. */
export function startRows(item) {
  const s = (item && item.start) || {};
  return sessionRows({ kind: 'session', tile: s.tile, preview: { tile: s.tile, session: s } });
}

/** planNeed(cs): a plan (or a request from another person) as a row of Needs you — danger: 'delete' | 'disable' | '' (D353: the row says what is asked, in the danger tone). */
export function planNeed(cs) {
  const all = items(cs);
  const w = all.filter((it) => it.warnings && it.warnings.length).length, a = all.filter((it) => it.admin && !it.needsAdmin).length, na = all.filter((it) => it.needsAdmin && !it.result).length;
  const danger = dangerOf(cs);
  return {
    danger: danger.length ? (danger[0].kind === 'tile.delete' ? 'delete' : 'disable') : '',
    title: cs.from ? `${cs.from} asks for ${plural(all.length, 'admin change')}` : danger.length ? DANGER.need(cs) : `A plan of ${plural(all.length, 'change')}`,
    note: [w ? `${w} ${w === 1 ? 'has' : 'have'} a warning` : '', !cs.from && a ? `${a} ${a === 1 ? 'is' : 'are'} an admin's` : '', na ? `${na} ${na === 1 ? 'needs' : 'need'} an admin` : ''].filter(Boolean).join(' · '), // theme-ok: mirrored in the app, swept with it
  };
}

/** askedWords(cs): the results' line about what was sent to, or waits for, an admin ('' nothing). */
export function askedWords(cs) {
  const all = items(cs);
  const asked = all.filter((it) => it.result === 'asked').length, waits = all.filter((it) => it.needsAdmin && !it.result).length;
  return [asked ? `${plural(asked, 'line')} ${asked === 1 ? 'was' : 'were'} sent to the workspace's admins. You are told here when one of them decides.` : '',
    waits ? `${plural(waits, 'line')} ${waits === 1 ? 'needs' : 'need'} an admin and ${waits === 1 ? 'was' : 'were'} not applied.` : ''].filter(Boolean).join(' ');
}

// ---- the person's pick of a binding's provider (D280; docs/protocol/delegation.md §The person's pick of a provider) ----

/**
 * PICK: the words of the pick — the quiet control at the end of a pickable
 * line's After row, the list's heading and the marks of its rows, what a
 * list with nothing else (or more than it shows) says, the line under a
 * picked one and the way back to the proposed one; and the app's (it has
 * no picker: a picked line reads "changed on the web", and its plan sheet
 * says where a binding is changed).
 */
export const PICK = Object.freeze({
  change: 'Change…',
  heading: 'Bind it to another tile instead',
  proposed: 'proposed',
  admin: 'admin',
  needsAdmin: 'needs an admin',
  waits: 'waits',
  blocked: 'can’t be applied',
  none: 'No other tile here provides what this slot takes.',
  more: 'More tiles provide it: these are the first 50.',
  changed: (provider) => `Changed by you — your agent proposed ${provider}`,
  use: 'Use the proposed one',
  web: 'changed on the web',
  webFoot: 'A binding can be changed on the web before you apply.',
});

/**
 * pickable(cs, item): line `item` offers Change… — xbind marks it pickable
 * (a binding of one provider tile to an http slot: never the LLM connector,
 * a named set, a route, several providers, a remove), it is a line of the
 * person's own plan (their agent's — not a request from another person, not
 * an undo xbind made) and not decided.
 */
export function pickable(cs, item) {
  return !!(cs && cs.plan && !cs.from && cs.agent && item && item.kind === 'binding.set' && item.pickable === true && !item.result);
}

/** proposedOf(item): the provider the agent proposed — of a picked line its own arguments (`proposed`), else the line's. */
export function proposedOf(item) {
  const a = (item && (item.picked ? item.proposed : item.args)) || {};
  return String(a.provider || (Array.isArray(a.providers) && a.providers.length === 1 ? a.providers[0] : '') || '');
}

/** pickedLine(item): under a line whose provider the person changed (xbind's `picked`), "Changed by you — your agent proposed apps/crm"; '' else. */
export function pickedLine(item) {
  return item && item.picked ? PICK.changed(proposedOf(item)) : '';
}

/**
 * withPicks(cs, picks): cs as the review shows it — each picked line
 * (picks: {n: {provider, pin, item}}) replaced by xbind's description of
 * the binding as picked. What the ticks, the notes and the footer are
 * judged on.
 */
export function withPicks(cs, picks = {}) {
  if (!cs || !Object.keys(picks || {}).length) return cs;
  return { ...cs, items: items(cs).map((it) => (picks[it.n] && picks[it.n].item ? { ...picks[it.n].item, n: it.n } : it)) };
}

/**
 * pickedTicks(cs, ticks, n): the ticks once line n of cs (as withPicks
 * shows it) was picked or put back — the tick stays, but a line with a
 * warning is unticked (the standing rule) and one that can't be ticked
 * (blocked, not the person's to apply) is unticked with the lines that
 * need it. A line that was not ticked stays so. untickWarned false: the
 * proposed line is put back ("Use the proposed one") — its warning was the
 * person's to read when they ticked it.
 */
export function pickedTicks(cs, ticks, n, untickWarned = true) {
  const it = items(cs)[n - 1];
  if (!it || !ticks.includes(n)) return ticks;
  const warned = untickWarned && CHOICES.warnedStartUnticked && it.warnings && it.warnings.length;
  return warned || !canTick(cs, ticks.filter((x) => x !== n), it) ? setTick(cs, ticks, n, false) : ticks;
}

/** pickBody(picks, ticks): an Apply's picks — {"<n>": {provider, pin}} of the ticked lines that were picked ({} none). */
export function pickBody(picks, ticks) {
  return Object.fromEntries(Object.entries(picks || {}).filter(([n, p]) => p && p.provider && ticks.includes(Number(n))).map(([n, p]) => [n, { provider: p.provider, pin: p.pin }]));
}

/** pickRow(choice, proposed): a row of the list — {provider, line, marks: [word…], blocked}: the marks separate words, never joined. */
export function pickRow(c, proposed) {
  const marks = [c.provider === proposed ? PICK.proposed : '', c.needsAdmin ? PICK.needsAdmin : c.admin ? PICK.admin : '', c.waits ? PICK.waits : '', c.blocked ? PICK.blocked : ''].filter(Boolean);
  return { provider: String(c.provider || ''), line: String(c.line || ''), marks, blocked: String(c.blocked || '') };
}

/** appPickWord(item): the app's word beside a picked line (it shows and applies a plan as proposed): "changed on the web"; '' else. */
export function appPickWord(item) {
  return item && item.picked ? PICK.web : '';
}

/** appPickFoot(cs): the app's plan sheet footer line where a line of the person's own plan could be changed on the web; '' else. */
export function appPickFoot(cs) {
  return items(cs).some((it) => pickable(cs, it)) ? PICK.webFoot : '';
}

/**
 * createdTiles(cs, chosen): the tiles an Apply made in this page created —
 * the paths (xbind's `out.path`) of its applied tile.create and tile.import
 * lines among those chosen. The review hands them to the shell when it
 * closes, which opens each on the screen in view (D281; an imported tile is
 * a new tile too, D291).
 */
const CREATES = ['tile.create', 'tile.import'];
export function createdTiles(cs, chosen) {
  return items(cs).filter((it) => CREATES.includes(it.kind) && it.result === 'applied' && (chosen || []).includes(it.n))
    .map((it) => it.out && typeof it.out.path === 'string' ? it.out.path : '').filter(Boolean);
}

/**
 * appliedScreens(cs, chosen): the screens an Apply made in this page made
 * or arranged (D362) — {ref, tiles} of its applied screen.new and
 * screen.layout lines among those chosen: xbind's `out.screen`, and the
 * tiles the line puts on it (`after.tiles`). The review hands them to the
 * shell with the created tiles: it shows the screen once its layout holds
 * it, and doesn't also open a tile such a line places on the screen in view.
 */
const SHOWS = ['screen.new', 'screen.layout'];
export function appliedScreens(cs, chosen) {
  return items(cs).filter((it) => SHOWS.includes(it.kind) && it.result === 'applied' && (chosen || []).includes(it.n) && it.out && typeof it.out.screen === 'string')
    .map((it) => ({ ref: it.out.screen, tiles: ((it.after && Array.isArray(it.after.tiles) && it.after.tiles) || []).filter((p) => typeof p === 'string') }));
}
