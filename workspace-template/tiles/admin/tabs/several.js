// tabs/several.js — the sessions on several tiles in the admin console
// (D441), what the Sandboxes and the Resources tab share of them: their
// tiles as icons, the memory of its limit, Stop (which stands on every
// session's row of the Sandboxes tab), and the resources tab's own table of
// them, under the live tiles. Their words and their place in the listings'
// arithmetic are sbx-model.js's.
import { html, nothing } from 'lit';
import { xbinApi as api } from '/vendor/bx-kit.js';
import { fmtBytes, fmtDur } from '../shared.js'; // (which loads <bx-tile-icon>)
import { SEVERAL_WORD, placeOf, stopAsk } from './sbx-model.js';

// the icons a row draws before "+4"
const ICONS = 8;
// tilesOf(tiles): a session's tiles as icons, each named by its tooltip
export function tilesOf(tiles) {
  const shown = tiles.length > ICONS + 1 ? tiles.slice(0, ICONS) : tiles, rest = tiles.slice(shown.length);
  return html`<span class="mts" data-tiles=${tiles.length} role="list" aria-label=${`${tiles.length} tiles`}>${shown.map((t) => html`<span class="mt" role="listitem" title=${t}><bx-tile-icon tile=${t} size="16" label=${t}><bx-icon name="window" label=${t}></bx-icon></bx-tile-icon></span>`)}${rest.length
    ? html`<span class="mt more" role="listitem" title=${rest.join('\n')} aria-label=${rest.join(', ')}>+${rest.length}</span>` : nothing}</span>`;
}

// ofMax(max): " of 8.0G" after a session's memory, nothing where no limit holds it
export const ofMax = (max) => (max > 0 ? html`<span class="muted ofmax"> of ${fmtBytes(max)}</span>` : nothing);

// sinceWords(iso): when it began, for the tooltip of how long it runs
export const sinceWords = (iso) => { const d = new Date(iso); return Number.isNaN(+d) ? '' : `since ${d.toLocaleString([], { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })}`; };

// stopButton(el, e): ends the session of row e — a person's terminal or
// agent session. el._ending holds the ids on their way out, until a listing
// is without them.
export const stopButton = (el, e) => html`<button class="act quiet rm" data-session-stop=${e.id} ?disabled=${el._ending?.has(e.id)}
  @click=${(ev) => { ev.stopPropagation(); stop(el, e); }}>${el._ending?.has(e.id) ? 'Stopping' : 'Stop'}</button>`;

async function stop(el, e) {
  if (el._ending?.has(e.id) || !confirm(stopAsk(e))) return;
  el._ending = new Set([...(el._ending || []), e.id]);
  try {
    await api(`/term/sessions/${encodeURIComponent(e.id)}`, { method: 'DELETE' });
    el._ok();
    el._emit('bx-admin-notice', `stopped ${e.user ? `${e.user}'s` : 'the'} ${e.kind === 'agent' ? 'agent session' : 'terminal'} on ${placeOf(e)}`);
  } catch (err) {
    el._ending = new Set([...el._ending].filter((x) => x !== e.id));
    el._fail(err);
  }
  await el.load();
}

// ended(el, ids): a listing came: those it no longer has are gone
export function ended(el, ids) {
  if (el._ending?.size) el._ending = new Set([...el._ending].filter((x) => ids.includes(x)));
}

// severalSection(el, rows, grid, chart): the resources tab's table, its
// columns, order and filter the live tiles' (el, runtime-resources.js); chart
// says whether they are <bx-chart>s. A row opens to the big charts, as a
// tile's does.
export function severalSection(el, several, grid, chart) {
  if (!several?.length) return nothing;
  const M = el.constructor.stMetrics, f = (el._stFilter || '').trim(), dir = el._stSort.dir;
  const rows = several.map((s) => ({ ...s, path: placeOf(s), owner: s.user || '' }))
    .filter((s) => !f || s.tiles.some((t) => t.startsWith(f)) || s.owner.startsWith(f))
    .sort((a, b) => {
      const x = el._stSortKey(a), y = el._stSortKey(b), c = typeof x === 'string' ? x.localeCompare(y) : x - y;
      return c * dir || a.path.localeCompare(b.path) || (a.id < b.id ? -1 : 1);
    });
  const now = Date.now();
  const row = (s) => {
    const key = `session:${s.id}`, open = el._stOpen === key;
    return html`<tr class="strow ${open ? 'on' : ''}" data-st-several=${s.id} @click=${() => { el._stOpen = open ? null : key; }}>
      <td><span class="mtname"><span>${s.path}</span>${tilesOf(s.tiles)}<span class="muted">${s.kind === 'agent' ? s.label || 'agent' : 'terminal'}</span></span></td>
      <td class="muted mono">${s.user || '—'}</td>
      ${M.map((m) => html`<td class=${m.keys.length > 1 ? 'no-phone' : ''} title=${m.label === 'mem' && s.memMax ? `of ${fmtBytes(s.memMax)}` : ''}>${chart ? el._stChartCell(s, m, grid) : el._stCell(s, m.keys, m.colors, (c) => m.fmt(c))}</td>`)}
      <td class="no-phone">${s.cur?.pids || 0}</td>
      <td class="num no-phone" title=${sinceWords(s.started)}>${fmtDur((now - Date.parse(s.started)) / 1000)}</td>
      <td class="acts">${stopButton(el, s)}</td>
    </tr>
    ${open ? html`<tr><td colspan="9" class="stbig">
      ${M.map((m) => (chart ? el._stChart(m, el._stSeries(s, m, grid), grid, 'big', `${s.id} ${m.label}`) : html`<div class="stchart">
        <div class="lbl">${m.label}<b> ${m.fmt(s.cur || {})}</b></div>${el._stSpark(s.series, m.keys, m.colors, 300, 56)}</div>`))}
      ${s.memMax ? html`<div class="muted" data-st-limit>memory limit ${fmtBytes(s.memMax)}</div>` : nothing}
    </td></tr>` : nothing}`;
  };
  return html`<h4 data-st-several-head>${SEVERAL_WORD} <span class="muted plainw">${several.length} session${several.length === 1 ? '' : 's'}, not in the workspace totals</span></h4>
    ${rows.length ? html`<table class="stats" data-st-several-table>
      <tr>${el._stTh('tile', 'session')}${el._stTh('org', 'person')}${el._stTh('cpu', 'cpu %')}${el._stTh('mem', 'memory')}
        ${el._stTh('io', 'i/o', 'read and write, syscall-level (includes resource and FUSE I/O)')}${el._stTh('iops', 'iops', 'read and write operations per second')}
        ${el._stTh('pids', 'pids')}<th class="num no-phone">up</th><th></th></tr>
      ${rows.map(row)}</table>` : html`<p class="muted">no sessions match the filter.</p>`}`;
}
