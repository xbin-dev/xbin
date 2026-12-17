/**
 * trace/mount.js — `createDebugger` (/vendor/trace/kit.js re-exports it;
 * D355, kit revision 2): mount the debugger in an element.
 *
 * It paints the grey loading layout at once (plain DOM, before any of the
 * app's code has loaded), then imports the app (`app.js`: lit, the model,
 * the graph) and hands it the options. Everything else — the request
 * inspector, the prompt explorer, the panels — loads when first shown.
 * The handle it returns works at once: calls made before the app is there
 * wait for it.
 */
const FALLBACK = '--bx-panel-2, #262730';
const BAR = (w, h = 12) => `<i style="display:block;width:${w};height:${h}px;background:var(${FALLBACK})"></i>`;

/** The grey layout, as the app draws it while it reads: the same boxes, so nothing jumps. */
export function skeletonHTML(note = 'Opening the debugger…') {
  const rows = Array.from({ length: 9 }, (_, i) => `<div style="display:flex;gap:8px;padding:6px 12px">${BAR(`${18 + ((i * 37) % 50)}%`)}</div>`).join('');
  return `<div data-bxt-skeleton style="position:absolute;inset:0;display:flex;flex-direction:column;background:var(--bx-bg, #0B0C12);color:var(--bx-muted, #A3A6B6);font:var(--bx-font-ui);letter-spacing:var(--bx-tracking-ui);overflow:hidden">
<div style="height:40px;flex:none;display:flex;align-items:center;gap:16px;padding:0 12px;background:var(--bx-panel, #1F2028);border-bottom:1px solid var(--bx-border, #33353F)">${BAR('220px', 16)}${BAR('90px')}${BAR('90px')}${BAR('140px')}</div>
<div style="height:30px;flex:none;display:flex;align-items:center;gap:12px;padding:0 12px;border-bottom:1px solid var(--bx-border, #33353F)">${BAR('60px')}${BAR('70px')}${BAR('60px')}${BAR('64px')}</div>
<div style="flex:1;display:flex;min-height:0">
<div style="flex:1;display:flex;flex-direction:column;gap:10px;padding:12px">${BAR('100%', 220)}${BAR('100%', 48)}${BAR('100%', 48)}</div>
<div style="width:38%;border-left:1px solid var(--bx-border, #33353F);background:var(--bx-panel, #1F2028)">${rows}</div>
</div>
<div role="status" aria-live="polite" style="height:24px;flex:none;display:flex;align-items:center;padding:0 12px;border-top:1px solid var(--bx-border, #33353F);font:var(--bx-font-meta);letter-spacing:var(--bx-tracking-meta)">${note}</div>
</div>`;
}

/**
 * @param {import('./kit.js').DebuggerOpts} opts
 * @param {function(object): string[]} problemsOf  checkExt
 * @returns {import('./kit.js').Debugger}
 */
export function mountDebugger(opts, problemsOf) {
  const { el, source, host } = opts || {};
  if (!el || typeof el.appendChild !== 'function' || !el.ownerDocument) throw new Error('createDebugger: `el`, the element to mount in');
  if (!source || typeof source.head !== 'function') throw new Error('createDebugger: `source`, a TraceSource');
  if (!host || typeof host.close !== 'function') throw new Error('createDebugger: `host`, a DbgCtx with close()');
  if (opts.extensions !== undefined && !Array.isArray(opts.extensions)) throw new Error('createDebugger: `extensions`, an array of TraceExt');
  const t0 = globalThis.performance?.now?.() ?? 0;
  const doc = el.ownerDocument;
  const app = doc.createElement('bx-trace');
  app.style.display = 'block';
  app.style.position = 'relative';
  app.style.width = '100%';
  app.style.height = '100%';
  app.innerHTML = skeletonHTML();
  el.appendChild(app);
  let dead = false;
  const ready = import('./app.js')
    .then(() => doc.defaultView.customElements.whenDefined('bx-trace'))
    .then(() => {
      if (dead) return;
      app.open({ ...opts, problemsOf, openedAt: t0 });
    }, (e) => {
      const st = app.querySelector('[role=status]');
      if (st) st.textContent = `The debugger could not load (${e?.message || e}): reload the page to try again.`;
      throw e;
    });
  ready.catch(() => {});
  const later = (f) => { ready.then(() => { if (!dead) f(); }, () => {}); };
  return {
    el: app,
    ready,
    select(ref) { later(() => app.select(ref)); },
    show(id) { later(() => app.show(id)); },
    refresh() { later(() => app.refresh()); },
    destroy() { dead = true; later(() => {}); app.remove(); },
  };
}
