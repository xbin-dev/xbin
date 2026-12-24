// settings-ui.js — what every page of the settings dialog (settings.js) is
// built from: its head, its groups, a field of the config with its mark, a
// loading page, and the stylesheet. A field explains nothing in the open: its
// tip is on its label (tooltips.js), and what is refused is said under it.
import { html, nothing } from '/vendor/lit-all.min.js';
import './tooltips.js';
import { PAGES, docOf, placeholderOf } from './model/settings.js';

/**
 * pageTpl(id, body, {actions, back, title, tip}): a page: its title, what is
 * done to the page as a whole at the right, its body. back: a sub-page's way
 * back (() => void), its title in title.
 */
export function pageTpl(id, body, { actions = nothing, back = null, title = '', tip = '' } = {}) {
  const p = PAGES.find((x) => x.id === id);
  return html`<div class="sphead">${back ? html`<button class="btn ghost btnsm icon" data-back aria-label=${`Back to ${p.title}`} data-tip=${`Back to ${p.title}`} @click=${back}><bx-icon name="arrow-left"></bx-icon></button>` : nothing}
      <h2 data-tip=${tip || nothing} data-tip-doc=${tip ? docOf(id) : nothing}>${title || p.title}</h2><span class="sp"></span>${actions}</div>
    <div class="spbody">${body}</div>`;
}

/** groupTpl(title, body, {tip, doc, note, id}): fields that belong together; note: a short state beside its title. */
export const groupTpl = (title, body, { tip = '', doc = '', note = nothing, id = '' } = {}) => html`<section class="sg" id=${id || nothing}>
  <h3><span data-tip=${tip || nothing} data-tip-doc=${tip && doc ? docOf(doc) : nothing}>${title}</span>${note}</h3>${body}</section>`;

const MARK = { saving: ['live', 'saving'], saved: ['check', 'saved'], error: ['error', 'not saved'] };
/** markTpl(mark): a field's state beside it, room kept for it. */
export const markTpl = (m) => html`<span class="sfm ${m ? m.state : ''}" role="status">${m ? html`<bx-icon name=${MARK[m.state][0]} label=${MARK[m.state][1]}></bx-icon>` : nothing}</span>`;

/** rowTpl(f, control, {mark, page, err, cls}): a label, its mark, its control, and under them why it was refused. */
export function rowTpl(f, control, { mark = null, page = '', cls = '' } = {}) {
  const id = `sf-${f.key.replace(/\./g, '-')}`;
  return html`<div class="sf ${cls} ${mark?.state === 'error' ? 'bad' : ''}" data-key=${f.key}>
    <label for=${id} data-tip=${f.tip || nothing} data-tip-doc=${f.tip && page ? docOf(page) : nothing}>${f.label}${f.unit ? html` <span class="unit">${f.unit}</span>` : nothing}</label>
    ${markTpl(mark)}<span class="sfc">${control(id)}</span>
    ${mark?.state === 'error' ? html`<span class="sferr" role="alert">${mark.text}</span>` : nothing}</div>`;
}

const grouped = (v) => (/^\d+$/.test(v) ? Number(v).toLocaleString('en-US') : v);

/** inputTpl(st, f, page): a number or a duration of the config: saved when it is left, or on Enter. */
export const inputTpl = (st, f, page) => rowTpl(f, (id) => html`<input id=${id} type="text" autocomplete="off" spellcheck="false"
    inputmode=${f.kind === 'number' ? 'numeric' : nothing} placeholder=${placeholderOf(f)} .value=${grouped(st.value(f))} aria-invalid=${st.mark(f)?.state === 'error' ? 'true' : nothing}
    @change=${(e) => st.set(f, e.target.value)}>`, { mark: st.mark(f), page });

/** switchTpl(st, f, page): a switch of the config; off: why it does nothing now. */
export function switchTpl(st, f, page, off = false) {
  const m = st.mark(f), id = `sf-${f.key.replace(/\./g, '-')}`;
  return html`<div class="sf sw ${m?.state === 'error' ? 'bad' : ''}" data-key=${f.key}>
    <label data-tip=${f.tip || nothing} data-tip-doc=${f.tip ? docOf(page) : nothing} class=${off ? 'off' : nothing}><input type="checkbox" role="switch" id=${id} .checked=${st.value(f)} ?disabled=${off}
      @change=${(e) => st.set(f, e.target.checked)}><span>${f.label}</span></label>${markTpl(m)}
    ${m?.state === 'error' ? html`<span class="sferr" role="alert">${m.text}</span>` : nothing}</div>`;
}

/** selectTpl(st, f, options, page, tip): options [{value, label, group?}]; one that isn't listed any more stays chosen. */
export function selectTpl(st, f, options, page, tip = '') {
  const cur = st.value(f);
  const list = options.some((o) => o.value === cur) ? options : [...options, { value: cur, label: `${cur} (not listed)` }];
  const groups = [...new Set(list.map((o) => o.group || ''))].filter(Boolean);
  const opt = (o) => html`<option value=${o.value} .selected=${o.value === cur}>${o.label}</option>`;
  return rowTpl(f, (id) => html`<select id=${id} data-tip=${tip || nothing} @change=${(e) => st.set(f, e.target.value)}>
    ${list.filter((o) => !o.group).map(opt)}${groups.length > 1 ? groups.map((g) => html`<optgroup label=${g}>${list.filter((o) => o.group === g).map(opt)}</optgroup>`)
      : list.filter((o) => o.group).map(opt)}</select>`, { mark: st.mark(f), page, cls: 'pick' });
}

/** greyTpl(id): a page that is being read, in grey. */
export const greyTpl = (id) => pageTpl(id, html`<div class="sgrey" role="status" aria-label="Loading">${[0, 1, 2, 3, 4, 5].map((i) => html`<i style=${`width:${[42, 78, 64, 82, 50, 70][i]}%`}></i>`)}</div>`);

/** failTpl(id, e, again): a page that could not be read. */
export const failTpl = (id, e, again) => pageTpl(id, html`<div class="sfail"><span class="err"><bx-icon name="error"></bx-icon> ${(e && e.message) || e}</span>
  <button class="btn ghost btnsm" data-retry @click=${again}>Retry</button></div>`);

const CSS = `
  .setdlg { box-sizing: border-box; width: min(1000px, calc(100vw - 32px)); height: min(680px, calc(100vh - 32px)); max-width: none; max-height: none; overflow: hidden; }
  .setdlg[open] { display: grid; grid-template: auto minmax(0, 1fr) / 176px minmax(0, 1fr); }
  .setdlg .shd { grid-column: 1 / -1; display: flex; align-items: center; gap: 8px; min-height: 40px; padding: 0 8px 0 16px; border-bottom: 1px solid var(--bx-border); }
  .setdlg h1, .setdlg h2, .setdlg h3 { margin: 0; }
  .setdlg h1, .setdlg h2 { font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); }
  .setdlg .sp { flex: 1; }
  .sphead h2 { flex: none; } .sphead .err { min-width: 0; overflow-wrap: anywhere; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
  .setdlg .shalted { color: var(--bx-danger); display: inline-flex; align-items: center; gap: 4px; font-weight: 600; }
  .setdlg nav { min-width: 0; overflow: auto; padding: 8px 0; background: var(--bx-panel-2); border-right: 1px solid var(--bx-border); }
  .bx .setdlg nav button { box-sizing: border-box; width: 100%; display: flex; align-items: center; gap: 8px; min-height: 32px; padding: 0 12px 0 16px; border: 0; border-radius: 0;
    background: none; color: var(--bx-text); font: var(--bx-font); letter-spacing: var(--bx-tracking-ui); font-weight: 450; text-align: left; cursor: pointer; }
  .bx .setdlg nav button:hover { background: var(--bx-hover); }
  .bx .setdlg nav button[aria-current] { background: var(--bx-selection); color: var(--bx-selection-text); box-shadow: inset 2px 0 0 var(--bx-accent); font-weight: 600; }
  .setdlg nav button > bx-icon { flex: none; color: var(--bx-muted); }
  .setdlg nav button[aria-current] > bx-icon { color: inherit; }
  .setdlg nav button > .t { flex: 1; min-width: 0; }
  .setdlg nav button > .nm-err { color: var(--bx-danger); }
  .setdlg nav button > .go { display: none; }
  .setdlg main { min-width: 0; min-height: 0; outline: none; display: flex; flex-direction: column; }
  .setdlg main > .spage { flex: 1; min-height: 0; display: flex; flex-direction: column; }
  .setdlg[data-one] { grid-template-columns: minmax(0, 1fr); }
  .sphead { flex: none; display: flex; align-items: center; gap: 8px; min-height: 28px; padding: 12px 20px 8px; }
  .spbody { flex: 1; min-height: 0; overflow: auto; padding: 0 20px 20px; }
  .sg + .sg, #mcp-more > .sg { margin-top: 16px; }
  .sg > h3 { display: flex; align-items: center; gap: 8px; min-height: 20px; padding-bottom: 4px; margin-bottom: 4px; border-bottom: 1px solid var(--bx-border);
    font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted); }
  .sgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(330px, 100%), 1fr)); gap: 0 24px; }
  .sgrid.sws { grid-template-columns: repeat(auto-fill, minmax(min(200px, 100%), 1fr)); }
  .sf { display: grid; grid-template-columns: minmax(0, 218px) 16px auto; justify-content: start; align-items: center; gap: 0 6px; min-height: calc(var(--bx-row) + 4px); }
  .sf > label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sf .unit { color: var(--bx-muted); }
  .sf.pick { grid-template-columns: 108px 16px minmax(0, 1fr); justify-content: stretch; }
  .bx .sf .sfc input { width: 108px; text-align: right; font-variant-numeric: tabular-nums; }
  .bx .sf .sfc select { width: 100%; text-overflow: ellipsis; }
  .sf.sw { grid-template-columns: minmax(0, auto) 16px; justify-content: start; }
  .sf.sw > label { display: flex; align-items: center; gap: 8px; cursor: pointer; }
  .sf.sw > label > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .sf.sw > label.off { color: var(--bx-muted); cursor: default; }
  .sf.sw input { flex: none; width: 15px; height: 15px; margin: 0; }
  .sfm { display: inline-flex; width: 16px; height: 16px; --bx-icon-size: 14px; align-items: center; justify-content: center; }
  .sfm.saving { color: var(--bx-accent); --bx-icon-size: 12px; } .sfm.saved { color: var(--bx-ok); } .sfm.error { color: var(--bx-danger); }
  .bx .sf.bad .sfc input, .bx .sf.bad .sfc select, .bx .sprompt.bad textarea { border-color: var(--bx-danger); }
  .sferr { grid-column: 1 / -1; padding: 0 0 4px; color: var(--bx-danger); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); overflow-wrap: anywhere; }
  .sprompt { height: 100%; display: flex; flex-direction: column; gap: 4px; }
  .bx .sprompt textarea { flex: 1; min-height: 160px; resize: none; width: 100%; box-sizing: border-box; font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); padding: 8px 12px; }
  .sgrey { display: grid; gap: 14px; padding-top: 8px; } .sgrey i { height: 14px; background: var(--bx-hover); }
  .sfail { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; padding: 8px 0; }
  .snone { color: var(--bx-muted); padding: 4px 0; }
  .sprov { display: flex; flex-wrap: wrap; gap: 4px 24px; padding: 4px 0; }
  .sprov > span { display: inline-flex; align-items: center; gap: 6px; min-width: 0; }
  .sprov .ok { color: var(--bx-ok); }
  /* a list of things (classes, skills, servers, coding agents): one line each, its actions at its end */
  .srow { box-sizing: border-box; display: flex; flex-wrap: wrap; align-items: center; gap: 8px; min-height: calc(var(--bx-row) + 4px); padding: 2px 0; border-bottom: 1px solid var(--bx-border); }
  .srow:hover { background: var(--bx-hover); }
  .srow .nm { flex: none; min-width: 128px; display: inline-flex; align-items: center; gap: 6px; font-weight: 600; }
  .srow .grow { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--bx-muted); }
  .srow .st { flex: none; display: inline-flex; align-items: center; gap: 4px; }
  .srow .st.ok, .sst.ok { color: var(--bx-ok); } .srow .st.warn, .sst.warn { color: var(--bx-warn); } .srow .st.bad, .sst.bad { color: var(--bx-danger); }
  .srow .btn { flex: none; }
  .bx .srow .btn.dng { color: var(--bx-danger); } .bx .srow .btn.dng:hover { background: var(--bx-danger-bg); border-color: var(--bx-danger); }
  .sform { display: grid; gap: 12px; }
  .sform .g3 { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(160px, 100%), 1fr)); gap: 8px 16px; align-items: end; }
  .sform .field { min-width: 0; }
  .sform .field > label > .unit { text-transform: none; letter-spacing: normal; font: var(--bx-font-meta); }
  .bx .sform .field input:not([type=checkbox]), .bx .sform .field select, .bx .sform .field textarea { width: 100%; box-sizing: border-box; }
  .sform .checks { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(150px, 100%), 1fr)); gap: 0 16px; }
  .sform .checks .chk { min-height: var(--bx-row); padding: 0; margin: 0; color: var(--bx-text); }
  .sform .checks.line { display: flex; flex-wrap: wrap; gap: 0 24px; }
  .sform .checks .chk > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .clsmixed { display: flex; gap: 8px; align-items: center; justify-self: start; padding: 4px 12px; border-radius: var(--bx-radius); background: var(--bx-warn-bg); border: 1px solid var(--bx-warn); }
  .clsmixed > bx-icon { color: var(--bx-warn); }
  .sdef { white-space: nowrap; color: var(--bx-muted); }
  .bx #cl-default { max-width: 180px; }
  @media (max-width: 640px) {
    .setdlg { width: 100vw; height: 100vh; height: 100dvh; border: 0; border-radius: 0; }
    .setdlg[open] { grid-template-columns: minmax(0, 1fr); }
    .setdlg[data-view=list] main, .setdlg[data-view=page] nav { display: none; }
    .setdlg nav { background: none; border: 0; padding: 0; }
    .bx .setdlg nav button { min-height: 44px; border-bottom: 1px solid var(--bx-border); }
    .bx .setdlg nav button[aria-current] { background: none; color: var(--bx-text); box-shadow: none; font-weight: 450; }
    .setdlg nav button[aria-current] > bx-icon { color: var(--bx-muted); }
    .setdlg nav button > .go { display: inline-flex; }
    .setdlg .shd { min-height: 44px; padding: 0 8px; } .setdlg .shd h1 { padding-left: 8px; }
    .sphead { padding: 12px 16px 4px; } .spbody { padding: 0 16px 16px; }
    /* the page's title is in the dialog's head */
    .sphead { flex-wrap: wrap; } .sphead:not(:has([data-back])) h2, .sphead:not(:has(button, select)) { display: none; } .sphead:not(:has(button, select)) + .spbody { padding-top: 12px; }
    .sf { min-height: 40px; }
    .srow { padding: 6px 0; } .srow .nm { min-width: 0; } .srow .grow { flex-basis: 96px; }
  }
`;
if (!document.getElementById('settings-css')) document.head.append(Object.assign(document.createElement('style'), { id: 'settings-css', textContent: CSS }));
