// native/chat.js — an open conversation. An app of today's draws it as
// native/talk.js does (D425: a turn's work folded to a line, what waits
// docked); what follows is the screen of an app from before that, and what
// both share: the transcript drawn
// from the model's blocks (model/fold.js → the chat family: message,
// thinking, toolcard with a subagent's own transcript inside, step, notice,
// activity, approval, question) and the composer (attachments the app
// uploads itself, Stop giving queued text back, queued messages as chips you
// take back, a placeholder by state). Its bar, its ⋯ and the composer's own
// row of controls are native/head.js; the coding sandbox's picker
// native/sandboxes.js. Who may do what is model/rules.js.
// Feature modules draw into it through the seams (ctx.ext, native/ext.js):
// a block their way, the transcript's end, the bar, the menu, the composer.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx, fail, guard, push, clip, base, picture, IMAGE, draftKey, draftOf, setDraft, clearer } from './ui.js';
import { markCrowd } from '../model/crowd.js';
import { PREVIEW } from '../model/shown.js';
import { isOpen, thinkTpl, assistantTpl, draftTpl, noticeTpl, toolTpl, agentTpl, copyTpl, moreTpl, olderTpl } from './blocks.js'; // the rows both native views draw
import { KEEP, winOf, more, anchors, scrolled, edge, pillOf, jump, chatDrawn } from './win.js'; // the window of rows it draws (D130)
export { chatDrawn };
import { MAX_ATTACH, fmtBytes } from '../model/actions.js';
import { brokenTpl } from './sandboxes.js';
import { openRender, openLive } from './tools.js';
import { docCardTpl } from './doc-card.js'; // a document the agent wrote (D201)
import { barTpl, controlsTpl, pinsTpl, subtitleOf } from './head.js';
import { hostedNoticeTpl, hostedComposer, hostedButtonsTpl } from './hosted.js'; // a non-secure conversation's warning and lock
import { steerWords } from '../model/harness-ask.js'; // a coding harness's queued chips
import { activityStill } from '../model/harness.js'; // …and its activity line
import { slashOf, typed } from './commands.js'; // xbin's own slash commands (D316)
import { folds } from './caps.js';
import { didOf } from './compacted.js'; // what a compaction did to the context, and its undo
import { talkScreen, underScreen, comingScreen } from './talk.js'; // an app that folds a turn's work (D425)
import { boxTpl } from './box.js';

// --- blocks → the chat family -----------------------------------------------------

export function blockTpl(b, depth = 0) {
  return ctx.ext.block(b, depth) || builtInTpl(b, depth);
}

function builtInTpl(b, depth) {
  switch (b.k) {
    case 'user': return userTpl(b);
    case 'notice': return noticeTpl(b);
    case 'think': return thinkTpl(b);
    case 'assistant': return assistantTpl(b, depth ? undefined : { why: true }); // (a subagent's message is its own run's)
    case 'draft': return draftTpl(b);
    case 'tool': return toolTpl(b, depth, blockTpl, { approval: approvalTpl });
    case 'agent': return agentTpl(b, depth, blockTpl, { approval: approvalTpl, open: openChild });
    case 'step': return stepTpl(b);
  }
  return nothing;
}

// rowTpl: a transcript row, built again only when its block (the fold hands
// back the same object until it changes) or its open state changed. A
// subagent's card and a call with a harness subagent's blocks inside (their
// own rows open and close inside them), a workflow's (its times move), a user's message (its files come and
// go) and a row a seam draws (ext.block keeps its own memo) are built every time.
const rowMemo = new WeakMap();
function rowTpl(b) {
  const x = ctx.ext.block(b, 0);
  if (x) return x;
  const stamp = b.k === 'think' ? isOpen(b.id, b.live) : (b.k === 'tool' && !b.kids && !b.workflow && !b.notice) || b.k === 'notice' ? isOpen(b.id, false)
    : b.k === 'assistant' || (b.k === 'step' && b.kind !== 'compaction') ? true : null; // (whether a compaction can be undone moves)
  if (stamp == null) return builtInTpl(b, 0);
  const m = rowMemo.get(b);
  if (m && m.stamp === stamp) return m.tpl;
  const tpl = builtInTpl(b, 0);
  rowMemo.set(b, { stamp, tpl });
  return tpl;
}

function userTpl(b) {
  const s = ctx.app.session;
  const me = s.ui.me ? s.ui.me() : '';
  const other = b.sender && b.sender !== me; // someone else in a shared conversation: say who
  const v = s.current();
  const files = (b.files || []).map((f) => ({ f, linked: linked(v, b.msgId, f) }));
  const box = (pic) => (pic && pic.w && pic.h && sizedFiles() ? { w: pic.w, h: pic.h } : {});
  return html`<message role="user" text=${b.text} sender=${other ? b.sender : nothing}
      files=${files.length ? files.map(({ f, linked: ok }) => ({
        name: ok ? `${base(f.path)} (${f.size})` : `${base(f.path)} (deleted)`, mime: f.mime,
        src: ok && IMAGE.test(f.mime) ? picture(f.pic || { run: v.run.id, path: f.path, mime: f.mime }, PREVIEW) : undefined, ...(ok ? box(f.pic) : {}),
      })) : nothing}>
    <actions>
      ${b.text ? copyTpl(b.text) : nothing}
      ${repeat(files.filter((x) => x.linked), (x) => x.f.path, (x) => html`<button icon="folder"
        @tap=${() => openFile(v.run.id, x.f.path)}>${`Open ${base(x.f.path)}`}</button>`)}
    </actions>
  </message>`;
}

// an app that is told a message's pictures' sizes (`message` revision 3): their boxes don't move when they arrive
const sizedFiles = () => { try { return !!native.supports?.('message', 3); } catch { return false; } };

// linked: the attachment still exists (a message_files link; the web's fileState).
const linked = (v, msgId, f) => !!(v && ((v.messageFiles || {})[msgId] || []).includes(f.path));

export function openFile(runId, path) {
  push({ kind: 'files', run: runId });
  push({ kind: 'file', run: runId, path });
}

// openChild pushes a subagent's session full screen (the web's "open ↗"):
// over its parent's, so back returns to it (native/nav.js).
export function openChild(id) {
  ctx.app.select(id);
}

// a journal line's glyph is text (the step primitive draws a string): no emoji (D184)
const STEP = {
  error: ['!', 'danger', (d) => d.error || d.text || ''],
  compaction: ['≡', 'muted', (d) => ctx.app.rules.compactionWords(d)],
  yield: ['⏸', 'muted', (d) => `slept ${d.seconds ?? ''}s`], // theme-ok: the native step primitive takes its glyph as text the app draws (vocab step.glyph)
  finish: ['✓', 'ok', (d) => (d.result ? `finished: ${d.result}` : 'finished')], // theme-ok: the step primitive's text glyph
  state_changed: ['✳', 'accent', (d) => `state changed${d.summary ? ': ' + d.summary : ''}`],
  cancel: ['⏹', 'warn', (d) => `cancelled${d.reason ? ': ' + d.reason : ''}`], // theme-ok: the step primitive's text glyph
  ask: ['?', 'accent', (d) => `asked: ${d.question || ''}`],
  render: ['▢', 'accent', (d) => `rendered ${d.path || ''} v${d.version || ''}`],
  live: ['◎', 'accent', (d) => `showing ${d.name || d.sandbox || 'the sandbox'}:${d.port || ''}${d.path || '/'} live`],
};
// stepTpl: a journal line. A render or a live page is a card that opens it
// again (a step has no tap); finish's result is markdown under its line.
function stepTpl(b) {
  const d = b.detail || {};
  const [glyph, tone, text] = STEP[b.kind] || ['•', 'muted', (x) => x.text || ''];
  if (b.kind === 'older') return olderTpl(b);
  if (b.kind === 'compaction') {
    const { said, row } = didOf(ctx.app.session, b);
    return html`<step glyph=${glyph} tone=${tone} text=${`${text(d)}${said ? ` (${said})` : ''}`}/>${row}`;
  }
  const run = b.run || ctx.app.sel; // a subagent's step, shown in its parent: the file (the page) is its run's
  if (b.kind === 'render' && d.path && d.doc) return docCardTpl(run, d);
  if (b.kind === 'render' && d.path) {
    return html`<toolcard title=${text(d)} icon="photo" family="render" state="ok" @open=${() => openRender(run, d.path, d.version, false, d.links)}/>`;
  }
  if (b.kind === 'live' && d.sandbox) {
    return html`<toolcard title=${text(d)} icon="globe" family="live" state="ok" @open=${() => openLive(run, d, false)}/>`;
  }
  if (b.kind === 'finish' && d.result) return html`<step glyph="✓" tone="ok" text="finished"/><markdown source=${d.result}/>`; // theme-ok: the step primitive's text glyph
  if (d.more && b.kind !== 'error') return moreTpl(b, d, text(d), true);
  return html`<step glyph=${glyph} tone=${tone} text=${text(d)}/>${d.more ? moreTpl(b, d, 'Details') : nothing}`;
}

// approvalTpl: the calls a run wants to run, approve or deny (a subagent's
// from its parent's card too).
// grant (rules grantAsk) is a capability only the conversation's owner may
// allow (D111): once, or here for an hour; others may only deny.
export function approvalTpl(calls, runId, lead = 'The agent wants to run', grant = null, park = undefined) {
  const names = (calls || []).map((c) => (c.function ? c.function.name : String(c)));
  const options = !grant ? [{ id: 'approve', label: 'Approve', kind: 'allow_once' }, { id: 'deny', label: 'Deny', kind: 'reject_once' }]
    : [...(grant.canAllow ? [{ id: 'once', label: 'Allow once', kind: 'allow_once' }, { id: 'hour', label: 'Allow here for 1 hour', kind: 'allow_always' }] : []),
      { id: 'deny', label: 'Deny', kind: 'reject_once' }];
  const text = grant ? [grant.note, ...names].join('\n') : names.join('\n');
  return html`<approval title=${grant ? grant.lead : lead} text=${text} options=${options}
    @choose=${guard((e) => ctx.app.session.approve(runId, e.id !== 'deny', grant && e.id !== 'deny' ? e.id : undefined, park))}/>`;
}

// --- the conversation screen ------------------------------------------------------------

// chatRouteScreen: a conversation's entry of the stack (native/nav.js
// {kind: 'chat', run}) — the open one in full; one under it (a subagent's
// parent, a conversation another was opened from) as last seen, read again
// when back makes it the open one.
export function chatRouteScreen(s) {
  const app = ctx.app;
  if (app.sel === s.run) {
    const v = app.session.current();
    return v ? chatScreen(v) : loadingScreen(s);
  }
  const v = app.session.merged(s.run);
  return v ? parentScreen({ id: s.run, title: v.run.title || s.title }) : loadingScreen(s);
}

const titleOf = (s) => s.title || (ctx.app.convs.find(s.run) || {}).title || '';
const loadingScreen = (s) => (folds() ? comingScreen(titleOf(s)) : html`<screen title=${s.title || (ctx.app.convs.find(s.run) || {}).title || 'Loading…'} style="scroll"><progress label="Loading…"/></screen>`);

// A conversation under the open one: the end of its transcript as last seen
// (back re-reads it) — drawn again only when its blocks changed.
const parentMemo = new Map(); // run id → {blocks, title, tpl}
function parentScreen(c) {
  if (folds()) return underScreen(c);
  const blocks = ctx.app.session.blocks(c.id);
  const title = c.title || '#' + c.id;
  const m = parentMemo.get(c.id);
  if (m && m.blocks === blocks && m.title === title && blocks) return m.tpl;
  const rows = blocks && blocks.length > KEEP ? blocks.slice(-KEEP) : blocks;
  const tpl = html`<screen title=${title} style="scroll">
    <transcript>${rows ? repeat(rows, (b) => b.id, rowTpl) : html`<progress/>`}</transcript>
  </screen>`;
  if (parentMemo.size > 8) parentMemo.clear(); // only the chain under the open conversation is drawn
  parentMemo.set(c.id, { blocks, title, tpl });
  return tpl;
}

export function chatScreen(v) {
  if (folds()) return talkScreen(v);
  const app = ctx.app;
  const { rules } = app;
  const s = app.session.shown();
  const w = winOf(s, v.run.id);
  const r = v.run;
  const t = rules.topBar(v, app.convs.find(r.rootId || r.id), app.me);
  const ps = r.pendingState || {};
  const tail = ctx.ext.end(v, s);
  const parked = r.status === 'waiting_input' && !(tail && ps.harness); // a harness park is the seams' while they answer
  return html`<screen title=${t.title} subtitle=${subtitleOf(v, t) || nothing} style="scroll">
    ${barTpl(v, t)}
    ${pinsTpl(v, t, !!w.atBottom)}
    <transcript follow ?older=${w.start > 0 || s.hasOlder} @more=${more}
        anchor=${anchors() && !w.atBottom && w.anchor != null ? String(w.anchor) : nothing}
        scrollTo=${anchors() ? `end#${w.jumps}` : nothing}
        @scrolled=${anchors() ? nothing : scrolled} @edge=${anchors() ? edge : nothing}>
      ${hostedNoticeTpl(v)}
      ${s.olderHidden && !w.start && !s.hasOlder ? html`<notice tone="muted" text="Earlier turns were compacted into the summary."/>` : nothing}
      ${repeat(markCrowd(w.start || w.end < s.blocks.length ? s.blocks.slice(w.start, w.end) : s.blocks), (b) => b.id, rowTpl)}
      ${tail || nothing}
      ${parked && ps.kind === 'approval' ? approvalTpl(ps.toolCalls, r.id, undefined, rules.grantAsk(r, app.me), ps.park) : nothing}
      ${parked && ps.kind !== 'approval' && r.result ? questionTpl(r) : nothing}
      ${s.activity ? html`<activity ?live=${!activityStill(r)} text=${s.activity}/>` : nothing}
      ${s.conn === 'reconnecting' ? html`<notice tone="warn" text="Live updates lost. Reconnecting…"/>` : nothing}
      ${app.halted ? html`<notice tone="warn" title="Halted" text="Every agent is stopped until a manager resumes them."/>` : nothing}
      ${brokenTpl(v)}
      ${ui.err ? html`<notice tone="danger" text=${ui.err}/>` : nothing}
      ${ui.note ? html`<notice tone="ok" text=${ui.note}/>` : nothing}
    </transcript>
    ${composerTpl(v, t, pillOf(w, s))}
  </screen>`;
}

// plain: a markdown question as text (a schema's description is never markup).
const plain = (md) => String(md ?? '').replace(/\*\*(.+?)\*\*|__(.+?)__|`([^`]+)`/g, (m, a, b, c) => a ?? b ?? c).replace(/^#+\s*/gm, '');

// The agent's question (its run's result), answered by your next message —
// here or in the composer.
function questionTpl(r) {
  const schema = { type: 'object', description: plain(r.result), required: ['answer'],
    properties: { answer: { type: 'string', title: 'Your answer' } } };
  return html`<question title="The agent is asking" schema=${schema}
    @submit=${(e) => ctx.app.send(String((e.content || {}).answer || ''), clearer())}/>`;
}

// --- the composer ------------------------------------------------------------------------

// composerTpl: the composer — and, while the reader is away from the live
// end of the open conversation, its "↓ N new — jump to latest" (pill).
// extra: the new chat screen's own controls; focus: a word that puts the
// caret in the box when it changes (composer `focus`).
export function composerTpl(v, t, pill = '', extra = [], { focus = nothing } = {}) {
  if (folds()) return boxTpl(v, t, { extra, focus: focus === nothing ? '' : focus });
  const app = ctx.app;
  const c = v ? hostedComposer(app.rules.composer(v, app.HOME), v) : app.rules.composer(v, app.HOME);
  // the seams' part (ext.composer): the last placeholder given, every slash command, their buttons
  const xs = ctx.ext.composer(v, t) || [];
  const placeholder = xs.reduce((p, x) => x.placeholder || p, c.placeholder);
  const agent = xs.flatMap((x) => x.slash || []);
  const talk = !v || app.rules.access(v).talk;
  // what was picked here (at home: into the new ask's draft, which Send sends)
  const place = v ? v.run.id : 'home';
  const att = app.attach.here(place).map((a) => ({
    id: String(a.key), name: a.err ? `${a.name}: ${a.err}` : a.name, mime: a.type || '',
    ...(a.state === 'up' ? { progress: 0 } : {}),
  }));
  const queued = v ? app.session.queued() : [];
  const qw = steerWords(v, { native: true });
  const dk = draftKey(); // its own draft: each conversation's, the new chat screen's (native/ui.js)
  const slash = slashOf(v, agent, c.disabled);
  return html`<composer value=${draftOf(dk)} placeholder=${placeholder} ?busy=${c.busy} ?disabled=${c.disabled}
      attachments=${att} slash=${slash.length ? slash : nothing}
      upload=${talk ? app.uploadTarget() : nothing} focus=${focus}
      @input=${(e) => setDraft(e.value, dk)}
      @send=${(e) => typed(v, e.value, dk, agent) || app.send(e.value, clearer(dk))}
      @stop=${stop}
      @uploaded=${uploaded(place)}
      @remove=${(e) => app.attach.remove(+e.id)}>
    ${v && !talk ? nothing : controlsTpl(v, extra)}
    ${pill ? html`<button role="primary" @tap=${jump}>${pill}</button>` : nothing}
    ${t && t.retry ? html`<button icon="refresh" role="primary" @tap=${guard(() => app.actions.control(v.run.id, 'resume'))}>Retry</button>` : nothing}
    ${v ? hostedButtonsTpl(v) : nothing}
    ${repeat(queued, (q) => q.id, (q) => html`<button icon="xmark"
      @tap=${guard(() => app.session.removeQueued(q.id))}>${(qw ? qw.label : 'queued') + ': ' + clip(q.text || '(files)', 40)}</button>`)}
    ${xs.map((x) => (x.tpl ? x.tpl() : nothing))}
  </composer>`;
}

// Stop interrupts the run; what was still queued comes back into the composer.
const stop = guard(async () => {
  const k = draftKey();
  const text = await ctx.app.stop();
  if (text) setDraft([text, draftOf(k)].filter(Boolean).join('\n\n'), k);
});

// uploaded: the app put a picked file into the run (PUT /runs/{id}/upload),
// or at home into the new ask's draft (PUT /ask/upload?draft=), and hands over
// the backend's answer; the next Send there names it. The chip stays where it
// was picked (`at`), even if you went elsewhere meanwhile.
const uploaded = (place) => (e) => {
  const r = e.response || {};
  if (r.path) {
    ctx.app.attach.uploaded({ name: e.name, size: r.bytes || 0, type: r.mime || '', path: r.path, at: place });
    return;
  }
  // Refused over the 128 MiB cap (413): a chip marked like the web's, which
  // holds Send until it is removed. Any other failure is just said.
  if (!/413|too large|over 16/i.test(JSON.stringify(r))) { fail(`${e.name}: ${r.error || 'upload failed'}`); return; }
  const a = ctx.app.attach;
  a.items.push({ key: ++a.seq, name: e.name, size: MAX_ATTACH + 1, type: '', state: 'bad', err: `too large (max ${fmtBytes(MAX_ATTACH)})`, at: place });
  a.changed();
};
