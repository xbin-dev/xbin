/**
 * <welcome-notes> — a clickable board of builder notes: the working parts.
 *
 * Three levels: the board (all notes) → a topic (intro + child notes) →
 * a detail page (prose + code). What they say is notes-data.js; each note
 * has a small picture (minis.js) that moves only while the note is under
 * the pointer or focused, and once as it opens (D278). Deep-linkable:
 * #rbac, #storage/kv.
 */
import { LitElement, html, css, nothing } from 'lit';
import { scrollCss } from '/vendor/scroll-css.js';
import { NOTES } from './notes-data.js';
import { MINI, MINI_CSS } from './minis.js';

const framed = window.parent !== window;
const mini = (id, play = false) => (MINI[id]
  ? html`<svg class="mini ${play ? 'play' : ''}" viewBox="0 0 48 48" width="48" height="48" aria-hidden="true" focusable="false">${MINI[id]}</svg>`
  : nothing);

class WelcomeNotes extends LitElement {
  static properties = {
    _path: { state: true }, // [] board · [topic] · [topic, child]
  };

  constructor() {
    super();
    this._path = WelcomeNotes.fromHash();
    // the fragment moved under us (a workspace link here, Back in the shell)
    this._onHash = () => {
      const p = WelcomeNotes.fromHash();
      if (p.join('/') === this._path.join('/')) return;
      this._path = p;
      this.updateComplete.then(() => this.scrollIntoView({ block: 'nearest', behavior: 'smooth' }));
    };
  }
  connectedCallback() { super.connectedCallback(); addEventListener('hashchange', this._onHash); }
  firstUpdated() { if (this._path.length) this.scrollIntoView({ block: 'nearest' }); } // opened on a note: it's in view
  disconnectedCallback() { super.disconnectedCallback(); removeEventListener('hashchange', this._onHash); }

  // deep-linkable: /c/apps/welcome/#rbac or #storage/kv
  static fromHash() {
    const [topId, childId] = location.hash.replace(/^#/, '').split('/');
    const top = NOTES.find((n) => n.id === topId);
    const child = top?.children?.find((c) => c.id === childId);
    return child ? [top.id, child.id] : top ? [top.id] : [];
  }

  // Base Two (D184): theme.css's tokens only (the page links it and opts
  // in), so the board is right in light and dark — plates on the panel, the
  // in-app docs' body type, code on the code well. The featured note is a
  // plate with its caps bar (design.md), not a field colour.
  static styles = [scrollCss, MINI_CSS, css`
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

    /* ---- breadcrumbs ---- */
    .crumbs {
      display: flex; align-items: center; gap: 6px; flex-wrap: wrap;
      margin: 2px 0 12px; color: var(--bx-muted);
    }
    .crumbs button {
      background: none; border: none; padding: 0; cursor: pointer;
      font: inherit; letter-spacing: inherit; color: var(--bx-link);
    }
    .crumbs button:hover { text-decoration: underline; }
    .crumbs .here { color: var(--bx-text); font-weight: 600; }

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

    /* ---- the featured "start here" note: a plate, its caps bar in the text colour ---- */
    .note.featured {
      grid-column: 1 / -1; padding: 0; gap: 0; grid-template-columns: minmax(0, 1fr);
      border-color: var(--bx-border-strong);
    }
    .note.featured .ph {
      padding: 4px 12px; background: var(--bx-text); color: var(--bx-panel);
      font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase;
    }
    .note.featured .pb { display: grid; grid-template-columns: 48px minmax(0, 1fr); gap: 16px; align-items: start; padding: 12px 16px 14px; }
    .note.featured .h { font: var(--bx-font-heading); letter-spacing: var(--bx-tracking-heading); }
    .note.featured .teaser { font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); color: var(--bx-text); margin-top: 2px; }

    /* ---- opened topic / detail: one plate ---- */
    .sheet {
      position: relative;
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

  _go(path) {
    this._path = path;
    history.replaceState(null, '', path.length ? `#${path.join('/')}`
                                               : location.pathname);
    this.updateComplete.then(() =>
      this.scrollIntoView({ block: 'nearest', behavior: 'smooth' }));
  }

  _crumbs(top, child) {
    if (!top) return nothing;
    return html`
      <nav class="crumbs">
        <button @click=${() => this._go([])}>all notes</button>
        <span>›</span>
        ${child
          ? html`<button @click=${() => this._go([top.id])}>${top.title}</button>
                 <span>›</span><span class="here">${child.title}</span>`
          : html`<span class="here">${top.title}</span>`}
      </nav>`;
  }

  _sticky(note, path) {
    const kid = path.length > 1;
    const words = html`<span><span class="h">${note.title}</span><span class="teaser">${note.teaser}</span></span>`;
    if (note.featured) {
      return html`<button class="note featured go" @click=${() => this._go(path)}>
        <span class="ph">${note.badge ?? 'start here'}</span>
        <span class="pb">${mini(note.id)}${words}</span></button>`;
    }
    return html`<button class="note ${kid ? 'kid' : 'go'}" @click=${() => this._go(path)}>${kid ? nothing : mini(note.id)}${words}</button>`;
  }

  _board() {
    return html`<div class="board">
      ${NOTES.map((n) => this._sticky(n, [n.id]))}
    </div>`;
  }

  // the agent note's way to its dock: the shell opens it as its chip would (xbin:open-agent, D278)
  _openAgent(top) {
    if (!top.opens) return nothing;
    if (!framed) return html`<p class="docs-link">Open it from your workspace: the workspace agent chip in the top bar, or Ctrl+J.</p>`;
    return html`<div class="open-agent">
      <button @click=${() => window.parent.postMessage({ type: 'xbin:open-agent' }, '*')}>Open my workspace agent</button>
      <span>${matchMedia('(max-width: 600px)').matches ? 'or the agent\u2019s button in the top bar' : 'or the workspace agent chip in the top bar, or Ctrl+J'}</span></div>`;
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
      ${this._crumbs(top, child)}
      ${!top ? this._board() : child ? this._detail(top, child) : this._topic(top)}
    `;
  }
}

customElements.define('welcome-notes', WelcomeNotes);
