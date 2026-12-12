// web/deploy-import-view.js — how an imported tile's work tree stands to
// its import, drawn in the Deployments panel (D292, ui.md §B3): the
// editable deployment's row gets the facts ("2 commits not in the
// repository", "the import is 1 version ahead"), each an element of its
// own; its page the sentences, with the commands that act on them as a
// block to copy into the tile's terminal. The words are
// web/import-model.js's workTreeView; web/bx-deploy.js places them.
import { html, css, nothing } from 'lit';
import '/vendor/bx-icons.js';

export const standingCss = css`
  /* each fact an element of its own, never joined by a dot (the row's .m line is a block of its own) */
  span.m.wt { display: flex; flex-wrap: wrap; gap: 0 10px; white-space: normal; }
  span.m.wt > span { color: var(--bx-muted, #A3A6B6); }
  span.m.wt > span.ahead { color: var(--bx-text, #E9EAF0); }
  .wtb { display: flex; flex-direction: column; gap: 8px; margin-top: 12px; padding: 8px 12px; border: 1px solid var(--bx-border, #33353F);
    border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
  .wtb h4 { margin: 0; }
  .wtb pre { margin: 4px 0 0; padding: 6px 8px; overflow-x: auto; background: var(--bx-panel, #1F2028); border: 1px solid var(--bx-border, #33353F);
    border-radius: var(--bx-radius, 2px); font: var(--bx-mono-size, 13px)/1.5 var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
  .wtb .cmd { display: flex; gap: 6px; align-items: flex-start; }
  .wtb .cmd pre { flex: 1; min-width: 0; }
  /* a command named in the sentence is read whole: the sentence wraps around it */
  .wtb code { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); white-space: nowrap; }
`;

// standingLine(view): the row's facts, each its own element
export const standingLine = (view) => (view?.facts?.length
  ? html`<span class="m wt" data-standing>${view.facts.map((f) => html`<span class=${/not in the repository/.test(f) ? 'ahead' : ''}>${f}</span>`)}</span>` : nothing);

// standingBlock(view, copy): the page's sentences and command blocks;
// copy(text) puts a block on the clipboard
export function standingBlock(view, copy) {
  if (!view?.blocks?.length) return nothing;
  return html`<div class="wtb" data-standing-block>
    <h4>The import and your files</h4>
    ${view.blocks.map((b) => html`<div>
      <div>${b.text}${b.code ? html` <code>${b.code}</code>${b.after || ''}` : nothing}</div>
      ${b.commands ? html`<div class="cmd"><pre>${b.commands.join('\n')}</pre>
        <button class="btn" aria-label=${`copy ${b.commands.join(' and ')}`} @click=${() => copy(b.commands.join('\n'))}>copy</button></div>` : nothing}
    </div>`)}
  </div>`;
}
