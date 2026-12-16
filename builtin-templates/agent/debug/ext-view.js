// debug/ext-view.js — "Tool time", the example view of debug/ext.js: every
// tool call of the conversation by how long it ran, longest first. A view is
// a module exporting mount(el, api) → {select(ref), update(), destroy()}:
// `api.source` is the trajectory's reads (/docs/protocol/trace.md), `api.select(ref)`
// moves the selection every view follows, `api.ctx` is the host (who reads).
// Plain DOM and the theme's tokens: nothing to build, nothing to import.

export function mount(el, api) {
  const doc = el.ownerDocument;
  const box = doc.createElement('div');
  box.className = 'x-tool-time';
  const css = doc.createElement('style');
  css.textContent = `.x-tool-time { height: 100%; overflow: auto; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
    .x-tool-time table { width: 100%; border-collapse: collapse; }
    .x-tool-time th { text-align: left; color: var(--bx-muted); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
    .x-tool-time th, .x-tool-time td { padding: 4px 8px; border-bottom: 1px solid var(--bx-border); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 480px; }
    .x-tool-time tr[data-ref] { cursor: pointer; }
    .x-tool-time tr[data-ref]:hover { background: var(--bx-hover); }
    .x-tool-time tr.on { background: var(--bx-selection); color: var(--bx-selection-text); }`;
  el.replaceChildren(css, box);
  let rows = [], sel = null, gone = false;

  async function load() {
    const out = [];
    for (let from = 1, n = 0; from != null && n < 20; n++) { // at most 20 pages of steps
      const page = await api.source.steps({ from, kinds: ['tool'] });
      out.push(...page.items);
      from = page.next;
    }
    if (gone) return;
    rows = out.filter((s) => s.kind === 'tool').sort((a, b) => (b.ms || 0) - (a.ms || 0));
    draw();
  }

  function draw() {
    const t = doc.createElement('table');
    t.setAttribute('aria-label', 'Tool calls by how long they ran');
    const head = t.createTHead().insertRow();
    for (const h of ['Tool', 'Ran', 'Status', 'Arguments']) { const th = doc.createElement('th'); th.textContent = h; head.append(th); }
    const body = t.createTBody();
    for (const s of rows) {
      const ref = `tool:${s.id}`;
      const tr = body.insertRow();
      tr.tabIndex = 0;
      tr.dataset.ref = ref;
      if (ref === sel) tr.className = 'on';
      const cells = [s.name, s.ms == null ? '—' : `${(s.ms / 1000).toFixed(1)} s`, s.status, s.argsPreview || ''];
      for (const c of cells) tr.insertCell().textContent = c;
      const pick = () => api.select(ref);
      tr.addEventListener('click', pick);
      tr.addEventListener('keydown', (e) => { if (e.key === 'Enter') pick(); });
    }
    box.replaceChildren(rows.length ? t : Object.assign(doc.createElement('p'), { textContent: 'No tool calls in this conversation.' }));
  }

  load().catch((e) => { box.textContent = `Couldn't read the tool calls: ${(e && e.message) || e}`; });
  return {
    select(ref) { sel = ref; draw(); },
    update() { load().catch(() => { }); },
    destroy() { gone = true; css.remove(); box.remove(); },
  };
}
