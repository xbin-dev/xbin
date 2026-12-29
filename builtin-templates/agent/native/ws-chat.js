// native/ws-chat.js — a workspace agent's conversation in the app (D233): the
// transcript — the run's rows (native/blocks.js) with the agent's own cards
// set where the conversation made them (ws/place.js compose, the same
// placing the web page draws) — and the composer with its context chip,
// quick replies. The words are ws/words.js; what happens on a tap
// is the store's (ws/store.js), shared with the web page.
//
// Nothing here grants. A request and an admin change set are a `request`
// node: the tile names xbind's id, THE APP draws the card and its Review…
// from xbind's own reading and presents its own sheet. A tile agent is a
// `session` node the app draws from xbind's session directory. A brief's
// "Review and start…" files the request and asks the app's chrome to open
// it (xbin.native.agent); there is no Allow, Deny or Resume in this file.
//
// Older apps: every node of vocabulary D233 is asked for first
// (xbin.native.supports) and has a fallback the app can draw — a notice
// for a request or a tile agent, markdown and composer chips for a card,
// the rev-1 question and plan, a plain composer. So is D324's: without
// `muted` the summarised turns are not kept (the store's `summarised` is
// off: today's view), without `live` a card has no mark (its words say it);
// `muted` goes on a `request` (rev 3) or a `session` (rev 2) only where the
// app draws it.
//
// Summarised turns (D322, D324): a row the fold flags `summarised` is drawn
// `muted` — the person's words, the agent's, its thinking and tool calls,
// the decided cards set at their turn's end. What still waits for the person
// is never set there (ws/place.js keeps it at the tail, in full); a question
// asked there that nobody answered takes no answer (`stale`: its choices
// shown as words, nothing to tap). The compaction's line says the web's two
// sentences and folds the summary the agent works from ("Show the summary").
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx, fail } from './ui.js';
import { markCrowd } from '../model/crowd.js';
import { isOpen, setOpen, thinkTpl, assistantTpl, draftTpl, noticeTpl, toolTpl, agentTpl, copyTpl, moreTpl } from './blocks.js';
import { winOf, more, anchors, scrolled, edge, pillOf, jump } from './win.js';
import { W, aboutOf, aboutLabel, agentCard, requestCard, briefCard, refusalCard, possessive, compactedLine, compactedNext, compactedFrom, failureLines, updateMarks, updateMark } from '../ws/words.js';
import { UPDATES } from '../ws/place.js';
import { figures } from '/vendor/chat/gauge-model.js';
import * as dock from '../ws/dock.js';
import { reviewable } from '../ws/store.js';
import { didOf } from './compacted.js';
import { isUndone, tokensOf } from '../model/compacted.js';
import * as cmds from './ws-commands.js';
import { folds } from './caps.js';
import { foldRows, drawRow } from './ws-rows.js';
import { latestOf, asksMore, moreAsked } from './win.js';

/** has(name, rev): the app draws this primitive at this revision (or lists this feature). */
export const has = (name, rev = 1) => { try { return !!native.supports?.(name, rev); } catch { return false; } };
/** compact(): a phone's width (an app that doesn't say is drawn as one). */
export const compact = () => { try { return native.width !== 'regular'; } catch { return true; } };

// What the app has of vocabulary D233. The three card nodes are a
// transcript's children only from its rev 3.
const T3 = () => has('transcript', 3);
const CARD = () => has('card') && T3();
const REQUEST = () => has('request') && T3();
const SESSION = () => has('session') && T3();
// request rev 2 (D302): the approval that waits docks above the composer, where the input is
const DOCK = () => has('request', 2) && T3();
const D233 = () => has('card') || has('connection');
/**
 * MUTED(): the app draws a summarised turn quieter (D324: `muted` on
 * message, thinking, toolcard, card) — the view keeps those turns (the
 * store's `summarised`). An app before it gets today's view.
 */
export const MUTED = () => has('message', 2) && has('thinking', 2) && has('toolcard', 2) && has('card', 2) && T3();
// D324: a card's live mark (D313) — work going on for it, or it waits for the person
const LIVE = () => has('card', 2);
const muted = (on) => (on && MUTED() ? true : nothing);
// …and the app's own cards of a summarised turn, as quiet as the rows around them (request rev 3, session rev 2)
const mutedReq = (on) => (on && has('request', 3) ? muted(on) : nothing);
const mutedSession = (on) => (on && has('session', 2) ? muted(on) : nothing);

// the web's glyph names → the vocabulary's icons (an older app has no plug or tick boxes)
const ICON = { signal: 'network', grid: 'box', compact: 'archive', stop: 'stop', 'chevron-down': 'expand' };
export const ico = (name) => {
  if (!name) return nothing;
  if (name === 'plug') return D233() ? 'plug' : 'link';
  return ICON[name] || name;
};
const TONE = { bad: 'danger', warn: 'warn', ok: 'ok' };
export const tone = (t) => TONE[t] || nothing;

// The store this view draws (native/ws.js binds it), and the cards' buttons
// an app without `card` shows as composer chips (collected per draw).
let st = null;
let late = [];
export function bind(store) { st = store; }

// ---- cards -----------------------------------------------------------------------------------

// cardTpl(c): a card of the tile's own — c: {key, title, subtitle, icon,
// tone, badge, note, parts, buttons, live, muted, key}. parts: {text, style?,
// tone?, mono?} | {caption} | {field: {label, value, input}} | {picker:
// {label, value, options, change}} | {notice: {tone, text}}; buttons:
// {label, role?, icon?, tap, disabled?}; live: the host block's live state
// (ws/place.js liveOf: 'agent' | 'needs' | ''), its mark where the app draws
// one (D313, D324); muted: a card of a summarised turn; key: its node's key
// (a tile agent's: what Show in conversation scrolls to). Without `card`:
// its words as markdown, its buttons among the composer's chips.
function cardTpl(c) {
  const parts = (c.parts || []).filter(Boolean);
  const buttons = (c.buttons || []).filter(Boolean);
  if (!CARD()) {
    const md = [c.title ? `**${c.title}**${c.badge ? ` — ${c.badge}` : ''}` : '', c.subtitle || '',
      ...parts.map((p) => (p.caption ? `_${p.caption}_` : p.field ? `_${p.field.label}_: ${p.field.value || '—'}` : p.notice ? p.notice.text : p.picker ? '' : p.text || '')),
      c.note || ''].filter(Boolean).join('\n\n');
    for (const b of buttons) if (!b.disabled) late.push(b);
    return html`<markdown source=${md}/>`;
  }
  return html`<card key=${c.key || nothing} title=${c.title || nothing} subtitle=${c.subtitle || nothing} icon=${c.icon ? ico(c.icon) : nothing} tone=${c.tone || nothing}
      badge=${c.badge || nothing} note=${c.note || nothing} muted=${muted(c.muted)} live=${c.live && LIVE() ? c.live : nothing}>
    ${parts.map(partTpl)}
    ${buttons.map((b) => html`<button role=${b.role || nothing} icon=${b.icon ? ico(b.icon) : nothing} ?disabled=${!!b.disabled} @tap=${b.tap}>${b.label}</button>`)}
  </card>`;
}
function partTpl(p) {
  if (p.caption) return html`<text style="caption" tone="muted">${p.caption}</text>`;
  if (p.field) return html`<field kind="multiline" label=${p.field.label} value=${p.field.value} @input=${p.field.input}/>`;
  if (p.picker) return html`<picker label=${p.picker.label} style="menu" value=${p.picker.value} options=${p.picker.options} @change=${p.picker.change}/>`;
  if (p.notice) return html`<notice tone=${p.notice.tone || 'info'} text=${p.notice.text}/>`;
  return html`<text style=${p.style || nothing} tone=${p.tone || nothing} ?mono=${!!p.mono} selectable>${p.text}</text>`;
}

// ---- a request for the person's approval, a tile agent: the app's own nodes --------------------------

const KINDS = ['call', 'session', 'template', 'changeset'];

// requestTpl: a request xbind holds is the app's to draw, by id. One the
// brief's own button confirms (no id of xbind's) is a line of this view's.
function requestTpl(q, o = {}) {
  const w = requestCard(q, Date.now(), st.tileName);
  if (!reviewable(q)) {
    const local = w.local && w.waits;
    return cardTpl({ icon: local ? 'shield' : w.glyph, tone: local ? nothing : tone(w.tone), title: local ? W.readyToStart : w.head, subtitle: w.what,
      parts: [w.result ? { text: w.result } : null, w.line && !local ? { text: w.line, style: 'footnote', tone: 'muted' } : null], note: local ? W.startFromBrief : '', ...o });
  }
  // withdrawn because its person wrote instead of deciding it (D335): this view's own card — xbind's reading, which the
  // app draws a `request` from, says the agent withdrew it and not why (as a session the agent ended, D321)
  if (q.state === 'withdrawn' && q.by === 'person' && CARD()) {
    return cardTpl({ icon: w.glyph, title: w.head, subtitle: w.what, ...o });
  }
  const again = w.button === W.askAgain ? cardTpl({ buttons: [{ label: W.askAgain, tap: () => st.send(`Please ask again: ${q.title || w.what}`) }] }) : nothing;
  // the one docked above the composer (D302) is a quiet line here: the dock is where it is reviewed
  // (in a summarised turn: quiet, as the rows around it — what still waits is never placed there, and the app draws one in full anyway)
  if (REQUEST()) return html`<request id=${q.ref} kind=${KINDS.includes(q.kind) ? q.kind : 'call'} docked=${(q.ref && q.ref === dockedRef()) || nothing} muted=${mutedReq(o.muted)}/>${again}`;
  // an app from before the node can't review it: say so; what came of a decided one is words
  return w.waits ? html`<notice tone="warn" title=${W.updateToReview} text=${w.what}/>`
    : html`<notice tone=${w.tone === 'bad' ? 'danger' : w.tone === 'ok' ? 'ok' : 'muted'} title=${w.head} text=${[w.what, w.line, w.result].filter(Boolean).join('. ')}/>`;
}

// how many tiles it is on, a line of its own (null on one: D441)
const onPart = (w) => (w.on ? { text: w.on, style: 'footnote', tone: 'muted' } : null);

// sessionTpl: a tile agent the agent started. Its session is the app's to
// draw (xbind's directory; Open goes to the app's agent screen); before it
// has one, and in an app from before the node, its words.
function sessionTpl(a, o = {}) {
  // ended by the workspace agent itself (session_end, D321): this view's own card — xbind's session directory, which the
  // app draws a `session` from, says "finished" for it and not who ended it — with Open, the app's agent screen
  const endedHere = a.status === 'ended' && a.endedBy === 'agent';
  // (keyed: the bar's tile agents show their card in the conversation by it, D313)
  if (a.session && SESSION() && !(endedHere && CARD())) return html`<session key=${'agent-' + a.id} id=${a.session} tile=${a.tile || nothing} muted=${mutedSession(o.muted)}/>`;
  const w = agentCard(a, Date.now(), st.tileName);
  if (a.session && endedHere) {
    return cardTpl({ key: 'agent-' + a.id, icon: w.glyph, title: w.title, subtitle: w.harness, badge: w.word, parts: [onPart(w), w.line ? { text: w.line } : null],
      buttons: [{ label: w.button, icon: 'external', tap: () => st.chrome(dock.openSession(a.session, a.tile)) }], ...o });
  }
  // (before it has a session: its tile, and its coding agent apart — no "·" in new UI)
  if (!a.session) return cardTpl({ key: 'agent-' + a.id, icon: w.glyph, tone: tone(w.tone), title: w.title, subtitle: w.harness, badge: w.word, parts: [onPart(w), w.line ? { text: w.line } : null], note: w.note, ...o });
  const fails = failureLines(a).map((l) => `${l.when} ${l.error}: ${[l.mark.word, l.mark.at, l.mark.how].filter(Boolean).join(', ')}.`); // (D334)
  return html`<notice tone=${w.waits ? 'warn' : 'muted'} title=${`${w.title} (${w.harness}): ${w.word}`} text=${[w.on ? `On ${w.on}.` : '', w.line, w.note, ...fails, 'Open it from the tile.'].filter(Boolean).join(' ')}/>`;
}

// ---- the brief ("scope, then hand off") ----------------------------------------------------------

function briefTpl(blk, o = {}) {
  const b = blk.data;
  const w = briefCard(b, st.tileName, st.startDefaults(b));
  const bag = st.bag(blk.k);
  const editing = !!bag.editing && w.editable && CARD();
  const save = async () => {
    bag.busy = true; bag.err = ''; st.S.rev++; ctx.paint();
    const err = await st.briefSave(b, bag.vals || {});
    bag.busy = false; bag.err = err || '';
    if (!err) { bag.editing = false; bag.vals = null; }
    ctx.paint();
  };
  const start = async () => {
    bag.busy = true; bag.err = ''; ctx.paint();
    bag.err = (await st.briefStart(b)) || '';
    bag.busy = false; ctx.paint();
  };
  const fields = w.fields.flatMap((f) => (editing
    ? [{ field: { label: f.label, value: (bag.vals || {})[f.key] || '', input: (e) => { bag.vals[f.key] = e.value; } } }]
    : [{ caption: f.label }, { text: f.value || '—' }]));
  const buttons = editing
    ? [{ label: 'Save', role: 'primary', disabled: bag.busy, tap: save }, { label: 'Cancel', disabled: bag.busy, tap: () => { bag.editing = false; bag.vals = null; ctx.paint(); } }]
    : [w.button ? { label: w.button, role: 'primary', icon: w.button === W.start ? 'play' : 'shield', disabled: bag.busy || w.none || (st.offline() && w.button !== W.start), tap: start } : null,
      // ONE item a pending start (D250): the marker opens the app's own approval of it — never an Allow of its own. The
      // card says that it waits (a line of its own, below) and the button "Show it" (D302: the card sits at the end of
      // its turn, nothing above it to point at — the web's waitingLine)
      w.waiting ? { label: W.markerShow, role: 'plain', icon: 'shield', disabled: st.offline(), tap: () => st.review(w.request) } : null,
      w.editable && CARD() ? { label: 'Edit', icon: 'pencil', role: 'plain', tap: () => { bag.vals = Object.fromEntries(w.fields.map((f) => [f.key, f.value])); bag.editing = true; ctx.paint(); } } : null];
  return cardTpl({ icon: 'doc', title: w.title, badge: w.status,
    parts: [{ caption: w.by }, ...(w.tiles.length ? [{ caption: 'Tiles' }, ...w.tiles.map((t) => ({ text: t.why ? `${t.name}: ${t.why}` : t.name }))] : []), ...fields, bag.err ? { notice: { tone: 'danger', text: bag.err } } : null,
      // what it would run on, a fact an element (D250: never one line joined with "·"); the person picks on the approval
      ...(w.editable && w.chips.length ? [{ caption: 'Runs on' }, ...w.chips.map((c) => ({ text: c.text, style: 'footnote', tone: c.tone === 'bad' ? 'danger' : c.tone === 'ok' ? 'ok' : 'muted' }))] : []),
      ...(w.waiting ? [{ text: W.marker, style: 'footnote', tone: 'warn' }, ...w.parts.map((p) => ({ text: p, style: 'footnote', tone: 'muted' }))] : []),
      w.outcome ? { text: w.outcome, style: 'footnote' } : null,
      w.signin ? { notice: { tone: 'warn', text: w.signin.elsewhere } } : null], // the app has no sign-in card: say so (D230)
    buttons, ...o });
}

// ---- xbin's refusals, a redirect, a "can't" ---------------------------------------------------------

const WAYS = {
  scope: () => ({ label: 'Open scope', tap: () => st.openScope({}) }),
  model: () => ({ label: 'Change the model…', tap: () => st.openScope({ models: true }) }),
  whatCan: () => ({ label: W.whatCanItDo, tap: () => st.showWhatCan() }),
};
function refusalTpl(f, o = {}) {
  const r = refusalCard(f, st.tileName);
  if (r.quiet) return html`<step glyph="–" tone="muted" text=${r.text}/>`; // (a quiet line's mark, as a quiet step's elsewhere)
  return cardTpl({ icon: r.icon, tone: r.kind === 'policy' || r.kind === 'taint' ? 'warn' : nothing, title: r.title,
    parts: [r.text ? { text: r.text } : null], note: r.note || '',
    buttons: r.ways.map((x, i) => ({ ...WAYS[x](), ...(i === 0 ? { role: 'primary' } : {}) })), ...o });
}

// a request about code: the tile's own agent takes it as written (the app opens a new session of it, the words
// as its draft — nothing is sent), or the person says the outcome
function redirectTpl(d, o = {}) {
  const tile = d.tile ? st.tileName(d.tile) || d.tile : '';
  return cardTpl({ icon: 'code', title: 'Your agent doesn’t edit code',
    parts: [d.question ? { text: d.question } : null],
    // (asked in a summarised turn and never answered: it takes no answer now, D322)
    note: d.waits ? '' : d.answer != null ? 'You answered in the conversation.' : d.stale ? W.staleQuestion : W.replaced,
    buttons: d.waits ? [tile ? { label: `Hand this to ${possessive(tile)} own agent`, icon: 'external', tap: () => st.chrome(dock.openSession('new', d.tile, d.draft)) } : null,
      { label: 'Tell me the outcome instead', icon: 'pencil', tap: () => st.fill('The outcome I want: ') }] : [], ...o });
}

// what it can't do, and the nearest things it can (each a reply)
function cantTpl(d, o = {}) {
  return cardTpl({ icon: 'info', title: 'Can’t do this', parts: [d.question ? { text: d.question } : null],
    note: d.answer != null ? `You answered: ${d.answer}` : d.stale ? W.staleQuestion : '',
    buttons: [...(d.waits ? d.choices.map((c) => ({ label: c, tap: () => st.send(c) })) : []), ...(o.muted ? [] : [WAYS.whatCan()])], ...o });
}

// ---- the plan, a question ------------------------------------------------------------------------

// planTpl: the session's plan — numbered steps, each tagged with what it does or where it stands (plan rev 2);
// an app of rev 1 gets the tag in the step's line and the note under the list.
function planTpl(p) {
  if (has('plan', 2)) {
    const tags = p.entries.map((e) => ({ text: (e.tag && e.tag.text) || '', ...(e.tag && e.tag.icon ? { icon: ico(e.tag.icon) } : {}), ...(e.tag && TONE[e.tag.tone] ? { tone: TONE[e.tag.tone] } : {}) }));
    return html`<plan title=${p.title || 'Plan'} ?numbered=${!!p.numbered} entries=${p.entries.map((e) => ({ text: e.content, status: e.status }))} tags=${tags}
      note=${p.note || nothing} meta=${p.meta || nothing}/>`;
  }
  return html`<plan entries=${p.entries.map((e, i) => ({ text: `${p.numbered ? `${i + 1}. ` : ''}${e.content}${e.tag && e.tag.text ? ` (${e.tag.text})` : ''}`, status: e.status }))}/>
    ${p.note ? html`<text style="footnote" tone="muted">${p.note}</text>` : nothing}`;
}

// askTpl: the agent's question (ws/place.js askBlock). Its choices are rows with "Something else" riding on them
// (question rev 2; rev 1: a menu and a field); the answer is the person's next message, and Skip is never consent.
function askTpl(a, past = false) {
  if (a.action === 'cancel') return html`<step glyph="?" tone="muted" text=${`${a.message} (${W.replaced})`}/>`;
  // in a summarised turn (D322): read, never answered here — asked and not answered, it takes no answer now (its
  // choices as words, nothing to tap); answered, what was answered
  if (past) {
    const choices = a.schema ? a.schema.properties.answer.enum || [] : [];
    const answer = a.action === 'accept' ? String((a.content && (a.content.answer || a.content.other)) || '') : '';
    return cardTpl({ icon: 'question', title: a.message, muted: true,
      parts: answer ? [{ text: `You answered: ${answer}`, style: 'footnote' }] : choices.map((c) => ({ text: c, style: 'footnote', tone: 'muted' })),
      note: answer ? '' : W.staleQuestion });
  }
  if (a.mode !== 'form') return a.action ? nothing : cardTpl({ icon: 'question', title: a.message, note: W.answerBelow });
  const q2 = has('question', 2);
  const choices = a.schema.properties.answer.enum || [];
  const schema = { type: 'object', properties: {
    answer: { type: 'string', title: q2 ? '' : 'Choose', enum: choices },
    other: { type: 'string', title: W.somethingElse, description: W.somethingElseHint },
  } };
  const answer = (e) => { const c = (e && e.content) || {}; const text = String(c.other || c.answer || '').trim(); if (text) st.send(text); };
  return html`<question title=${a.message} schema=${schema} settled=${a.action === 'accept' ? a.content || {} : nothing}
    style=${q2 ? 'rows' : nothing} other=${q2 ? { answer: 'other' } : nothing} submitLabel=${q2 ? W.answer : nothing} skipLabel=${q2 ? W.skip : nothing}
    @submit=${a.action ? nothing : answer} @skip=${a.action ? nothing : () => st.send(W.skipSent)}/>`;
}

// ---- a block the conversation placed: a card of the agent's, the plan, a question -----------------------

// (past: placed in a summarised turn's row — drawn quieter, and a question there takes no answer)
function placedTpl(b, past = false) {
  if (b.kind === 'plan') return planTpl(b);
  if (b.kind === 'ask') return askTpl(b, past);
  if (b.kind !== 'host') return nothing;
  // a host block says its live state (ws/place.js liveOf): its card wears the mark (D313)
  const o = { live: b.live || '', muted: past };
  switch (b.type) {
    case 'wsession': return sessionTpl(b.data, o);
    case 'request': return requestTpl(b.data, o);
    case 'brief': return briefTpl(b, o);
    case 'refusal': return refusalTpl(b.data, o);
    case 'redirect': return redirectTpl(b.data, o);
    case 'cant': return cantTpl(b.data, o);
    case 'replies': return nothing; // quick replies sit above the composer (composerTpl)
    case 'notice': return html`<notice tone="info" title=${b.data.bold || nothing} text=${b.data.text || ''}/>`;
  }
  return nothing;
}

// ---- the run's own rows ---------------------------------------------------------------------------

// the context the backend answers back on the person's message (API.md §Workspace mode, "In fields")
function contextOf(b) {
  const v = b.msgId != null ? st.session.views.get(st.S.sel) : null;
  const m = v && v.messages.find((x) => x.id === b.msgId);
  return (m && m.context) || null;
}

// (past: a row of a summarised turn — drawn `muted`, D324)
function plainTpl(b, past = false) {
  const o = { muted: past, why: true };
  switch (b.k) {
    case 'user': {
      const text = String(b.text || '');
      if (text.startsWith(UPDATES)) {
        // what xbin and the tile agents reported: folded, never drawn as the person's words
        const nl = text.indexOf('\n');
        // one that told of a tile agent's failure wears its mark (D334): a chip on the folded card, a notice for each
        const marks = updateMarks((st.S.cards && st.S.cards.agents) || []).get(b.msgId) || [];
        const mk = updateMark(marks);
        return html`<toolcard title=${'↵ ' + W.updates} icon="info" family="notice" open=${isOpen(b.id, false)} @toggle=${setOpen(b.id)} muted=${muted(past)}
          chips=${mk ? [{ text: mk.word, tone: tone(mk.tone) }] : nothing}>
          <text selectable>${nl >= 0 ? text.slice(nl + 1) : ''}</text>
          ${marks.map((m) => html`<notice tone=${tone(m.mark.tone)} title=${m.mark.word} text=${[`tile agent #${m.agent}`, m.mark.at, m.mark.how].filter(Boolean).join(', ')}/>`)}</toolcard>`;
      }
      // its "About …" chip, from what the backend resolved, rides above the words
      const about = aboutOf(contextOf(b));
      return html`<message role="user" text=${text} sender=${about ? aboutLabel(about) : nothing} muted=${muted(past)}>
        <actions>${text ? copyTpl(text) : nothing}</actions></message>`;
    }
    case 'think': return thinkTpl(b, o);
    case 'assistant': return assistantTpl(b, o);
    case 'draft': return draftTpl(b);
    case 'notice': return noticeTpl(b, o);
    case 'tool': return toolTpl(b, 0, undefined, o);
    case 'agent': return agentTpl(b, 0, undefined, o); // a research subagent: its steps inside its card
    case 'step': return stepTpl(b);
  }
  return nothing;
}

// a journal line, in this page's words (the web page's plainOther)
function stepTpl(b) {
  const d = b.detail || {};
  switch (b.kind) {
    case 'error': return html`<notice tone="danger" text=${d.error || d.text || 'It failed.'}/>${d.more ? moreTpl(b, d, 'Details') : nothing}`;
    case 'compaction': return compactionTpl(b, d); // after how long, when idleness did it (D317); what it means here (D322)
    case 'finish': return d.result ? html`<step glyph="✓" tone="ok" text="finished"/><markdown source=${d.result}/>` : html`<step glyph="✓" tone="ok" text="finished"/>`; // theme-ok: the step primitive's text glyph
    case 'cancel': return html`<step glyph="■" tone="warn" text=${`stopped${d.reason ? ': ' + d.reason : ''}`}/>`;
    case 'ask': return nothing;
    // the agent's switch met this message or turn: answered without the model — which switch, who changes it, where
    case 'off': return html`<step glyph="‖" tone="warn" text=${d.text || ''}/>`;
  }
  const text = d.text || d.summary || '';
  if (d.more) return moreTpl(b, d, text, true);
  return text ? html`<step glyph="•" tone="muted" text=${text}/>` : nothing;
}

// compactionTpl: where a compaction happened and why (D332) — the budget, a rest, after how long (D317), a person's
// request — with what the context came to, and Undo on the newest (native/compacted.js; a step from before has the
// budget's figures, "985k / 985k": the step draws text alone) — and, folded under the line, what the web
// says in its tip (what the dimmed turns are, on a view that keeps them: D322, the app drawing `muted`; where the
// rest's time is set), where the budget is from, and the summary itself ("Show the summary": the view's `summaries`,
// by the step's id), as markdown, never as a message. The web page's words (ws/words.js), so the two say the same
function compactionTpl(b, d) {
  const from = compactedFrom(d);
  const k = b.id + ':summary';
  const open = isOpen(k, false);
  const id = String(b.id || '').replace(/^s/, '');
  const v = st.session.views.get(st.S.sel);
  const sum = d.messages > 0 && v ? (v.summaries || []).find((x) => String(x.step) === id) : null;
  const { said, row } = didOf(st.session, b);
  const next = compactedNext(d), fig = tokensOf(d) ? said : (d.reason === 'budget' || d.tight) && Number(d.budget) > 0 ? figures({ used: Number(d.promptTokens) || 0, of: Number(d.budget) }) : '';
  const line = html`<step glyph="≡" tone="muted" text=${`${compactedLine(d)}${fig ? ` (${fig})` : ''}${d.tight && next ? `. ${next}` : ''}`}/>${row}`;
  const has = !!(sum && sum.text) && MUTED();
  const more = [d.messages > 0 && !isUndone(d) && MUTED() ? W.summarisedNote : '', d.tight ? '' : next].filter(Boolean).join(' ');
  if (!has && !from) return line;
  return html`${line}<toolcard style=${folds() ? 'line' : nothing} title=${has ? (open ? W.hideSummary : W.showSummary) : (open ? W.hideBudget : W.showBudget)} icon=${has ? 'archive' : 'info'} family="notice" open=${open} @toggle=${setOpen(k)}>
    ${more ? html`<text style="footnote" tone="muted">${more}</text>` : nothing}${from ? html`<text style="footnote" tone="muted">${from}</text>` : nothing}${has ? html`<markdown source=${sum.text}/>` : nothing}</toolcard>`;
}

// rowTpl: a row of the fold, with what the conversation placed at it — in its place, or after it. A row of a turn a
// compaction summarised (the fold's `summarised`, D322) is drawn quieter, with what is placed there (D324).
function rowTpl(b, layout) {
  const past = !!b.summarised && MUTED();
  const e = layout.at.get(b.id);
  if (!e) return plainTpl(b, past);
  const own = e.hide ? nothing : e.replace ? e.replace.map((x) => placedTpl(x, past)) : plainTpl(b, past);
  return html`${own}${e.after.map((x) => placedTpl(x, past))}`;
}

// ---- the transcript -----------------------------------------------------------------------------

// emptyOf: the empty state (GET /ws/empty) as the transcript's `empty` slot: a heading and starters from the person's
// own tiles (three on a phone, four beside it); what the agent can and can't do is asked for (What can it do?). With `off` (the agent's switch: xbind says it can't act) only its sentence — which switch,
// who changes it, where — as the web page's empty state says it (ws/panels.js emptyView).
function emptyOf(e) {
  const n = compact() ? 3 : 4;
  if (e.off) return { title: e.heading || W.title, text: e.line || W.offWhy[e.off] || '' };
  return {
    title: e.heading || 'Ask for an outcome',
    ...((e.starters || []).length ? { suggestionsTitle: e.startersTitle || 'Try one', suggestions: e.starters.slice(0, n).map((s, i) => ({ id: String(i), kind: s.kind || '', text: s.text || '' })) } : {}),
  };
}
/** starter(i): a starter fills the composer — it never sends (CHOICES.starterSends). */
export function starter(i) {
  const e = st.S.empty;
  const s = (e && !e.off && e.starters) ? e.starters[Number(i)] : null;
  if (s) st.fill(s.text);
}

/**
 * transcriptTpl(): the conversation — {tpl, pill}: the transcript, and the
 * "jump to latest" words while the reader is away from its end. The earlier
 * cards (ws/place.js `head`) sit above the first row while the transcript's
 * start is in view, as on the web page.
 */
export function transcriptTpl() {
  late = [];
  const S = st.S;
  if (!st.session.current()) return { tpl: html`<progress label="Loading…"/>`, pill: '' };
  const { shown: s, layout } = st.place();
  if (folds()) return foldedTpl(s, layout);
  const w = winOf(s, S.sel);
  const rows = w.start || w.end < s.blocks.length ? s.blocks.slice(w.start, w.end) : s.blocks;
  const atEnd = w.end >= s.blocks.length && !s.hasNewer;
  const empty = !s.blocks.length && !s.hasOlder;
  const agents = st.working();
  const line = [s.activity, agents ? `${agents} tile agent${agents === 1 ? '' : 's'} working` : ''].filter(Boolean).join(', ');
  const slot = empty && S.empty && T3();
  // drawn now, not when the tree is built: a card's buttons may be the composer's chips (cardTpl, `late`)
  markCrowd(rows);
  const drawn = rows.map((b) => ({ id: b.id, tpl: rowTpl(b, layout) }));
  // (scrollTo: the end, or the card Show in conversation named — `w.target`, the card's key — whenever it changes)
  const tpl = html`<transcript follow ?older=${w.start > 0 || s.hasOlder} @more=${more}
      anchor=${anchors() && !w.atBottom && w.anchor != null ? String(w.anchor) : nothing}
      scrollTo=${anchors() ? `${w.target || 'end'}#${w.jumps}` : nothing}
      @scrolled=${anchors() ? nothing : scrolled} @edge=${anchors() ? edge : nothing}
      empty=${slot ? emptyOf(S.empty) : nothing} @suggestion=${slot ? (e) => starter(e.id) : nothing}>
    ${empty && S.empty && !T3() ? emptyFallback(S.empty) : nothing}
    ${empty && !S.empty ? html`<progress label="Loading…"/>` : nothing}
    ${!w.start && !s.hasOlder ? layout.head.map(placedTpl) : nothing}
    ${repeat(drawn, (x) => x.id, (x) => x.tpl)}
    ${atEnd ? layout.tail.map((x) => placedTpl(x)) : nothing}
    ${atEnd && line ? html`<activity ?live=${st.busy() || agents > 0} text=${line}/>` : nothing}
    ${cmds.saidTpl()}
  </transcript>`;
  return { tpl, pill: pillOf(w, s) };
}

// foldedTpl: the conversation in an app that folds a turn's work (D425): the same cards, under the line of the work that
// made them; what goes on is the live line's, and the way back to the end the transcript's own (`latest`)
function foldedTpl(s, layout) {
  const S = st.S, { rows, after } = foldRows(st, s, layout), w = winOf({ blocks: rows }, S.sel);
  const seen = w.start || w.end < rows.length ? rows.slice(w.start, w.end) : rows;
  const atEnd = w.end >= rows.length && !s.hasNewer, empty = !s.blocks.length && !s.hasOlder, slot = empty && S.empty;
  const host = { placed: placedTpl, step: stepTpl, muted, status: s.run.status, agents: () => (S.cards && S.cards.agents) || [],
    replaced: (id, past) => { const e = layout.at.get(id); return e && !e.hide && e.replace ? e.replace.map((x) => placedTpl(x, past)) : nothing; },
    about: (b) => { const a = aboutOf(contextOf(b)); return a ? aboutLabel(a) : ''; } };
  const drawn = seen.map((r) => ({ id: r.id, tpl: drawRow(r, after.get(r.id), host) }));
  const older = w.start > 0 || s.hasOlder, by = asksMore(w);
  const tpl = html`<transcript follow ?older=${older && by} @more=${more} anchor=${!w.atBottom && w.anchor != null ? String(w.anchor) : nothing}
      scrollTo=${`${w.target || 'end'}#${w.jumps}`} @edge=${edge} latest=${latestOf(w, s) || nothing} @latest=${jump}
      empty=${slot ? emptyOf(S.empty) : nothing} @suggestion=${slot ? (e) => starter(e.id) : nothing}>
    ${empty && !S.empty ? html`<progress label="Loading…"/>` : nothing}
    ${older && !by ? html`<toolcard style="line" title="Earlier messages" icon="arrow-up" state="ok" @open=${moreAsked}/>` : nothing}
    ${!w.start && !s.hasOlder ? layout.head.map(placedTpl) : nothing}
    ${repeat(drawn, (x) => x.id, (x) => x.tpl)}
    ${atEnd ? layout.tail.map((x) => placedTpl(x)) : nothing}
    ${cmds.saidTpl()}
  </transcript>`;
  return { tpl, pill: '' };
}

// ---- Show in conversation (the bar's tile agents, D313) -----------------------------------------

// where a tile agent's card sits in what the view holds: the id of the row it follows, 'tail', 'head' (an earlier card,
// ws/place.js: above the first row, and only once no older page is left to load), or null (not held: an earlier page)
function cardAt(layout, id) {
  const k = 'ws:agent:' + id;
  for (const [row, e] of layout.at) if ((e.replace || []).some((b) => b.k === k) || e.after.some((b) => b.k === k)) return row;
  if (layout.tail.some((b) => b.k === k)) return 'tail';
  if (!(layout.head || []).some((b) => b.k === k)) return null;
  return st.session.current() && !st.session.shown().hasOlder ? 'head' : null;
}

/**
 * showCard(a): Show in conversation — the sheet closes and the transcript
 * scrolls to the tile agent's card (its node's key, `agent-<id>`). A card on
 * an earlier page than the view holds is reached by reading the earlier
 * pages until one holds its line, as the web page does (D318); the window of
 * rows is moved to it first. A card nowhere in what could be read is said.
 */
export async function showCard(a) {
  const S = st.S;
  S.pop = '';
  S.view = 'chat';
  ctx.paint();
  let at = cardAt(st.place().layout, a.id);
  for (let i = 0; at == null && i < 60 && st.session.current() && st.session.shown().hasOlder; i++) {
    if (!i) st.announce(W.loadingEarlier);
    const had = st.session.shown().blocks.length;
    await st.session.loadOlder();
    if (st.session.shown().blocks.length === had) break;
    at = cardAt(st.place().layout, a.id);
  }
  const w = ui.win;
  // (said where the view says what went wrong: the page's live region has no counterpart in the app)
  if (at == null || !w) { fail(W.cardNotLoaded); return false; }
  const blocks = st.session.shown().blocks;
  if (at === 'tail') { w.fromKey = w.toKey = w.anchor = null; }
  else {
    // the window from a little above its row (or from the first row: the head is drawn above it), down to the end held
    const list = folds() ? foldRows(st, st.session.shown(), st.place().layout).rows : blocks;
    const has = (r) => r.id === at || (r.items || []).some((x) => x.id === at || (x.items || []).some((y) => y.id === at));
    const i = at === 'head' ? 0 : Math.max(0, list.findIndex(has) - 2);
    w.fromKey = list[i] ? list[i].id : null;
    w.toKey = null;
    w.anchor = null;
    if (w.atBottom) { w.atBottom = false; st.session.follow(false); }
  }
  w.target = 'agent-' + a.id;
  w.jumps++;
  ctx.paint();
  return true;
}

// an app whose transcript has no `empty` slot: the same words as text, the starters as the composer's chips
function emptyFallback(e) {
  if (e.off) return html`<text style="title3">${e.heading || W.title}</text><text>${e.line || W.offWhy[e.off] || ''}</text>`;
  (e.starters || []).slice(0, 3).forEach((s, i) => late.push({ label: s.text, tap: () => starter(i) }));
  return html`<text style="title3">${e.heading || 'Ask for an outcome'}</text>`;
}

// ---- the composer ------------------------------------------------------------------------------

/**
 * dockTpl(): what waits for the person's approval in this conversation,
 * docked by the app above the composer (request rev 2, D302) — the first of
 * store.waits() (xbind's ids, oldest first), how many more, and whether the
 * agent's turn runs (the app shows it quietly then). The app draws it from
 * its own reading of the id, as the transcript's card, with Review… — its
 * own sheet — and a way to set it aside; nothing here approves. Not while
 * paused (the app's bar says that), nor in an app before rev 2 (the card in
 * the transcript is the way there).
 */
// dockedRef(): xbind's id of the request docked above the composer ('' none)
function dockedRef() {
  if (!DOCK() || st.paused()) return '';
  const w = st.waits();
  return w.length ? w[0].id : '';
}

function dockTpl() {
  const id = dockedRef();
  if (!id) return nothing;
  const w = st.waits();
  const q = ((st.S.cards && st.S.cards.requests) || []).find((r) => r.ref === id);
  const kind = w[0].kind === 'changeset' ? 'changeset' : q && KINDS.includes(q.kind) ? q.kind : 'call';
  // busy: the turn running now filed it — the app holds its Review… until that turn ends (D381); one an earlier turn filed
  // is never held by a later one
  const dw = st.dockWaits();
  return html`<request id=${id} kind=${kind} dock more=${w.length > 1 ? w.length - 1 : nothing} busy=${(dw.busy && dw.turn.includes(id)) || nothing}/>`;
}

/**
 * composerTpl(pill, uses): the message box — the context chip, the quick
 * replies and a state's note (composer rev 2; rev 1: chips above the box),
 * and what the session uses in its own row (rev 3, native/ws-uses.js). Paused, it is
 * read-only and keeps the draft in view (nothing can be sent until the
 * person resumes, and an editable box with nowhere to send would invite
 * words that go nowhere); the app's own bar under it says it is paused and
 * holds Resume — resuming is a grant, and this view draws none. Its
 * `value` is the draft, controlled
 * (docs/native.md §Controlled props): a send takes the words as the draft,
 * and only a message the backend took clears it — one it refused (the
 * agent's switch, 409 agent-off; no connection) stays in the box, unsent.
 */
export function composerTpl(pill = '', uses = nothing) {
  const S = st.S;
  S.dockAware = DOCK(); // (the placeholder says the other way forward while one waits: ws/words.js composerState)
  if (st.paused()) {
    // the words the person typed stay where they were, read-only, until they resume
    return html`${nothing}<composer style=${folds() ? 'box' : nothing} value=${S.drafts.get(S.sel) || ''} placeholder=${W.paused} disabled hint=${has('composer', 2) ? W.keptPaused : nothing}>${uses}</composer>`;
  }
  const cs = st.composerNow();
  const c2 = has('composer', 2);
  const c = st.contextNow();
  const chips = c ? [{ id: 'about', label: aboutLabel(c), icon: c.tile ? 'box' : 'list', ...(c.not ? { tone: 'warn' } : {}) }] : [];
  const replies = cs.disabled ? [] : st.replies();
  const off = cs.disabled || S.sel == null;
  const box = folds();
  return html`${dockTpl()}<composer style=${box ? 'box' : nothing} ?dictate=${box && !off} value=${S.drafts.get(S.sel) || ''} placeholder=${box && cs.placeholder === W.placeholderLater ? 'Reply…' : cs.placeholder} ?busy=${st.busy()} ?disabled=${off}
      context=${c2 && chips.length ? chips : nothing} replies=${c2 && replies.length ? replies.map((r) => ({ id: r.id, label: r.label })) : nothing}
      hint=${c2 && cs.note ? cs.note : nothing}
      slash=${cmds.slashOf().length ? cmds.slashOf() : nothing}
      @input=${(e) => { S.drafts.set(S.sel, e.value); }} @stop=${() => st.stop()}
      @send=${(e) => { S.drafts.set(S.sel, e.value); if (!cmds.typed(e.value)) { cmds.forget(); st.send(e.value); } }}
      @context=${c2 && c && c.not ? () => st.openScope({}) : nothing} @remove-context=${c2 ? () => st.dropContext() : nothing}
      @reply=${c2 ? (e) => st.reply(e.id) : nothing}>
    ${uses}
    ${pill ? html`<button role="primary" @tap=${jump}>${pill}</button>` : nothing}
    ${!c2 && c ? html`<button icon="xmark" @tap=${() => st.dropContext()}>${aboutLabel(c)}</button>` : nothing}
    ${!c2 ? replies.map((r) => html`<button role=${r.primary ? 'primary' : nothing} @tap=${() => st.reply(r.id)}>${r.label}</button>`) : nothing}
    ${late.slice(-4).map((b) => html`<button role=${b.role || nothing} @tap=${b.tap}>${b.label}</button>`)}
    ${repeat(st.session.queued(), (q) => q.id, (q) => html`<button icon="xmark" @tap=${() => st.takeBack(q.id)}>${'queued: ' + String(q.text || '').slice(0, 40)}</button>`)}
  </composer>`;
}
