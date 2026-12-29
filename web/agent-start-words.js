/**
 * agent-start-words.js — one approval, one place (D250): what xbin's chrome
 * says, and decides by, for a tile agent's start that the person picks on
 * the sheet, a message to a tile agent that acts without asking, and the
 * one batch of everything that waits (/vendor/agent-start-words.js). Pure:
 * no DOM, no lit — bx-agent-approve.js and bx-agent-panels.js draw what
 * these return, node tests hold them (hack/agent-start-words.test.mjs) and
 * the app's port is held to them by vectors (native/tools/delegation-words.mjs).
 *
 * A fact is never joined to another with "·" (the owner's rule): the
 * functions return lists of facts (`parts`, `chips`), each drawn as an
 * element of its own.
 *
 * Everything is read from xbind's answers (docs/protocol/delegation.md):
 * a start's preview.session — what it opens with, `choices` (what may be
 * picked, each model's `from` whose it is), `from` (where each part came
 * from), `suggested`, `modeNotTaken`, `modelNotTaken` and `modeHeld` (the
 * agent's suggestion, and xbind's lines for a model it couldn't take and a
 * mode it held to asking: D380),
 * `continue` (the agent's own idle session the start would continue) — and
 * a message's preview.message.
 */
import { needTitle, heading, asked as askedJoined, left, toMs, clock, needChangeTitle, sessionRows, MODE_FACT, reveal, TRY_AGAIN, approveBody, SIGNIN_START, waitWhat } from './agent-chrome-words.js';
import { DANGER, dangerOf } from './agent-danger-words.js';
import { isSeveral, setName, tilesWord } from './several.js';
import { isSet, setHeading, SET } from './agent-several-words.js';

/** FROM: where a start's choice came from, as the sheet says it under each picker. */
export const FROM = Object.freeze({
  tile: 'remembered for this tile', preference: 'your preference', agent: 'suggested by your agent', default: 'the default', you: 'your pick',
  // a mode held to asking: the coding agent the agent named would have acted without asking where the person's own asks (D380)
  held: 'asks, as your own choice does',
});
// a model's and a coding agent's `from` the list says beside it: the person's own, and the agent's (a connector's says nothing)
const MODEL_FROM = Object.freeze(['tile', 'preference', 'agent']);

/** askedParts(x, now): when it was asked and when it expires — two facts, never one joined line ([] for none) — and that it replaces an earlier request of the agent's (xbind's replaces, D265). */
export function askedParts(x, now = Date.now()) {
  const c = toMs(x && x.created), e = toMs(x && x.expires);
  return [c ? `asked ${clock(c)}` : '', e ? (e > now ? `expires in ${left(e - now)}` : 'expired') : '', x && x.replaces ? 'replaces an earlier request' : ''].filter(Boolean);
}
export { askedJoined };

const sess = (req) => (req && req.preview && req.preview.session) || {};
// the coding agents' names where a row carries only the id (a session row: GET /term/sessions)
const PROVIDER_NAMES = Object.freeze({ xbin: 'xbin Agent', claude: 'Claude Code', codex: 'Codex', gemini: 'Gemini CLI', opencode: 'OpenCode' });

/**
 * pickOf(req): the sheet's first pick for a start — what xbind preselected
 * (the coding agent, its model and mode), continuing the session there when
 * the start offers one; remember unticked. The person changes it on the sheet.
 */
export function pickOf(req) {
  const s = sess(req);
  const ch = req && req.state === 'failed' && req.chosen;
  if (ch) { // Try again (D250 review L3): the picks that were approved, preselected — never the sign-in tick
    return { harness: String(ch.provider || s.provider || ''), model: String(ch.model || ''), mode: String(ch.mode ?? ''), remember: false, cont: !!ch.continue, changed: [] };
  }
  const c = s.continue && s.continue.session ? s.continue : null;
  // a start that would continue the agent's own idle session there: continuing it is the first choice — that session's coding agent
  return { harness: String((c && c.provider) || s.provider || ''), model: String(s.model || ''), mode: String(s.mode ?? ''), remember: false, cont: !!c, changed: [] };
}

/**
 * repick(pick, req): the pick once its start was drawn again on fewer tiles
 * (D441) — what the person changed stays where it can still be had; else
 * what the start preselects now. A new session they chose stays one.
 */
export function repick(pick, req) {
  const s = sess(req), c = s.continue && s.continue.session ? s.continue : null;
  if (pick.cont && c && pick.harness === c.provider) return pick;
  const h = harnessesOf(s).find((x) => x.id === pick.harness), has = (list, id) => (list || []).some((x) => x.id === id);
  if (!pick.cont && pick.changed.length && h && has(h.models, pick.model) && has(h.modes, pick.mode)) return pick;
  return pick.cont ? pickOf(req) : contChoice(pickOf(req), req, false);
}

/** contChoice(pick, req, cont): the person continues the session there (true), or starts a new one — on what xbind preselected for a new one. */
export function contChoice(pick, req, cont) {
  const s = sess(req);
  if (cont && s.continue && s.continue.session) return { ...pick, cont: true, harness: s.continue.provider, changed: pick.changed.filter((f) => f !== 'harness') };
  return { ...pick, cont: false, harness: String(s.provider || ''), model: String(s.model || ''), mode: String(s.mode ?? ''), changed: [], defaulted: [], modelFrom: '', modeFrom: '' };
}

const harnessesOf = (s) => (s.choices && Array.isArray(s.choices.harnesses) ? s.choices.harnesses : []);

/**
 * picked(req, pick): the start as the person has picked it so far — the
 * request with its preview.session drawn for that pick (the coding agent's
 * name, the mode and whether it asks, the model, and THAT coding agent's
 * sign-in offer), so every row of the sheet says what will run. A request
 * without choices (an older xbind's) is itself.
 */
export function picked(req, pick) {
  const s = sess(req);
  const c = s.continue && s.continue.session ? s.continue : null;
  if (c && pick.cont && pick.harness === c.provider) {
    // continuing the session there: its own sign-in, a fact of that session (D251: no tick again, nothing accepted:
    // D268) — what seen says
    return { ...req, preview: { ...req.preview, session: { ...s, signInId: c.signInId || '', signInTrust: null, signInWithStart: false } } };
  }
  const h = harnessesOf(s).find((x) => x.id === pick.harness);
  if (!h) return req;
  const mode = (h.modes || []).find((m) => m.id === pick.mode);
  const same = h.id === s.provider;
  return { ...req, preview: { ...req.preview, session: { ...s, provider: h.id, providerName: h.name, mode: pick.mode, asks: !!(mode && mode.asks), model: pick.model, net: h.net ?? s.net, netLabel: h.netLabel ?? s.netLabel,
    signIn: h.signIn ?? (same ? s.signIn : ''), signInId: h.signInId || (same ? s.signInId || '' : ''), signInTrust: h.signInTrust || (same ? s.signInTrust || null : null) } } };
}

/**
 * startView(req, pick): the sheet's choosing part for a start —
 *   pickers   [{id: 'harness' | 'model' | 'mode', label, value, options: [{value, label}], from, note, warn, held?}]
 *             (held: the note is xbind's line for a mode held to asking — neutral, never a warning: D380)
 *             (none while it continues a session there: that session keeps its own)
 *   cont      {session, label, sub, chips} — the session the start would continue, or null
 *   continuing  the person continues it
 *   remember  {shown, label, tip}
 *   asks      the picked mode asks before acting
 *   modeChip  the mode as a fact: 'asks before acting' | 'acts without asking' (D251: never a warning)
 *   fact      the plain line under it — what a mode that acts without asking means ('' when it asks)
 *   label     the Allow button's words: Start | Send (continuing)
 *   details   the call, for the sheet's Details: "POST /api/xbin/term/sessions"
 */
/**
 * rememberWords: "Remember for this tile" as the sheet offers it (D250
 * review M1) — it keeps only what the person changed here: the coding
 * agent, the model, the mode, asking or not (D251) — never a bypass one.
 */
function rememberWords(continuing, hs, h, pick, agents) {
  const mode = h && (h.modes || []).find((m) => m.id === pick.mode);
  const tip = mode && mode.explicit ? 'Your next start here preselects the coding agent and model you changed. A mode that skips every check is picked each time.'
    : 'Your next start here preselects what you changed.';
  // (agents: the coding agent is the one the agent named, left as it came — never theirs to keep, nor what they changed on it: D380)
  return { shown: !continuing && !agents && hs.length > 0 && !!h, label: 'Remember for this tile', tip, keepsMode: !!(mode && !mode.explicit) };
}

/** agentsHarness(req, pick): the coding agent picked is the one the agent named, left as xbind preselected it (D380). */
const agentsHarness = (req, pick) => { const s = sess(req); return !!s.from && s.from.harness === 'agent' && pick.harness === s.provider; };
const NO_REMEMBER = Object.freeze({ shown: false, label: '', tip: '', keepsMode: false });

/** modeChip(asks): a mode as the one fact the sheet, the batch and the app show of it (D251). */
export const modeChip = (asks) => (asks ? 'asks before acting' : 'acts without asking');

/**
 * contChips(c): a session the start (or a message) goes to, as its facts —
 * coding agent, model, mode, the sign-in it carries, and its own reach as
 * xbind recorded it (reachChips). Which saved sign-in that is, the chrome
 * draws beside them as an element of its own, from the person's own list
 * by its id (signInIdOf).
 */
export function contChips(c) {
  const name = (c && (c.providerName || c.provider)) || 'the tile agent';
  return [name, c && c.model ? `model ${c.model}` : '', modeChip(!!(c && c.asks === true)), c && c.signInId ? `uses your ${name} sign-in` : '', ...reachChips(c)].filter(Boolean);
}

/**
 * reachChips(c): a continued session's own reach, from xbind's record of
 * it (continue.net, netLabel, api) — in place of a new session's Network
 * and Other tiles rows, which the sheet hides while it continues one: its
 * network ("its model only" offline), and whether it can call tile APIs
 * (a token, and a network that reaches xbind: offline it can't). Nothing
 * where xbind said nothing (a request filed before D253).
 */
export function reachChips(c) {
  if (!c) return [];
  const net = typeof c.net === 'string' ? c.net : null;
  const label = (typeof c.netLabel === 'string' && c.netLabel) || net || '';
  const where = net === null ? '' : net === 'none' ? 'its model only' : label === 'internet' ? 'internet' : label ? `network ${label}` : '';
  const api = typeof c.api !== 'boolean' ? '' : c.api && net !== 'none' ? 'can call tile APIs' : 'can call no other tile';
  return [where, api].filter(Boolean);
}

export function startView(req, pick) {
  const s = sess(req), from = s.from || {}, sug = s.suggested || {};
  const hs = harnessesOf(s);
  const h = hs.find((x) => x.id === pick.harness) || null;
  const c = s.continue && s.continue.session ? s.continue : null;
  const continuing = !!(c && pick.cont && pick.harness === c.provider);
  const changed = (f) => pick.changed.includes(f);
  // a field the person changed is theirs; one a coding agent they switched to reset is its default — not theirs (so
  // not what Remember keeps: the server's rule, D250 review M1) and no longer what the first chain said; the model
  // the chain preselects for the coding agent they switched to says where xbind's came from (D380: modelFrom)
  const fromWords = (f) => FROM[changed(f) ? 'you' : (pick.defaulted || []).includes(f) ? 'default' : f === 'model' && pick.modelFrom ? pick.modelFrom
    : f === 'mode' && pick.modeFrom ? pick.modeFrom : from[f]] || '';
  const pickers = [];
  if (s.resume && h) {
    // a resume keeps its coding agent and model; its mode is picked again — a bypass one it ran in last is never
    // taken: it resumes in its coding agent's work mode, and says what it was in (D251 review M2)
    const m = (h.modes || []).find((x) => x.id === pick.mode);
    pickers.push({ id: 'mode', label: 'Mode', value: pick.mode, from: '',
      options: (h.modes || []).map((x) => ({ value: x.id, label: `${x.name || x.id || 'its own default'}, ${x.explicit ? 'skips every check' : modeChip(x.asks)}` })),
      note: m && m.explicit ? `${m.name || m.id} skips every check of ${h.name}'s own` : '',
      warn: s.resumeModeNotTaken ? `Resumes in ${s.mode || 'its own default mode'}, not ${s.resumeModeNotTaken} (skips every check)` : '' });
  } else if (!continuing && hs.length) {
    // whose each coding agent is beside each one not picked — the person's own (remembered, preferred) one pick from the
    // agent's preselected one (D380: xbind's `from` on it; an older xbind's, the suggestion only)
    pickers.push({ id: 'harness', label: 'Coding agent', value: pick.harness, from: fromWords('harness'),
      options: hs.map((x) => { const whose = x.from || (x.id === sug.harness ? 'agent' : ''); return { value: x.id, label: MODEL_FROM.includes(whose) && x.id !== pick.harness ? `${x.name} (${FROM[whose]})` : x.name }; }), warn: '' });
    if (h) {
      // whose a model is beside each one not picked — the person's own (remembered, preferred) one pick from the
      // agent's preselected suggestion (D380); the picked one's says it under the picker
      const models = (h.models || []).map((m) => ({ value: m.id, label: !m.id ? 'its default' : MODEL_FROM.includes(m.from) && m.id !== pick.model ? `${m.id} (${FROM[m.from]})` : m.id }));
      // xbind's line for a model the agent suggested that the start isn't on (D380): beside the coding agent it was said of
      const modelNotTaken = s.modelNotTaken && h.id === s.provider ? String(s.modelNotTaken) : '';
      pickers.push({ id: 'model', label: 'Model', value: pick.model, from: fromWords('model'), options: models,
        note: h.modelsKnown ? '' : `The models xbin knows of; ${h.name} lists its own once it runs`, warn: modelNotTaken });
      const notTaken = s.modeNotTaken && h.id === s.provider && pick.mode !== s.modeNotTaken ? s.modeNotTaken : '';
      // xbind's line for the agent's coding agent held to a mode that asks, as theirs asks (D380): while it and that mode are picked
      const held = s.modeHeld && h.id === s.provider && pick.mode === String(s.mode ?? '') ? String(s.modeHeld) : '';
      // held TO its asking mode (from.mode "held"): xbin did the safe thing — a neutral note, said once (it takes the place of
      // the from words); one with no mode that asks keeps a mode that acts without asking — a warning
      const asking = !!held && (s.from || {}).mode === 'held';
      const m = (h.modes || []).find((x) => x.id === pick.mode);
      const notTakenWords = notTaken ? `Your agent suggested ${notTaken}, which skips every check: not picked.` : '';
      pickers.push({ id: 'mode', label: 'Mode', value: pick.mode, from: asking ? '' : fromWords('mode'),
        options: (h.modes || []).map((x) => ({ value: x.id, label: `${x.name || x.id || 'its own default'}, ${x.explicit ? 'skips every check' : modeChip(x.asks)}` })),
        // a bypass mode is the one still said as more than a fact: it skips the coding agent's own checks too
        note: m && m.explicit ? `${m.name || m.id} skips every check of ${h.name}'s own` : asking ? held : '',
        ...(asking && !(m && m.explicit) ? { held: true } : {}),
        // the agent's suggestion of a bypass mode, never preselected (only the person names one); the line for one with no
        // mode that asks
        warn: [notTakenWords, asking ? '' : held].filter(Boolean).join(' ') });
    }
  }
  const p = picked(req, pick);
  const ps = sess(p);
  const asks = continuing ? c.asks === true : ps.asks === true;
  return {
    pickers,
    // continuing: one plain approval (D251) — the session's facts as chips, the sign-in it carries one of them
    cont: c ? { session: c.session, label: `Continue the ${c.providerName || c.provider} session${c.started ? ` from ${clock(toMs(c.started))}` : ''} with this follow-up`,
      sub: 'Start a new session instead', chips: contChips(c), signInId: String(c.signInId || '') } : null,
    continuing,
    // a resume picks its mode only; a Try again remembers nothing (a retry takes no remember: D253), nor a start on several tiles
    remember: s.resume || req.state === 'failed' || isSet(req) ? NO_REMEMBER : rememberWords(continuing, hs, h, pick, agentsHarness(req, pick)),
    asks,
    modeChip: modeChip(asks),
    fact: asks ? '' : isSet(req) ? SET.acts : MODE_FACT,
    label: continuing ? 'Send' : 'Start',
    details: `${req.method || 'POST'} ${req.target || '/api/xbin/term/sessions'}`,
  };
}

/**
 * choose(pick, req, field, value): the pick after the person changed one
 * picker — a coding agent changed brings the model and the mode the chain
 * preselects for it, xbind's `model`, `modelFrom`, `mode` and `modeFrom` on
 * it (D380: the agent's suggestion where it can be picked there, else the
 * person's own), or — from an xbind that doesn't say them — its default
 * model and default mode.
 */
export function choose(pick, req, field, value) {
  const next = { ...pick, changed: [...new Set([...pick.changed, field])], defaulted: (pick.defaulted || []).filter((f) => f !== field) };
  if (field === 'harness') {
    const h = harnessesOf(sess(req)).find((x) => x.id === value);
    next.harness = value;
    if (h) {
      const chain = typeof h.model === 'string' && h.model !== '' ? h.model : '';
      const chainMode = typeof h.modeFrom === 'string' && h.modeFrom !== '' && typeof h.mode === 'string' && (h.modes || []).some((x) => x.id === h.mode) ? h.mode : null;
      next.model = chain; next.mode = chainMode ?? (h.defaultMode ?? ''); next.changed = next.changed.filter((f) => f !== 'model' && f !== 'mode');
      next.defaulted = [...(chain ? [] : ['model']), ...(chainMode === null ? ['mode'] : [])];
      next.modelFrom = chain ? String(h.modelFrom || '') : '';
      next.modeFrom = chainMode === null ? '' : String(h.modeFrom);
    }
  } else if (field === 'model') next.model = value;
  else if (field === 'mode') next.mode = value;
  next.remember = true; // a pick of their own: offered to keep — they can untick it
  return next;
}

/**
 * pickBody(req, pick): what the approval sends of the pick (POST …/approve):
 * {harness, model, mode, remember?, continue: false?, knows: ['continue']}
 * — continuing the offered session: {continue: true, seen: {…, harness,
 * mode}}, nothing picked —
 * only for a start with choices; {} for anything else, and for an older
 * xbind's start (it takes no pick).
 */
export function pickBody(req, pick) {
  const s = sess(req);
  if (req.kind !== 'session' || !harnessesOf(s).length) return {};
  // seen: what this sheet shows of what xbind resolves again when it is decided — the sign-in it offers, the
  // network — held to it there: a change since is refused, nothing decided, and the sheet looks again (D250 review L2)
  const ps = sess(picked(req, pick));
  // (how much of what it would be told was on screen is the caller's to say: withSeenText — D252)
  const out = { knows: ['continue'], seen: { signInId: String(ps.signInId || ''), net: String(ps.net || '') } };
  const c = s.continue && s.continue.session ? s.continue : null;
  const continuing = !!(c && pick.cont && pick.harness === c.provider);
  // approving a new session is accepting the sign-in it names (D268): said, and held to seen.signInId — a continue
  // carries its session's own (D251)
  if (s.signInWithStart === true && !continuing) out.knows.push(SIGNIN_START);
  if (s.resume) { // a resume picks its mode again, nothing else (D251 review M2)
    out.mode = pick.mode;
    return out;
  }
  if (continuing) {
    // continuing: the session keeps its own — held to it as shown: its coding agent and mode (D251); said, not
    // left to a default (a Try again continues only when told: D253)
    out.seen.harness = String(c.provider || '');
    out.seen.mode = String(c.mode ?? '');
    out.continue = true;
    return out;
  }
  if (c) out.continue = false;
  Object.assign(out, { harness: pick.harness, model: pick.model, mode: pick.mode });
  if (pick.remember && !agentsHarness(req, pick)) out.remember = true; // (nothing of the agent's coding agent is kept: D380)
  return out;
}

/** textBytes(text): its length as xbind counts it — UTF-8 bytes (seen.textLen, D251 review H1). */
export const textBytes = (text) => new TextEncoder().encode(String(text ?? '')).length;

/**
 * SEEN_TEXT: the approve's word (knows) that its seen.textLen is how much of
 * the text — a start's brief, a follow-up, a message — was on screen when
 * its person clicked: with it xbind requires the length, and allows only a
 * text that was all on screen (D252).
 */
export const SEEN_TEXT = 'seen-text';

/**
 * SIGNIN_START: the approve's word (knows) that approving a start accepts
 * the saved sign-in its sheet named (D268): with it, xbind puts the sign-in
 * it offers (preview.session.signInId, held to seen.signInId) into the
 * session unless the approval says signin: false — "Start without my
 * sign-in". Said only for a start whose preview says so (signInWithStart):
 * one filed by an older xbind keeps its line to tick. (approveBody and
 * pickBody say it; joinBody keeps both.)
 */
export { SIGNIN_START };

/**
 * joinBody(base, pick): an approve body of base (approveBody's) with a
 * start's pick (pickBody's) over it — their knows and seen joined, never
 * one dropped for the other.
 */
export function joinBody(base, pick) {
  const out = { ...base, ...pick };
  if (base.knows && pick.knows) out.knows = [...new Set([...pick.knows, ...base.knows])];
  if (base.seen && pick.seen) out.seen = { ...base.seen, ...pick.seen };
  return out;
}

/** withSeenText(body, onScreen): an approve body that says how much of the text was on screen (onScreen: the part shown) when its person clicked. */
export function withSeenText(body, onScreen) {
  return { ...body, knows: [...new Set([...(body.knows || []), SEEN_TEXT])], seen: { ...(body.seen || {}), textLen: textBytes(onScreen) } };
}

/**
 * boundText(req): the text a person reads of a request whose approval
 * sends no brief and no message but binds a text all the same, as xbind
 * shows it ('' none) — a tile call's or a new tile's body when it is text,
 * a web page's address, an MCP tool's arguments. Its sheet and its row say
 * how much of it was on screen (withSeenText), and xbind holds them to all
 * of it, as for a brief (D266; internal/server boundText).
 */
export function boundText(req) {
  if (!req) return '';
  const p = req.preview || {};
  switch (req.kind) {
    case 'call': case 'template': return req.bodyBinary || req.bodyShown !== true || (p.body && p.body.binary) ? '' : String(req.body ?? '');
    case 'web': return String(p.url || '');
    case 'mcp': return String(p.arguments || '');
  }
  return '';
}

/**
 * sheetBody(req, pick, onScreen, base): what the sheet's Allow sends — base
 * (approveBody's {grant, scope?, unseen?, signin?, trust?}) with the pick
 * (pickBody: a start's), how much of the text it sends was on screen when
 * its person clicked (withSeenText: a start's brief, a message, another
 * kind's bound text — onScreen, the part shown; a Try again's too: xbind
 * holds it to all of a brief as an approve), and for a Try again (a start that failed: POST …/retry)
 * only what a retry takes: no grant, nothing remembered — and continue as
 * its sheet shows it, said either way where the start offers a session
 * (xbind continues one on a Try again only when told).
 * The web's sheet and the app's send exactly this (D253).
 */
export function sheetBody(req, pick, onScreen, base = { grant: 'once' }) {
  const body = joinBody(base, pick ? pickBody(req, pick) : {});
  const out = req.kind === 'message' || req.kind === 'session' || boundText(req) ? withSeenText(body, onScreen) : body;
  // (a Try again keeps the pick's continue — true or false, as its sheet shows: absent, xbind opens a new session)
  if (req.state === 'failed') { delete out.grant; delete out.scope; delete out.unseen; delete out.remember; }
  return out;
}

/** briefOf(req): what a start's session is told first — xbind's reading (preview.session.prompt), never the body's bytes (D252). */
export function briefOf(req) {
  return sessionRows(req).brief;
}

// ---- a start that would begin signed out (D267) ----------------------------------------------------

/**
 * SIGNED_OUT: the sheet's words for a start whose coding agent would begin
 * signed out — said above its buttons — and a row of Approvals'
 * shorter ones (D266, D267): row, where the row's own sign-in tick would
 * sign it in (Start waits for the tick; starting signed out is the
 * sheet's); review, where there is no saved sign-in to tick.
 */
export const SIGNED_OUT = Object.freeze({
  line: (name) => `${name} would start signed out: its brief waits until you sign in`,
  start: 'Start signed out',
  row: (name) => `${name} would start signed out: tick your sign-in to start it`,
  review: (name) => `${name} isn't signed in here: Review… to sign in`,
  // a start that names the sign-in, its person chose "Start without my sign-in" (D268)
  without: (name) => `Without your sign-in ${name} starts signed out: its brief waits`,
});

/**
 * signedOutStart(req, pick, ticks): the coding agent's name when the start as
 * picked would begin signed out — xbind says it needs a sign-in (signIn
 * "needed") and no saved sign-in is ticked for it — else ''. Not for a
 * session the start continues (it has its own), nor a Try again.
 */
export function signedOutStart(req, pick, ticks) {
  if (!req || req.kind !== 'session' || req.state === 'failed') return '';
  const p = pick ? picked(req, pick) : req, s = sess(p);
  if (s.continuing || (pick && s.continue && s.continue.session && pick.cont && pick.harness === s.continue.provider)) return '';
  // the sign-in it names goes in with the start (D268) unless its person chose to start without it; an older
  // xbind's start only where its line was ticked
  const signed = s.signInWithStart === true ? !!s.signInId && !(ticks && ticks.without) : !!(ticks && ticks.signin && s.signInId);
  return s.signIn === 'needed' && !signed ? (s.providerName || s.provider || 'The coding agent') : '';
}

/**
 * offerSaved(req, signin, here): req as xbind would offer it once the person
 * saved signin — their default for its coding agent — on the sheet: the
 * start's "Use my … sign-in for this session" line, unticked, and the trust
 * line where the tile asks for it (here: GET /agent/signins?tile=…'s
 * `here`). req as it was where a saved sign-in can't go into a session
 * there, and for one its coding agent refused or that expired (refusedAt,
 * expiresAt): it would not sign the session in.
 */
export function offerSaved(req, signin, here, now = Date.now()) {
  const s = sess(req);
  // (one its coding agent refused, or one expired, is no sign-in to offer: xbind offers none such either)
  if (!signin || !signin.default || req.kind !== 'session' || signin.refusedAt || (signin.expiresAt && signin.expiresAt <= now)) return req;
  const trust = here && !here.inject && here.trust && here.trust.allowed ? here.trust : null;
  if (here && !here.inject && !trust) return req;
  const offer = { signInId: signin.id, signInTrust: trust };
  const harnesses = harnessesOf(s).map((h) => (h.id === signin.harness ? { ...h, ...offer } : h));
  return { ...req, preview: { ...req.preview, session: { ...s, ...(s.provider === signin.harness ? offer : {}), ...(s.choices ? { choices: { ...s.choices, harnesses } } : {}) } } };
}

/**
 * startChips(req): a pending start as the batch's chips — the coding agent
 * it would run on and whether it asks ([] for anything else).
 */
export function startChips(req) {
  if (!req || req.kind !== 'session') return [];
  const s = sess(req);
  if (s.continue && s.continue.session) return contChips(s.continue);
  return [s.providerName || s.provider || '', s.model ? `model ${s.model}` : '', modeChip(s.asks === true)].filter(Boolean);
}

/**
 * signinDecision(req, pick): a start as picked (pickOf's, unless said) asks
 * its person something about its sign-in — the saved sign-in's tick, a
 * trust line, a sign-in first: its sheet draws a Sign-in row (sessionRows'
 * signin). A row of Approvals starts such a start only where that is
 * the saved sign-in's own tick and nothing else (signinTick): it draws the
 * tick itself, unticked (D267). Anything more — a trust line, a sign-in
 * first — is Deny and Review… there (D266). The one place that says it —
 * what else a start's sign-in asks, it asks here.
 */
export function signinDecision(req, pick = null) {
  if (!req || req.kind !== 'session') return false;
  const s = sess(picked(req, pick || pickOf(req)));
  if (signinWith(req, pick)) return !!s.signInTrust; // its Start accepts the sign-in (D268): only a trust line is left to ask
  return !!sessionRows({ ...req, preview: { ...req.preview, session: s } }).signin || !!s.signInTrust;
}

/**
 * signinWith(req, pick): the saved sign-in approving the start as picked
 * accepts (D268) — where xbind says its Start is the acceptance
 * (preview.session.signInWithStart) and names one for the coding agent
 * picked (signInId): {id, name, trust} — the chrome names it from the
 * person's own list by id; trust, the tile's trust question, a separate
 * answer (null none). null for anything else: a session the start
 * continues (it carries its own), a pick that names none, and a start an
 * older xbind filed (its line is ticked: signinTick).
 */
export function signinWith(req, pick = null) {
  if (!req || req.kind !== 'session' || sess(req).signInWithStart !== true) return null;
  const pk = pick || pickOf(req), s = sess(req);
  if (s.continue && s.continue.session && pk.cont && pk.harness === s.continue.provider) return null;
  const ps = sess(picked(req, pk));
  if (typeof ps.signInId !== 'string' || !ps.signInId) return null;
  return { id: ps.signInId, name: ps.providerName || ps.provider || 'coding agent', trust: ps.signInTrust && typeof ps.signInTrust === 'object' ? ps.signInTrust : null };
}

/**
 * signinTick(req, pick): the one sign-in decision a row of Approvals
 * takes itself (D267) — the saved sign-in's own tick, where it is ALL the
 * start as picked asks of its sign-in: xbind offers a saved sign-in
 * (signInId) and no trust line goes with it. {id, name, out}: the sign-in's
 * id (the chrome names it from the person's own list), the coding agent's
 * name, and out — that name where the start would begin signed out without
 * the tick (signedOutStart), '' where it runs either way. The row draws it
 * unticked, the sheet's words, and remembers nothing of it. null for
 * anything else.
 */
export function signinTick(req, pick = null) {
  if (!req || req.kind !== 'session' || sess(req).signInWithStart === true) return null; // (D268: its Start accepts it, no tick)
  const pk = pick || pickOf(req), s = sess(picked(req, pk));
  if (typeof s.signInId !== 'string' || !s.signInId || s.signInTrust) return null;
  return { id: s.signInId, name: s.providerName || s.provider || 'coding agent', out: signedOutStart(req, pk, null) };
}

/**
 * allowBase(req, pick, choice, duration, ticks): what an Allow sends before
 * the pick and the text (approveBody, for the start as picked: its
 * sign-in's tick counts only where the coding agent picked offers one) —
 * the sheet's Allow and a row's Start both build on it, with pickBody and
 * withSeenText (sheetBody), so a row and the sheet cannot drift (D266, D267).
 */
export function allowBase(req, pick, choice = 'once', duration = '', ticks = null) {
  return approveBody(pick ? picked(req, pick) : req, choice, duration, ticks);
}

// ---- a message to a tile agent that acts without asking ---------------------------------------------

/** signInIdOf(req): the saved sign-in a follow-up's session carries — a message's, a continue's — by id: the chrome names it from the person's own list ('' none). */
export function signInIdOf(req) {
  if (!req) return '';
  if (req.kind === 'message') return messageOf(req).signInId;
  const c = sess(req).continue;
  return req.kind === 'session' && c && c.session ? String(c.signInId || '') : '';
}

/** messageOf(req): a message request as xbind previews it — {session, provider, name, mode, model, text, signInId}. */
export function messageOf(req) {
  const m = (req && req.preview && req.preview.message) || {};
  return { session: String(m.session || ''), provider: String(m.providerName || m.provider || 'the tile agent'), mode: String(m.mode || ''), model: String(m.model || ''), text: String(m.text ?? ''),
    signInId: String(m.signInId || '') };
}

/** messageView(req): the sheet's rows for a message — {heading, agent: [chips], text, tip, label}. */
export function messageView(req) {
  const m = messageOf(req);
  return {
    heading: heading(req),
    title: needTitle(req),
    agent: [m.provider, m.mode ? `mode ${m.mode}` : '', modeChip(false), m.model ? `model ${m.model}` : '', m.signInId ? `uses your ${m.provider} sign-in` : ''].filter(Boolean),
    signInId: m.signInId,
    text: m.text,
    tip: 'Not sent if the session\'s mode or coding agent changed since.',
    label: 'Send',
  };
}

// ---- a follow-up allowed on its batch row (D251) -------------------------------------------------

/**
 * ROW_FIT_LINES, ROW_FIT_CHARS: a follow-up shown whole on its batch row —
 * at most 12 lines and 1,200 characters — so the usual short one is one
 * click (Send). A longer one shows ROW_LINES lines (at most ROW_CHARS
 * characters) and Show all; Send comes only once all of it is on screen
 * (D251 review H1).
 */
export const ROW_FIT_LINES = 12;
export const ROW_FIT_CHARS = 1200;
export const ROW_LINES = 3;
export const ROW_CHARS = 280;

// xbin's update brief opens with this line: the row leads with what follows (the goal), and shows the line after
// it, once the text is shown whole — only where xbind says xbin wrote it (briefBy), never by what the text says
const BRIEF_OPENING = 'This is a piece of work in this tile, handed to you by ';

/**
 * rowText(text, all, byXbin): a follow-up's text as its batch row shows it
 * — {whole, lead, opening, note, shown}. whole: all of it is shown (it
 * fits, or all) — lead, then opening (xbin's own brief's first paragraph,
 * its standing words, moved after the goal — only when byXbin: xbind says
 * xbin wrote it; '' otherwise) — and Send may be offered; otherwise lead is
 * its first lines and note says how long the text is. shown: the part of
 * the text on screen (all of it, or the first lines), what withSeenText
 * counts. Fitting counts lines at the line breaks a sheet draws as breaks
 * (\n: the others are drawn as escapes, reveal); whether it fits its box
 * on this screen is the row's to measure.
 */
export function rowText(text, all = false, byXbin = false) {
  const t = String(text ?? '');
  const chars = [...t].length, lines = t.split('\n').length;
  let lead = t, opening = '';
  const cut = t.indexOf('\n\n');
  if (byXbin && t.startsWith(BRIEF_OPENING) && cut > 0) {
    opening = t.slice(0, cut);
    lead = t.slice(cut).replace(/^\n+/, '');
  }
  const size = `${lines} ${lines === 1 ? 'line' : 'lines'}, ${chars.toLocaleString('en-US')} characters`;
  if (all || (lines <= ROW_FIT_LINES && chars <= ROW_FIT_CHARS)) return { whole: true, lead, opening, note: all && (lines > ROW_FIT_LINES || chars > ROW_FIT_CHARS) ? size : '', shown: t };
  let head = [...lead.split('\n').slice(0, ROW_LINES).join('\n')];
  if (head.length > ROW_CHARS) head = head.slice(0, ROW_CHARS);
  return { whole: false, lead: head.join(''), opening: '', note: size, shown: head.join('') };
}

/**
 * rowSeen(d, all): how much of a row's text was on screen as the row shows
 * it, what withSeenText counts — d: inPlace's or rowAllow's {text, byXbin,
 * standing?}: the part of the text shown (rowText) and, once that text is
 * whole, the standing lines drawn under it as one element (D270: xbin's
 * fixed lines, marked by xbind; closed or open) — then the whole brief. A
 * text without them is counted alone, as before.
 */
export function rowSeen(d, all = false) {
  const t = rowText(d.text, all, d.byXbin);
  return t.whole && d.standing ? d.text + d.standing : t.shown;
}

/**
 * inPlace(req): a follow-up its person can allow on its batch row — a
 * message to a tile agent's session, or a start that continues the agent's
 * own session there (D251 B2): {kind: 'message' | 'continue', title, chips,
 * text, byXbin, body, standing?} — body is what Send sends (POST …/approve), what the
 * sheet sends for it as preselected; the row adds how much of the text was
 * on screen when its person clicked (withSeenText, rowSeen); a continue's
 * text is its brief above xbin's standing lines where xbind marked them,
 * the lines its standing (D270: one element under the box; a message has
 * none); byXbin: xbind says xbin wrote the text (its update brief), so the row may
 * move its opening line (rowText). null for anything else, and for one the
 * sheet must show:
 * text that holds hidden characters, a conversation that read the web, a
 * start xbind offers no choices for, one on several tiles (each has a tick).
 */
export function inPlace(req) {
  if (!req || req.state !== 'pending' || (req.preview && req.preview.readWeb) || (req.kind === 'session' && isSet(req))) return null;
  const tile = String(req.tile || '').split('/').filter(Boolean).pop() || 'the tile';
  if (req.kind === 'message') {
    const m = messageView(req);
    return !m.text || reveal(m.text).hidden ? null : { kind: 'message', title: m.title, chips: m.agent, text: m.text, byXbin: false, body: { grant: 'once' } };
  }
  const s = sess(req), c = s.continue && s.continue.session ? s.continue : null;
  if (req.kind !== 'session' || !c || s.resume || !harnessesOf(s).length) return null;
  const r = sessionRows(req), text = r.brief;
  if (!text || reveal(text).hidden) return null;
  // (where xbind marked xbin's standing lines at its end, the row's text is what is above them and the lines are one
  // element under it — D270: rowSeen)
  return { kind: 'continue', title: `Continue the ${c.providerName || c.provider} session in ${tile}`, chips: contChips(c), text: r.standing ? r.briefText : text, byXbin: s.briefBy === 'xbin',
    body: { grant: 'once', ...pickBody(req, pickOf(req)) }, ...(r.standing ? { standing: r.standing } : {}) };
}

// ---- the one batch ------------------------------------------------------------------------------

/**
 * batch({requests, failed, changesets, sessions}, now): everything that
 * waits for the person, ONE row a pending act, oldest first — {kind:
 * 'request' | 'retry' | 'changeset' | 'session', id, title, chips, parts,
 * action, review, permits?, agentName?, at, waits?, inline?}. review: it
 * opens a review that Review all walks (a request's sheet, a plan's
 * review); retry: a start that was approved and didn't open, which the
 * person tries again; inline: a follow-up allowed on the row (inPlace) —
 * its action is Send, beside Deny and Review….
 */
export function batch({ requests = [], failed = [], changesets = [], sessions = [] } = {}, now = Date.now()) {
  const rows = [];
  for (const r of requests) {
    if (r.state !== 'pending') continue;
    const inline = inPlace(r);
    const title = inline ? inline.title : r.kind === 'message' ? messageView(r).title : needTitle(r);
    const named = r.kind === 'session' && isSet(r) ? [String(sess(r).name || '')].filter(Boolean) : []; // (on several tiles: what it is called, beside how many)
    rows.push({ kind: 'request', id: r.id, title, chips: inline ? inline.chips : startChips(r), signInId: signInIdOf(r), parts: [...named, ...askedParts(r, now)], action: inline ? 'Send' : 'Review…', review: true,
      at: toMs(r.created), ...(inline ? { inline } : {}) });
  }
  for (const r of failed) {
    if (r.state !== 'failed' || !(r.failure && r.failure.retry)) continue;
    rows.push({ kind: 'retry', id: r.id, title: `Didn't start: ${needTitle(r)}`, chips: [], parts: [String(r.failure.why || ''), 'approved by you'].filter(Boolean), action: TRY_AGAIN, review: false, at: toMs(r.created) });
  }
  for (const c of changesets) {
    for (const it of c.state === 'proposed' ? [] : c.items || []) {
      if (it.result !== 'waiting' || !it.wait) continue;
      const u = toMs(it.wait.until);
      rows.push({ kind: 'changeset', id: c.id, waits: true, title: `Waiting: ${it.line || 'a line of your plan'}`, chips: [], review: false, action: 'Open', at: toMs(c.decided || c.created),
        parts: [it.wait.held ? `not bound: ${it.wait.held}` : `xbin applies it once ${waitWhat(it.wait)}`, u > now ? `lapses in ${left(u - now)}` : ''].filter(Boolean) });
    }
    if (c.state !== 'proposed') continue;
    const w = needChangeTitle(c), e = toMs(c.expires);
    const danger = dangerOf(c); // a plan that disables or deletes a tile says what it asks, in the danger tone (D353)
    rows.push({ kind: 'changeset', id: c.id, title: danger.length ? DANGER.need(c) : w.title, chips: [], review: true, action: 'Review…', at: toMs(c.created),
      ...(danger.length ? { danger: danger[0].kind === 'tile.delete' ? 'delete' : 'disable' } : {}),
      // (a proposal's notes, each its own element, as the shared words give them)
      parts: [...(w.parts || []), e > now ? `expires in ${left(e - now)}` : ''].filter(Boolean) });
  }
  for (const s of sessions) {
    if (s.needsSignin && s.origin === 'agent') { // signed out: only its person can sign it in (D267) — Sign in… opens its card in the tile's Agent tab
      const tile = s.cwd || s.tile || '', name = s.providerName || PROVIDER_NAMES[s.provider] || s.provider || 'The tile agent';
      rows.push({ kind: 'session', id: s.id, tile, title: `${name} on ${tile || 'a tile'} needs you to sign in`, chips: ['started by your agent'],
        parts: ['only you can sign in', 'its brief is sent once you do'], action: 'Sign in…', review: false, signin: true, at: toMs(s.waitingSince || s.updated || s.created) });
      continue;
    }
    if (!(s.pending > 0 || s.questions > 0 || s.status === 'waiting_permission')) continue;
    const t = isSeveral(s) ? s.name || setName(s.tiles) : String(s.cwd || s.tile || '').split('/').filter(Boolean).pop() || 'A tile';
    const name = s.providerName || s.provider || 'the tile agent';
    rows.push({ kind: 'session', id: s.id, tile: s.cwd || s.tile || '', title: `${t[0].toUpperCase()}${t.slice(1)}: ${name} ${s.questions > 0 ? 'asks a question' : 'asks permission'}`,
      chips: [...(isSeveral(s) ? [tilesWord(s.tiles.length)] : []), ...(s.origin === 'agent' ? ['started by your agent'] : [])], parts: [], action: 'Open', review: false, at: toMs(s.waitingSince || s.updated || s.created),
      permits: !(s.questions > 0) && (s.pending > 0 || s.status === 'waiting_permission'), agentName: name });
  }
  return rows.sort((a, b) => a.at - b.at);
}

// ---- the sheet's own words, and the app's row (D253) ---------------------------------------------

/**
 * SHEET: the words xbin's approval sheet says around a text it sends — the
 * web's and the app's (D253): what holds Allow back while some of the text
 * isn't on screen, what is sent, and the rows of a message.
 */
export const SHEET = Object.freeze({
  unread: 'Show all of the text to allow it',
  reachEnd: 'Scroll to the end of the text to allow it',
  sent: 'sent exactly like this',
  sentOnce: 'sent exactly like this, once',
  whereItGoes: 'Where it goes',
  agentRow: 'Tile agent',
  messageRow: 'Message',
  details: 'Details',
  opensWith: 'It opens with: ', // (a row: xbin's own brief's opening paragraph, after the goal — rowText)
  // the app's, where its workspace's xbind is older than what it would have to say (GET /delegate/state takes)
  olderXbind: "This xbin is out of date: update it, or use the web",
});

/**
 * sheetHeading(req, view): the sheet's heading — {before, strong, after}:
 * a message's; a start the person continues (view.continuing: startView's)
 * "Continue the session in …?"; a start that failed and may be tried again
 * "Try again to start a tile agent in …?"; else the request's own heading.
 */
export function sheetHeading(req, view = null, on = undefined) {
  if (isSet(req)) return setHeading(req, on, !!(view && view.continuing)); // (on: how many tiles are left ticked)
  const h = heading(req);
  if (req.kind !== 'session') return h;
  if (view && view.continuing) return { before: 'Continue the session in ', strong: h.strong, after: '?' };
  if (req.state === 'failed' && req.failure && req.failure.retry) return { before: 'Try again to start a tile agent in ', strong: h.strong, after: '?' };
  return h;
}

/**
 * APP_ROW_LINES, APP_ROW_CHARS: a follow-up the xbin app allows on its Needs
 * you row (D253) — one inPlace allows, short enough for a phone's list row
 * to show whole at an ordinary text size: at most 6 lines and 400
 * characters. Any other opens the sheet (and the app's row never offers
 * Send at an accessibility text size).
 */
export const APP_ROW_LINES = 6;
export const APP_ROW_CHARS = 400;

/** appRowFits(text): the app's row shows all of text (APP_ROW_LINES, APP_ROW_CHARS; lines at the breaks a sheet draws as breaks). */
export function appRowFits(text) {
  const t = String(text ?? '');
  return t.split('\n').length <= APP_ROW_LINES && [...t].length <= APP_ROW_CHARS;
}

/** appInPlace(req): inPlace(req) where the app's row may allow it — its text fits the row (appRowFits) — else null. */
export function appInPlace(req) {
  const x = inPlace(req);
  return x && appRowFits(x.text) ? x : null;
}

/** batchTitle(rows): the batch's title and its count, apart: {title: 'Pending', count} — the first part of the Approvals panel (D412). */
export const batchTitle = (rows) => ({ title: 'Pending', count: rows.length, reviewAll: rows.filter((r) => r.review).length > 1 ? 'Review all' : '' });

/** sessionAgentLine(req): sessionRows' agent line for a picked start, unchanged for the rest (re-exported for the sheet). */
export { sessionRows };

/** The Approvals panel's two tips (D414), and where the docs have the rest: in-step with the conversations, nothing dismissed. */
export const PENDING_TIP = 'Oldest first. One goes when you decide it, or when your agent withdraws it.';
export const STANDING_TIP = 'What your agent does without asking. Take back also stops a change running under it.';
export const APPROVALS_DOC = '/docs/workspace-agent.md#approvals';
