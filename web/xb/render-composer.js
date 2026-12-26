/**
 * xb/render-composer.js — `composer` in the reference renderer: a bar (its
 * parts beside and under the field) and, rev 5, `style="box"`: one box over
 * the transcript's end with everything in it (D426; docs/native-patterns.md
 * "An agent's conversation"). While nobody writes and nothing is written the
 * box is one line, its controls beside the words; the caret in it, or a
 * draft, gives the text its own lines and the controls a row under them.
 *
 * `dictate`: the app turns speech into text on the device. A browser here has
 * no such ear, so the host plays it: view.ondictate(say) starts, `say(words)`
 * is what was heard so far, and what it returns stops it (the preview host
 * answers from `&calls={"dictate": "…"}`, xb/preview-kit.js). The rules are
 * the app's: a tap starts it, one at a time, and it ends without a word when
 * its composer leaves the screen or the page is hidden; the tile hears only
 * what is accepted, as an `input`.
 */
import { css, live } from '/vendor/lit-all.min.js';
import { html, nothing, own, P, cls, tone, icon, str, composing } from '/vendor/xb/render-base.js';
import { pasteFiles } from '/vendor/xb/render-media.js';

const list = (v) => (Array.isArray(v) ? v : []).filter((x) => x && typeof x === 'object');

// ── the parts both styles draw ──────────────────────────────────────────────

const slashTpl = (n, cx, slash) => (slash.length ? html`<div class="cm-slash">${slash.map((s) => html`<button class="cm-cmd" @click=${() => cx.emit(n, 'input', { value: `/${s.name} ` })}>
  <span class="cm-name">/${s.name}${s.hint ? html` <span class="cm-hint">${s.hint}</span>` : nothing}</span>
  ${s.description ? html`<span class="cm-desc">${s.description}</span>` : nothing}</button>`)}</div>` : nothing);

const repliesTpl = (n, cx, replies, dis) => (replies.length ? html`<div class="cm-replies">${replies.map((r) => html`<button class="cm-reply" ?disabled=${dis || !cx.on(n, 'reply')}
  @click=${() => cx.emit(n, 'reply', { id: str(r.id) })}>${str(r.label ?? r.id)}</button>`)}</div>` : nothing);

const aboutTpl = (n, cx, about) => about.map((c) => html`<span class=${cls('cm-ctx', tone(c.tone))}>
  <button class="cm-cl" ?disabled=${!cx.on(n, 'context')} @click=${() => cx.emit(n, 'context', { id: str(c.id) })}>${c.icon ? icon(c.icon) : nothing}<span>${str(c.label)}</span></button>
  ${cx.on(n, 'remove-context') ? html`<button class="cm-ax" aria-label=${`Remove ${str(c.label)}`} @click=${() => cx.emit(n, 'remove-context', { id: str(c.id) })}>${icon('xmark')}</button>` : nothing}</span>`);

const attsTpl = (n, cx, atts) => atts.map((a) => { const going = typeof a.progress === 'number' && a.progress < 1; return html`<span class=${cls('cm-att', going && 'going')} style=${going ? `--done:${Math.round(Math.max(0, a.progress) * 100)}%` : nothing}>${icon(/^image\//.test(str(a.mime)) ? 'photo' : 'file')}
  <span class="cm-an">${str(a.name)}</span>${going ? html`<span class="cm-ap">${Math.round(a.progress * 100)}%</span>` : nothing}
  ${cx.on(n, 'remove') ? html`<button class="cm-ax" aria-label=${`Remove ${str(a.name)}`} @click=${() => cx.emit(n, 'remove', { id: str(a.id) })}>${icon('xmark')}</button>` : nothing}</span>`; });

function composer(n, cx) {
  const p = P(n);
  const u = cx.ui(n.k);
  const v = str(cx.val(n, 'value', ''));
  const dis = !!p.disabled;
  const bound = own(n.p, 'value');
  const send = () => {
    const now = str(cx.val(n, 'value', ''));
    if (dis || !now.trim()) return;
    cx.emit(n, 'send', { value: now });
    if (!bound) { u.value = ''; cx.update(); }
  };
  const key = (e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); send(); } };
  const ime = composing(n, cx);
  const files = pasteFiles(n, cx); // D419: a pasted or dropped file is uploaded as an attached one
  // rev 4: `focus` puts the caret in the box — a first value too, and any change; "" doesn't
  const token = str(p.focus);
  if (token && token !== u.focusSeen) cx.v.updateComplete.then(() => cx.v.renderRoot.querySelector(`xb-composer[data-k="${CSS.escape(n.k)}"] textarea`)?.focus());
  u.focusSeen = token;
  if (u.hear && !(p.dictate === true && p.style === 'box')) queueMicrotask(() => endHearing(cx.v)); // it no longer asks: nobody would see that it hears
  const slash = Array.isArray(p.slash) && /^\/\S*$/.test(v)
    ? p.slash.filter((s) => s && str(s.name).startsWith(v.slice(1))).slice(0, 6) : [];
  const caret = (on) => { if (!!u.caret !== on) { u.caret = on; cx.update(); } cx.emit(n, 'focus', { value: on }); };
  const text = html`<textarea rows="1" placeholder=${str(p.placeholder) || 'Message'} ?disabled=${dis} ?hidden=${!!u.hear} .value=${ime.value(v)}
    @input=${ime.input} @compositionstart=${ime.start} @compositionend=${ime.end} @keydown=${key}
    @paste=${files.paste} @drop=${files.drop} @dragover=${files.over} @focus=${() => caret(true)} @blur=${() => caret(false)}></textarea>`;
  const pick = (e) => {
    const f = e.target.files?.[0]; e.target.value = '';
    if (f && typeof cx.v.onupload === 'function') cx.v.onupload(n, f);
  };
  const attach = p.upload ? html`<label class="cm-attach" aria-label="Attach">${icon('plus')}<input type="file" accept=${str(p.accept) || nothing} ?disabled=${dis} @change=${pick}></label>` : nothing;
  const m = { p, u, v, dis, send, text, attach, slash,
    atts: list(p.attachments), about: list(p.context), replies: list(p.replies), // (context, replies, hint: rev 2, D233)
    bars: (n.c || []).filter((c) => c.t === 'toolbar'), // rev 3 (D413): its own controls; the other children are chips
    chips: (n.c || []).filter((c) => c.t !== 'toolbar') };
  return p.style === 'box' ? box(n, cx, m) : bar(n, cx, m);
}

function bar(n, cx, { p, v, dis, send, text, attach, slash, atts, about, replies, bars, chips }) {
  return html`<xb-composer data-k=${n.k} class=${cls('composer', dis && 'disabled')}>
    ${slashTpl(n, cx, slash)}
    ${repliesTpl(n, cx, replies, dis)}
    ${chips.length ? html`<div class="cm-chips">${cx.kids({ c: chips }, 'chips')}</div>` : nothing}
    ${about.length ? html`<div class="cm-about">${aboutTpl(n, cx, about)}</div>` : nothing}
    ${atts.length ? html`<div class="cm-atts">${attsTpl(n, cx, atts)}</div>` : nothing}
    <div class="cm-row">
      ${attach}
      <div class="cm-box">${text}</div>
      ${p.busy ? html`<button class="cm-send stop" aria-label="Stop" @click=${() => cx.emit(n, 'stop', {})}>${icon('ui-square')}</button>`
        : html`<button class="cm-send" aria-label="Send" ?disabled=${dis || !v.trim()} @click=${send}>${icon('ui-arrow-up')}</button>`}
    </div>
    ${bars.map((b) => html`<xb-toolbar data-k=${b.k} class="toolbar cm-bar">${cx.kids(b, 'controls')}</xb-toolbar>`)}
    ${p.hint ? html`<div class="cm-hint-line">${p.hint}</div>` : nothing}
  </xb-composer>`;
}

// ── the box (rev 5) ─────────────────────────────────────────────────────────

function box(n, cx, { p, u, v, dis, send, text, attach, slash, atts, about, replies, bars, chips }) {
  const hear = u.hear;
  // one line while nobody writes in it (the app's ComposerBoxModel.oneLine)
  const oneLine = !u.caret && !v && !hear;
  const written = !!v.trim();
  const mic = p.dictate === true && !dis && !v;
  // a press on what is in the box leaves the caret where it is; one on the box itself puts it in the text
  const hold = (e) => { if (!e.target.closest('textarea, input, .cb-heard')) e.preventDefault(); };
  const into = (e) => { if (e.target === e.currentTarget || e.target.closest('.cb-bar') === e.target) e.currentTarget.querySelector('textarea')?.focus(); };
  const inside = about.length || atts.length || chips.length || p.hint;
  return html`<xb-composer data-k=${n.k} class=${cls('composer box', dis && 'disabled')}>
    ${slashTpl(n, cx, slash)}
    ${repliesTpl(n, cx, replies, dis)}
    <div class=${cls('cb', oneLine && 'line', !bars.length && 'bare', hear && 'hears')} @mousedown=${hold} @click=${into}>
      ${inside ? html`<div class="cb-top">
        ${p.hint ? html`<div class="cb-hint">${p.hint}</div>` : nothing}
        ${about.length ? html`<div class="cb-chips">${aboutTpl(n, cx, about)}</div>` : nothing}
        ${atts.length ? html`<div class="cb-chips">${attsTpl(n, cx, atts)}</div>` : nothing}
        ${chips.length ? html`<div class="cb-chips">${cx.kids({ c: chips }, 'chips')}</div>` : nothing}
      </div>` : nothing}
      ${text}
      ${hear ? html`<div class="cb-heard" role="status">${hear.words || html`<span class="cb-quiet">Listening</span>`}</div>
        <button class="cb-b" aria-label="Cancel dictation" @click=${() => endHearing(cx.v)}>${icon('xmark')}</button>
        <div class="cb-bar cb-ear"><span class="cb-level" aria-hidden="true">${[0, 1, 2, 3, 4].map((i) => html`<i style=${`--i:${i}`}></i>`)}</span><span>${clock(hear.at)}</span></div>
        <div class="cb-end"><button class="cb-b go" aria-label="Use these words" @click=${() => accept(n, cx)}>${icon('check')}</button></div>`
      : html`${attach === nothing ? html`<span class="cb-none"></span>` : attach}
        <div class="cb-bar">${bars.map((b) => html`<xb-toolbar data-k=${b.k} class="toolbar">${cx.kids(b, 'controls')}</xb-toolbar>`)}</div>
        <div class="cb-end">
          ${p.busy ? html`<button class="cb-b stop" aria-label="Stop" @click=${() => cx.emit(n, 'stop', {})}>${icon('ui-square')}</button>` : nothing}
          ${mic ? html`<button class="cb-b" aria-label="Dictate" @click=${() => startHearing(n, cx)}>${icon('mic')}</button>`
            : p.busy && !written ? nothing : html`<button class=${cls('cb-b', written && 'go')} aria-label="Send" ?disabled=${dis || !written} @click=${send}>${icon('ui-arrow-up')}</button>`}
        </div>`}
    </div>
  </xb-composer>`;
}

// ── the mic (rev 5 `dictate`) ───────────────────────────────────────────────

const clock = (at) => { const s = Math.max(0, Math.floor((Date.now() - at) / 1000)); return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`; };

/** joinHeard(draft, heard): the draft with what was said after it (the app's Dictated.joined). */
export const joinHeard = (draft, heard) => { const h = str(heard).trim(); return !h ? draft : !draft || /\s$/.test(draft) ? draft + h : `${draft} ${h}`; };

function startHearing(n, cx) {
  const v = cx.v;
  endHearing(v); // one listener at a time
  const u = cx.ui(n.k);
  const h = { k: n.k, words: '', at: Date.now(), u, stop: null, tick: 0 };
  u.hear = h;
  v._hears = h;
  h.stop = typeof v.ondictate === 'function' ? v.ondictate((words) => { if (v._hears === h) { h.words = str(words); v.requestUpdate(); } }) : null;
  h.tick = setInterval(() => v.requestUpdate(), 1000);
  h.away = () => { if (document.hidden) endHearing(v); };
  document.addEventListener('visibilitychange', h.away);
  cx.update();
}

/** endHearing(view): it stops, and what was heard is dropped. */
export function endHearing(view) {
  const h = view._hears;
  if (!h) return '';
  view._hears = null;
  delete h.u.hear;
  clearInterval(h.tick);
  document.removeEventListener('visibilitychange', h.away);
  if (typeof h.stop === 'function') h.stop();
  view.requestUpdate();
  return h.words;
}

/** checkHearing(view): after a render — a composer that left the screen hears nothing more. */
export function checkHearing(view) {
  const h = view._hears;
  if (h && !view.renderRoot.querySelector(`xb-composer[data-k="${CSS.escape(h.k)}"]`)?.getClientRects().length) endHearing(view);
}

function accept(n, cx) {
  const words = endHearing(cx.v);
  if (words.trim()) cx.emit(n, 'input', { value: joinHeard(str(cx.val(n, 'value', '')), words) });
}

export const COMPOSER = { composer };

export const COMPOSER_CSS = css`
  xb-composer { display: flex; flex-direction: column; gap: 8px; flex: none; padding: 8px 12px 24px; background: color-mix(in srgb, var(--xb-bg) 92%, transparent);
    border-top: 0.5px solid var(--xb-separator); backdrop-filter: blur(18px); }
  .cm-row { display: flex; align-items: flex-end; gap: 8px; }
  .cm-box { flex: 1; min-width: 0; display: flex; background: var(--xb-surface); border-radius: var(--xb-radius); box-shadow: inset 0 0 0 1px var(--xb-border); padding: 7px 12px; }
  .cm-box textarea { flex: 1; min-width: 0; border: 0; outline: 0; background: none; resize: none; font: var(--xb-font-body); color: var(--xb-text);
    field-sizing: content; min-height: 22px; max-height: 132px; padding: 0; }
  .cm-box textarea::placeholder { color: color-mix(in srgb, var(--xb-muted) 75%, transparent); }
  .cm-send, .cm-attach { flex: none; width: 36px; height: 36px; border-radius: var(--xb-radius); display: flex; align-items: center; justify-content: center; }
  .cm-send { background: var(--xb-accent); color: var(--xb-on-accent); }
  .cm-send .ic { stroke-width: 2.6; }
  .cm-send:disabled { background: var(--xb-fill); color: var(--xb-muted); opacity: 1; }
  .cm-send.stop { background: var(--xb-text); color: var(--xb-bg); }
  .cm-send.stop .ic { width: 14px; height: 14px; fill: currentColor; }
  .cm-attach { background: var(--xb-fill); color: var(--xb-text); cursor: pointer; position: relative; overflow: hidden; }
  .cm-attach input { position: absolute; inset: 0; opacity: 0; cursor: pointer; }
  .cm-chips, .cm-atts { display: flex; gap: 6px; overflow-x: auto; }
  .cm-chips > xb-button { flex: none; }
  .cm-att { display: inline-flex; align-items: center; gap: 6px; padding: 4px 6px 4px 10px; border-radius: var(--xb-radius); background: var(--xb-surface); box-shadow: inset 0 0 0 0.5px var(--xb-border); font: var(--xb-font-footnote); flex: none; }
  .cm-att .ic { width: 16px; height: 16px; color: var(--xb-muted); }
  .cm-an { max-width: 140px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .cm-ap { color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .cm-ax { display: flex; color: var(--xb-muted); padding: 2px; }
  .cm-ax .ic { width: 14px; height: 14px; }
  .cm-replies { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; }
  .cm-reply { flex: none; min-height: 36px; padding: 0 14px; border-radius: var(--xb-radius); background: var(--xb-surface); box-shadow: inset 0 0 0 1px var(--xb-border);
    font: var(--xb-font-subheadline); font-weight: 600; white-space: nowrap; }
  .cm-reply:disabled { opacity: 0.5; }
  .cm-about { display: flex; flex-wrap: wrap; gap: 6px; }
  .cm-ctx { display: inline-flex; align-items: center; max-width: 100%; border-radius: var(--xb-radius); background: var(--xb-surface); box-shadow: inset 0 0 0 0.5px var(--xb-border); font: var(--xb-font-footnote); color: var(--xb-text); }
  .cm-cl { display: inline-flex; align-items: center; gap: 6px; min-width: 0; padding: 5px 4px 5px 10px; text-align: left; }
  .cm-cl:disabled { opacity: 1; }
  .cm-cl .ic { width: 14px; height: 14px; color: var(--xb-muted); }
  .cm-cl span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .cm-ctx > .cm-ax { padding: 5px 8px 5px 2px; }
  .cm-ctx.tone-accent .cm-cl .ic { color: var(--xb-accent-text); }
  .cm-ctx.tone-ok .cm-cl .ic { color: var(--xb-ok); }
  .cm-ctx.tone-warn { box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--xb-warn) 55%, transparent); }
  .cm-ctx.tone-warn .cm-cl .ic { color: var(--xb-warn); }
  .cm-ctx.tone-danger { box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--xb-danger) 55%, transparent); }
  .cm-ctx.tone-danger .cm-cl .ic { color: var(--xb-danger); }
  .cm-ctx.tone-muted { color: var(--xb-muted); }
  .cm-bar { display: flex; align-items: center; gap: 4px; margin: -4px -6px -4px; overflow-x: auto; scrollbar-width: none; }
  .cm-bar > * { flex: none; }
  .cm-hint-line { font: var(--xb-font-caption); color: var(--xb-muted); padding: 0 2px; }
  .cm-slash { display: flex; flex-direction: column; background: var(--xb-surface); border-radius: var(--xb-radius); box-shadow: var(--xb-shadow); overflow: hidden; }
  .cm-cmd { display: flex; flex-direction: column; align-items: flex-start; gap: 1px; padding: 8px 12px; text-align: left; }
  .cm-cmd + .cm-cmd { border-top: 0.5px solid var(--xb-separator); }
  .cm-name { font: var(--xb-font-subheadline); font-weight: 600; font-family: var(--xb-mono); font-variant-ligatures: none; }
  .cm-hint { font-weight: 400; color: var(--xb-muted); }
  .cm-desc { font: var(--xb-font-caption); color: var(--xb-muted); }

  /* rev 5: one box (D426). What passes under it shows through; the square corners are the field's. */
  xb-composer.box { padding: 0; background: none; border: 0; backdrop-filter: none; gap: 8px; }
  .cb { display: grid; align-items: center; grid-template-columns: auto minmax(0, 1fr) auto; grid-template-areas: "top top top" "text text text" "plus bar end";
    padding: 4px; color: var(--xb-text); cursor: text;
    background: color-mix(in srgb, var(--xb-surface) 82%, transparent); backdrop-filter: saturate(1.6) blur(20px); -webkit-backdrop-filter: saturate(1.6) blur(20px);
    border-radius: var(--xb-radius); box-shadow: inset 0 0 0 1px var(--xb-border), var(--xb-control-shadow); }
  /* (one line: the words have their own width, the controls what is left and scroll in it) */
  .cb.line { grid-template-columns: auto fit-content(62%) minmax(0, 1fr) auto; grid-template-areas: "top top top top" "plus text bar end"; }
  .cb > textarea, .cb-heard { grid-area: text; min-width: 0; margin: 8px 8px 6px; font: var(--xb-font-body); overflow-wrap: anywhere; }
  .cb > textarea { border: 0; outline: 0; padding: 0; background: none; resize: none; color: var(--xb-text);
    field-sizing: content; min-height: var(--xb-line-body); max-height: calc(6 * var(--xb-line-body)); }
  .cb > textarea::placeholder { color: var(--xb-muted); }
  .cb.line.bare { grid-template-columns: auto minmax(0, 1fr) 0 auto; }
  .cb.line > textarea { margin: 0 4px; height: var(--xb-line-body); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .cb.line:has(> .cb-none) > textarea { margin-left: 8px; }
  .cb-top { grid-area: top; display: flex; flex-direction: column; gap: 6px; padding: 4px 4px 2px; min-width: 0; }
  .cb-hint { font: var(--xb-font-caption); color: var(--xb-muted); padding: 2px 4px 0; overflow-wrap: anywhere; }
  .cb-chips { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; min-width: 0; }
  .cb-chips::-webkit-scrollbar, .cb-bar::-webkit-scrollbar { display: none; }
  .cb-chips > * { flex: none; max-width: 85%; }
  .cb .cm-ctx, .cb .cm-att { background: var(--xb-fill); box-shadow: none; }
  .cb .cm-ctx.tone-warn { background: var(--xb-warn-bg); }
  .cb .cm-att { position: relative; overflow: hidden; }
  .cb .cm-att.going::after { content: ''; position: absolute; left: 0; bottom: 0; height: 2px; width: var(--done); background: var(--xb-accent); }
  .cb > .cm-attach, .cb-b { flex: none; width: 36px; height: 36px; border-radius: var(--xb-radius); display: flex; align-items: center; justify-content: center; background: none; color: var(--xb-muted); }
  .cb > .cm-attach, .cb > .cb-b, .cb-none { grid-area: plus; }
  .cb-bar { grid-area: bar; min-width: 0; min-height: 36px; display: flex; align-items: center; overflow-x: auto; scrollbar-width: none; padding-right: 10px;
    -webkit-mask-image: linear-gradient(to left, transparent, #000 12px); mask-image: linear-gradient(to left, transparent, #000 12px); }
  .cb.line > .cb-bar > :first-child { margin-left: auto; }
  .cb-bar > xb-toolbar { gap: 0; } .cb-bar > xb-toolbar > * { flex: none; }
  .cb-end { grid-area: end; display: flex; align-items: center; gap: 4px; }
  .cb-b.go { background: var(--xb-accent); color: var(--xb-on-accent); }
  .cb-b.go .ic, .cb-b[aria-label="Send"] .ic { stroke-width: 2.6; }
  .cb-b:disabled { opacity: 0.55; }
  .cb-b.stop { background: var(--xb-fill); color: var(--xb-text); box-shadow: inset 0 0 0 1px var(--xb-border); }
  .cb-b.stop .ic { width: 14px; height: 14px; fill: currentColor; }
  xb-composer.box.disabled .cb { opacity: 0.6; }
  .cb-heard { max-height: calc(6 * var(--xb-line-body)); overflow-y: auto; }
  .cb-quiet { color: var(--xb-muted); }
  .cb-ear { gap: 8px; padding: 0 4px; font: var(--xb-font-footnote); color: var(--xb-muted); font-variant-numeric: tabular-nums; }
  .cb-level { display: flex; align-items: center; gap: 2px; height: 16px; }
  .cb-level i { width: 3px; height: calc(4px + var(--i) * 2px); background: var(--xb-accent); animation: cb-hear 0.9s calc(var(--i) * -0.17s) ease-in-out infinite alternate; }
  @keyframes cb-hear { from { transform: scaleY(0.4); } }
  @media (prefers-reduced-motion: reduce) { .cb-level i { animation: none; } }
  xb-composer.box > .cm-replies { margin: 0 calc(-1 * var(--xb-margin)); padding: 0 var(--xb-margin); }
  xb-composer.box > .cm-replies::-webkit-scrollbar { display: none; }
  xb-composer.box > .cm-replies > .cm-reply, xb-composer.box > .cm-slash { background: color-mix(in srgb, var(--xb-surface) 88%, transparent); backdrop-filter: saturate(1.6) blur(20px); }
  xb-composer.box > .cm-slash { box-shadow: inset 0 0 0 1px var(--xb-border), var(--xb-shadow); max-height: 40cqh; overflow-y: auto; }
`;
