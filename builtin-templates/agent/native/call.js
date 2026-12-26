// native/call.js — one tool call in full, on a screen of its own (a card's
// ↗; a coding agent's too): how it went, what was asked, what came back.
// Short values are facts, a command and a file's text are code that wraps and
// copies, an edit is a diff, JSON is a tree that opens where it is pressed (or
// its text), pictures are pictures; a long text comes a piece at a time. What
// is what is model/call.js.
//
//   callBody(s, b)   a block's call as a screen's sections (s: the entry, which keeps what is open)
//   callScreens      {call, hcall}, for native/tools.js's stack
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { callOf, jsonRows } from '../model/call.js';
import { fmtBytes } from '../model/actions.js';
import { ui, ctx } from './ui.js';
import { can, narrow } from './screen-kit.js';
import { longText } from './file.js';
import { shotsTpl } from './media.js';

function findBlock(blocks, id) {
  for (const b of blocks || []) {
    if (b.id === id) return b;
    const inner = findBlock(b.kids, id) || findBlock(b.blocks, id);
    if (inner) return inner;
  }
  return null;
}

// a value as a tree: its rows in the list the screen is
function treeTpl(s, slot, value) {
  const t = (s.trees ||= {})[slot] ||= { turned: new Set(), limits: new Map() }, tree = can('row', 4), rich = can('row', 5);
  const turn = (id) => () => { if (t.turned.has(id)) t.turned.delete(id); else t.turned.add(id); ctx.paint(); };
  const rows = jsonRows(value, t);
  if (!rows.length) return html`<row title=${Array.isArray(value) ? 'An empty list' : 'Nothing in it'}/>`;
  return repeat(rows, (r) => `${slot}${r.id}`, (r) => {
    if (r.more) return html`<row title=${`${r.more.left} more`} level=${tree ? r.level : nothing} icon="expand" @tap=${() => { t.limits.set(r.more.of, r.more.n); ctx.paint(); }}/>`;
    const name = tree ? r.name : '\u2003'.repeat(r.level) + r.name;
    if (r.open !== undefined) return html`<row title=${name} mono="title" level=${tree ? r.level : nothing} open=${tree ? r.open : nothing} icon=${tree ? nothing : r.open ? 'expand' : 'forward'} subtitle=${r.words || nothing} subtitleLines=${rich ? 1 : nothing} detail=${r.n} @tap=${turn(r.id)}/>`;
    return html`<row title=${name} mono="all" level=${tree ? r.level : nothing} detail=${r.text ?? nothing} subtitle=${r.words || nothing} @tap=${r.long ? turn(r.id) : nothing}/>`;
  });
}

function partTpl(s, slot, p) {
  switch (p.kind) {
    case 'facts': return p.of.map((x) => partTpl(s, slot, x));
    case 'lines': return p.rows.map((r) => html`<row title=${r.label} subtitle=${r.value} mono="subtitle"/>`);
    case 'kv': return can('kv') ? html`<kv rows=${p.rows.map((r) => ({ label: r.label, value: r.value, mono: true }))}/>` : p.rows.map((r) => html`<row title=${r.label} detail=${r.value} mono="detail"/>`);
    case 'diff': return html`<diff files=${p.files} patch=${p.patch} wrap=${narrow()}/>`;
    case 'json': return (s.raw || {})[slot] ? longText(s, p.text || JSON.stringify(p.value, null, 2), { slot: `n${slot}` }) : treeTpl(s, slot, p.value);
    case 'words': return html`<text style="footnote" tone=${p.tone || 'muted'}>${p.text}</text>`;
  }
  return p.code ? longText(s, p.text, { slot: `n${slot}` }) : html`<text selectable>${p.text}</text>`;
}

const sizeWords = (t) => (t.length > 2000 ? fmtBytes(t.length) : nothing);
// parts: each a section, the first under the group's own title
function partsTpl(s, side, title, parts) {
  // (facts of one line and of two stand together)
  const list = parts.flatMap((p, i) => (p.kind === 'lines' && i && parts[i - 1].kind === 'kv' ? [] : p.kind === 'kv' && parts[i + 1] && parts[i + 1].kind === 'lines' ? [{ kind: 'facts', of: [p, parts[i + 1]] }] : [p]));
  return list.map((p, i) => {
    const slot = `${side}${i}`, tree = p.kind === 'json';
    return html`<section title=${i ? p.title || nothing : p.title && list.length > 1 ? `${title}: ${p.title}` : title} badge=${p.text ? sizeWords(p.text) : nothing}
      more=${tree && can('section', 3) ? ((s.raw || {})[slot] ? 'Tree' : 'Text') : nothing} @more=${() => { s.raw = { ...s.raw, [slot]: !(s.raw || {})[slot] }; ctx.paint(); }}>
      ${partTpl(s, slot, p)}</section>`;
  });
}

const markOf = { ok: 'check-circle', danger: 'error', warn: 'warning', accent: 'clock', muted: 'clock' };
export function callBody(s, b) {
  const c = callOf(b);
  const says = c.says ? c.says.text[0].toUpperCase() + c.says.text.slice(1) : c.state.text;
  return html`<section>
      <row title=${says} tone=${c.state.tone} icon=${c.state.live && can('row', 6) ? nothing : markOf[c.state.tone] || 'clock'} live=${c.state.live ? 'work' : nothing} detailAt=${c.at || nothing} detailFormat="time"/>
    </section>
    ${partsTpl(s, 'a', 'Asked', c.asked)}
    ${(b.images || []).length ? html`<section title="Seen">${shotsTpl(b)}</section>` : nothing}
    ${c.got.length ? partsTpl(s, 'g', 'Answer', c.got) : c.state.live ? nothing : html`<section title="Answer"><text tone="muted">Nothing</text></section>`}`;
}

function callTpl(s) {
  const b = (ctx.app.sel === s.run && findBlock(ctx.app.session.shown().blocks, s.id)) || s.last;
  if (b) s.last = b;
  if (!b) return html`<screen title="Tool call" style="form"><section><empty icon="wrench" title="Not here any more"/></section></screen>`;
  const { copy, name } = callOf(b);
  return html`<screen title=${b.headline} subtitle=${name} style="list">
    ${copy.asked || copy.got ? html`<toolbar><menu icon="ellipsis" label="More">
      ${copy.got ? html`<button icon="copy" copy=${copy.got}>Copy the answer</button>` : nothing}
      ${copy.asked ? html`<button icon="copy" copy=${copy.asked}>Copy what was asked</button>` : nothing}
      ${copy.got ? html`<button icon="share" @tap=${() => native.share({ text: copy.got }).catch((e) => ctx.app.fail(e))}>Share the answer</button>` : nothing}
    </menu></toolbar>` : nothing}
    ${can('list', 3) ? html`<list style="inset" density="compact">${callBody(s, b)}</list>` : callBody(s, b)}
  </screen>`;
}

export const callScreens = { call: callTpl, hcall: callTpl };
void ui;
