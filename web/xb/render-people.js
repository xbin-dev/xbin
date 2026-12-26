/**
 * xb/render-people.js — a chat between people (`message` rev 4, D419): whom
 * a message is from, what it answers, the reactions under it, what became of
 * it, and the menu a press on it opens. render-chat.js draws the message and
 * puts these round its words. The rules are the app's (XbinRendererModel
 * ChatPeople.swift): whose picture shows, what a press offers.
 *
 * What a finger does in the app a browser does with what it has: the menu
 * opens on a right-click (a long press on a touch screen), and Reply is its
 * first item — the swipe that replies is the app's alone.
 */
import { css } from '/vendor/lit-all.min.js';
import { html, nothing, P, cls, icon, str, toneVar } from '/vendor/xb/render-base.js';
import { initials } from '/vendor/xb/kit-format.js';
import { fileKind, fileIcon } from '/vendor/xb/media-format.js';

const shape = (v) => (v && typeof v === 'object' && !Array.isArray(v) ? v : null);

// senderOf(n): whom another's message is from ({name, src, tone}), or null —
// the person's own and a system note have no picture.
export function senderOf(n) {
  const p = P(n), a = n.t === 'message' ? shape(p.avatar) : null;
  if (!a || p.role === 'user' || p.role === 'system' || !(str(a.name) || str(a.src))) return null;
  return { name: str(a.name), src: str(a.src), tone: str(a.tone) };
}

// besides(kids) → Map(key → 'shown' | 'held'): messages of one sender in a
// row show the picture once, by the last; the others keep its place. Null
// where no message has one.
export function besides(kids) {
  const all = (kids || []).map(senderOf);
  if (!all.some(Boolean)) return null;
  const same = (a, b) => !!a && !!b && a.name === b.name && a.src === b.src && a.tone === b.tone;
  return new Map(all.flatMap((a, i) => (a ? [[kids[i].k, same(a, all[i + 1]) ? 'held' : 'shown']] : [])));
}

export function avatarTpl(who, cx) {
  const url = who.src ? cx.v.image(who.src) : '', letters = initials(who.name);
  return html`<span class="m-av" role="img" aria-label=${who.name || nothing} style=${`--av:${toneVar(who.tone || 'accent')}`}>
    ${letters ? html`<span>${letters}</span>` : icon('person')}${url
      ? html`<img src=${url} alt="" @error=${(e) => e.currentTarget.setAttribute('data-failed', '')}>` : nothing}</span>`;
}

// quoteTpl(n, cx): who said what it answers, and one line of it
export function quoteTpl(n, cx) {
  const q = P(n).role === 'system' ? null : shape(P(n).quote);
  const who = str(q?.sender), said = str(q?.text).split(/\s+/).filter(Boolean).join(' ');
  if (!who && !said) return nothing;
  const spoken = `${who ? `In reply to ${who}` : 'In reply'}${said ? `: ${said}` : ''}`;
  const face = html`${who ? html`<span class="m-qw">${who}</span>` : nothing}${said ? html`<span class="m-qt">${said}</span>` : nothing}`;
  return cx.on(n, 'quote') ? html`<button class="m-quote" aria-label=${spoken} @click=${(e) => { e.stopPropagation(); cx.emit(n, 'quote', {}); }}>${face}</button>`
    : html`<div class="m-quote" aria-label=${spoken}>${face}</div>`;
}

// reactionsTpl(n, cx): a chip each, once per emoji; the person's own is
// outlined and its count bold
export function reactionsTpl(n, cx) {
  const list = P(n).role !== 'system' && Array.isArray(P(n).reactions) ? P(n).reactions : [];
  const seen = new Set();
  const chips = list.filter((r) => {
    const e = str(shape(r)?.emoji);
    if (!e || seen.has(e) || !((r.count ?? 1) >= 1)) return false;
    seen.add(e);
    return true;
  }).map((r) => {
    const count = Math.floor(r.count ?? 1), mine = r.mine === true;
    const spoken = [r.emoji, count > 1 ? count : '', str(r.label) || (mine ? (count > 1 ? 'yours too' : 'yours') : '')].filter(Boolean).join(', ');
    return html`<button class=${cls('m-react', mine && 'mine')} aria-label=${spoken} aria-pressed=${mine ? 'true' : 'false'} ?disabled=${!cx.on(n, 'react')}
      @click=${() => cx.emit(n, 'react', { emoji: r.emoji })}><span>${r.emoji}</span>${count > 1 ? html`<span class="m-rn">${count}</span>` : nothing}</button>`;
  });
  return chips.length ? html`<div class="m-reacts">${chips}</div>` : nothing;
}

const STATUS = { sending: 'Sending…', sent: 'Sent', delivered: 'Delivered', read: 'Read', failed: 'Not sent' };
// statusTpl(n, cx): what became of the person's own message
export function statusTpl(n, cx) {
  const s = P(n).role === 'user' ? P(n).status : null;
  if (!Object.hasOwn(STATUS, str(s))) return nothing;
  if (s !== 'failed') return html`<div class="m-status">${STATUS[s]}</div>`;
  return html`<div class="m-status failed">${icon('error')}<span>${STATUS.failed}</span>${cx.on(n, 'retry')
    ? html`<button class="m-retry" @click=${() => cx.emit(n, 'retry', {})}>Try again</button>` : nothing}</div>`;
}

// messageMenu(n, acts, cx) → {press, button, menu}: whether a press on the
// bubble opens the menu, whether the ⋯ stands by the message, and the menu
// itself — the reactions in a row, Reply, the tile's items, Select text.
export function messageMenu(n, acts, cx) {
  const p = P(n), own = acts[0], items = own?.c || [];
  const emojis = cx.on(n, 'react') && Array.isArray(p.emojis) ? [...new Set(p.emojis.map(str).filter(Boolean))].slice(0, 6) : [];
  const reply = cx.on(n, 'reply');
  const only = items.length > 0 && ['press', 'foot'].includes(P(own).menu);
  const press = only || reply || emojis.length > 0;
  if (!press) return { press, button: items.length > 0, menu: own };
  const words = str(p.text);
  return { press, button: items.length > 0 && !only, menu: { k: `${n.k}#menu`, t: 'actions', c: [
    ...(emojis.length || reply ? [{ k: `${n.k}#head`, t: '#message-head', of: n, emojis, reply }] : []),
    ...items,
    ...(words ? [{ k: `${n.k}#foot`, t: '#message-foot', of: n }] : []),
  ] } };
}

function menuHead(h, cx) {
  const say = (type, payload) => () => { cx.v.closeOverlay(); cx.emit(h.of, type, payload); };
  return html`${h.emojis.length ? html`<div class="m-emojis">${h.emojis.map((e) => html`<button aria-label=${`React ${e}`} @click=${say('react', { emoji: e })}>${e}</button>`)}</div>` : nothing}
    ${h.reply ? html`<button class="btn b-menu r-default m-item" @click=${say('reply', {})}><span class="b-label">Reply</span>${icon('reply')}</button>` : nothing}`;
}
// Select text: the bubble's words, all of them to begin with
function menuFoot(f, cx) {
  const select = () => {
    cx.v.closeOverlay();
    const words = cx.v.renderRoot.querySelector(`xb-message[data-k="${CSS.escape(f.of.k)}"] .m-words`);
    if (words) getSelection()?.selectAllChildren(words);
  };
  return html`<div class="pop-sep"></div><button class="btn b-menu r-default m-item" @click=${select}><span class="b-label">Select text</span></button>`;
}
// (nodes of the menu alone: no tile can name them)
export const MENU_PARTS = { '#message-head': menuHead, '#message-foot': menuFoot };

// fileTap(n, cx, files, i): what a tap on a message's file does — the
// tile's `file`, else the viewer with all of them that can be opened; null:
// as before rev 4 (a picture large, another file nothing).
export function fileTap(n, cx, files, i) {
  if (cx.on(n, 'file')) return () => cx.emit(n, 'file', { index: i });
  const there = files.filter((f) => str(f?.src));
  if (typeof cx.v.openFiles !== 'function' || !str(files[i]?.src)) return null;
  return () => cx.v.openFiles(there, there.indexOf(files[i]));
}
export const chipIcon = (f, opens) => (opens ? fileIcon(fileKind(str(f?.name), str(f?.mime))) : /^image\//.test(str(f?.mime)) ? 'photo' : 'paperclip');

export const PEOPLE_CSS = css`
  /* another person's: in a bubble, the picture at its foot or its place kept */
  .m-person { padding: 0 24px 0 36px; }
  .m-person .m-bubble { position: relative; align-self: flex-start; padding: 9px 14px; border-radius: var(--xb-radius); border: 1px solid var(--xb-border); background: var(--xb-surface); }
  .m-person.muted .m-bubble { background: none; }
  .m-av { position: absolute; left: -37px; bottom: -1px; width: 28px; height: 28px; display: flex; align-items: center; justify-content: center; overflow: hidden;
    border-radius: 50%; /* theme-ok: a person's picture is round, as the app draws it */
    background: color-mix(in srgb, var(--av) 16%, var(--xb-surface)); color: var(--av); font-size: calc(28px * 0.43); font-weight: 600; line-height: 1; } /* (a part of the picture, whatever the text size) */
  .m-av img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
  .m-av img[data-failed] { display: none; }
  .m-av .ic { width: 16px; height: 16px; }
  .m-quote { display: flex; flex-direction: column; gap: 1px; max-width: 100%; margin: 1px 0 8px; padding: 1px 0 1px 10px; border-left: 2px solid var(--xb-accent-text); text-align: left; font: var(--xb-font-footnote); }
  .m-quote > * { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
  .m-qw { font-weight: 600; color: var(--xb-accent-text); }
  .m-qt { color: var(--xb-muted); }
  .m-reacts { display: flex; flex-wrap: wrap; gap: 6px; }
  .m-user .m-reacts { justify-content: flex-end; }
  .m-react { display: inline-flex; align-items: center; gap: 4px; padding: 4px 8px; border-radius: var(--xb-radius); background: var(--xb-fill); font: var(--xb-font-footnote); }
  .m-react:disabled { opacity: 1; }
  .m-rn { color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .m-react.mine { background: color-mix(in srgb, var(--xb-accent) 16%, transparent); box-shadow: inset 0 0 0 1.5px var(--xb-accent-text); }
  .m-react.mine .m-rn { color: var(--xb-accent-text); font-weight: 700; }
  .m-status { display: flex; align-items: center; gap: 4px; font: var(--xb-font-caption); color: var(--xb-muted); }
  .m-status.failed { color: var(--xb-danger); }
  .m-status .ic { width: 1.1em; height: 1.1em; }
  .m-retry { margin-left: 6px; font-weight: 600; color: var(--xb-accent-text); }
  button.m-file { color: var(--xb-text); text-align: left; cursor: pointer; }
  /* with menu="press" nothing stands by the message: the button is there for a keyboard, and shows when it has the focus */
  .m-more.away:not(:focus-visible) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  .m-emojis { display: flex; justify-content: space-between; gap: 2px; padding: 6px 10px; border-bottom: 0.5px solid var(--xb-separator); font-size: 24px; line-height: 36px; }
  .m-emojis button { flex: 1; text-align: center; }
  .m-item + xb-button { border-top: 0.5px solid var(--xb-separator); }
`;
