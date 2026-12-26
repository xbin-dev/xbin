// native/auto-parts.js — what the screens of the four kinds of automation
// share: two facts at a glance, facts as lines, a list of things on an
// automation's own screen, what a section shows of a long one.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx, when } from './ui.js';
import { rev } from './caps.js';
import { failed, asks } from '../model/auto-list.js';

/** glance(cells): two facts side by side: {label, word?, tone?, at?, none?} — a word with its moment under it, or the moment itself. */
export function glance(cells) {
  if (!rev('grid') || !rev('time')) return html`<section>${cells.map((c) => html`<row title=${c.label} detail=${c.word || (c.at ? when(c.at) : c.none || 'None')}/>`)}</section>`; // an app from before the kit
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
  return failed(it) ? { label: 'Last run', word: 'Failed', tone: 'danger', at } : { label: 'Last run', word: 'Done', at };
}

/** factsTpl(rows): facts, a line each ({label, value, mono?, tone?}; false: left out). */
export const factsTpl = (rows) => html`<section title="Details">${rev('kv') ? html`<kv rows=${rows.filter(Boolean)}/>` : rows.filter(Boolean).map((x) => html`<row title=${x.label} detail=${x.value}/>`)}</section>`;
export const seenBy = (it) => (it.access !== 'owner' && it.owner ? { label: 'Owner', value: it.owner } : { label: 'Seen by', value: it.visibility === 'team' ? 'Everyone here' : 'You alone' });

/** WHERE: which conversation a run is in, as a value of "Conversation". */
export const WHERE = { isolated: 'New each time', persistent: 'The same one', conversation: 'One of yours' };

const open = new Set(); // the lists shown whole, by name
/** goalTpl(title, text): what it is told, as it was written. */
export const goalTpl = (title, text, tip = nothing) => (text ? html`<section title=${title} tip=${tip}><text selectable>${text}</text></section>` : nothing);
/** listTpl(name, title, items, key, row): a list of things as a section: its first few, the rest behind the header's button. */
export function listTpl(name, title, items, key, row, { few = 5, more = null } = {}) {
  if (!items.length) return nothing;
  const whole = open.has(name) || (items.length <= few + 1 && !more);
  return html`<section title=${title} more=${whole ? nothing : more ? 'All' : `All ${items.length}`} @more=${() => { open.add(name); ctx.paint(); }}>
    ${repeat(whole ? items : items.slice(0, few), key, row)}
    ${whole && more ? html`<button @tap=${more}>Earlier</button>` : nothing}</section>`;
}
