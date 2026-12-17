// card.js — the admin console's card on the xbin app's mobile screens
// (xbin.json "mobile"; docs/native.md §The control kit): what waits for a
// workspace admin — the workspace's alerts, worst first, with the needs-you
// mark beside the words while one warns; the tiles switched off; the tiles
// deleted and held until they are wiped. Each opens the console's page at
// the place that shows it (an action the app runs: {web: '#tab'}).
//
// This tile has no backend: it reads xbind's own routes with its xbin:admin
// grant (GET /alerts, /tiles/deleted, /components), so no ETag and no
// changed signal of its own. It reloads when the screen is pulled, when the
// tile is opened, and when the workspace's event stream says something it
// shows changed (a deleted or restored tile, a lifecycle reload, a limit,
// a tile's status) — never on a timer. Painted from the copy this phone
// kept (the store) while the runtime starts. The console has no native view:
// its card entry is its runtime's only module, and opening it opens the page.
import { html, widget, native, nothing, repeat } from '/vendor/xb-native.js';
import { xbinApi } from '/vendor/bx-kit.js';

let c = null;      // {alerts, off, deleted}
let failed = '';
const KEPT = 'card';

async function load() {
  try {
    const [al, del, comps] = await Promise.all([
      xbinApi('/alerts'),
      xbinApi('/tiles/deleted').catch(() => ({ deleted: [] })), // an xbind before D351: none
      xbinApi('/components'),
    ]);
    const rank = { crit: 0, error: 0, warn: 1, info: 2 };
    c = {
      alerts: (al?.alerts || []).map((a) => ({ level: a.level, kind: a.kind || '', tile: a.tile || '', message: String(a.message || '').slice(0, 200) }))
        .sort((a, b) => (rank[a.level] ?? 3) - (rank[b.level] ?? 3)),
      off: (Array.isArray(comps) ? comps : []).filter((x) => x.state === 'disabled' || x.state === 'hidden').map((x) => x.path).sort(),
      deleted: (del?.deleted || []).filter((d) => d.state === 'deleted').map((d) => ({ tile: d.tile, wipesAt: d.wipesAt || 0, by: d.by?.user || '' }))
        .sort((a, b) => (a.wipesAt || Infinity) - (b.wipesAt || Infinity)),
    };
    failed = '';
    try { await native.store.set(KEPT, c); } catch { /* a full store: not kept */ }
  } catch (e) {
    failed = String(e.message ?? e);
  }
  paint();
}

const TONE = { crit: 'danger', error: 'danger', warn: 'warn', info: 'muted' };
const ICON = { crit: 'error', error: 'error', warn: 'warning', info: 'info' };
const n = (k, one, many) => `${k} ${k === 1 ? one : many}`;
// an alert's words on the card: what it says before xbind's " — " (what follows explains it, on the console's page)
const alertWords = (a) => a.message.split(' — ')[0];

let live = '';
function mark(needs) {
  const v = needs ? 'needs' : null;
  if ((v ?? '') === live) return;
  live = v ?? '';
  try { native.meta({ live: v }); } catch { /* an app before D350 */ }
}

function paint() {
  if (!native.supports('cards')) return; // an app before the kit: its standard card
  if (!c) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="row"/></stack>`);
    return;
  }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3 };
  const rows = box.rows === 'auto' ? 8 : box.rows;
  const warns = c.alerts.filter((a) => a.level !== 'info');
  mark(warns.length > 0);
  const alerts = html`<stat label="Alerts" value=${c.alerts.length}
    delta=${warns.length ? n(warns.length, 'needs you', 'need you') : c.alerts.length ? 'for information' : 'all clear'}
    deltaTone=${warns.some((a) => TONE[a.level] === 'danger') ? 'danger' : warns.length ? 'warn' : 'ok'} action=${{ web: '' }}/>`;
  // an alert: its glyph in its tone, its words (two lines at most); the stat opens the page that has them all
  const alertLine = (a, lines = 2) => html`<stack axis="h" gap="xs" align="start">
    <icon name=${ICON[a.level] || 'info'} tone=${TONE[a.level] || 'muted'}/><text style="footnote" lines=${lines}>${alertWords(a)}</text></stack>`;
  const first = c.deleted[0];
  if (box.span <= 2) {
    // three rows hold the count and the worst alert's two lines: the count in
    // its tone (valueTone, D350's second round), the alert's glyph and the
    // title bar's mark say it needs you, so the count's words go
    // (two rows: the count in its tone alone)
    const tight = rows <= 2 || (rows === 3 && c.alerts[0]);
    const tone = warns.some((a) => TONE[a.level] === 'danger') ? 'danger' : warns.length ? 'warn' : undefined;
    widget(html`<stack gap="s">${tight ? html`<stat label="Alerts" value=${c.alerts.length} valueTone=${tone} action=${{ web: '' }}/>` : alerts}
      ${rows >= 3 && c.alerts[0] ? alertLine(c.alerts[0], rows >= 4 ? 3 : 2)
        : rows >= 3 && c.off.length ? html`<text style="footnote" tone="muted" lines="2">${n(c.off.length, 'tile switched off', 'tiles switched off')}</text>` : nothing}
    </stack>`);
    return;
  }
  // wide: the counts with their line under them (66 pt), then as many alerts as the box holds, worst
  // first, at most five — each one line or two as its words need at the box's width (a footnote's
  // character is under 7 pt; 18 pt a line, 8 the gap), and one line where two no longer fit (a 4 × 3
  // card holds the counts and 38 pt: two lines clipped it) — over the next wipe's line from 4 rows
  // and the switched-off tiles' from 5
  // (at a large text size: the box the card grows to, grownHeight, where every line is textScale taller and a
  // line holds fewer characters — docs/native.md §Cards; an alert there gets a third line where it needs one)
  const k = Number(box.textScale) > 1 ? Number(box.textScale) : 1;
  const h = Number(box.grownHeight) || Number(box.height) || rows * 52 - 8 - 28 - 16;
  const perLine = Math.max(k > 1 ? 14 : 20, Math.floor(((Number(box.width) || 358) - 24) / (7 * k)));
  const maxLines = k >= 1.3 ? 3 : 2;
  let budget = h - (66 + (first && rows >= 4 ? 26 : 0) + (c.off.length && rows >= 5 ? 44 : 0)) * k;
  const shown = []; // [alert, its lines]
  for (const a of c.alerts) {
    const need = Math.min(maxLines, Math.ceil(alertWords(a).length / perLine));
    const lines = budget >= 8 + 18 * k * need ? need : 1;
    const cost = 8 + 18 * k * lines;
    if (shown.length >= 5 || budget < cost) break;
    budget -= cost;
    shown.push([a, lines]);
  }
  widget(html`<stack gap="s">
    <grid columns="3" gap="s">${alerts}
      <stat label="Switched off" value=${c.off.length} action=${{ web: '#components' }}/>
      <stat label="Deleted" value=${c.deleted.length} delta=${first?.wipesAt ? 'held until wiped' : undefined} deltaTone="muted" action=${{ web: '#deleted' }}/>
    </grid>
    ${shown.length ? repeat(shown, ([a], i) => `${a.kind}:${a.tile}:${i}`, ([a, lines]) => alertLine(a, lines)) : nothing}
    ${first && rows >= 4 ? html`<stack axis="h" gap="xs" align="center">
      <icon name="trash" tone="muted"/><text style="footnote" tone="muted" lines="1">${`Next wiped: ${first.tile}`}</text>
      <spacer/>${first.wipesAt ? html`<time at=${first.wipesAt} style="footnote" tone="muted"/>` : nothing}
    </stack>` : nothing}
    ${c.off.length && rows >= 5 ? html`<text style="footnote" tone="muted" lines="2">${`Switched off: ${c.off.slice(0, 4).join(', ')}${c.off.length > 4 ? ` and ${c.off.length - 4} more` : ''}`}</text>` : nothing}
  </stack>`);
}

// only an app that shows the kit's cards hears anything from here
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('widgetsize', paint);
  native.on('refresh', load);
}

// what this card shows changed (the workspace's event stream: the tile has no backend to say so)
const SHOWN = new Set(['deleted-tiles', 'limits', 'status', 'reload', 'workspace-settings', 'harnesses']);
let soon = null;
function heard(e) {
  if (!SHOWN.has(e?.type) || soon) return;
  soon = setTimeout(() => { soon = null; load(); }, 1000); // a burst (a bulk disable) is one reload
}

async function start() {
  if (!native.supports('cards')) return;
  try { c = await native.store.get(KEPT); } catch { c = null; }
  paint();
  if (c) native.ready(); // the kept copy is real data too
  try { globalThis.xbin?.events?.on?.(heard); } catch { /* no event stream here */ }
  await load();
  if (c) native.ready();
}
start();
