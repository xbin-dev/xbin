/**
 * chat/views.js — the chat kit's views (/vendor/chat/views.js): a transcript
 * of blocks (/vendor/chat/blocks.js) drawn as lit templates. Every view is a
 * function of (block, ctx): it reads its block and asks its host only
 * through ctx (blocks.js ChatCtx) — nothing here knows the Agent tab's
 * element or a tile's page, so the same functions draw both.
 *
 *   rowsView(blocks, ctx)   the rows of a transcript (or of the window of it
 *                           a host renders): one keyed element per block,
 *                           drawn again only when the block's version, what
 *                           the host keeps for it (ctx.rev) or a highlighter
 *                           changed
 *   blockView(block, ctx)   one block: the host is asked first (ctx.other),
 *                           then the kit's view of its kind — messages and
 *                           the small kinds here, cards in cards.js, what an
 *                           agent asks in asks.js
 *   activityView, usageView the line under a running transcript, the usage
 *                           badge
 *   copyView(block, ctx)    a message's Copy as Markdown: by every message,
 *                           the person's and the agent's (copy.js); after
 *                           it on the agent's, where the host has the
 *                           context debugger (ChatCtx.diagnose), Inspect
 *                           request and Why?
 *   noticeView(block, ctx)  a line of the host's, with its × where the host
 *                           lets its reader hide it (ChatCtx.noticeDismiss)
 *
 * Rows are template functions, not elements: a selection spans them, a host
 * measures them as the scroller's direct children (/vendor/chat/window.js),
 * and one stylesheet (css.js, `bxc-` classes) draws them in a shadow root or
 * in a document. All imports are by /vendor/ URL.
 */
import { html, nothing, repeat, guard, noChange, directive, Directive } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { mdInto, mdEpoch } from '/vendor/chat/md.js';
import { usageBadge, fromWords, markCrowd, crowded } from '/vendor/chat/blocks.js';
import { headline } from '/vendor/chat/tools.js';
import { toolView, agentView, changesView, planView, diffEpoch, DIAGNOSE_WORDS } from '/vendor/chat/cards.js';
import { permView, askView, signinView } from '/vendor/chat/asks.js';
import { wfRev, viewOf } from '/vendor/chat/workflow.js';
import { messageMarkdown, copyMarkdown, COPY_WORDS } from '/vendor/chat/copy.js';

/**
 * mdLive(text, block): markdown rendered into the element it sits on, a
 * top-level block at a time (md.js mdInto) — for text that streams: only
 * the last paragraph re-parses and the rest keep their DOM (a selection
 * survives). The parsed parts are memoized on the block ($memo).
 *
 * With `end`, the element is a box of capped height whose text arrives at
 * its end (a live thought): it is kept at its end as the text grows — as a
 * transcript is — unless its reader has left the end (awayByWheel,
 * awayByScroll below, which the element's template listens with).
 */
class MdLive extends Directive {
  render() { return noChange; }
  update(part, [text, b, end]) {
    const el = part.element;
    const memo = b ? ((b.$memo ||= Object.create(null)).mdparts ||= {}) : null;
    mdInto(el, text, memo);
    if (end && !el.bxcAway) el.scrollTop = el.scrollHeight;
    return noChange;
  }
}
export const mdLive = directive(MdLive);

// How a capped box that follows its end (mdLive's `end`) learns that its reader left it. The word is the element's
// own (bxcAway): a new element starts at its end. A wheel up, where there is somewhere to go, lets go at once —
// before the scroll it causes, so text that arrives in between doesn't take the box back; a scroll by any other
// means (the bar, a touch, a selection dragged past the edge) lets go when it leaves the end, and one that comes
// back to the end takes hold again. Our own scroll to the end reads as at the end.
const END_SLACK = 4; // px short of the end that still count as at it (a fractional line height, a zoomed page)
const awayByWheel = { passive: true, handleEvent(e) { const el = e.currentTarget; if (e.deltaY < 0 && el.scrollTop > 0) el.bxcAway = true; } };
const awayByScroll = (e) => { const el = e.currentTarget; el.bxcAway = el.scrollHeight - el.scrollTop - el.clientHeight > END_SLACK; };

const fmtN = (n) => String(Math.round(Number(n) || 0)).replace(/\B(?=(\d{3})+(?!\d))/g, ' ');

/**
 * What a host hangs on a block's element (ChatCtx.rowAttrs): hook classes
 * and data-* attributes of its own — for its tests, its instances' styles
 * — beside the kit's. Anything else it names is ignored; data-k and
 * data-kind stay the kit's.
 */
class HostAttrs extends Directive {
  render() { return noChange; }
  update(part, [attrs]) {
    const el = part.element, prev = this.prev || {}, next = attrs || {};
    const words = (v) => String(v || '').split(/\s+/).filter(Boolean);
    for (const c of words(prev.class)) if (!words(next.class).includes(c)) el.classList.remove(c);
    for (const c of words(next.class)) el.classList.add(c);
    const mine = (k) => k.startsWith('data-') && k !== 'data-k' && k !== 'data-kind';
    for (const k of Object.keys(prev)) if (mine(k) && (next[k] == null || next[k] === false)) el.removeAttribute(k);
    for (const k of Object.keys(next)) if (mine(k) && next[k] != null && next[k] !== false && prev[k] !== next[k]) el.setAttribute(k, String(next[k]));
    this.prev = next;
    return noChange;
  }
}
const hostAttrs = directive(HostAttrs);
const attrsOf = (ctx, b, depth) => hostAttrs(ctx.rowAttrs ? ctx.rowAttrs(b, depth) : null);

// ---- messages ---------------------------------------------------------------------------

// a file that came with a message: its picture when the host has one, else a glyph by its type; its name, its size
function fileChip(b, f, ctx) {
  const st = ctx.fileState ? ctx.fileState(b, f) : null;
  const size = f.size != null ? `${fmtN(f.size)} bytes` : f.sizeText || '';
  const title = [f.path && f.path !== f.name ? f.path : '', f.mime || '', size].filter(Boolean).join(', ');
  const gone = st && st.linked === false;
  const pic = st && st.thumb ? html`<img src=${st.thumb} alt="">` : html`<bx-icon name=${/^image\//.test(f.mime || '') ? 'photo' : /^text(\/|$)/.test(f.mime || '') ? 'file' : 'box'}></bx-icon>`;
  const inside = html`${pic}<span class="bxc-mono">${f.path || f.name}</span>${f.sizeText ? html`<span class="bxc-sz">${f.sizeText}</span>` : nothing}`;
  return ctx.openFile && !gone
    ? html`<button class="bxc-att-file" data-path=${f.path || f.name} title=${title} @click=${() => ctx.openFile(b, f)}>${inside}</button>`
    : html`<span class="bxc-att-file ${gone ? 'bxc-gone' : ''}" title=${gone ? 'this file is gone' : title}>${inside}</span>`;
}

/**
 * userView(b, ctx): what a person sent — their words as typed, the files
 * that came with them — on the reader's side of the chat; another person's
 * (a shared conversation) on the other side, under their name.
 */
export function userView(b, ctx) {
  const other = !!b.sender && !!ctx.me && b.sender !== ctx.me;
  return html`<div class="bxc-msg bxc-user ${other ? 'bxc-other' : ''}">${other ? html`<div class="bxc-who">${b.sender}</div>` : nothing}<div class="bxc-bubble">${copyView(b, ctx)}${b.text ? html`<div class="bxc-text">${b.text}</div>` : nothing}${b.files?.length
    ? html`<div class="bxc-att ${b.text ? 'bxc-below' : ''}">${b.files.map((f) => fileChip(b, f, ctx))}</div>` : nothing}${b.steered ? html`<span class="bxc-steer">taken in mid-turn</span>` : nothing}${b.from === 'agent' || b.from === 'subagent' || b.from === 'parent' || b.from === 'schedule'
    ? html`<span class="bxc-steer" data-from=${b.from} data-preset=${b.preset || nothing}>${fromWords(b)}</span>` : nothing}</div></div>`;
}

/**
 * assistantView(b, ctx): a message of the agent's, markdown (it may still
 * be growing), with its Copy as Markdown (copyView).
 */
export function assistantView(b, ctx) {
  return html`<div class="bxc-msg bxc-agent">${copyView(b, ctx)}<div class="bxc-bubble bxc-md" ${mdLive(b.text, b)}></div></div>`;
}

/** draftView(b, ctx): the answer being written, before its block exists: a message with a still cursor at its end (and its Copy: what has arrived). */
export function draftView(b, ctx = {}) {
  return html`<div class="bxc-msg bxc-agent bxc-draft">${copyView(b, ctx)}<div class="bxc-bubble bxc-md bxc-cursor" ${mdLive(b.text, b)}></div></div>`;
}

// ---- a message's Copy as Markdown (copy.js) -------------------------------------------------

const SHOWN_MS = { done: 1500, refused: 3000 }; // how long the button says how the copy went

/**
 * copyView(b, ctx): a message's Copy as Markdown — one small button by every
 * message (the person's, the agent's, one still being written; nothing for
 * one without text), its action row: beside the agent's text at its top
 * right, beside the person's bubble on the open side. It is shown with the
 * pointer on the message or the keyboard on the button, always where
 * nothing hovers (a touch screen; css.js), takes no room of the text when it
 * appears and is never part of a selection. A click puts the message's
 * markdown source on the clipboard as plain text — the host's reading of
 * the whole message (ChatCtx.markdownOf: its parts a call split), else the
 * block's own text (copy.js messageMarkdown) — through the host's writer
 * (ChatCtx.copyText), else copy.js copyMarkdown; then the button says how
 * that went in its place: a check and "Copied" for a second and a half, or
 * that the clipboard refused.
 */
export function copyView(b, ctx = {}) {
  if (!messageMarkdown(b)) return nothing;
  return html`<span class="bxc-acts"><button class="bxc-act" type="button" title=${COPY_WORDS.label} aria-label=${COPY_WORDS.label}
    @click=${(e) => copyOne(e.currentTarget, b, ctx)}><bx-icon name="copy"></bx-icon></button>${b.kind === 'assistant' && ctx.diagnose ? diagnoseActs(b, ctx) : nothing}<span class="bxc-cpw" role="status"></span></span>`;
}

// an agent's message's two entries into the context debugger (revision 8, ChatCtx.diagnose): what the model was sent
// when it wrote this, and why it did — after the Copy (the row's first button stays the Copy), in the same row and its rules (shown with the pointer on the
// message or the keyboard on a button, always where nothing hovers, never part of a selection)
function diagnoseActs(b, ctx) {
  const go = (e, at) => { e.preventDefault(); e.stopPropagation(); ctx.diagnose(b, { at }); };
  return html`<button class="bxc-act" type="button" data-diagnose="request" title=${DIAGNOSE_WORDS.inspectTitle} aria-label=${DIAGNOSE_WORDS.inspect}
    @click=${(e) => go(e, 'request')}><bx-icon name="code"></bx-icon></button><button class="bxc-act" type="button" data-diagnose="why" title=${DIAGNOSE_WORDS.whyTitle} aria-label=${DIAGNOSE_WORDS.why}
    @click=${(e) => go(e, 'why')}><bx-icon name="question"></bx-icon></button>`;
}

async function copyOne(btn, b, ctx) {
  const text = (ctx.markdownOf && ctx.markdownOf(b)) || messageMarkdown(b);
  let ok = false;
  try { ok = !!(await (ctx.copyText ? ctx.copyText(text) : copyMarkdown(text))); } catch { /* refused */ }
  copied(btn, ok);
}

// the word in the button's place, and back after a moment (a second click starts it again). Set on the elements
// themselves, never through the template: the row is not drawn again for it, and a row drawn again keeps it
function copied(btn, ok) {
  const box = btn.parentElement, word = box && box.querySelector('.bxc-cpw'), icon = btn.firstElementChild; // (the glyph)
  if (!box) return;
  clearTimeout(box.bxcCopied);
  const show = (how) => {
    if (how) box.dataset.copied = how; else delete box.dataset.copied;
    btn.classList.toggle('done', how === 'done'); // (the hook an instance's styles may have: `.bxc-act.done`)
    if (icon) icon.setAttribute('name', how === 'done' ? 'check' : how ? 'warning' : 'copy');
    if (word) word.textContent = how === 'done' ? COPY_WORDS.done : how ? COPY_WORDS.refused : '';
    btn.title = how === 'refused' ? COPY_WORDS.refusedTitle : COPY_WORDS.label;
  };
  show(ok ? 'done' : 'refused');
  box.bxcCopied = setTimeout(() => show(''), ok ? SHOWN_MS.done : SHOWN_MS.refused);
}

const took = (ms) => { const s = Math.max(1, Math.round(ms / 1000)); return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`; };
// thoughtTokens(n) → a thought's reasoning tokens as a tail for its time, a separator before them ('' for none; D249):
// kept as it was for a tile that imports it; the fold draws thoughtTokenWords beside its time, an element each
// theme-ok: an export a tile may import keeps its words (compat); the kit draws thoughtTokenWords instead
export const thoughtTokens = (n) => !(n > 0) ? '' : n < 1000 ? ` · ${n} tokens` : ` · ${(n / 1000).toFixed(n < 10000 ? 1 : 0).replace(/\.0$/, '')}k tokens`;
// thoughtTokenWords(n) → "4.3k tokens": a thought's reasoning tokens ('' for none)
export const thoughtTokenWords = (n) => !(n > 0) ? '' : n < 1000 ? `${n} tokens` : `${(n / 1000).toFixed(n < 10000 ? 1 : 0).replace(/\.0$/, '')}k tokens`;

/**
 * thoughtView(b, ctx): the agent thinking — open while it streams (the block
 * is live and a turn runs), then folded to how long it took. Its text sits
 * in a box of capped height (css.js): while it streams the box stays at its
 * end, where the new words are, unless the reader scrolled up in it.
 */
export function thoughtView(b, ctx) {
  const live = !!b.live && !!ctx.running && !ctx.ended;
  const timed = b.ms > 0 || !!b.at; // a reducer that times thoughts says when one began: under a second is still a second
  const open = ctx.isOpen(b, 'body', live);
  const toggle = (e) => { if (e.target.open !== ctx.isOpen(b, 'body', live)) ctx.setOpen(b, 'body', e.target.open, live); };
  return html`<div class="bxc-msg"><details class="bxc-thought" ?open=${open} @toggle=${toggle}>
    <summary><bx-icon class="bxc-cr" name="caret-right"></bx-icon><bx-icon class="bxc-cd" name="caret-down"></bx-icon>${live ? html`<span class="bxc-live">Thinking…</span>` : html`<span class="bxc-facts"><span>${timed ? `Thought for ${took(b.ms || 0)}` : 'Thought'}</span>${b.tokens > 0 ? html`<span>${thoughtTokenWords(b.tokens)}</span>` : nothing}</span>`}</summary>
    ${open ? html`<div class="bxc-md" @wheel=${awayByWheel} @scroll=${awayByScroll} ${mdLive(b.text, b, live)}></div>` : nothing}</details></div>`;
}

/**
 * noticeView(b, ctx): a line that is neither the person's nor the agent's —
 * what an automation delivered, a journal line, a restart. Its first line
 * is its heading when more follow. A block may say more: `icon` (a glyph
 * before it; '' a bullet in the glyph's place), `tone` ('bad': something went wrong), `md` (its text is
 * markdown), `fold` (folded to its heading — `title`, else its first line —
 * until the reader opens it; with `md` what is under it is markdown), `action` ({label, title}: the line is a button
 * that tells the host, ChatCtx.act).
 *
 * A host that lets its reader hide its lines (ChatCtx.noticeDismiss: the
 * Agent tab, for xbin's informational ones) is asked about each line that
 * is no button and says nothing went wrong: a line it hides draws nothing
 * (its row stays, keyed and empty: nothing around it moves), one it offers
 * carries a small × — "Don't show this again" — in the visual language of a
 * message's Copy (copyView): shown with the pointer on the line or the
 * keyboard on the button, always where nothing hovers, never part of a
 * selection, its room kept so nothing moves when it shows.
 */
export function noticeView(b, ctx = {}) {
  const text = String(b.text || '');
  const off = ctx.noticeDismiss && !b.action && b.tone !== 'bad' ? ctx.noticeDismiss(b) : null;
  if (off && off.hidden) return nothing;
  const x = off ? noticeX(off) : nothing;
  // (icon '': a line among lines with glyphs keeps their column, with a bullet)
  const glyph = b.icon ? html`<bx-icon class="bxc-ng" name=${b.icon}></bx-icon>` : b.icon === '' ? html`<span class="bxc-ng">•</span>` : nothing;
  const cls = `bxc-notice ${b.tone ? 'bxc-' + b.tone : ''} ${b.icon != null ? 'bxc-line' : ''}`;
  if (b.action && ctx.act) {
    return html`<div class=${cls}>${glyph}<button class="bxc-more" title=${b.action.title || nothing} @click=${() => ctx.act(b)}>${b.action.label || text}</button></div>`;
  }
  if (b.md && !b.fold) return html`<div class="${cls} bxc-nmd">${x}${glyph}<div class="bxc-md" ${mdLive(text, b)}></div></div>`;
  const nl = text.indexOf('\n');
  if (b.fold) {
    const open = ctx.isOpen ? ctx.isOpen(b, 'body', false) : false;
    const toggle = (e) => { if (ctx.setOpen && e.target.open !== open) ctx.setOpen(b, 'body', e.target.open, false); };
    return html`<details class="${cls} bxc-nfold" ?open=${open} @toggle=${toggle}>
      <summary><bx-icon class="bxc-cr" name="caret-right"></bx-icon><bx-icon class="bxc-cd" name="caret-down"></bx-icon>${glyph}${b.title || (nl < 0 ? text : text.slice(0, nl))}${x}</summary>
      ${open && nl >= 0 ? b.md ? html`<div class="bxc-nbody bxc-md" ${mdLive(text.slice(nl + 1), b)}></div>` : html`<div class="bxc-nbody">${text.slice(nl + 1)}</div>` : nothing}</details>`;
  }
  return nl < 0 ? html`<div class=${cls}>${x}${glyph}<span>${text}</span></div>` : html`<div class=${cls}>${x}${glyph}<span><b>${text.slice(0, nl)}</b>${text.slice(nl + 1)}</span></div>`;
}

/** The words of a notice's ×, when its host says none of its own (ChatCtx.noticeDismiss). */
export const NOTICE_X = Object.freeze({ label: "Don't show this again" });

// a notice's × (noticeView): its action row, a message's Copy's look (css.js); a press inside a fold's summary
// neither opens nor closes it
function noticeX(off) {
  const label = off.label || NOTICE_X.label;
  return html`<span class="bxc-acts"><button class="bxc-act" type="button" title=${off.tip ? nothing : off.title || label} data-tip=${off.tip || nothing} aria-label=${label}
    @click=${(e) => { e.preventDefault(); e.stopPropagation(); off.dismiss(); }}><bx-icon name="xmark"></bx-icon></button></span>`;
}

/** turnView(b): a turn's end — its number, why it stopped, what went wrong. */
export function turnView(b) {
  return html`<div class="bxc-turn"><span class="bxc-facts"><span>turn ${b.turn ?? ''}</span><span>${b.stopReason || 'done'}</span></span>${b.error ? html` — <span class="bxc-err">${b.error}</span>` : nothing}</div>`;
}

/** gapView(): part of the transcript is not here. */
export const gapView = () => html`<div class="bxc-gap">… earlier events dropped (log limit)</div>`;

// a host block's live state (its `live`) as the workspace's live mark on the frame (D313, /vendor/bx-live.js)
const LIVE = Object.freeze({ work: 'bx-working', agent: 'bx-working agent', needs: 'bx-needs-you' });

/**
 * hostView(b, ctx): a host block — the kit's frame, the host's card inside
 * it (ctx.host); its title alone when the host draws none. A block may say
 * its live state, `live`: 'work' (work goes on in the background for it),
 * 'agent' (a coding agent works on it) or 'needs' (it waits for the
 * person): the frame carries the live mark (`bx-working`, `bx-working
 * agent`, `bx-needs-you`) and `data-live`, beside the words the card says.
 */
export function hostView(b, ctx) {
  const own = ctx.host ? ctx.host(b) : null;
  if (own == null && !b.title) return nothing;
  const live = LIVE[b.live] ? b.live : '';
  return html`<div class="bxc-host ${live ? LIVE[live] : ''}" data-type=${b.type || ''} data-live=${live || nothing}>${own ?? html`<span class="bxc-muted">${b.title}</span>`}</div>`;
}

// ---- dispatch ---------------------------------------------------------------------------

/**
 * blockView(block, ctx, depth): one block drawn. The host is asked first
 * (ctx.other: a kind of its own, or a kit kind it draws its own way); null
 * or undefined leaves the block to the kit. A kind nobody draws is nothing.
 */
export function blockView(b, ctx, depth = 0) {
  if (!b) return nothing;
  if (ctx.other) { const own = ctx.other(b, depth); if (own != null) return own; }
  switch (b.kind) {
    case 'user': return userView(b, ctx);
    case 'assistant': return assistantView(b, ctx);
    case 'draft': return draftView(b, ctx);
    case 'thought': return thoughtView(b, ctx);
    case 'tool': return toolView(b, ctx, depth, innerView);
    case 'agent': return agentView(b, ctx, depth, innerView);
    case 'changes': return changesView(b, ctx);
    case 'plan': return planView(b, ctx);
    case 'perm': return permView(b, ctx);
    case 'ask': return askView(b, ctx);
    case 'signin': return signinView(b, ctx);
    case 'notice': return noticeView(b, ctx);
    case 'turn': return turnView(b, ctx);
    case 'gap': return gapView(b, ctx);
    case 'host': return hostView(b, ctx);
  }
  return nothing;
}

/**
 * innerView(block, ctx, depth): a block inside another's card (a subagent's
 * steps, a sub-conversation's blocks) — its view in an element that carries
 * its key, like a row: `<div class="bxc-in" data-k=…>`.
 */
export function innerView(b, ctx, depth = 1) {
  return b ? html`<div class="bxc-in" data-k=${b.k} data-kind=${b.kind} ${attrsOf(ctx, b, depth)}>${blockView(b, ctx, depth)}</div>` : nothing;
}

// a request that waits holds live form state (values, a busy answer): it is drawn every time
const waits = (b) => (b.kind === 'perm' && !b.by) || (b.kind === 'ask' && !b.action);

/** rowKey(b): what a row is drawn again for — everything outside the block's own version that its picture reads. */
const rowDeps = (b, ctx) => [b.v, ctx.rev ? ctx.rev(b) : 0, !!ctx.ended, !!ctx.readonly,
  (b.kind === 'thought' || b.kind === 'agent' || !!b.children) && !!ctx.running, mdEpoch, diffEpoch, crowded(b), b.kind === 'tool' ? wfRev(b, ctx) : 0];

/**
 * rowView(block, ctx): one row of a transcript — `<div class="bxc-row"
 * data-k=…>` holding the block's view, which is computed again only when
 * the block's version, the host's revision for it (ctx.rev), the turn's
 * running (for the kinds that read it) or a highlighter's arrival changed.
 */
export function rowView(b, ctx) {
  return html`<div class="bxc-row" data-k=${b.k} data-kind=${b.kind} ${attrsOf(ctx, b, 0)}>${waits(b) ? blockView(b, ctx) : guard(rowDeps(b, ctx), () => blockView(b, ctx))}</div>`;
}

/** markCrowd(blocks): sub-agents started together are a line each (blocks.js) — for a host that draws its rows with rowView. */
export { markCrowd };

/** rowsView(blocks, ctx): the rows of blocks, keyed by k (the scroller's direct children: /vendor/chat/window.js measures them). */
export function rowsView(blocks, ctx) {
  markCrowd(blocks);
  return repeat(blocks || [], (b) => b.k, (b) => rowView(b, ctx));
}

// ---- beside the transcript --------------------------------------------------------------

/**
 * activityView(blocks, ctx): what the running turn is doing right now, for
 * under the transcript — the call in flight, else "Working…"; nothing when
 * no turn runs or an open thought already says it.
 */
export function activityView(blocks, ctx) {
  if (!ctx.running || ctx.ended) return nothing;
  const last = blocks[blocks.length - 1];
  if (last && last.kind === 'thought' && last.live) return nothing;
  let tool = null;
  for (let i = blocks.length - 1; i >= 0 && !tool && blocks[i].kind !== 'turn'; i--) if (blocks[i].kind === 'tool' && blocks[i].rec.status === 'in_progress') tool = blocks[i];
  const flow = tool && viewOf(tool); // (its script is no headline)
  return html`<div class="bxc-activity bxc-muted"><span class="bxc-live">${flow ? `Running workflow ${flow.name || ''}…` : tool ? `Running ${headline(tool.rec)}…` : 'Working…'}</span></div>`;
}

/**
 * usageView(usage, opts): a Transcript's usage as a badge — the share of the
 * context in use (the tokens when its size is unknown), the cost when the
 * host has it, tinted as it fills (blocks.js usageBadge). opts.short: without
 * the cost.
 */
export function usageView(usage, opts = {}) {
  const u = usageBadge(usage);
  if (!u) return nothing;
  return html`<span class="bxc-usage bxc-facts ${u.tone ? 'bxc-' + u.tone : ''}" title=${u.tip} data-pct=${u.pct ?? ''}>${(opts.short ? [u.head] : u.parts).map((p) => html`<span>${p}</span>`)}</span>`;
}
