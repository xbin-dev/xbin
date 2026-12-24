// terminals.js — the terminal dock on the web (D147 §2.1, §8 U5): one
// pane docked under the top bar, holding a tab per terminal — a shell in a
// coding sandbox (the ▣ popover's Open terminal, a Sandboxes row's
// Terminal, ＋ another one here, Terminal in the ⋯ of a coding agent's
// conversation: a shell at its cwd) or a login tab running a coding
// agent's sign-in command (signin.js). Each tab is a <bx-terminal src>
// dialling the sandbox manager's tty route with the page's own credential
// (xbin.ws — the manager sees the verified person). The tabs are the page's,
// not a conversation's: they survive switching conversations. ✕ ends a
// tab's shell (DELETE its exec at the manager); ▾ Hide folds the dock away
// with the shells still running, leaving a button in the head; Escape
// stays with the shell. What the tabs say is model/terminals.js.
import { html, render, nothing, repeat } from '/vendor/lit-all.min.js';
import { termsOf, tabLabel, tabIcon, tabHead } from './model/terminals.js';
import { isHarness, harnessOf } from './model/harness.js';
import { ext, ctx } from './web-ext.js';

let dock = null;

// termDock(app): the page's dock, made the first time something opens a
// terminal or the head asks — {open(spec), close(key), terms}.
export function termDock(app) {
  if (dock) return dock;
  const T = termsOf(app);
  const el = document.getElementById('sbxterm') || document.body.appendChild(Object.assign(document.createElement('div'), { id: 'sbxterm' }));
  let loading = null;
  const draw = () => render(tpl(), el);
  // the dock draws itself; the head carries its button
  app.on('terms', () => { draw(); ctx.paint(); });

  // open shows a new tab for spec (app.sbx.terminal()'s answer; a login tab
  // adds purpose 'login', run and harness) — once the element has loaded.
  async function open(spec) {
    if (!spec || !spec.src) return null;
    try { await (loading || (loading = import('/vendor/bx-terminal.js'))); } catch (e) {
      loading = null;
      alert(`The terminal could not load: ${e.message}`);
      return null;
    }
    return T.open(spec);
  }
  // close takes a tab away and ends its shell at the manager (a terminal a
  // page leaves runs on until the manager ends it).
  function close(key) {
    const t = T.close(key);
    if (t && t.session && !t.ended) app.sbx.endTerminal(t, t.session).catch(() => {});
    return t;
  }
  // again: a New shell where the tab's ended (the login shell, even in a login tab).
  function again(t) {
    const n = app.sbx.terminal(t.ref, t.cwd);
    if (n.src) T.again(t.key, { ...n, purpose: 'shell' });
  }
  // another: ＋ — one more shell in the shown tab's sandbox, at its cwd.
  function another(t) {
    const n = app.sbx.terminal(t.ref, t.cwd);
    if (n.src) open(n);
  }
  // retry: "Signed in? Retry ‹name›" — POST /runs/{id}/resume (the adapter
  // starts afresh and reads the new credentials), then the login tab goes.
  async function retry(t) {
    t.err = '';
    try { await app.harness.retry(t.run); close(t.key); } catch (e) { t.err = e.message; draw(); }
  }

  function tpl() {
    const t = T.current;
    if (!t) return nothing;
    const h = tabHead(t);
    // docked just under the top bar (it wraps on a narrow window), clear of
    // the composer. Escape belongs to the program in the terminal (vim,
    // less): the page's own Escape handling (a popover, the preview) must
    // not see it — so a fixed pane, not a modal <dialog> (which closes on it).
    // Hidden, it stays in the page (display:none): its shells stay connected.
    const top = Math.round((document.getElementById('top')?.getBoundingClientRect().bottom || 40) + 6);
    const style = T.hidden ? 'display:none' : T.max ? '' : `top:${top}px`;
    return html`<div class="sbxterm ${T.max ? 'max' : ''}" id="sbxterm-pane" role="dialog" aria-label=${`Terminal in ${t.name}`} style=${style}
        @keydown=${(e) => { if (e.key === 'Escape') e.stopPropagation(); }}>
      ${T.tabs.length > 1 ? html`<div class="sbxttabs" role="tablist">${repeat(T.tabs, (x) => x.key, (x) => html`<span role="tab"
          class="sbxtab ${x.key === T.active ? 'on' : ''} ${x.ended ? 'ended' : ''}" data-tab=${x.key} aria-selected=${x.key === T.active ? 'true' : 'false'}
          title=${`${tabLabel(x)} — ${x.cwd || 'its workdir'}${x.ended ? ' (ended)' : ''}`} @click=${() => T.select(x.key)}>${tabIcon(x) ? html`<bx-icon name=${tabIcon(x)}></bx-icon>` : nothing}<span class="lb">${tabLabel(x)}</span><button
          class="x" data-close=${x.key} title="Close — ends the shell" aria-label="Close — ends the shell" @click=${(e) => { e.stopPropagation(); close(x.key); }}><bx-icon name="xmark"></bx-icon></button></span>`)}</div>` : nothing}
      <div class="sbxthd">${h.icon ? html`<bx-icon name=${h.icon}></bx-icon>` : nothing}<b title=${h.title}>${h.title}</b><span class="mono muted" title=${`the working directory: ${h.where}`}>${h.where}</span>
        <span class="muted" title=${h.manager}>${h.manager}</span>
        ${t.ended ? html`<span class="badge" id="sbxterm-ended">${t.ended}</span>` : nothing}
        <span style="flex:1"></span>
        ${h.retry ? html`${h.done ? html`<span class="muted" id="sbxterm-done">${h.done}</span>` : nothing}<button class="btn btnsm" id="sbxterm-retry"
          title="Start it afresh: it reads the new credentials, and your message is sent again" @click=${() => retry(t)}>${h.done ? h.retry : `Signed in? ${h.retry}`}</button>` : nothing}
        ${t.ended ? html`<button class="btn ghost btnsm" id="sbxterm-again" title="Start another shell here" @click=${() => again(t)}>New shell</button>` : nothing}
        <button class="btn ghost btnsm icon" id="sbxterm-new" title=${`Another shell in ${t.name}`} aria-label="Another shell" @click=${() => another(t)}><bx-icon name="plus"></bx-icon></button>
        <button class="btn ghost btnsm icon" id="sbxterm-max" title=${T.max ? 'Smaller' : 'Larger'} aria-label=${T.max ? 'Smaller' : 'Larger'} @click=${() => T.toggleMax()}><bx-icon name=${T.max ? 'restore' : 'maximize'}></bx-icon></button>
        <button class="btn ghost btnsm icon" id="sbxterm-hide" title="Hide — the shells keep running" aria-label="Hide" @click=${() => T.hide()}><bx-icon name="minimize"></bx-icon></button>
        <button class="btn ghost btnsm icon" id="sbxterm-close" title="Close — ends the shell" aria-label="Close — ends the shell" @click=${() => close(t.key)}><bx-icon name="xmark"></bx-icon></button></div>
      ${h.hint ? html`<div class="hint sbxthint">${h.hint}</div>` : nothing}
      ${t.err ? html`<div class="err sbxthint" id="sbxterm-err">${t.err}</div>` : nothing}
      <div class="sbxtbody">${repeat(T.tabs, (x) => `${x.key}.${x.gen}`, (x) => html`<bx-terminal src=${x.src} data-tab=${x.key}
        style=${x.key === T.active ? 'flex:1 1 0; min-width:0; height:auto' : 'display:none'}
        @bx-session=${(e) => T.session(x.key, e.detail.id)}
        @bx-exit=${() => T.ended(x.key)}></bx-terminal>`)}</div>
    </div>`;
  }

  dock = { open, close, terms: T };
  return dock;
}

// focusShown: once the dock is drawn again, the shown tab's terminal takes
// the keys (xterm's input in its shadow root) — else ▾, which hid it.
function focusShown() {
  requestAnimationFrame(() => {
    const t = document.querySelector('#sbxterm-pane bx-terminal:not([style*="display:none"])');
    const input = t && t.shadowRoot && t.shadowRoot.querySelector('textarea');
    (input || document.getElementById('sbxterm-hide'))?.focus();
  });
}

// The head: a hidden dock's button, which brings its terminals back; in the
// ⋯ of a coding agent's conversation, Terminal: a shell in its sandbox at its cwd.
ext.register({
  head() {
    const d = ctx.app && termDock(ctx.app), n = d && d.terms.pill() ? d.terms.tabs.length : 0;
    // (the keys go to its shell)
    return n ? { key: 'terminals', id: 'sbxterm-pill', cls: 'termpill', icon: 'terminal', word: 'Terminals', count: n, tip: 'Show the terminals. Their shells kept running.',
      run: () => { d.terms.show(); focusShown(); } } : null;
  },
  menu(v) {
    const app = ctx.app;
    const h = app && v && isHarness(v.run) ? harnessOf(v) : null;
    const sb = h && h.sandbox && h.sandbox.ref ? h.sandbox : null;
    if (!sb) return null;
    const tt = app.sbx.terminal(sb.ref, sb.cwd);
    return tt.shown ? { label: 'Terminal', icon: 'terminal', action: 'terminal', off: tt.why ? `No terminal: ${tt.why}` : '',
      tip: `A shell, as you. In ${tt.name} at ${tt.cwd || 'its workdir'}.`, run: () => termDock(app).open(tt) } : null;
  },
  // its manager is asked for before the menu is opened: whether it offers terminals
  paint(v) { if (ctx.app && v && isHarness(v.run) && (harnessOf(v).sandbox || {}).ref) ctx.app.sbx.ensure(); },
});
