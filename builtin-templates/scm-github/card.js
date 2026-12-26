// card.js — scm-github's card on the xbin app's mobile screens (xbin.json
// "mobile"; docs/native.md §The control kit). In a person's own partition,
// signed in: what of their open pull requests waits for them — a review asked
// of them, their own that fail, were answered or can be merged — then the
// rest, a line each, opening in this tile (native.js #pr=<owner>/<repo>/<n>).
// Not signed in: Sign in, which opens the native view's sign-in. Elsewhere
// (the shared instance, an unpartitioned copy): the GitHub App's state.
// One read, GET /api/card (_backend/card.go), under its ETag; the backend
// says when a webhook brought a pull request, a review or a finished check
// (xbin.TileChanged), so the card reloads then and when the screen is
// pulled — never on a timer. Painted from the copy this phone kept
// (peekCached) while the runtime starts. native.js imports it.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';

let c = null;
let failed = '';

async function load() {
  try {
    c = (await cachedApi('/api/card')).data;
    failed = '';
  } catch (e) {
    failed = String(e.message ?? e);
  }
  paint();
}

// checksWords: a pull request's checks in words, with their tone.
export function checksWords(k) {
  if (!k || k.state === 'none' || !k.total) return { text: 'no checks', tone: 'muted', icon: 'minus' };
  const f = k.failing || [];
  if (k.state === 'failure') return { text: f.length === 1 ? `${f[0]} failing` : `${f.length || 1} checks failing`, tone: 'danger', icon: 'error' };
  if (k.state === 'pending') return { text: `${k.passed} of ${k.total} passed so far`, tone: 'warn', icon: 'clock' };
  return { text: `${k.total} ${k.total === 1 ? 'check' : 'checks'} passed`, tone: 'ok', icon: 'check' };
}
export const REVIEW = { approved: ['approved', 'ok'], changes: ['changes asked', 'warn'], required: ['review needed', 'muted'] };
export const prRoute = (p) => `pr=${p.repo}/${p.number}`;

// WAITS, CHECKS: what a pull request waits for, else its checks, in a word or two for a line of the card
const WAITS = { review: ['review', 'accent'], changes: ['changes asked', 'warn'], failing: ['failing', 'danger'], conflict: ['conflicts', 'warn'], merge: ['merge', 'ok'] };
const CHECKS = { failure: ['failing', 'danger'], success: ['passing'], pending: ['running'], none: [''] };
// prs: the pull requests as facts, a line each — its number and that word, its title in its tone — each opening in this tile
const prs = (list) => html`<kv rows=${list.map((p) => {
  const [word, tone] = WAITS[p.waits] ?? (p.draft ? ['draft', 'muted'] : CHECKS[p.checks.state] ?? ['']);
  return { label: `#${p.number} ${word}`.trim(), value: p.title, tone, action: { open: prRoute(p) } };
})}/>`;
// the room the card lays out in: its content's height — at a large text size the box it grows to (grownHeight),
// where every line is textScale taller (docs/native.md §Cards): more of the same, never clipped
const scaleOf = (box) => (Number(box.textScale) > 1 ? Number(box.textScale) : 1);
const roomOf = (box) => Number(box.grownHeight) || (box.height ?? ((box.rows === 'auto' ? 8 : box.rows) * 52 - 52));
// linesIn: how many 28-pt facts fit in the room under what is drawn (`used`: its points at the default size)
const linesIn = (box, used) => { const k = scaleOf(box); return Math.max(0, Math.floor((roomOf(box) - used * k) / (28 * k))); };
// wordLines: at a large text size, how many lines of footnote words fit under a headline (and a button), between
// `min` (what the default size gives them: they fit there) and `max`
const wordLines = (box, min, max, button) => {
  const k = scaleOf(box);
  return k === 1 ? min : Math.max(min, Math.min(max, Math.floor((roomOf(box) - (30 + 8 + (button ? 40 : 0)) * k) / (18 * k))));
};

function paint() {
  if (!native.supports('cards')) return; // an app before the kit: its standard card
  if (!c) {
    native.cardState(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="stat"/><skeleton kind="row"/></stack>`);
    return;
  }
  native.cardState(null);
  native.meta({ live: c.waiting ? 'needs' : null });
  const box = native.card ?? { span: 2, rows: 3 };
  const rows = box.rows === 'auto' ? 8 : box.rows;
  const small = box.span <= 2;
  // (two rows: the state in a line — its words below need a third)
  if (!c.signin) { // no person here: the shared instance or an unpartitioned copy — the App
    widget(html`<stack gap="s">
      <stack axis="h" gap="xs" align="center"><icon name=${c.configured ? 'check' : 'warning'} tone=${c.configured ? 'ok' : 'warn'}/>
        <text style="headline" lines="1">${c.configured ? 'GitHub App set up' : 'Not set up yet'}</text></stack>
      ${rows <= 2 ? nothing : c.configured ? html`<kv rows=${[{ label: 'App', value: c.app || '?', mono: true },
        { label: 'Webhooks', value: c.webhooks, tone: c.webhooks === 'active' && c.healthy ? 'ok' : 'muted' }]}/>`
        : html`<text style="footnote" tone="muted" lines=${wordLines(box, 2, 4, c.manager)}>A manager sets it up on the web page.</text>`}
      ${!c.configured && c.manager && rows >= 3 ? html`<button style="bordered" size="s" icon="external" action=${{ web: '' }}>Set it up</button>` : nothing}
    </stack>`);
    return;
  }
  if (c.signin !== 'done') {
    widget(html`<stack gap="s">
      <stack axis="h" gap="xs" align="center"><icon name=${c.signin === 'pending' ? 'clock' : 'person'} tone=${c.signin === 'pending' ? 'warn' : 'muted'}/>
        <text style="headline" lines="1">${c.signin === 'pending' ? 'Sign-in waiting' : 'Not signed in'}</text></stack>
      ${rows <= 2 ? nothing : html`<text style="footnote" tone="muted" lines=${wordLines(box, small ? 3 : 2, 6, c.configured)}>${c.signin === 'pending' ? 'Enter your code on GitHub to finish.'
        : c.configured ? 'Sign in with GitHub to see your pull requests and their checks here.'
          // (a person's own partition: the App is set up at the tile's global instance, by a manager there)
          : small ? 'The GitHub App isn\'t set up yet.' : 'The GitHub App isn\'t set up yet: a manager sets it up, then your pull requests show here.'}</text>`}
      ${c.configured && rows >= 3 ? html`<button style="filled" size="s" icon="person" action=${{ open: 'signin' }}>${c.signin === 'pending' ? 'Show the code' : 'Sign in'}</button>` : nothing}
    </stack>`);
    return;
  }
  const waiting = c.waiting ?? 0;
  const failing = c.pulls.filter((p) => p.checks.state === 'failure').length;
  // the number that matters: how many wait for them; none do: how many are open
  const open = waiting ? html`<stat label="Waits for you" value=${waiting} delta=${`${c.open} open`} deltaTone="muted" action=${{ open: 'pulls' }}/>`
    : html`<stat label="Open pull requests" value=${c.open} delta=${failing ? `${failing} failing` : undefined} deltaTone=${failing ? 'danger' : undefined} action=${{ open: 'pulls' }}/>`;
  const problem = c.pullsError ? html`<notice tone="warn" text=${c.pullsError}/>` : nothing;
  if (!c.pulls.length) {
    widget(html`<stack gap="s">${open}${problem}
      ${!c.pullsError ? html`<text style="footnote" tone="muted" lines=${wordLines(box, 2, 4, false)}>${`Nothing open that involves ${c.login}.`}</text>` : nothing}</stack>`);
    return;
  }
  if (small) {
    // one column: the count, and the pull request that most needs a look (what waits, then what fails) in a line
    const top = c.pulls.find((p) => p.waits) ?? c.pulls.find((p) => p.checks.state === 'failure') ?? c.pulls[0];
    const tone = WAITS[top.waits]?.[1] ?? checksWords(top.checks).tone;
    // two rows hold the count alone: in the warning tone while something waits (valueTone, D350's second round)
    if (rows <= 2) {
      widget(html`<stat label=${waiting ? 'Waits for you' : 'Open pull requests'} value=${waiting || c.open} valueTone=${waiting ? 'warn' : undefined} action=${{ open: 'pulls' }}/>`);
      return;
    }
    widget(html`<stack gap="xs">${open}
      ${linesIn(box, 66) >= 1 ? html`<text style="footnote" tone=${tone === 'muted' ? undefined : tone} lines=${linesIn(box, 66) >= 2 ? 2 : 1}>${`#${top.number} ${top.title}`}</text>` : nothing}
    </stack>`);
    return;
  }
  // wide: the counts in a line (or as stats where there is room), then a row a pull request
  const stats = rows >= 6;
  const head = stats ? html`<grid columns="3" gap="s">${open}
      <stat label="Failing" value=${failing} valueTone=${failing ? 'danger' : undefined}/>
      <stat label="Approved" value=${c.pulls.filter((p) => p.review === 'approved').length}/></grid>`
    : html`<stack axis="h" gap="s" align="center">
      <text style="subheadline" tone=${waiting ? 'warn' : undefined} lines="1">${waiting ? `${waiting} wait${waiting === 1 ? 's' : ''} for you` : `${c.open} open`}</text>
      ${waiting ? html`<text style="subheadline" tone="muted" lines="1">${`${c.open} open`}</text>` : failing ? html`<text style="subheadline" tone="danger" lines="1">${`${failing} failing`}</text>` : nothing}
      <spacer/><button style="plain" size="s" action=${{ open: 'pulls' }}>All</button></stack>`;
  const n = Math.max(1, Math.min(c.pulls.length, linesIn(box, (stats ? 66 : 38) + 8 + (c.pullsError ? 52 : 0))));
  widget(html`<stack gap="s">
    ${head}
    ${problem}
    ${prs(c.pulls.slice(0, n))}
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
  const kept = await peekCached('/api/card');
  if (kept) c = kept.data;
  paint();
  if (c) native.ready(); // the kept answer is real data too
  await load();
  if (c) native.ready();
}
start();
