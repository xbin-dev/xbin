// settings.js — the agent's settings (D413): a dialog over the page. The
// conversation stays drawn behind it, dimmed, goes on streaming, and is where
// it was when the dialog goes: nothing of the page is touched. All of it is
// the whole agent's; what is a conversation's is on the conversation.
//
// At the left the pages with their icons (model/settings.js PAGES), at the
// right the one that is open; on a phone the list, then the page, full
// screen. Esc, × and a click beside it close it. Esc first takes back what
// was typed in a field and not saved yet. A change is saved as it is made
// (settings-config.js, model/config-store.js); a class or a skill is written
// in a form, kept as it is typed until it is saved or cancelled, whatever is
// opened or closed meanwhile.
//
// The brake stays one click away: a modal dialog covers the page's #halt, so
// it is in the dialog's head too while anything runs (or is halted).
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { PAGES, pagesFor, pageOf } from './model/settings.js';
import { ConfigStore } from './model/config-store.js';
import { halt as haltRule } from './model/rules.js';
import { greyTpl, failTpl } from './settings-ui.js';
import { pageModels, pageInstructions, pageLimits, pageFeatures, configErrors } from './settings-config.js';
import { pageClasses } from './settings-classes.js';
import { pageHarnesses } from './harness-catalog.js';
import { pageSkills } from './settings-skills.js';
import { pageMcp } from './settings-mcp.js';

// a page: (box, ctx) draws into box, now and whenever it has something new; it answers once it is drawn from what was read
const DRAW = { models: pageModels, instructions: pageInstructions, limits: pageLimits, features: pageFeatures,
  classes: pageClasses, harnesses: pageHarnesses, skills: pageSkills, mcp: pageMcp };
const NOT_TEXT = new Set(['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'file']);
const textField = (t) => !!t && (t.localName === 'textarea' || (t.localName === 'input' && !NOT_TEXT.has(t.type)));

/**
 * makeSettings(app, {dlg, gear, setHalt}): the dialog in dlg (a <dialog>).
 * setHalt(on): the page's brake. Answers {open(page?), close(), shown, page,
 * sync()}; sync: who the person is, or what runs, changed.
 */
export function makeSettings(app, { dlg, gear, setHalt }) {
  const narrow = matchMedia('(max-width: 640px)');
  let page = '';      // the page that is open ('' before the first)
  let list = true;    // narrow: the list shows, not the page
  let repaint = null; // the open page's
  const paintPage = () => { if (repaint) repaint(); };
  const store = new ConfigStore(() => { paintPage(); if (dlg.open) frame(); });
  store.refused = (f, message) => { if (!dlg.open) alert(`Settings: ${f.full || f.label} was not saved. ${message}`); };
  // what the pages share. drafts: a class's or a skill's form, by page, kept while the page lives
  const ctx = { app, store, drafts: new Map(), frame: () => frame(), onPaint: (box, fn) => { if (box.isConnected) repaint = fn; } };

  const main = document.createElement('main');
  main.tabIndex = -1;

  function brakeTpl() {
    const h = haltRule(app.me, app.halted, app.convs.all());
    if (!h.shown) return nothing;
    return html`${app.halted ? html`<span class="shalted"><bx-icon name="power"></bx-icon>Halted</span>` : nothing}
      <button class="btn ${app.halted ? 'ghost' : 'rm'} btnsm" id="set-halt" data-tip=${app.halted ? 'Let the agent work again.' : 'Every running agent stops now.'}
        @click=${() => setHalt(!app.halted)}><bx-icon name=${app.halted ? 'play' : 'power'}></bx-icon>${app.halted ? 'Resume' : 'Stop all'}</button>`;
  }
  function frame() {
    const mine = pagesFor(app.me);
    const inPage = narrow.matches && !list;
    dlg.dataset.view = list && mine.length > 1 ? 'list' : 'page';
    dlg.toggleAttribute('data-one', mine.length < 2);
    const nav = (p) => {
      const bad = configErrors(store, p.id), draft = ctx.drafts.get(p.id)?.dirty;
      return html`<button type="button" data-page=${p.id} aria-current=${p.id === page ? 'page' : nothing} @click=${() => show(p.id)}><bx-icon name=${p.icon}></bx-icon><span class="t">${p.title}</span>${
        bad ? html`<bx-icon class="nm-err" name="error" label="not saved"></bx-icon>` : draft ? html`<bx-icon name="pencil" label="unsaved changes"></bx-icon>` : nothing}<bx-icon class="go" name="chevron-right"></bx-icon></button>`;
    };
    render(html`<header class="shd">
        ${inPage && mine.length > 1 ? html`<button type="button" class="btn ghost btnsm icon" id="set-back" aria-label="Back to the list" @click=${toList}><bx-icon name="arrow-left"></bx-icon></button>
          <h1>${PAGES.find((p) => p.id === page)?.title}</h1>` : html`<h1>Settings</h1>`}
        <span class="sp"></span>${brakeTpl()}
        <button type="button" class="btn ghost btnsm icon" id="set-close" aria-label="Close settings" data-tip="Close (Esc)" @click=${close}><bx-icon name="xmark"></bx-icon></button></header>
      ${mine.length > 1 ? html`<nav aria-label="Settings" @keydown=${navKey}>${mine.map(nav)}</nav>` : nothing}${main}`, dlg);
  }
  function toList() { list = true; frame(); dlg.querySelector(`nav [data-page="${page}"]`)?.focus(); }
  function navKey(e) {
    const items = [...dlg.querySelectorAll('nav button')], i = items.indexOf(e.target);
    const j = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: items.length - 1 }[e.key];
    if (j === undefined || i < 0) return;
    e.preventDefault();
    items[(j + items.length) % items.length].focus();
  }

  // Each opening of a page draws into a box of its own: one whose reads land after another was opened writes into a
  // box no longer in the page.
  async function draw() {
    const id = page, box = document.createElement('div');
    box.className = 'spage';
    box.dataset.page = id;
    main.replaceChildren(box);
    repaint = null;
    render(greyTpl(id), box);
    try { await DRAW[id](box, ctx); } catch (e) { if (box.isConnected) { repaint = null; render(failTpl(id, e, draw), box); } }
  }
  function show(id) {
    page = id;
    list = false;
    frame();
    draw();
    if (narrow.matches) dlg.querySelector('#set-back')?.focus();
  }

  /** open(id): the settings on that page; without one, on the last (a phone: the list). */
  function open(id) {
    const to = pageOf(id || page, app.me);
    if (!dlg.open) dlg.showModal();
    page = to;
    list = !id;
    frame();
    draw();
    if (!narrow.matches) dlg.querySelector('nav [aria-current]')?.focus();
  }
  function close() {
    if (!dlg.open) return;
    if (dlg.contains(document.activeElement)) document.activeElement.blur(); // a text that was being typed is saved as when it is left
    dlg.close();
  }

  // Esc: what was typed in the field since it was entered goes first; then the dialog
  let edit = null;
  dlg.addEventListener('focusin', (e) => { edit = textField(e.target) ? { t: e.target, v: e.target.value } : null; });
  dlg.addEventListener('change', (e) => { if (edit && edit.t === e.target) edit.v = e.target.value; });
  dlg.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !edit || edit.t !== e.target || edit.t.value === edit.v) return;
    e.preventDefault();
    e.stopPropagation();
    edit.t.value = edit.v;
    edit.t.dispatchEvent(new Event('input', { bubbles: true }));
  });
  // a click beside it: pressed and let go there (a selection dragged out of a field isn't one)
  let beside = false;
  const outside = (e) => { const r = dlg.getBoundingClientRect(); return e.target === dlg && (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom); };
  dlg.addEventListener('pointerdown', (e) => { beside = outside(e); });
  dlg.addEventListener('click', (e) => { if (beside && outside(e)) close(); beside = false; });
  dlg.addEventListener('cancel', (e) => { if (e.target === dlg) { e.preventDefault(); close(); } });
  narrow.addEventListener('change', () => { if (dlg.open) frame(); });
  gear.onclick = () => open();

  return { open, close, sync: () => { if (dlg.open) { if (!pagesFor(app.me).some((p) => p.id === page)) open(); else frame(); } }, get shown() { return dlg.open; }, get page() { return page; } };
}
