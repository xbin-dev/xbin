/**
 * code-pending.js — changes offered to a file and not in it yet (D286): a
 * proposal's chunks (code-buffers.js propose) and the inline edit's
 * (Ctrl/Cmd+K), drawn in the editor over the person's text, each with
 * Accept and Reject. A chunk is a range of the text and what would replace
 * it; its range follows the person's typing. Accepting one is an ordinary
 * edit of the text (undo takes it back, autosave writes it); rejecting one
 * drops it. Nothing pending is in the text, so nothing pending is written.
 *
 *   pendingExt(hooks)      the field, its drawing, the bar over the editor
 *                          (Accept all, Reject all), the inline prompt and
 *                          the keys: Ctrl/Cmd+Enter accepts an inline
 *                          change, Esc rejects it (or stops it, or closes
 *                          the prompt). hooks: {submit(text, {from, to}),
 *                          stop()}: the inline prompt's Enter and Stop
 *   stage.of({group, label, chunks})   replace a group's chunks ('p': a
 *                          proposal, 'i': the inline edit); a chunk is {id,
 *                          from, to, insert, kind} (code-lines.js editOf's
 *                          kinds, or 'inline': any range)
 *   restream.of({id, insert, streaming, error})   an inline chunk as it streams
 *   decide.of({id, accepted})   a chunk decided (accept/reject dispatch it)
 *   acceptChunk(view, id), rejectChunk(view, id), acceptAll(view, group),
 *   rejectAll(view, group), chunksOf(state, group)
 *   openPrompt.of({from, to}), promptBusy.of(bool), closePrompt.of(null),
 *   promptOf(state)
 */
import { StateField, StateEffect, Facet, Prec, EditorState } from '/vendor/cm/state.js';
import { EditorView, Decoration, WidgetType, showPanel, keymap } from '/vendor/cm/view.js';
import { highlightInto } from '/vendor/code-cm.js';

export const stage = StateEffect.define();
export const restream = StateEffect.define();
export const decide = StateEffect.define();
export const openPrompt = StateEffect.define();
export const promptBusy = StateEffect.define();
export const closePrompt = StateEffect.define();
const hooksFacet = Facet.define({ combine: (v) => v[0] || {} });

let nextId = 0;
/** newChunkId(): an id no chunk on this page had. */
export const newChunkId = () => ++nextId;

function mapChunk(c, changes) {
  const ins = c.from === c.to;
  const from = changes.mapPos(c.from, ins ? -1 : 1);
  const to = ins ? from : Math.max(from, changes.mapPos(c.to, -1));
  return from === c.from && to === c.to ? c : { ...c, from, to };
}

export const pendingField = StateField.define({
  create: () => ({ chunks: [], labels: {} }),
  update(v, tr) {
    let { chunks, labels } = v;
    if (tr.docChanged && chunks.length) chunks = chunks.map((c) => mapChunk(c, tr.changes));
    for (const e of tr.effects) {
      if (e.is(stage)) {
        chunks = chunks.filter((c) => c.group !== e.value.group).concat(e.value.chunks.map((c) => ({ ...c, group: e.value.group })));
        labels = { ...labels, [e.value.group]: e.value.label || '' };
      } else if (e.is(decide)) chunks = chunks.filter((c) => c.id !== e.value.id);
      else if (e.is(restream)) chunks = chunks.map((c) => (c.id === e.value.id ? { ...c, ...e.value } : c));
    }
    return chunks === v.chunks && labels === v.labels ? v : { chunks, labels };
  },
});

let promptIds = 0;
export const promptField = StateField.define({
  create: () => null,
  update(v, tr) {
    for (const e of tr.effects) {
      if (e.is(openPrompt)) v = { id: ++promptIds, from: e.value.from, to: e.value.to, busy: false };
      else if (e.is(promptBusy) && v) v = { ...v, busy: !!e.value };
      else if (e.is(closePrompt)) v = null;
    }
    if (v && tr.docChanged) {
      const from = tr.changes.mapPos(v.from, 1), to = Math.max(from, tr.changes.mapPos(v.to, -1));
      if (from !== v.from || to !== v.to) v = { ...v, from, to };
    }
    return v;
  },
});

/** chunksOf(state, group): the pending chunks (of one group, or all), in text order. */
export function chunksOf(state, group) {
  const f = state.field(pendingField, false);
  return (f ? f.chunks : []).filter((c) => !group || c.group === group).sort((a, b) => a.from - b.from || a.id - b.id);
}
export const promptOf = (state) => state.field(promptField, false) || null;

/** acceptChunk(view, id): the chunk's text into the file — one undoable edit. */
export function acceptChunk(view, id) {
  const c = chunksOf(view.state).find((x) => x.id === id);
  if (!c || c.streaming) return false;
  view.dispatch({ changes: { from: c.from, to: c.to, insert: c.insert }, effects: decide.of({ id, accepted: true }), userEvent: 'input.accept' });
  return true;
}
export function rejectChunk(view, id) {
  if (!chunksOf(view.state).some((x) => x.id === id)) return false;
  view.dispatch({ effects: decide.of({ id, accepted: false }) });
  return true;
}
export function acceptAll(view, group) {
  const cs = chunksOf(view.state, group).filter((c) => !c.streaming);
  if (!cs.length) return false;
  view.dispatch({ changes: cs.map((c) => ({ from: c.from, to: c.to, insert: c.insert })), effects: cs.map((c) => decide.of({ id: c.id, accepted: true })), userEvent: 'input.accept' });
  return true;
}
export function rejectAll(view, group) {
  const cs = chunksOf(view.state, group);
  if (!cs.length) return false;
  view.dispatch({ effects: cs.map((c) => decide.of({ id: c.id, accepted: false })) });
  return true;
}

// what a chunk's widget shows of its new text: the lines, without the line
// break that joins them to the text around
function shownText(c, sep) {
  let s = c.insert;
  if (c.kind === 'ins' && s.endsWith(sep)) s = s.slice(0, -sep.length);
  if (c.kind === 'insEnd' && s.startsWith(sep)) s = s.slice(sep.length);
  return s.split(sep).join('\n');
}

const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
function button(label, act, title, fn) {
  const b = el('button', 'cm-button', label);
  b.dataset.act = act;
  if (title) b.title = title;
  b.onmousedown = (e) => e.preventDefault(); // keep the editor's focus and selection
  b.onclick = (e) => { e.preventDefault(); fn(); };
  return b;
}

class ChunkWidget extends WidgetType {
  constructor(c, sep, mod) { super(); this.c = c; this.sep = sep; this.mod = mod; }
  eq(o) { return o.c.id === this.c.id && o.c.insert === this.c.insert && !!o.c.streaming === !!this.c.streaming && o.c.error === this.c.error; }
  toDOM(view) {
    const c = this.c, box = el('div', `cm-pend ${c.group === 'i' ? 'inline' : 'proposal'}`);
    box.dataset.chunk = String(c.id);
    const text = shownText(c, this.sep);
    if (text || c.kind === 'inline') { const pre = el('pre', 'cm-pend-new'); highlightInto(pre, text || ' ', view.state); box.append(pre); }
    const bar = el('div', 'cm-pend-bar');
    const what = c.error ? `The edit stopped: ${c.error}` : c.streaming ? 'Writing…'
      : c.group === 'i' ? `The assistant's edit: ${this.mod}+Enter accepts, Esc rejects` : !text ? 'Proposed: delete these lines' : c.from === c.to ? 'Proposed: add these lines' : 'Proposed change';
    bar.append(el('span', `what${c.error ? ' err' : ''}`, what));
    const hooks = view.state.facet(hooksFacet);
    if (c.streaming) bar.append(button('Stop', 'stop', 'Stop writing (Esc)', () => hooks.stop?.()));
    else {
      if (!c.error) bar.append(button('Accept', 'accept', c.group === 'i' ? `Accept (${this.mod}+Enter)` : 'Put this change in the file', () => { acceptChunk(view, c.id); view.focus(); }));
      bar.append(button(c.error ? 'Close' : 'Reject', 'reject', c.group === 'i' ? 'Reject (Esc)' : 'Leave the file as it is here', () => { rejectChunk(view, c.id); view.focus(); }));
    }
    box.append(bar);
    return box;
  }
  updateDOM(dom, view) {
    // streaming: only the text grows, so keep the box (no flicker)
    const pre = dom.querySelector('pre.cm-pend-new');
    if (!pre || !this.c.streaming || !dom.querySelector('[data-act="stop"]')) return false;
    highlightInto(pre, shownText(this.c, this.sep) || ' ', view.state);
    dom.dataset.chunk = String(this.c.id);
    return true;
  }
  ignoreEvent() { return true; }
}

class PromptWidget extends WidgetType {
  constructor(p, mod) { super(); this.p = p; this.mod = mod; }
  eq(o) { return o.p.id === this.p.id && o.p.busy === this.p.busy; }
  toDOM(view) {
    const box = el('div', 'cm-inline');
    box.dataset.prompt = String(this.p.id);
    const input = el('input', 'cm-textfield');
    input.placeholder = this.p.from === this.p.to ? 'What should be written here?' : 'How should the selection change?';
    input.setAttribute('aria-label', 'Describe the edit');
    input.disabled = this.p.busy;
    const hooks = view.state.facet(hooksFacet);
    input.onkeydown = (e) => {
      if (e.key === 'Enter' && input.value.trim() && !this.p.busy) { e.preventDefault(); hooks.submit?.(input.value.trim(), { from: this.p.from, to: this.p.to }); }
      else if (e.key === 'Escape') { e.preventDefault(); view.dispatch({ effects: closePrompt.of(null) }); view.focus(); }
      e.stopPropagation();
    };
    box.append(input, el('span', 'what', this.p.busy ? 'Writing…' : 'Enter sends, Esc closes'));
    if (!this.p.busy) requestAnimationFrame(() => { if (input.isConnected) input.focus(); });
    return box;
  }
  updateDOM(dom) {
    const input = dom.querySelector('input'), what = dom.querySelector('.what');
    if (!input || dom.dataset.prompt !== String(this.p.id)) return false;
    input.disabled = this.p.busy;
    what.textContent = this.p.busy ? 'Writing…' : 'Enter sends, Esc closes';
    return true;
  }
  ignoreEvent() { return true; }
}

const MOD = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent || '') ? 'Cmd' : 'Ctrl';

const decorations = EditorView.decorations.compute([pendingField, promptField], (state) => {
  const doc = state.doc, sep = state.facet(EditorState.lineSeparator) || '\n';
  const ranges = [];
  for (const c of chunksOf(state)) {
    const w = new ChunkWidget(c, sep, MOD);
    let first = null, last = null;
    if (c.kind === 'inline') {
      if (c.to > c.from) ranges.push(Decoration.mark({ class: 'cm-pend-old-text' }).range(c.from, c.to));
      ranges.push(Decoration.widget({ widget: w, block: true, side: 1 }).range(doc.lineAt(c.to).to));
      continue;
    }
    if (c.kind === 'rep') { first = doc.lineAt(c.from).number; last = doc.lineAt(c.to).number; }
    else if (c.kind === 'del') { first = doc.lineAt(c.from).number; last = doc.lineAt(Math.max(c.from, c.to - 1)).number; }
    else if (c.kind === 'delEnd') { first = Math.min(doc.lines, doc.lineAt(c.from).number + 1); last = doc.lineAt(c.to).number; }
    else if (c.kind === 'delAll') { first = 1; last = doc.lineAt(c.to).number; }
    if (first != null) {
      for (let n = first; n <= last; n++) ranges.push(Decoration.line({ class: 'cm-pend-old' }).range(doc.line(n).from));
      ranges.push(Decoration.widget({ widget: w, block: true, side: 1 }).range(doc.line(last).to));
    } else if (c.kind === 'ins') ranges.push(Decoration.widget({ widget: w, block: true, side: -1 }).range(doc.lineAt(c.from).from));
    else ranges.push(Decoration.widget({ widget: w, block: true, side: 1 }).range(doc.lineAt(c.from).to));
  }
  const p = promptOf(state);
  if (p) {
    const at = doc.lineAt(Math.min(p.from, doc.length)).from;
    ranges.push(Decoration.widget({ widget: new PromptWidget(p, MOD), block: true, side: -2 }).range(at));
    if (p.to > p.from && !chunksOf(state, 'i').length) ranges.push(Decoration.mark({ class: 'cm-pend-sel' }).range(p.from, p.to));
  }
  return Decoration.set(ranges, true);
});

// the bar over the editor while a proposal waits: how many, Accept all, Reject all
function proposalPanel(view) {
  const dom = el('div', 'cm-pend-panel');
  const what = el('span', 'what');
  dom.append(what, button('Accept all', 'accept-all', 'Put every proposed change in the file', () => { acceptAll(view, 'p'); view.focus(); }),
    button('Reject all', 'reject-all', 'Leave the file as it is here', () => { rejectAll(view, 'p'); view.focus(); }));
  const paint = (state) => {
    const n = chunksOf(state, 'p').length, label = state.field(pendingField).labels.p;
    what.textContent = `${n} proposed change${n === 1 ? '' : 's'}${label ? `: ${label}` : ''}`;
  };
  paint(view.state);
  return { dom, top: true, update: (u) => paint(u.state) };
}

const keys = Prec.highest(keymap.of([
  { key: 'Mod-Enter', run: (view) => { const c = chunksOf(view.state, 'i')[0]; return c ? acceptChunk(view, c.id) : false; } },
  {
    key: 'Escape',
    run: (view) => {
      const c = chunksOf(view.state, 'i')[0];
      if (c?.streaming) { view.state.facet(hooksFacet).stop?.(); return true; }
      if (c) return rejectChunk(view, c.id);
      if (promptOf(view.state)) { view.dispatch({ effects: closePrompt.of(null) }); return true; }
      return false;
    },
  },
]));

const UI = 'var(--bx-font-ui, 450 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif)';
const CODE = 'var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace)';
const theme = EditorView.theme({
  '.cm-pend-old': { backgroundColor: 'var(--bx-diff-del-bg, #342429)' },
  '.cm-pend-old-text': { backgroundColor: 'var(--bx-diff-del-bg, #342429)', textDecoration: 'line-through' },
  '.cm-pend-sel': { backgroundColor: 'var(--bx-selection, #262C5C)' },
  '.cm-pend': { margin: '0', borderTop: '1px solid var(--bx-border, #33353F)', borderBottom: '1px solid var(--bx-border, #33353F)', font: UI },
  '.cm-pend-new': { margin: '0', padding: '0 12px 0 6px', whiteSpace: 'pre', overflowX: 'auto', color: 'var(--bx-text, #E9EAF0)', backgroundColor: 'var(--bx-diff-add-bg, #1D302D)', font: CODE },
  '.cm-pend-bar, .cm-inline, .cm-pend-panel': { display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: '8px', padding: '4px 8px', backgroundColor: 'var(--bx-panel, #1F2028)', color: 'var(--bx-text, #E9EAF0)', font: UI },
  '.cm-pend-bar .what, .cm-inline .what, .cm-pend-panel .what': { color: 'var(--bx-muted, #A3A6B6)', marginRight: 'auto', minWidth: '0' },
  '.cm-pend-bar .what.err': { color: 'var(--bx-danger, #FF7A7A)' },
  '.cm-inline': { borderTop: '1px solid var(--bx-border, #33353F)', borderBottom: '1px solid var(--bx-border, #33353F)' },
  '.cm-inline .cm-textfield': { flex: '1 1 220px', minWidth: '0', height: 'var(--bx-control-h, 28px)', boxSizing: 'border-box', font: UI },
  '.cm-inline .cm-textfield::placeholder': { color: 'var(--bx-subtle, #8E91A2)', opacity: '1' },
  '.cm-pend .cm-button:focus-visible, .cm-inline .cm-textfield:focus-visible, .cm-pend-panel .cm-button:focus-visible': { outline: 'var(--bx-focus-outline, 3px solid #3DD6F5)', outlineOffset: 'var(--bx-focus-offset, 2px)' },
});

/** pendingExt(hooks): everything pending changes need in an editor. */
export function pendingExt(hooks = {}) {
  return [
    hooksFacet.of(hooks), pendingField, promptField, decorations, keys, theme,
    showPanel.compute([pendingField], (state) => (chunksOf(state, 'p').length ? proposalPanel : null)),
  ];
}
