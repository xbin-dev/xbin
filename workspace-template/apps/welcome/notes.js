/**
 * <welcome-notes> — a clickable board of builder notes: the working parts.
 *
 * Three levels: the board (all notes) → a topic (intro + child notes) →
 * a detail page (prose + code). What they say is notes-data.js; each note
 * has a small picture (minis.js) that moves only while the note is under
 * the pointer or focused, and once as it opens (D278). The notes marked
 * featured — the workspace agent and the mental model (model.js) — lead
 * the board together, as "start here". Deep-linkable: #rbac, #storage/kv;
 * the page's old anchor for the mental model, #model-h, lands on its note.
 *
 * Its bar stays at the top of the view (D328; on a phone it scrolls with
 * the note): on the board the page's title (slot "title"), on a note a
 * back control — a button the size of any control, "Back to the working
 * parts", first in the keyboard's order — and where the note sits; the
 * page's own control at its end (slot "end": the showcase again). Escape
 * goes up a level. On the board the page's heading for it (slot "head")
 * leads.
 */
import { LitElement, html, css, nothing } from 'lit';
import { scrollCss } from '/vendor/scroll-css.js';
import { NOTES } from './notes-data.js';
import { MINI, MINI_CSS } from './minis.js';
import { MODEL_CSS } from './model.js';
import '/vendor/bx-icons.js'; // (<bx-icon>: the way back's arrow)

const framed = window.parent !== window;
const mini = (id, play = false) => (MINI[id]
  ? html`<svg class="mini ${play ? 'play' : ''}" viewBox="0 0 48 48" width="48" height="48" aria-hidden="true" focusable="false">${MINI[id]}</svg>`
  : nothing);
// old anchors on the page that are notes now
const ALIAS = { 'model-h': 'model' };

// fromHash: the note the fragment names — [] the board, [topic], [topic, child] — an old anchor turned into its note's
export function fromHash() {
  let h = location.hash.replace(/^#/, '');
  if (ALIAS[h]) { h = ALIAS[h]; history.replaceState(null, '', `#${h}`); }
  const [topId, childId] = h.split('/');
  const top = NOTES.find((n) => n.id === topId);
  const child = top?.children?.find((c) => c.id === childId);
  return child ? [top.id, child.id] : top ? [top.id] : [];
}
// the fragment opens a note (the page then shows the working parts, whatever else it would show: page.js)
export const noteInHash = () => fromHash().length > 0;

class WelcomeNotes extends LitElement {
  static properties = {
    _path: { state: true }, // [] board, [topic], [topic, child]
  };

  constructor() {
    super();
    this._path = fromHash();
    // the fragment moved under us (a workspace link here, Back in the shell)
    this._onHash = () => {
      const p = fromHash();
      if (p.join('/') === this._path.join('/')) return;
      this._path = p;
      this.updateComplete.then(() => this._top());
    };
    // Escape: up a level, while a note is open and in sight
    this._onKey = (e) => {
      if (e.key !== 'Escape' || e.defaultPrevented || !this._path.length || !this.offsetParent) return;
      e.preventDefault();
      this._go(this._path.slice(0, -1), true);
    };
  }
  connectedCallback() { super.connectedCallback(); addEventListener('hashchange', this._onHash); document.addEventListener('keydown', this._onKey); }
  firstUpdated() { if (this._path.length) this._top(); } // opened on a note: it's in view
  disconnectedCallback() { super.disconnectedCallback(); removeEventListener('hashchange', this._onHash); document.removeEventListener('keydown', this._onKey); }

  // the view's top in sight (the bar is sticky: the note starts under it)
  _top() { if (this.offsetParent && this.getBoundingClientRect().top < 0) this.scrollIntoView({ block: 'start' }); }

  // Base Two (D184): theme.css's tokens only (the page links it and opts
  // in), so the board is right in light and dark — plates on the panel, the
  // in-app docs' body type, code on the code well. The start-here group is a
  // plate with its caps bar (design.md), not a field colour.
  static styles = [scrollCss, MINI_CSS, MODEL_CSS, css`
    :host { display: block; }
    p { margin: 8px 0 0; font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); color: var(--bx-text); }
    ul { margin: 8px 0 0; padding-left: 18px; }
    li { font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); margin-top: 4px; }
    code {
      background: var(--bx-code-bg);
      border: 1px solid var(--bx-border);
      border-radius: var(--bx-radius); padding: 0 4px;
      font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code);
    }
    pre {
      background: var(--bx-code-bg);
      border: 1px solid var(--bx-border);
      border-radius: var(--bx-radius); padding: 8px 12px; margin: 8px 0 0;
      font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code);
      overflow-x: auto; white-space: pre;
    }
    pre code { border: 0; padding: 0; background: none; }
    a { color: var(--bx-link); text-decoration: none; }
    a:hover { text-decoration: underline; }
    button { font: inherit; letter-spacing: inherit; }
    :focus-visible { outline: var(--bx-focus-outline); outline-offset: var(--bx-focus-offset); box-shadow: var(--bx-focus-halo); }

    /* ---- the bar: the title, or the way back and where the note sits; the page's control at its end ---- */
    .bar {
      position: sticky; top: 0; z-index: 2; display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px;
      padding: 8px 0; background: var(--bx-panel); border-bottom: 1px solid var(--bx-border);
    }
    .bar .lead { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; min-width: 0; flex: 1 1 auto; }
    .bar ::slotted([slot="end"]) { margin-left: auto; }
    button.back {
      flex: none; display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; min-height: var(--bx-control-h); padding: 0 12px 0 8px; cursor: pointer; white-space: nowrap;
      font: var(--bx-font); font-weight: 600; letter-spacing: var(--bx-tracking-ui); color: var(--bx-text);
      background: var(--bx-panel); border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius);
    }
    button.back:hover { background: var(--bx-hover); }
    button.back bx-icon { flex: none; }
    .crumbs { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; min-width: 0; color: var(--bx-muted);
      font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); }
    .crumbs button {
      background: none; border: none; padding: 0; cursor: pointer; min-height: var(--bx-control-h);
      font: inherit; letter-spacing: inherit; color: var(--bx-link);
    }
    .crumbs button:hover { text-decoration: underline; }
    .crumbs .here { color: var(--bx-text); font-weight: 600; }
    .head { margin-top: 16px; }
    /* a phone: the note keeps the screen's height — the bar scrolls with it (it is the first thing a note shows, and
       sticky its two rows took a fifth of a small screen); the crumb of a topic, which its heading repeats, and the
       showcase's button, which the board keeps, are left out there */
    @media (max-width: 520px) {
      .bar { position: static; }
      .bar.at-topic .crumbs, .bar.at-note slot[name="end"] { display: none; }
    }

    /* ---- the notes: plates, each with its picture ---- */
    .board {
      display: grid; gap: 8px;
      grid-template-columns: repeat(auto-fill, minmax(min(100%, 232px), 1fr));
      padding: 4px 0 8px;
    }
    .note {
      display: grid; grid-template-columns: 48px minmax(0, 1fr); gap: 12px; align-items: start;
      background: var(--bx-panel);
      border: 1px solid var(--bx-border);
      border-radius: var(--bx-radius);
      padding: 12px;
      min-height: 72px; box-sizing: border-box;
      cursor: pointer;
      text-align: left; color: var(--bx-text);
    }
    .note:hover { background: var(--bx-hover); border-color: var(--bx-border-strong); }
    .note .h { display: block; font-weight: 600; color: var(--bx-text); }
    .note .teaser { display: block; margin: 4px 0 0; font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); color: var(--bx-muted); }
    .note.kid { grid-template-columns: minmax(0, 1fr); }
    .board.sub { grid-template-columns: repeat(auto-fill, minmax(min(100%, 176px), 1fr)); }

    /* ---- "start here": one plate, its caps bar in the text colour, the featured notes side by side in it ---- */
    .start { grid-column: 1 / -1; border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); background: var(--bx-panel); }
    .start .ph {
      padding: 4px 12px; background: var(--bx-text); color: var(--bx-panel);
      font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase;
    }
    .start .pb { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 300px), 1fr)); }
    .note.featured { gap: 16px; padding: 12px 16px 14px; border: 0; border-radius: 0; box-shadow: -1px -1px 0 var(--bx-border); }
    .note.featured .h { font: var(--bx-font-heading); letter-spacing: var(--bx-tracking-heading); }
    .note.featured .teaser { font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); color: var(--bx-text); margin-top: 2px; }

    /* ---- opened topic / detail: one plate ---- */
    .sheet {
      position: relative;
      margin-top: 12px;
      background: var(--bx-panel);
      border: 1px solid var(--bx-border);
      border-radius: var(--bx-radius);
      padding: 16px;
    }
    .sheet .sh { display: flex; align-items: center; gap: 12px; }
    .sheet h3 { margin: 0; font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); }
    .sheet .kids-label {
      display: block; margin: 16px 0 4px;
      font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro);
      text-transform: uppercase; color: var(--bx-muted);
    }
    .sheet .docs-link { margin-top: 12px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
    .open-agent { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; margin-top: 12px; }
    .open-agent button {
      display: inline-flex; align-items: center; height: var(--bx-control-h); padding: 0 12px; cursor: pointer;
      font-weight: 600; color: var(--bx-text); background: var(--bx-panel);
      border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius);
    }
    .open-agent button:hover { background: var(--bx-hover); }
    .open-agent span { font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); color: var(--bx-muted); }
  `];

  // go(path, byKey): another note, or the board. A note's way back takes the keyboard's focus (it's the first thing in
  // it); back on the board, the note that was open has it.
  _go(path, focus = false) {
    const from = this._path;
    this._path = path;
    history.replaceState(null, '', path.length ? `#${path.join('/')}`
                                               : location.pathname);
    this.updateComplete.then(() => {
      this._top();
      if (!focus) return;
      const el = path.length ? this.renderRoot.querySelector('button.back')
        : this.renderRoot.querySelector(`[data-note="${from[0]}"]`);
      el?.focus({ preventScroll: true });
    });
  }

  _bar(top, child) {
    const lead = top
      ? html`<button class="back" @click=${() => this._go([], true)}><bx-icon name="arrow-left"></bx-icon>Back to the working parts</button>
        <nav class="crumbs" aria-label="Where this note is">
          ${child
            ? html`<button @click=${() => this._go([top.id], true)}>${top.title}</button>
                   <span aria-hidden="true">›</span><span class="here" aria-current="page">${child.title}</span>`
            : html`<span class="here" aria-current="page">${top.title}</span>`}
        </nav>`
      : html`<slot name="title"></slot>`;
    return html`<div class="bar ${top ? 'at-note' : ''} ${top && !child ? 'at-topic' : ''}"><div class="lead">${lead}</div><slot name="end"></slot></div>`;
  }

  _sticky(note, path) {
    const kid = path.length > 1;
    const words = html`<span><span class="h">${note.title}</span><span class="teaser">${note.teaser}</span></span>`;
    const go = () => this._go(path, true);
    if (note.featured) return html`<button class="note featured go" data-note=${note.id} @click=${go}>${mini(note.id)}${words}</button>`;
    return html`<button class="note ${kid ? 'kid' : 'go'}" data-note=${note.id} @click=${go}>${kid ? nothing : mini(note.id)}${words}</button>`;
  }

  _board() {
    const lead = NOTES.filter((n) => n.featured);
    return html`<div class="head"><slot name="head"></slot></div>
      <div class="board">
        <div class="start" role="group" aria-labelledby="start-h"><div class="ph" id="start-h">${lead[0]?.badge ?? 'start here'}</div>
          <div class="pb">${lead.map((n) => this._sticky(n, [n.id]))}</div></div>
        ${NOTES.filter((n) => !n.featured).map((n) => this._sticky(n, [n.id]))}
      </div>`;
  }

  // the agent note's way to its dock: the shell opens it as its chip would (xbin:open-agent, D278)
  _openAgent(top) {
    if (!top.opens) return nothing;
    if (!framed) return html`<p class="docs-link">Open it from your workspace: the workspace agent chip in the top bar, or Ctrl+J.</p>`;
    return html`<div class="open-agent">
      <button @click=${() => window.parent.postMessage({ type: 'xbin:open-agent' }, '*')}>Open my workspace agent</button>
      <span>${matchMedia('(max-width: 600px)').matches ? 'or the agent’s button in the top bar' : 'or the workspace agent chip in the top bar, or Ctrl+J'}</span></div>`;
  }

  _topic(top) {
    return html`
      <article class="sheet">
        <div class="sh">${mini(top.id, true)}<h3>${top.title}</h3></div>
        ${top.intro}
        ${this._openAgent(top)}
        ${top.children?.length
          ? html`<span class="kids-label">pull a thread</span>
                 <div class="board sub">
                   ${top.children.map((c) => this._sticky(c, [top.id, c.id]))}
                 </div>`
          : nothing}
        ${top.docs
          ? html`<p class="docs-link">full story:
              <a href="/docs/${top.docs}" target="_blank">docs/${top.docs}</a></p>`
          : nothing}
      </article>`;
  }

  _detail(top, child) {
    return html`
      <article class="sheet">
        <h3>${top.title} › ${child.title}</h3>
        ${child.body}
        ${top.docs
          ? html`<p class="docs-link">full story:
              <a href="/docs/${top.docs}" target="_blank">docs/${top.docs}</a></p>`
          : nothing}
      </article>`;
  }

  render() {
    const [topId, childId] = this._path;
    const top = NOTES.find((n) => n.id === topId);
    const child = top?.children?.find((c) => c.id === childId);
    return html`
      ${this._bar(top, child)}
      ${!top ? this._board() : child ? this._detail(top, child) : this._topic(top)}
    `;
  }
}

customElements.define('welcome-notes', WelcomeNotes);
