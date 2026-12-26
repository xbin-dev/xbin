// native/card.js — the coding-sandbox tile's card on the xbin app's mobile
// screens (xbin.json "mobile"; docs/native.md §The control kit): the
// sandboxes the person may use here — how many run, each one's state and
// when it was last used, Start and Stop for someone with write access (the
// app sends them to this tile's own /sbx/ routes with the tile's
// credential: the person's own page's calls, refused for a reader) — New
// sandbox, and for an operator the fleet and the images' builds. One read,
// GET /card (_backend/card.go), under its ETag; the backend says when a
// sandbox or an image changed (xbin.TileChanged), so the card reloads then
// and when the screen is pulled — never on a timer. Painted from the copy
// this phone kept (peekCached) while the runtime starts. native.js imports
// it: a runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import { stateTone } from '../model/format.js';
import { WORDS } from '../model/boxes.js';

let c = null;
let failed = '';

async function load() {
  try {
    c = (await cachedApi('/card')).data;
    failed = '';
  } catch (e) {
    failed = String(e.message ?? e);
  }
  paint();
}

const word = (s) => (s.state ? WORDS[s.state] || s.state : 'Unknown');

// problemWords: xbind's refusal while this tile's cap:sandboxes grant waits
// for a workspace admin, in the card's few words (the web's operations page
// says where to approve it); any other problem in its own words
const problemWords = (p) => (/cap:sandboxes/.test(p) ? 'Waits for an admin to approve its cap:sandboxes grant' : p);
const q = (id) => encodeURIComponent(id);

// power: Start or Stop one sandbox, as the app sends it (a stop asks first:
// what runs in it ends)
function power(s) {
  if (!c.write) return nothing;
  if (s.state === 'stopped') {
    return html`<button style="bordered" size="s" icon="play" action=${{ call: { path: `/sbx/sandboxes/${q(s.id)}/start?wait=30`, then: 'refresh' } }}>${`Start ${s.name}`}</button>`;
  }
  if (s.state === 'running') {
    return html`<button style="bordered" size="s" icon="stop" action=${{ call: { path: `/sbx/sandboxes/${q(s.id)}/stop?wait=30`, then: 'refresh',
      confirm: { title: `Stop ${s.name}?`, message: 'What runs in it ends; its files stay.', label: 'Stop' } } }}>${`Stop ${s.name}`}</button>`;
  }
  return nothing;
}

// facts: a line a sandbox — its name and its state in words (opening its screen)
const facts = (list) => html`<kv rows=${list.map((s) => ({ label: s.name, value: s.state === 'error' && s.detail ? `Failed: ${s.detail}` : word(s),
  tone: stateTone(s.state), action: { open: `mine=${s.id}` } }))}/>`;

// room: how many facts fit in the card's height under what is drawn already
// (a fact is about 27 pt, `used` in points at the default text size): at a
// larger text size the box the card grows to (grownHeight), where every line
// is textScale taller — docs/native.md §Cards
const ROW = 27, GAP = 8;
function room(box, used) {
  const k = Number(box.textScale) > 1 ? Number(box.textScale) : 1;
  const h = Number(box.grownHeight) || (box.height ?? ((box.rows === 'auto' ? 8 : box.rows) * 52 - 8 - 28 - 16));
  return Math.max(0, Math.floor((h - used * k) / (ROW * k)));
}

function paint() {
  if (!native.supports('cards')) return; // an app before the kit: its standard card
  if (!c) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="row"/></stack>`);
    return;
  }
  const f = c.fleet;
  if (!c.total && !c.write && !f) {
    native.cardState({ state: 'empty', text: c.problem ? problemWords(c.problem) : 'No sandbox you may use here yet' });
    widget(html`<stack/>`);
    return;
  }
  native.cardState(null);
  const box = native.card ?? { span: 2, rows: 3 };
  const yours = html`<stat label=${f ? 'Yours running' : 'Running'} value=${c.running} unit=${`of ${c.total}`}
    action=${{ open: 'mine' }}/>`;
  const create = c.write ? html`<button style="tinted" size="s" icon="plus" action=${{ open: 'new' }}>New</button>` : nothing;
  // the backend's or the substrate's problem in its words, in the danger tone: one line on a card of
  // up to 3 rows (a banner doesn't fit a 3-row card beside the counts; the counts open the whole), two on
  // 4 rows, three on a tall one — the first hurdle, the grant an admin approves, in short words
  const problemLine = (lines) => (c.problem ? html`<stack axis="h" gap="xs" align="start"><icon name="error" tone="danger"/>
    <text style="footnote" tone="danger" lines=${lines}>${problemWords(c.problem)}</text></stack>` : nothing);
  const first = c.sandboxes[0];
  const STAT = 48, BUTTONS = 30 + GAP;
  if (box.span <= 2) {
    const n = room(box, STAT + GAP);
    const lead = c.total || !f ? yours : html`<stat label="All running" value=${f.running} unit=${`of ${f.total}`} action=${{ open: 'ops' }}/>`;
    widget(html`<stack gap="s">${lead}
      ${n >= 1 && first ? facts(c.sandboxes.slice(0, n >= 3 ? n - 1 : n)) : nothing}
      ${n >= 3 && first ? power(first) : n >= 2 && !first ? create : nothing}
    </stack>`);
    return;
  }
  // an operator's: the fleet, and what needs a look (sandboxes in error,
  // images that failed to build) — how it moved only where there is room
  const tall = box.rows === 'auto' || box.rows >= 5;
  const look = f ? f.failed + f.buildFailed.length : 0;
  const stats = f ? html`<grid columns="3" gap="s">${yours}
      <stat label="All running" value=${f.running} unit=${`of ${f.total}`} delta=${tall && f.consumers ? `for ${f.consumers} ${f.consumers === 1 ? 'tile' : 'tiles'}` : undefined}
        deltaTone="muted" action=${{ open: 'ops' }}/>
      <stat label="Need a look" value=${look} delta=${tall ? [f.failed ? `${f.failed} in error` : '', f.buildFailed.length ? `${f.buildFailed.length} failed to build` : '',
        f.building.length ? `${f.building.length} building` : ''].filter(Boolean).join(', ') || undefined : undefined}
        deltaTone=${look ? 'danger' : 'warn'} action=${{ open: f.buildFailed.length && !f.failed ? 'images' : 'ops' }}/>
    </grid>`
    : html`<grid columns="2" gap="s">${yours}<stat label="Stopped" value=${c.sandboxes.filter((s) => s.state === 'stopped').length}/></grid>`;
  const statH = f && tall ? STAT + 20 : STAT;
  const buttons = c.write;
  const pLines = tall ? 3 : box.rows >= 4 ? 2 : 1;
  const pH = c.problem ? 6 + 18 * pLines : 0;
  const n = Math.min(c.sandboxes.length, room(box, statH + GAP + (buttons ? BUTTONS : 0) + pH));
  const shown = c.sandboxes.slice(0, n);
  const more = c.total - shown.length;
  // the one to start or stop: the sandbox used last that can be
  const next = c.sandboxes.find((s) => s.state === 'running' || s.state === 'stopped');
  widget(html`<stack gap="s">
    ${stats}
    ${problemLine(pLines)}
    ${shown.length ? facts(shown) : !c.total ? html`<text style="footnote" tone="muted">No sandbox of yours here yet</text>` : nothing}
    ${buttons && room(box, statH + GAP + pH) >= 1 ? html`<stack axis="h" gap="s" align="center">
      ${next ? power(next) : nothing}${create}<spacer/>
      ${more > 0 && tall ? html`<button style="plain" size="s" action=${{ open: 'mine' }}>${`${more} more`}</button>` : nothing}
    </stack>` : nothing}
  </stack>`);
}

// only an app that shows the kit's cards hears anything from here
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('widgetsize', paint);
  native.on('changed', load);
  native.on('refresh', load);
}

async function start() {
  if (!native.supports('cards')) return;
  const kept = await peekCached('/card');
  if (kept) c = kept.data;
  paint();
  if (c) native.ready(); // the kept answer is real data too
  await load();
  if (c) native.ready();
}
start();
