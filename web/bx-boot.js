/**
 * bx-boot.js — the boot indicator's second line (D298).
 *
 * /vendor/theme.css draws the indicator itself: while a page's root element
 * is not yet defined — <bx-shell>, or the element of one of xbind's own
 * pages (/xbin/agent, llm, system, limits, partitions, devices) — it shows
 * a short accent bar and "Loading the workspace…" ("Loading…" on xbind's
 * pages), from CSS alone, at first paint. On a slow link the shell's module
 * graph takes many seconds, so this adds what CSS can't: 2 s after the
 * navigation began, if the element is still undefined, a line under the
 * indicator — "Still loading on a slow connection" and, beside it, how much
 * has arrived so far — updated about once a second; and if the page has
 * finished loading and the element never got defined (a module that failed
 * to load or threw), it says so instead of "still loading". The moment the
 * element is defined the line and its timer are gone; the element itself is
 * never touched, so its upgrade is lit's as always.
 *
 * Top-level documents only (a tile that nests a shell keeps the CSS alone).
 * xbin-client.js imports it in a document whose <bx-shell> is undefined;
 * xbind's pages, which get no injection, load it themselves, before their
 * own module. Dependency-free: it runs the moment it arrives.
 */

// The root elements theme.css draws the indicator on (keep the two lists
// equal: hack/boot-indicator.test.mjs). bx-shell wherever it is; xbind's
// pages' elements only as the body's child (bx-agent-dock and bx-settings
// are also parts of the shell, drawn in its shadow root).
export const ROOTS = ['bx-shell', 'bx-agent-dock', 'bx-llm-page', 'bx-system-page', 'bx-limits-page', 'bx-partitions-page', 'bx-devices-page', 'bx-settings', 'bx-inbox'];
export const rootSelector = ROOTS.map((n) => (n === 'bx-shell' ? `${n}:not(:defined)` : `body > ${n}:not(:defined)`)).join(', ');

// How long a page may take before the second line appears (ms since the
// navigation began), how often it updates, and how long after the load
// event an element still undefined counts as failed (a shell that awaits
// something before it defines itself gets that long).
export const SLOW_AFTER = 2000;
const TICK = 1000;
const FAILED_AFTER = 5000;

// arrived is what the resource entries say has arrived: bytes (each entry's
// transferSize, else its encodedBodySize) and files.
export function arrived(entries) {
  let bytes = 0, files = 0;
  for (const e of entries) {
    bytes += e.transferSize || e.encodedBodySize || 0;
    files++;
  }
  return { bytes, files };
}

// sizeText is the second line's figure: the bytes when the browser reports
// any, else the files.
export function sizeText({ bytes, files }) {
  if (bytes >= 1e6) return `${(bytes / 1e6).toFixed(1)} MB so far`;
  if (bytes > 0) return `${Math.max(1, Math.round(bytes / 1e3))} KB so far`;
  return `${files} ${files === 1 ? 'file' : 'files'} so far`;
}

function boot() {
  if (window.top !== window) return;
  const el = document.querySelector(rootSelector);
  if (!el || customElements.get(el.localName)) return;
  // only under the indicator theme.css draws: a document without the sheet
  // (a root of a workspace's own) gets nothing from here either
  const drawn = getComputedStyle(el, '::after').content;
  if (!drawn || drawn === 'none' || drawn === 'normal') return;
  const name = el.localName;

  const entries = [];
  const nav = performance.getEntriesByType?.('navigation')?.[0];
  if (nav) entries.push(nav);
  let obs = null;
  try {
    obs = new PerformanceObserver((list) => { entries.push(...list.getEntries()); });
    obs.observe({ type: 'resource', buffered: true });
  } catch {
    obs = null; // no observer: read the buffer on every tick
  }
  const now = () => (obs ? entries : [...entries, ...performance.getEntriesByType('resource')]);

  // the line: its words, and the figure as an element of its own
  let line = null, words = null, size = null, timer = 0, failTimer = 0;
  const make = () => {
    if (line) return;
    line = document.createElement('div');
    line.dataset.bxBootSlow = '';
    words = document.createElement('span');
    size = document.createElement('span');
    size.dataset.bxBootSize = '';
    line.append(words, size);
    document.body.append(line);
  };
  const update = () => { size.textContent = sizeText(arrived(now())); };
  const slow = () => {
    make();
    words.textContent = 'Still loading on a slow connection';
    update();
    timer = setInterval(update, TICK);
  };
  // the page loaded and the element is still undefined: it failed. theme.css
  // turns the indicator into "… didn't start" (data-bx-boot on <html>)
  const failed = () => {
    if (customElements.get(name)) return;
    clearTimeout(start);
    clearInterval(timer);
    obs?.disconnect();
    make();
    document.documentElement.dataset.bxBoot = 'failed';
    words.textContent = 'The browser\'s console says why';
    size.remove();
  };
  const start = setTimeout(slow, Math.max(0, SLOW_AFTER - performance.now()));
  const onLoad = () => { failTimer = setTimeout(failed, FAILED_AFTER); };
  if (document.readyState === 'complete') onLoad();
  else addEventListener('load', onLoad, { once: true });

  customElements.whenDefined(name).then(() => {
    clearTimeout(start);
    clearTimeout(failTimer);
    clearInterval(timer);
    removeEventListener('load', onLoad);
    obs?.disconnect();
    line?.remove();
    delete document.documentElement.dataset.bxBoot;
  });
}

if (typeof document !== 'undefined') boot();
