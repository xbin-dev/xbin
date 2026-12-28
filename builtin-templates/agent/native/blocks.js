// native/blocks.js — a conversation's rows the way the chat family draws
// them, from the model's blocks (model/fold.js): the model's thinking, its
// answer and the one being written, a tool call (its arguments, its result
// cut where a long one is, a coding harness subagent's blocks inside), a
// subagent's card with its own transcript, a folded notice. Both native
// views draw with these: the template's (native/chat.js, which adds the
// seams, the journal lines and its own messages) and a workspace agent's
// (native/ws-chat.js, which sets its cards among them).
//
// What a row needs of its host is in ctx (native/ui.js): ctx.app.session
// (what is open: its ui map; a subagent's child read), ctx.app.sel (the open
// run, for a call opened in full) and ctx.paint.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ctx, push, guard, secs, clip, cardState, FAMILY_ICON } from './ui.js';
import { argsShown } from '../model/tool-heads.js';
import { answerOf, spentBy } from '../model/fold.js';
import { flowKit } from '../model/flows.js';
import { givenWords } from '../model/given.js'; // what a subagent was given of the session files (D358)
import { sizeChip, shotsTpl } from './media.js'; // the pictures a call showed the model (D398)
import { flowTpl } from './flow.js'; // a workflow's card (D411)
import { crowded } from '../model/crowd.js'; // subagents started together: a line each
import { toldTpl } from './told.js'; // what notify_user told: is it done?
import { whyItem } from './why.js'; // an agent message's Why? (D356): o.why on a row of the conversation itself

export const CUT = 1200; // a long result is cut here; the card's ↗ opens all of it

// A row of a turn a compaction summarised (D322) is drawn quieter where the
// app draws `muted` (vocabulary D324): the row templates below take {muted};
// the host says which rows (native/ws-chat.js). `m(o)` is the prop's value —
// absent unless set, so an app before D324 is never sent it.
const m = (o) => (o && o.muted ? true : nothing);

// isOpen/setOpen keep a card's open state where the web keeps it (the
// session's ui map), so a streamed token never folds what you opened.
export const isOpen = (id, dflt) => ctx.app.session.ui.isOpen(id, dflt);
export const setOpen = (id) => (e) => { ctx.app.session.open.set(id, !!e.open); ctx.paint(); };

// The engine's and the automations' notices fold like the web's (↵ head).
const NOTICE_ICON = { Scheduled: 'clock', 'Watcher check': 'eye', 'Learn a skill': 'doc', Triggered: 'bolt' };

// blockTpl: a block one of these rows holds inside (a subagent's steps), when
// the host gives no drawing of its own.
function blockTpl(b, depth = 0) {
  switch (b.k) {
    case 'think': return thinkTpl(b);
    case 'assistant': return assistantTpl(b);
    case 'draft': return draftTpl(b);
    case 'tool': return toolTpl(b, depth);
    case 'agent': return agentTpl(b, depth);
    case 'notice': return noticeTpl(b);
    case 'step': return b.kind === 'older' ? olderTpl(b) : nothing;
  }
  return nothing;
}

// a message's Copy as Markdown (the owner's, 2026-12-16): its markdown source on the pasteboard as plain text
// only — `copyFormat: "markdown"`, which an app with button rev 2 copies so (and draws as a button by the message,
// "Copied" after a tap); an older app copies the text as it is, which is the same text
const copyFmt = () => { try { return native.supports?.('button', 2) ? 'markdown' : undefined; } catch { return undefined; } };
export const COPY_MD = 'Copy as Markdown';
export const copyTpl = (text) => html`<button icon="copy" copy=${text} copyFormat=${copyFmt() || nothing}>${COPY_MD}</button>`;

export const thinkTpl = (b, o) => html`<thinking text=${b.text} ?live=${b.live} seconds=${b.live ? nothing : b.ms ? secs(b.ms) : nothing}
  open=${isOpen(b.id, b.live)} @toggle=${setOpen(b.id)} muted=${m(o)}/>`;
export const assistantTpl = (b, o) => html`<message role="assistant" markdown text=${b.text} muted=${m(o)}>
  <actions>${copyTpl(b.text)}${o && o.why ? whyItem(b) : nothing}</actions></message>`;
// (an answer still being written copies what has arrived)
export const draftTpl = (b) => html`<message role="assistant" markdown streaming text=${b.text}>
  ${b.text ? html`<actions>${copyTpl(b.text)}</actions>` : nothing}</message>`;

// moreTpl: a journal line that has something behind it (its step's `more`: a refusal as it came; the answers nobody
// was told of, markdown) as a card folded to `title`
export function moreTpl(b, d, title, md = false) {
  const k = b.id + ':more';
  return html`<toolcard title=${title} icon=${md ? 'agent' : 'info'} family="notice" open=${isOpen(k, false)} @toggle=${setOpen(k)}>
    ${md ? html`<markdown source=${d.more}/>` : html`<text selectable>${d.more}</text>`}</toolcard>`;
}

// olderTpl: the line at the top of a subagent's card whose earlier steps aren't read (model/fold.js OLDER_STEPS); a
// card that opens, as a render's line is: a transcript takes no button
export const olderTpl = (b) => html`<toolcard title=${b.detail.text} icon="clock" family="notice" state="ok" @open=${guard(() => ctx.app.session.loadOlder(b.run))}/>`;

export function noticeTpl(b, o) {
  const lines = b.text.split('\n');
  const head = lines[0].replace(/^\[|\]$/g, '').replace(/ — .*$/, '');
  const label = head.split(': ')[0]; // an automation's notice is "[Scheduled: its name]" (model/fold.js)
  return html`<toolcard title=${'↵ ' + head} icon=${NOTICE_ICON[label] || 'mail'} family="notice"
      open=${isOpen(b.id, false)} @toggle=${setOpen(b.id)} muted=${m(o)}>
    <text selectable>${lines.slice(1).join('\n')}</text>
  </toolcard>`;
}

// argRows: short arguments as one "key: value" block, long ones each their
// own — parsed once per block object (the fold hands back the same block
// until its call changes; a call being written is a new one each time).
const argMemo = new WeakMap();
function argRows(b) {
  let t = argMemo.get(b);
  if (t) return t;
  const short = [], long = [];
  for (const [k, v] of Object.entries(argsShown(b.args))) {
    const s = typeof v === 'string' ? v : JSON.stringify(v, null, 2);
    (s.length > 80 || s.includes('\n') ? long : short).push([k, s]);
  }
  t = html`${short.length ? html`<text mono selectable>${short.map(([k, s]) => `${k}: ${s}`).join('\n')}</text>` : nothing}
    ${repeat(long, ([k]) => k, ([k, s]) => html`<text style="caption" tone="muted">${k}</text><code text=${clip(s, CUT * 4)}/>`)}`;
  argMemo.set(b, t);
  return t;
}

// A sandbox call's outcome (model/tool-heads.js outcome) as a chip's tone.
const OUTCOME_TONE = { ok: 'ok', bad: 'danger', run: 'accent' };

// the live mark (D313) a subagent's card wears while it works — the agents' colour, as the web kit's — where the app
// draws `live` (vocabulary D324); absent else
const working = (on) => (on && liveMarks() ? 'agent' : nothing);
const liveMarks = () => { try { return !!native.supports?.('toolcard', 2); } catch { return false; } };

export function toolTpl(b, depth = 0, draw = blockTpl, o = {}) {
  if (b.workflow) return flowTpl(b, o);
  const { state, chip } = cardState(b.state);
  const long = b.result && b.result.length > CUT;
  const done = b.result && b.state !== 'running';
  // a sandbox call (▣) says what it came to on the card, and its command inside
  const oc = b.outcome ? [{ text: b.outcome.text, ...(OUTCOME_TONE[b.outcome.tone] ? { tone: OUTCOME_TONE[b.outcome.tone] } : {}) }] : [];
  const size = sizeChip(b); // (a card's line holds words alone: the picture itself is inside, native/media.js)
  const chips = [...oc, ...(size ? [size] : []), ...(chip ? [chip] : [])];
  // (a coding harness's subagent: its blocks inside, at work while it runs)
  return html`<toolcard title=${b.headline} icon=${FAMILY_ICON[b.fam] || 'wrench'} family=${b.fam} state=${state}
      chips=${chips.length ? chips : nothing} open=${isOpen(b.id, false)} @toggle=${setOpen(b.id)}
      @open=${long ? () => push({ kind: 'call', run: ctx.app.sel, id: b.id }) : nothing} muted=${m(o)} live=${working(b.kids && state === 'running')}>
    ${shotsTpl(b)}
    <text style="caption" tone="muted" mono>${b.name}</text>
    ${b.sub ? html`<text mono selectable>${b.sub}</text>` : nothing}
    ${argRows(b)}
    ${done ? html`<code text=${long ? b.result.slice(0, CUT) + '…' : b.result}/>` : nothing}
    ${done && long ? html`<text style="footnote" tone="muted">${`first ${CUT} of ${b.result.length} characters`}</text>` : nothing}
    ${b.kids ? html`<transcript>${repeat(b.kids, (x) => x.id, (x) => draw(x, depth + 1))}</transcript>` : nothing}
  </toolcard>${toldTpl(b)}`;
}

// a count of tokens in xbind's words ("48k"), '' where it has none or none were spent
const tokenText = (n) => (n && flowKit() ? flowKit().tokenWords(n) : '');

export function agentTpl(b, depth = 0, draw = blockTpl, { approval = null, open: openIt = null, muted = false } = {}) {
  const running = b.state === 'running' || b.state === 'approval';
  const open = isOpen(b.id, running && !crowded(b)); // (each open card reads its child's whole view)
  const child = b.child || {};
  const title = b.link && b.link.label ? b.link.label : b.headline;
  const phase = b.link && b.link.phase ? b.link.phase : child.status || '';
  const steps = child.llmCalls ? `${child.llmCalls} step${child.llmCalls === 1 ? '' : 's'}` : '';
  const spent = tokenText(spentBy(child));
  if (open && b.childId && !b.blocks) ctx.app.session.ui.act.loadChild(b.childId); // once: a failed read waits (model/session.js Failures)
  const readErr = open && b.childId && !b.blocks ? ctx.app.session.ui.readError(b.childId) : '';
  const chips = [
    ...(b.childId ? [{ text: '#' + b.childId }] : []),
    ...(b.fork ? [{ text: 'fork' }] : []), // it began with the whole conversation (D410)
    ...givenWords(b.link && b.link.files).map((text) => ({ text })), // the session files it was given (D358)
    ...(spent ? [{ text: `${spent} tokens` }] : []),
    ...(b.state === 'done' ? [{ text: steps || 'done' }] : phase ? [{ text: phase, tone: b.state === 'approval' ? 'warn' : 'accent' }] : []),
    ...(b.state === 'error' ? [{ text: 'failed', tone: 'danger' }] : b.state === 'stopped' ? [{ text: 'stopped' }] : []),
  ];
  const state = { running: 'running', approval: 'running', error: 'error', stopped: 'canceled', done: 'ok' }[b.state] || 'running';
  const answer = !running && b.result && !b.result.startsWith('(') ? answerOf(b.result) : '';
  return html`<toolcard title=${title} icon="branch" family="agent" state=${state} chips=${chips}
      open=${open} @toggle=${(e) => { if (e.open && b.childId) ctx.app.session.failed.clear(b.childId); setOpen(b.id)(e); }}
      @open=${b.childId && openIt ? () => openIt(b.childId) : nothing} muted=${m({ muted })} live=${working(b.state === 'running')}>
    ${b.task ? html`<text style="footnote" tone="muted" lines=${isOpen(b.id + ':task', false) ? nothing : 3}>${'task: ' + b.task}</text>` : nothing}
    <transcript>
      ${b.blocks ? repeat(b.blocks, (x) => x.id, (x) => draw(x, depth + 1))
        : readErr ? html`<notice tone="danger" text=${`Couldn't read its steps: ${readErr}. Fold the card and open it again to retry.`}/>`
        : html`<progress label="Loading…"/>`}
      ${b.pendingApproval && approval ? approval(b.pendingApproval, b.childId, 'The subagent wants to run') : nothing}
    </transcript>
    ${answer ? html`<text style="caption" tone="muted">answer</text><markdown source=${answer}/>` : nothing}
  </toolcard>`;
}

