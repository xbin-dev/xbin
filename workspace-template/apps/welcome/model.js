/**
 * model.js — the mental model, drawn (D328): one still diagram of how the
 * workspace's pieces relate, in the tour's own language (intro-stage.js):
 * flat blocks and rules in the theme's tokens, the real names of things,
 * a short line of words per part under it. HTML and CSS rather than one
 * SVG, so it restacks in a narrow tile and on a phone instead of shrinking
 * (container queries on the figure): the person and their agent above the
 * workspace; in it the shell's bar, then a scope holding two tiles — one
 * opened up (its page, its backend, its data, its >_ window), the other
 * using it through a binding.
 *
 * The drawing is hidden from screen readers; the figure's caption says
 * every part in words, the same ideas as the drawing (the key), and what
 * they add up to. The accent marks the one action in it: the person's
 * approval. notes.js shows it as the "The mental model" note.
 */
import { html, css } from '/vendor/lit-all.min.js';

const ROWS = [
  ['you', 'You ask for outcomes and approve each plan: nothing changes before you do.'],
  ['workspace agent', 'Your own agent across the whole workspace: it plans, briefs each tile’s own agent, and asks you before it changes anything.'],
  ['workspace', 'This directory tree, served live: the page you are reading is a file in it.'],
  ['shell/', 'The layout around every tile — top bar, sidebar, screens — is itself a component, editable like any other.'],
  ['scope', 'A subtree that acts as one app: it owns its resources and its trust boundary.'],
  ['tile', 'Any directory with an index.html and/or a backend (a component, in the docs), and its own git repo. Its path is its identity: moving it renames it, copying it forks it.'],
  ['backend', 'An optional live process (Go, Node or Python) beside the page, rebuilt and swapped in when you save: live reload, which a tile can pause.'],
  ['data', 'kv, sqlite, files, bus and cron: the resources its scope owns.'],
  ['>_', 'The tile’s window: terminals and coding agents in that tile’s own sandbox. They act as the tile, never as you; admin work stays in the browser or host-side bx.'],
  ['binding', 'A tile reaches another only through an API you granted.'],
];

// an arrow with its words: r → l ← d ↓ u ↑ (a line and a square head; the words beside it)
const arrow = (dir, words, cls = '') => html`<span class="mm-ar ${dir} ${cls}"><i></i><span>${words}</span></span>`;

export const MODEL = html`<figure class="mm">
  <div class="mm-draw" aria-hidden="true">
    <div class="mm-top">
      <div class="mm-who mm-you"><bx-icon name="person"></bx-icon><b>you</b></div>
      <div class="mm-asks">${arrow('r', 'ask for an outcome')}${arrow('l', 'approve its plan', 'yes')}</div>
      <div class="mm-who mm-agent"><bx-icon name="agent"></bx-icon><b>workspace agent</b></div>
      <div class="mm-brief">${arrow('d', 'briefs each tile’s agent')}</div>
    </div>
    <div class="mm-ws">
      <div class="mm-h"><b class="mono">workspace</b><span>a directory tree, served live</span></div>
      <div class="mm-shell"><b class="mono">shell/</b><span class="mm-tab on">Home</span><span class="mm-tab">Reports</span><span class="mu">top bar, sidebar, screens</span></div>
      <div class="mm-scope">
        <div class="mm-h"><b>scope</b><span class="mono">apps/</span><span>one app, one trust boundary</span></div>
        <div class="mm-tiles">
          <div class="mm-tile">
            <div class="mm-th"><b class="mono">apps/new-users</b><span class="mu">tile</span><span class="sp"></span><span class="mm-gl mono">&gt;_</span></div>
            <div class="mm-r"><span class="k">page</span><span class="mono">index.html</span></div>
            <div class="mm-r"><span class="k">backend</span><span>Go, Node or Python, live</span></div>
            <div class="mm-r"><span class="k">data</span><span class="mm-c">kv</span><span class="mm-c">sqlite</span><span class="mm-c">files</span><span class="mm-c">bus</span><span class="mm-c">cron</span></div>
            <div class="mm-r mm-win"><span class="k mono">&gt;_</span><bx-icon name="agent"></bx-icon><span>coding agent, acting as the tile</span></div>
          </div>
          <div class="mm-bind">${arrow('l', 'binding: an API you granted')}</div>
          <div class="mm-tile mm-other">
            <div class="mm-th"><b class="mono">apps/wbr-bot</b><span class="mu">tile</span><span class="sp"></span><span class="mm-gl mono">&gt;_</span></div>
            <div class="mm-r"><i class="ln w1"></i></div>
            <div class="mm-r"><i class="ln w2"></i></div>
            <div class="mm-r"><i class="ln w3"></i></div>
          </div>
        </div>
      </div>
    </div>
  </div>
  <figcaption>
    <dl class="mm-key">${ROWS.map(([k, v]) => html`<div><dt class=${/[/_]$|^>/.test(k) ? 'mono' : ''}>${k}</dt><dd>${v}</dd></div>`)}</dl>
    <p class="mm-sum"><b>What that adds up to.</b> You build and reshape apps from the inside, while they run: ask your
      agent for an outcome, or open a tile’s window and work in it; save a file and the tile reloads. No deploy step,
      no build step — see <a href="/docs/" target="_blank" rel="noopener">the docs</a> or <code>AGENTS.md</code> to start.</p>
  </figcaption>
</figure>`;

// MODEL_CSS: for the shadow root the note is drawn in (notes.js). Tokens only, square corners, nothing moves.
export const MODEL_CSS = css`
  .mm { margin: 12px 0 0; container: mm / inline-size; }
  .mm .mono { font-family: var(--bx-mono); font-size: var(--bx-mono-size); letter-spacing: var(--bx-tracking-code); }
  .mm .mu { color: var(--bx-muted); }
  .mm-draw { display: flex; flex-direction: column; gap: 0; padding: 12px; background: var(--bx-bg);
    border: 1px solid var(--bx-border); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-text); }
  .mm-draw b { font-weight: 600; }
  .mm-draw bx-icon { flex: none; color: var(--bx-muted); }

  /* the person and their agent; the arrows between them, and the agent's brief down into the workspace */
  /* (the agent above the tile that is opened up, so its brief points down at it) */
  .mm-top { display: grid; grid-template-columns: max-content minmax(150px, 220px) max-content minmax(0, 1fr); grid-template-areas: "you asks agent ." ". . brief ."; align-items: center; column-gap: 8px; padding-left: 8%; }
  .mm-you { grid-area: you; } .mm-asks { grid-area: asks; } .mm-agent { grid-area: agent; } .mm-brief { grid-area: brief; justify-self: center; }
  .mm-who { display: flex; align-items: center; gap: 6px; min-height: var(--bx-control-h); padding: 0 10px; box-sizing: border-box;
    background: var(--bx-panel); border: 1px solid var(--bx-border-strong); }
  .mm-asks { display: flex; flex-direction: column; gap: 22px; padding: 20px 0 22px; }

  .mm-ar { position: relative; display: flex; align-items: center; color: var(--bx-muted); }
  .mm-ar > i { position: relative; flex: 1; border-top: 1px solid var(--bx-border-strong); }
  .mm-ar > i::after { content: ''; position: absolute; top: -4px; width: 7px; height: 7px; box-sizing: border-box; border: solid var(--bx-border-strong); }
  .mm-ar.r > i::after { right: 0; border-width: 1px 1px 0 0; transform: rotate(45deg); }
  .mm-ar.l > i::after { left: 0; border-width: 0 0 1px 1px; transform: rotate(45deg); }
  .mm-ar > span { position: absolute; left: 0; right: 0; text-align: center; white-space: nowrap; }
  .mm-ar.r > span { bottom: calc(100% + 2px); }
  .mm-ar.l > span { top: calc(100% + 2px); }
  .mm-ar.yes { color: var(--bx-text); }
  .mm-ar.yes > i, .mm-ar.yes > i::after { border-color: var(--bx-accent); }
  .mm-ar.yes > i { border-top-width: 2px; }
  .mm-ar.d, .mm-ar.u { flex-direction: column; height: 34px; padding: 0; }
  .mm-ar.d > i, .mm-ar.u > i { flex: 1; border-top: 0; border-left: 1px solid var(--bx-border-strong); width: 0; }
  .mm-ar.d > i::after { top: auto; bottom: 0; left: -4px; border-width: 0 1px 1px 0; transform: rotate(45deg); }
  .mm-ar.d > span, .mm-ar.u > span { position: absolute; left: calc(50% + 10px); right: auto; top: 50%; transform: translateY(-50%); text-align: left; }
  .mm-brief { position: relative; height: 34px; }
  .mm-brief .mm-ar > span { left: auto; right: calc(50% + 10px); text-align: right; }

  /* the workspace, the shell's bar, a scope and its tiles */
  .mm-ws { display: flex; flex-direction: column; gap: 8px; padding: 8px; background: var(--bx-panel); border: 1px solid var(--bx-border-strong); }
  .mm-h { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 8px; }
  .mm-h > span:not(.mono) { color: var(--bx-muted); }
  .mm-shell { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; min-height: 24px; padding: 2px 8px; box-sizing: border-box;
    background: var(--bx-titlebar); border: 1px solid var(--bx-border); }
  .mm-tab { padding: 0 2px; border-bottom: 2px solid transparent; color: var(--bx-muted); }
  .mm-tab.on { color: var(--bx-text); border-bottom-color: var(--bx-text); }
  .mm-shell .mu { margin-left: auto; }
  .mm-scope { display: flex; flex-direction: column; gap: 8px; padding: 8px; border: 1px dashed var(--bx-border-strong); }
  .mm-tiles { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(96px, 0.55fr) minmax(0, 1fr); align-items: center; }
  .mm-tile { display: flex; flex-direction: column; min-width: 0; background: var(--bx-panel); border: 1px solid var(--bx-window-border); }
  .mm-th { display: flex; align-items: center; gap: 6px; min-height: 24px; padding: 0 8px; background: var(--bx-titlebar); border-bottom: 1px solid var(--bx-border); }
  .mm-th b { min-width: 0; overflow-wrap: anywhere; }
  .mm-th .sp { flex: 1; }
  .mm-gl { padding: 0 3px; border: 1px solid var(--bx-border-strong); color: var(--bx-muted); }
  .mm-r { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; min-height: 26px; padding: 3px 8px; box-sizing: border-box; border-top: 1px solid var(--bx-border); }
  .mm-th + .mm-r { border-top: 0; }
  .mm-r .k { flex: none; min-width: 58px; color: var(--bx-muted); }
  .mm-c { padding: 0 5px; border: 1px solid var(--bx-border-strong); font-family: var(--bx-mono); font-size: var(--bx-mono-size); letter-spacing: var(--bx-tracking-code); }
  .mm-win { background: var(--bx-panel-2); }
  .mm-win bx-icon { color: var(--bx-text); }
  .mm-other .ln { display: block; height: 6px; width: 70%; background: var(--bx-border); }
  .mm-other .ln.w2 { width: 52%; } .mm-other .ln.w3 { width: 84%; }
  .mm-bind { padding: 0 8px; }
  .mm-bind .mm-ar > span { white-space: normal; }

  /* the words: each part's line, under the drawing */
  figcaption { margin-top: 12px; }
  .mm-key { margin: 0; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 0 24px; }
  .mm-key > div { display: grid; grid-template-columns: 9em minmax(0, 1fr); gap: 8px; padding: 5px 0; border-top: 1px solid var(--bx-border); }
  .mm-key dt { font-weight: 600; }
  .mm-key dd { margin: 0; color: var(--bx-text); }
  .mm-key, .mm-sum { font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); }
  .mm-sum { margin: 12px 0 0; }

  /* a narrower note: one column of words; the second tile under the first, the binding between them */
  @container mm (max-width: 760px) {
    .mm-key { grid-template-columns: minmax(0, 1fr); }
  }
  @container mm (max-width: 600px) {
    .mm-tiles { grid-template-columns: minmax(0, 1fr); }
    .mm-bind { padding: 0 0 0 24px; height: 40px; display: flex; }
    .mm-bind .mm-ar { flex-direction: column; flex: none; }
    .mm-bind .mm-ar > i { flex: 1; border-top: 0; border-left: 1px solid var(--bx-border-strong); width: 0; }
    .mm-bind .mm-ar > i::after { top: 0; left: -4px; border-width: 1px 0 0 1px; transform: rotate(45deg); }
    .mm-bind .mm-ar > span { position: absolute; left: 12px; right: auto; top: 50%; bottom: auto; transform: translateY(-50%); white-space: nowrap; }
    .mm-key > div { grid-template-columns: 8em minmax(0, 1fr); }
  }
  /* a phone: the person, the arrows and the agent one under another */
  @container mm (max-width: 460px) {
    .mm-draw { padding: 8px; }
    .mm-top { grid-template-columns: minmax(0, 1fr); grid-template-areas: "you" "asks" "agent" "brief"; justify-items: start; padding-left: 0; }
    .mm-asks { flex-direction: row; gap: 0; padding: 0 0 0 16px; height: 56px; }
    .mm-asks .mm-ar { flex-direction: column; align-items: flex-start; width: 104px; }
    .mm-asks .mm-ar > i { flex: 1; border-top: 0; border-left: 1px solid var(--bx-border-strong); width: 0; }
    .mm-asks .mm-ar.yes > i { border-left-width: 2px; border-left-color: var(--bx-accent); }
    .mm-asks .mm-ar.r > i::after { top: auto; bottom: 0; left: -4px; border-width: 0 1px 1px 0; }
    .mm-asks .mm-ar.l > i::after { top: 0; left: -4px; border-width: 1px 0 0 1px; }
    .mm-asks .mm-ar > span { left: 10px; right: auto; top: 50%; bottom: auto; transform: translateY(-50%); text-align: left; white-space: normal; width: 88px; }
    .mm-brief { justify-self: start; margin-left: 16px; }
    .mm-brief .mm-ar > span { left: 10px; right: auto; text-align: left; }
    .mm-key > div { grid-template-columns: minmax(0, 1fr); gap: 0; }
    .mm-shell .mu { margin-left: 0; flex-basis: 100%; }
  }
`;
