// model/why.js — "Why?" on an agent message in the native view (D355, D356):
// the words and shapes of an analysis of kind `why` about one message of
// this conversation, asked from the message's ⋯ in the app (the web asks it
// in the debugger's Analyses view: /vendor/trace/views/analyses.js). The
// screen is native/why.js; the routes are this instance's own
// (API.md §Diagnose context: GET /runs/{id}/trace/head, …/analyses,
// POST …/analyses, GET …/analyses/{aid}, POST …/analyses/{aid}/stop; the
// shapes are /docs/protocol/trace.md's). Pure: no DOM, no lit, no network.
//
// The words are the web debugger's (analyses.js `REFUSED`, `budgetWords`,
// `usedWords`, the end of `start`; words.js `tok`) — hack/agent-template-
// native-why.test.mjs holds them to it. Models and budgets are the server's
// offer, never this file's.

/** The screen's own words (the rest is the web debugger's, below). */
export const WHY_WORDS = Object.freeze({
  item: 'Why?',
  title: 'Why?',
  question: 'Why did the agent write this here?', // the question it starts with (the app's compact sheet's)
  label: 'Your question',
  ask: 'Ask',
  stop: 'Stop',
  about: 'About this message',
  answer: 'The answer',
  loading: 'loading…',
  empty: 'Say what you want to know: the question is what the analyst answers.',
  noRequests: 'Nothing to analyse: no request of this trajectory was seen.',
  notSupported: 'not supported by the request',
  nothing: 'It wrote nothing.',
  predates: 'This agent\'s backend predates the debugger: update the template to ask why.',
  notStarted: 'It didn\'t start.',
  rejected: 'Citations the host rejected',
});

/** A refused analysis (analyses.js `REFUSED`). */
export const REFUSED = Object.freeze({
  unsupported: 'Analyses are not served for this trajectory',
  forbidden: 'You may read this trajectory, but starting an analysis is a participant\'s.',
});

/** A refused list or start in its own words (analyses.js `refusedWords`): unsupported leads with that it isn't served, then the source's why. */
export function refusedWords(code, why) {
  if (code === 'unsupported') return `${REFUSED.unsupported}${why ? `: ${why}` : '.'}`;
  return why || REFUSED[code] || '';
}

/** 1234 → "1.2k", 1234567 → "1.23M"; -1 or null → "–" (/vendor/trace/words.js `tok`). */
export function tok(v) {
  if (v === null || v === undefined || v < 0 || !Number.isFinite(v)) return '–';
  if (v < 1000) return String(Math.round(v));
  if (v < 10000) return `${(v / 1000).toFixed(1)}k`;
  if (v < 999500) return `${Math.round(v / 1000)}k`;
  if (v < 1e7) return `${(v / 1e6).toFixed(2)}M`;
  return `${(v / 1e6).toFixed(1)}M`;
}

/** What an AnalysisBudget comes to, in words (analyses.js `budgetWords`). */
export const budgetWords = (b) => (b ? `up to ${b.calls} model calls and ${tok(b.tokens)} prompt tokens${b.windows ? `, ${b.windows} windows read side by side` : ''}` : '');
/** What it has spent (analyses.js `usedWords`). */
export const usedWords = (u, b) => (u ? `${u.calls}${b ? ` of ${b.calls}` : ''} calls, ${tok(u.tokens)} tokens` : '');

/** The model an analysis asks: the one the offer names first, else its default (never one it doesn't name). */
export const pickModel = (offer) => (offer && Array.isArray(offer.models) && offer.models.length ? String(offer.models[0]) : (offer && offer.model) || '');

/** The line said before it starts: the model, then what it may spend, on whose quota. */
export function offerWords(offer) {
  const m = pickModel(offer);
  return { model: m ? `Model: ${m}` : '', budget: offer && offer.why ? `Asking why: ${budgetWords(offer.why)}. On your quota.` : '' };
}

/** A message block's id (`m<row id>`, model/fold.js) as the trace's message id; '' for none. */
export const msgIdOf = (b) => { const m = /^m(\d+)$/.exec(String((b && b.id) || '')); return m ? m[1] : ''; };

/** The AnalyseReq of "Why?" about message `msg`: the question (cut where the protocol's limit would), the model. */
export function whyRequest({ question, model, msg }) {
  const req = { kind: 'why', target: msg ? { msg: String(msg) } : {}, question: String(question || '').trim().slice(0, 4000) };
  if (model) req.model = model;
  return req;
}

/**
 * refusalWords(status, body, head): why it can't be asked here, or '' when
 * it can — a refused read in the web's words, a head that says no
 * (Caps.analyse false) as the web says it, a backend without the routes as
 * the debugger says it.
 */
export function refusalWords(status, body, head) {
  if (status && status !== 200) {
    const code = body && body.code;
    if (status === 404 && !code) return WHY_WORDS.predates;
    return refusedWords(code, (body && body.error) || '') || `HTTP ${status}`;
  }
  if (head && !(head.caps && head.caps.analyse)) return head.source === 'acp' ? WHY_WORDS.noRequests : REFUSED.forbidden;
  return '';
}

/** Still working: the one working mark and Stop. */
export const running = (a) => !!a && (a.status === 'queued' || a.status === 'running');

/** What a run that ended badly says (analyses.js `start`), '' for none. */
export function endWords(a) {
  if (!a || (a.status !== 'error' && a.status !== 'stopped')) return '';
  return `${a.kind === 'overview' ? 'The overview' : 'The answer'} ${a.status === 'stopped' ? 'was stopped' : 'failed'}: ${a.error || 'the analyst wrote nothing'}`;
}

/** The line while it runs: "Asking: <progress>, 2 of 6 calls, 12k tokens". */
export const progressWords = (a, budget) => `Asking: ${(a && (a.progress || a.status)) || 'starting'}${a && a.used ? `, ${usedWords(a.used, budget)}` : ''}`;

/** The newest analysis of kind why about message `msg` in a list (newest first), or null. */
export const priorWhy = (items, msg) => (Array.isArray(items) ? items.find((a) => a && a.kind === 'why' && a.target && String(a.target.msg || '') === String(msg)) : null) || null;

/** A citation's mark (analyses.js `citeView`): verified, verified and moved, or not. */
export const citeMark = (c) => (c && c.ok ? (c.fixed ? 'verified, moved' : 'verified') : WHY_WORDS.notSupported);

/**
 * claimsOf(a): the answer's claims, each {text, supported, cites} — every
 * citation {quote, ok, mark} (a claim without a verified one is "not
 * supported by the request": `supported` false; absent, a claim is
 * supported when a citation is `ok`).
 */
export function claimsOf(a) {
  const claims = (a && a.answer && Array.isArray(a.answer.claims)) ? a.answer.claims : [];
  return claims.map((c) => {
    const cites = (Array.isArray(c && c.cites) ? c.cites : []).filter((x) => x && String(x.quote || '').trim())
      .map((x) => ({ quote: String(x.quote), ok: !!x.ok, mark: citeMark(x) }));
    const supported = typeof c.supported === 'boolean' ? c.supported : cites.some((x) => x.ok);
    return { text: String((c && c.text) || ''), supported, cites };
  });
}

/** The citations the host rejected in the last round (analyses.js `rejected`), each {quote, why}. */
export const rejectedOf = (a) => (a && Array.isArray(a.rejected) ? a.rejected : []).filter((c) => c && String(c.quote || '').trim())
  .map((c) => ({ quote: String(c.quote), why: String(c.why || '') }));

/**
 * quoteMd(s): markdown that shows `s` verbatim as a block quote — every
 * ASCII punctuation mark escaped (CommonMark lets each be), a line's leading
 * blanks dropped (they would make a code block), each line quoted.
 */
export function quoteMd(s) {
  return String(s || '').split(/\r\n|\r|\n/).map((l) => `> ${l.replace(/^[ \t]+/, '').replace(/[!-/:-@[-`{-~]/g, (c) => `\\${c}`)}`).join('\n');
}

/** A message's beginning, for the screen's "About this message" (one paragraph, cut). */
export const aboutText = (text, n = 280) => { const t = String(text || '').replace(/\s+/g, ' ').trim(); return t.length > n ? `${t.slice(0, n - 1)}…` : t; };
