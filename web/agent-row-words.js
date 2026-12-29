/**
 * agent-row-words.js — what a pending row of Approvals lets its person
 * decide without opening the sheet (/vendor/agent-row-words.js, D266).
 * Pure: no DOM, no lit — bx-agent-panels.js draws what these return, node
 * tests hold them (hack/agent-row-words.test.mjs).
 *
 * THE RULE: a row offers Allow only where the row itself shows everything
 * the approval binds, as xbind reads it — and allows exactly what the sheet
 * would allow as it first shows (once, its preselection, no tick, nothing
 * remembered) — a start that names a saved sign-in its Start accepts
 * (D268) with that sign-in, its warning on the row as on the sheet; a start
 * an older xbind filed, whose one sign-in decision is the saved sign-in's
 * own tick, with that tick on the row, unticked, and exactly what the
 * sheet allows with it in either state (D267). Anything else the sheet
 * would ask a choice of, warn about, or show that a row can't, keeps the
 * row at Deny and Review…. Deny (Reject
 * for a plan or admin changes) is on every row that decides: denying needs
 * no reading. When in doubt, no Allow.
 *
 * A follow-up's row (a message, a continue: agent-start-words.js inPlace,
 * D251) is the model, and its text rule is everyone's: the text whole when
 * it fits (rowText), else its first lines and Show all; Allow once all of it
 * was on screen, and the approval says how much was (withSeenText) — xbind
 * allows only all of it (D252, D266). The rule is all of the agent's text:
 * where xbind marked xbin's standing lines at a brief's end (D270), the text
 * is what is above them; the lines are one labelled element under it,
 * closed, and count as shown with it (rowSeen).
 */
import { needTitle, reveal, sessionRows, mcpRows, webRows, ownerWords, approveBody, allowLabel, allowSpoken, stopRefusal } from './agent-chrome-words.js';
import { pickOf, picked, pickBody, joinBody, modeChip, boundText, signinDecision, signinTick, signinWith, allowBase, signedOutStart, textBytes, batch, SIGNED_OUT } from './agent-start-words.js';
import { homeOf, homeQuestion, offerWords } from './agent-signins.js';
import { isSet } from './agent-several-words.js';

/** ROW_KINDS: the request kinds a row may allow — what else xbind files is the sheet's (a newer kind: Review… alone). */
export const ROW_KINDS = Object.freeze(['call', 'template', 'web', 'mcp', 'session']);
/** DECIDES: the request kinds this chrome knows, so a row may deny them (a kind it doesn't know is never decided here). */
const DECIDES = ['call', 'session', 'template', 'message', 'web', 'mcp', 'end'];

const hides = (s) => reveal(s).hidden > 0;
const onlyKeys = (o, keys) => !!o && typeof o === 'object' && Object.keys(o).every((k) => keys.includes(k));
// what each kind's preview holds as xbind writes it (delegateapi.go, delegateweb.go, delegatemcp.go): anything else it
// says — an outside server, a host, a sign-in, a warning, a shape that came later — is the sheet's
const PREVIEW = Object.freeze({
  call: ['class', 'reversible', 'tile', 'owner', 'level', 'role', 'standing', 'readWeb', 'warnings'],
  template: ['class', 'reversible', 'create', 'readWeb'],
  web: ['class', 'reversible', 'url', 'host', 'orgs', 'why', 'readWeb'],
  mcp: ['class', 'reversible', 'tile', 'server', 'serverName', 'tool', 'title', 'description', 'readOnly', 'arguments', 'pin', 'changed', 'standing', 'readWeb'],
});
const CREATE = ['template', 'path', 'owner', 'partition'];
const TEXT_TYPES = ['', 'application/json', 'text/plain'];

// a body xbind shows whole, as text the row draws as it is
function plainBody(req) {
  const body = String(req.body ?? '');
  return !req.bodyBinary && req.bodyShown === true && !(req.preview && req.preview.body) && !hides(body) && textBytes(body) === (Number(req.bodySize) || 0);
}

/**
 * rowAllow(req): the Allow a pending row of Approvals offers for a pending
 * request, or null (Deny and Review… only) —
 *   {kind: 'call' | 'template' | 'web' | 'mcp' | 'start', title, chips,
 *    line, parts, textLabel, text, empty, byXbin, label, spoken, body,
 *    seenText}
 * chips: facts, each an element; line: a mono line drawn whole (the call,
 * the tile's or server's path; '' none); parts: small facts, each an
 * element; text: what the row's box shows (rowText rules: whole, or Show
 * all first) — of a start's brief, what is above xbin's standing lines
 * where xbind marked them, the lines its standing (D270: one element under
 * the box, counted once the text is whole: rowSeen); body: what Allow
 * sends but how much of the text was on screen,
 * which the row adds (withSeenText) where seenText — exactly the sheet's
 * Allow as it first shows (sheetBody). A start may carry tick {id, name,
 * line, warn, out, body}: the saved sign-in's own line, drawn on the row
 * unticked (signinTick), and body — what Start sends with it ticked. Or,
 * where its Start accepts the sign-in it names (D268), signin {id, name,
 * fact, risk}: the sheet's warning on the row, and Start uses it.
 */
export function rowAllow(req) {
  if (!req || req.state !== 'pending' || !ROW_KINDS.includes(req.kind)) return null;
  const p = req.preview || {};
  if (p.readWeb || (Array.isArray(p.warnings) && p.warnings.length)) return null; // the sheet says what it may come from, or the warning
  if (req.kind !== 'session' && !onlyKeys(p, PREVIEW[req.kind])) return null;
  const once = approveBody(req, 'once');
  const base = { title: needTitle(req), byXbin: false, label: allowLabel(req, 'once'), spoken: allowSpoken(req, 'once'), body: once, seenText: !!boundText(req) };
  switch (req.kind) {
    case 'call': return callRow(req, p, base);
    case 'template': return templateRow(req, p, base);
    case 'web': return webRow(req, base);
    case 'mcp': return mcpRow(req, p, base);
  }
  return startRow(req, p, base);
}

// a tile call: its method and path whole on a line, its body in the box (the lock screen's rule without its size: D241)
function callRow(req, p, base) {
  const method = String(req.method || ''), target = String(req.target || '');
  const ct = String(req.contentType || '').split(';')[0].trim().toLowerCase();
  if (!req.tile || hides(String(req.tile)) || !method || method === 'GET' || method === 'HEAD' || !target || hides(target) || /[\r\n\t]/.test(target) || !plainBody(req) || !TEXT_TYPES.includes(ct)) return null;
  if (typeof p.class === 'string' && p.class && !p.class.startsWith('tile-')) return null; // not a write to a tile's API
  return { ...base, kind: 'call', chips: [], line: `${method} ${target}`, parts: [], textLabel: 'Sends', text: String(req.body ?? ''), empty: 'nothing: the call has no body' };
}

// a new tile: what xbind read of it — the template, the place, whose — and the body as sent
function templateRow(req, p, base) {
  const c = p.create;
  if (!onlyKeys(c, CREATE) || !plainBody(req) || hides(String(c.template || '')) || hides(String(c.path || ''))) return null;
  return { ...base, kind: 'template', chips: [c.template ? `template ${c.template}` : 'the default template', typeof c.owner === 'string' ? `owned by ${ownerWords(req)}` : `owner: ${ownerWords(req)}`], line: c.path ? String(c.path) : 'xbin picks its place',
    parts: [], textLabel: 'Sends', text: String(req.body ?? ''), empty: 'nothing: the call has no body' };
}

// a web page: its whole address in the box, why xbin asks
function webRow(req, base) {
  const w = webRows(req);
  if (!w.url || [w.url, w.host, w.why].some(hides)) return null;
  return { ...base, kind: 'web', chips: [], line: '', parts: [w.why], textLabel: 'Address', text: w.url, empty: '' };
}

// an MCP tool of the workspace's own tiles: the server, the tool, its mark, the arguments as sent. An outside server's,
// a tool that changed since, is the sheet's
function mcpRow(req, p, base) {
  const m = mcpRows(req);
  if (m.outside || m.changed.length || !m.tool || [m.server, m.path, m.tool, m.arguments].some(hides)) return null;
  return { ...base, kind: 'mcp', chips: [m.server, `tool ${m.tool}`], line: m.path, parts: [m.marked], textLabel: 'Arguments', text: m.arguments, empty: '' };
}

// a tile agent's start, as its sheet PRESELECTS it — the coding agent, its model and mode, the network, the brief — and
// nothing else the sheet would have its person choose: no sign-in decision but the saved sign-in's own tick
// (signinDecision, signinTick: no trust line, no sign-in first), no Home question, no bypass mode, no suggestion not
// taken nor mode held to asking (D380: lines the sheet shows), no resume or session to continue (the continue's own
// row), nothing the sheet doesn't show (a VM, a GPU), nor one on several tiles, each of which has a tick there.
// The tick (D267) is the row's own, the sheet's words, unticked, remembered nowhere: tick.body is what Start sends
// ticked — the sheet's Start with it ticked — and where the start would begin signed out without it (tick.out)
// Start waits for it; starting signed out is the sheet's. Start remembers nothing
function startRow(req, p, base) {
  const s = p.session || {};
  const hs = s.choices && Array.isArray(s.choices.harnesses) ? s.choices.harnesses : [];
  const pick = pickOf(req), tick = signinTick(req, pick);
  if (!hs.length || isSet(req) || s.continue || s.resume || s.modeNotTaken || s.modelNotTaken || s.modeHeld || s.resumeModeNotTaken || s.vm || s.gpu || homeQuestion(req) || (signinDecision(req, pick) && !tick)) return null;
  const h = hs.find((x) => x.id === pick.harness);
  const mode = h && (h.modes || []).find((m) => m.id === pick.mode);
  if (!h || !mode || mode.explicit) return null;
  const eff = picked(req, pick), r = sessionRows(eff), es = eff.preview.session;
  if (hides(r.brief) || hides(String(h.name || '')) || hides(String(s.tile || req.tile || ''))) return null;
  const home = homeOf(req);
  const bodyFor = (ticks) => joinBody(allowBase(req, pick, 'once', '', ticks), pickBody(req, pick)); // (the sheet's: sheetBody over allowBase)
  const words = tick ? offerWords({ name: tick.name }) : null;
  // the sign-in its Start accepts (D268): the sheet's red warning, on the row — the sign-in named from the person's
  // own list by its id; no tick, and Start is the ordinary Start
  const sw = signinWith(req, pick), with_ = sw ? offerWords({ name: sw.name }) : null;
  return { ...base, kind: 'start', title: base.title, label: 'Start', spoken: 'Start',
    chips: [h.name || h.id, pick.model ? `model ${pick.model}` : 'its default model', `mode ${mode.name || mode.id || 'its own default'}`, modeChip(es.asks === true)],
    line: String(s.tile || req.tile || ''),
    parts: [r.network, r.others, ...(home && home.mode !== 'own' ? ['A fresh home: nothing from yours is visible to this tile'] : []), r.briefBy].filter(Boolean),
    // (where xbind marked xbin's standing lines at the brief's end, the box is what is above them and the lines one
    // element under it, D270: only that text is measured against the row, and rowSeen counts the lines once it is whole)
    textLabel: 'What it will be told', text: r.standing ? r.briefText : r.brief, empty: '(nothing: it starts without a message)', byXbin: s.briefBy === 'xbin',
    ...(r.standing ? { standing: r.standing } : {}),
    body: bodyFor(null), seenText: true,
    ...(tick ? { tick: { ...tick, line: words.line, warn: words.warn, body: bodyFor({ signin: true }) } } : {}),
    ...(sw ? { signin: { id: sw.id, name: sw.name, fact: with_.fact, risk: with_.risk } } : {}) };
}

/**
 * rowHold(req): why a start's row stays at Deny and Review… in one short
 * line, where the sheet has the remedy and the row can't — it would begin
 * signed out and there is no saved sign-in to tick (SIGNED_OUT.review; the
 * sheet offers the sign-in in place) — '' for anything else.
 */
export function rowHold(req) {
  if (!req || req.kind !== 'session' || req.state !== 'pending') return '';
  const pick = pickOf(req), out = signedOutStart(req, pick, null), s = (picked(req, pick).preview || {}).session || {};
  return out && !s.signInId ? SIGNED_OUT.review(out) : '';
}

/** rowDeny(row): the row's quiet decision — 'Deny' a request of a kind this chrome knows, 'Reject' a proposed plan or admin changes, '' none. */
export function rowDeny(row, req = null) {
  if (row.kind === 'changeset') return row.review ? 'Reject' : '';
  return row.kind === 'request' && req && DECIDES.includes(req.kind) ? 'Deny' : '';
}

/**
 * rows(store): the batch (agent-start-words.js batch) as the dock's list
 * draws it — each row with deny (rowDeny) and, for a request whose row
 * shows all it binds, allow (rowAllow); a follow-up keeps its inline
 * (inPlace); hold: why a start's row has no Allow, where the row says it
 * (rowHold; '' none). stopped: why nothing can be allowed now ('' when it
 * can, stopRefusal) — then no row offers Allow; Deny stays.
 */
export function rows(store, stopped = '') {
  const reqs = (store && store.requests) || [];
  const stop = stopped || stopRefusal(store && store.state);
  return batch(store).map((r) => {
    const req = r.kind === 'request' ? reqs.find((x) => x.id === r.id) : null;
    const allow = req && !r.inline ? rowAllow(req) : null;
    return { ...r, deny: rowDeny(r, req), ...(allow ? { allow } : {}), hold: req && !allow && !r.inline ? rowHold(req) : '', stopped: stop };
  });
}
