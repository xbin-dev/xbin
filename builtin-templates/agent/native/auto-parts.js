// native/auto-parts.js — what the screens of the four kinds of automation
// share: two facts at a glance, facts as lines, a list of things on an
// automation's own screen, what a section shows of a long one.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { failed, asks } from '../model/auto-list.js';

/** glance(cells): two facts side by side: {label, word?, tone?, at?, none?} — a word with its moment under it, or the moment itself. */
export function glance(cells) {
  const cell = (c) => html`<stack gap="xs">
    <text style="footnote" tone="muted">${c.label}</text>
    ${c.word ? html`<text style="title3" tone=${c.tone || nothing}>${c.word}</text>` : c.at ? html`<time at=${c.at} style="title3"/>` : html`<text style="title3" tone="muted">${c.none || 'None'}</text>`}
    ${c.at ? html`<time at=${c.at} format=${c.word ? 'relative' : 'datetime'} style="footnote" tone="muted"/>` : nothing}
  </stack>`;
  return html`<section><grid columns=${2} gap="m">${cells.map(cell)}</grid></section>`;
}

/** lastCell(it): what came of its last run, and when. */
export function lastCell(it) {
  const at = (it.lastRunAt || 0) * 1000;
  if (it.state === 'waiting' && asks(it)) return { label: 'Last run', word: 'Needs you', tone: 'warn', at };
  if (it.state === 'running') return { label: 'Last run', word: 'Working', tone: 'accent', at };
  if (!at) return { label: 'Last run', none: 'Not yet' };
  return failed(it) ? { label: 'Last run', word: 'Failed', tone: 'danger', at } : { label: 'Last run', word: 'Done', tone: 'ok', at };
}

/** factsTpl(rows): facts, a line each ({label, value, mono?, tone?}; false: left out). */
export const factsTpl = (rows) => html`<section><kv rows=${rows.filter(Boolean)}/></section>`;
export const seenBy = (it) => (it.access !== 'owner' && it.owner ? { label: 'Owner', value: it.owner } : { label: 'Seen by', value: it.visibility === 'team' ? 'Everyone here' : 'You alone' });

/** WHERE: where each run goes, as a value. */
export const WHERE = { isolated: 'A new conversation each time', persistent: 'One conversation that goes on', conversation: 'Its conversation' };

const open = new Set(); // the lists shown whole, by name
/** listTpl(name, title, items, key, row): a list, edge to edge: its first few, the rest behind the header's button. */
export function listTpl(name, title, items, key, row, few = 5) {
  if (!items.length) return nothing;
  const whole = open.has(name) || items.length <= few + 1;
  return html`<list style="plain" density="compact"><section title=${title} more=${whole ? nothing : `All ${items.length}`} @more=${() => { open.add(name); ctx.paint(); }}>
    ${repeat(whole ? items : items.slice(0, few), key, row)}</section></list>`;
}
