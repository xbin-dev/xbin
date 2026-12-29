/**
 * agent-home-line.js — a workspace agent's start's Home line on xbin's
 * approval sheet (D255; docs/protocol/delegation.md "The Home line"). The
 * request's preview says which home the session would have
 * (preview.session.home: {mode, trust?}); on a tile that isn't the
 * person's and that they haven't trusted it carries xbind's question, and
 * the sheet asks it as a line of its own: "A fresh home here" preselected,
 * "Trust this tile" the person's warned pick — a data-widen radio the
 * host's WidenGuard holds until it is their own click, and only once
 * everyone who can change the tile has been shown. The sign-in's own trust
 * line is not drawn beside it: one question, one answer.
 *
 *   homeRow(req, ticks)  the <dt>/<dd> row; ticks {home, all, guard, set} (null: read-only)
 *   homeQuestion, homeBody   agent-signins.js's (node tests them): the line's
 *                        question, and what Allow sends besides — {home, shown?}
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { homeChoiceWords, homePeopleWords, homeOf, homeQuestion, SHOW_FIRST } from '/vendor/agent-signins.js';
import { isSet, setTiles, trustOf } from '/vendor/agent-several-words.js';
import { shortNames } from '/vendor/several.js';

export { homeQuestion, homeBody } from '/vendor/agent-signins.js';

const named = (req) => shortNames(setTiles(req)); // each tile's name, told apart among the start's

/** homeRow(req, ticks): the start's Home row — the choice, or one quiet line where there is none. */
export function homeRow(req, ticks = null) {
  const h = homeOf(req);
  if (!h || h.mode === 'own') return nothing; // their own home, as ever: nothing to say
  const q = homeQuestion(req);
  if (!q) return html`<dt>Home</dt><dd data-row="home" data-home="fresh"><span class="small">Fresh: nothing from your home is visible to ${isSet(req) ? 'them' : 'this tile'}</span></dd>`;
  const t = ticks || {};
  // on several tiles: once for all of them that somebody else can change; each tile has its row above, so it is asked by person
  const w = isSet(req) ? homePeopleWords(trustOf(req).map((x) => ({ ...x, at: named(req).get(x.tile) })), !!t.all) : homeChoiceWords(q, !!t.all);
  const trust = t.home === 'trust';
  const pick = (v) => (e) => { if (e.target.checked) t.set({ home: v, trust: v === 'trust' }); };
  return html`<dt>Home</dt><dd data-row="home" data-home=${trust ? 'trust' : 'fresh'}>
      <div class="homefacts small" data-home-facts>${w.facts.map((f) => html`<div class="fact" data-fact=${f.key}><span class="muted">${f.label}</span><span class="chips">${f.chips.map((c) => html`<span class="chip">${c}</span>`)}</span></div>`)}
        ${w.more > 0 && ticks ? html`<button class="link" data-show-all-home @click=${() => { t.guard.rearm(); t.set({ all: true }); }}>${w.showAll}</button>` : nothing}</div>
      ${ticks ? html`<label class="row"><input type="radio" name="home" data-home-choice="fresh" .checked=${!trust} @change=${pick('fresh')}>
          <span><b>${w.fresh.label}</b><div class="small">${w.fresh.line}</div></span></label>` : html`<div class="small"><b>${w.fresh.label}</b> ${w.fresh.line}</div>`}
      ${w.trust.label ? html`<div class="trustline" data-home-trust>
          ${ticks ? html`<label class="row"><input type="radio" name="home" data-home-choice="trust" data-widen="on" .checked=${trust} ?disabled=${w.more > 0}
              @click=${t.guard.click} @keydown=${t.guard.key} @change=${pick('trust')}><span><b>${w.trust.label}</b>
              <div class="small" data-home-warning><span class="tag bad"><bx-icon name="warning"></bx-icon>NOT ONLY YOURS</span> <span data-risk>${w.trust.risk}</span></div></span></label>`
            : html`<div class="small" data-home-warning><span class="tag bad"><bx-icon name="warning"></bx-icon>NOT ONLY YOURS</span> <span data-risk>${w.trust.risk}</span></div>`}
          ${w.more > 0 ? html`<div class="small muted">${SHOW_FIRST}</div>` : nothing}
        </div>` : html`<div class="small muted" data-forbidden>${w.forbidden}</div>`}
    </dd>`;
}
