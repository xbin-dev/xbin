// model/auto-list.js — the automations as one list (D424): what needs its
// person first, then what runs by the clock in the order it runs, then what
// waits for something to happen, then what is paused — and what each row
// says: when, in words (cadence.js), what came of the last run, and what a
// run of it is at now. Pure: hack/agent-template-auto-list.test.mjs. The app's
// view draws it (native/auto.js); a kind's own facts are here, beside each other.
import { words } from './cadence.js';

/** KIND: what each kind is called, one and many, and its icon. */
export const KIND = {
  schedule: { one: 'Schedule', many: 'Schedules', icon: 'clock' },
  watcher: { one: 'Watcher', many: 'Watchers', icon: 'eye' },
  channel: { one: 'Channel', many: 'Channels', icon: 'chat' },
  trigger: { one: 'Trigger', many: 'Triggers', icon: 'bolt' },
};
const ORDER = ['schedule', 'watcher', 'trigger', 'channel'];

const line = (s) => String(s ?? '').replace(/\s+/g, ' ').trim();
const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
const clocked = (it) => it.kind === 'schedule' || it.kind === 'watcher';
/** plain(title): a run's title without the glyph the backend heads it with. */
export const plain = (s) => line(s).replace(/^[\u23f1\u{1f441}\u26a1\u{1f4ac}\ufe0f\s]+/u, '');
/** nameOf(ref): a tile or a bus by its last part ("webhooks", "calendar"): res:apps/calendar/bus is the calendar's. */
export const nameOf = (ref) => {
  const parts = String(ref || '').replace(/^res:/, '').split('/').filter(Boolean);
  return /^res:/.test(ref) && parts.length > 1 ? parts[parts.length - 2] : parts[parts.length - 1] || '';
};

/** whenWords(it, clocks): when an automation runs, or on what: "Every day at 03:00", "When webhooks sends deploy", "Slack, Acme". */
export function whenWords(it, clocks = {}) {
  const c = it.config || {};
  if (clocked(it)) return words(c.cron || String(it.summary || '').split(' — ')[0], clocks);
  if (it.kind === 'trigger') {
    if (!c.sourceRef) return cap(line(it.summary));
    const what = c.match ? `${c.match}…` : c.source === 'bus' ? 'any event' : 'anything';
    return c.source === 'bus' ? `On ${what} of ${nameOf(c.sourceRef)}` : `When ${nameOf(c.sourceRef)} sends ${what}`;
  }
  if (it.kind === 'channel' && c.platform) return [cap(c.platform), c.accountName || c.accountId].filter(Boolean).join(', ');
  return cap(line(it.summary));
}

/** failed(it): why its last run failed, in its own words ('failed' when it says nothing); '' when it didn't. */
export function failed(it) {
  const s = line(it.lastStatus);
  return /^error\b/.test(s) ? line(s.replace(/^error:?/, '')) || 'failed' : '';
}

/** asks(it): what it waits for from its person, in words ('' nothing): a claim, people to let in, a grant, an answer. */
export function asks(it) {
  const c = it.config || {};
  const n = (k, one, many) => (k === 1 ? one : `${k} ${many}`);
  if (it.access === 'claim') return 'Not claimed yet';
  if (it.access !== 'owner' && it.access !== 'viewer') return '';
  if (it.state === 'waiting') return 'A run needs you';
  if (it.access !== 'owner') return '';
  if (it.kind === 'channel') {
    const pair = c.pendingPeers ? n(c.pendingPeers, 'Someone wants to pair', 'people want to pair') : '';
    const lost = c.failedDeliveries ? n(c.failedDeliveries, 'A reply was not delivered', 'replies were not delivered') : '';
    return pair && lost ? `${pair}, ${lost[0].toLowerCase()}${lost.slice(1)}` : pair || lost;
  }
  if (it.kind === 'trigger' && line(it.lastStatus).startsWith('needs-grant')) return `May not read ${nameOf(c.sourceRef)} yet`;
  return '';
}

/** placeOf(it): needs | next | events | paused — where it stands in the list. */
export function placeOf(it) {
  if (asks(it)) return 'needs';
  if (!it.enabled) return 'paused';
  return clocked(it) ? 'next' : 'events';
}

const at = (it) => (it.last && it.last.ms) || (it.lastRunAt || (it.config || {}).lastSeen || 0) * 1000;

/**
 * rowView(it, {zone, mine, now}) → {title, icon, unread, live, at, sub, text,
 * tone, mark, place}: sub when it runs; text what came of the last run, or
 * what it is at or asks; at the moment at the row's end — its next run, else
 * the last thing that happened.
 */
export function rowView(it, clocks = {}) {
  const place = placeOf(it);
  const why = failed(it), ask = asks(it), c = it.config || {};
  const out = { title: line(it.name) || KIND[it.kind]?.one || 'Automation', icon: (KIND[it.kind] || {}).icon || 'clock', unread: !!it.unread, live: '', place,
    at: place === 'next' ? (it.next || 0) * 1000 : at(it), sub: whenWords(it, clocks), text: '', tone: '', mark: null };
  if (it.access === 'oversee' && it.owner) out.sub = `${out.sub}, ${it.owner}'s`;
  else if (it.access === 'viewer' && it.owner) out.sub = `${out.sub}, by ${it.owner}`;
  if (ask) {
    out.live = 'needs';
    out.text = ask;
  } else if (it.state === 'running') {
    out.live = 'work';
    out.text = 'Working';
  } else if (why) {
    out.text = why === 'failed' ? 'Failed' : `Failed: ${why}`;
    out.tone = 'danger';
    out.mark = { icon: 'warning', tone: 'danger', label: 'failed' };
  } else if (it.kind === 'channel' && it.enabled && c.connected === false) {
    out.text = 'Not connected';
    out.tone = 'warn';
    out.mark = { icon: 'warning', tone: 'warn', label: 'not connected' };
  } else out.text = line(it.last && it.last.text);
  if (place === 'paused') out.tone = 'muted';
  return out;
}

/** kindsOf(items): the kinds there are, as the list's filters — none while there is one kind at most. */
export function kindsOf(items) {
  const there = ORDER.filter((k) => items.some((i) => i.kind === k));
  return there.length < 2 ? [] : there.map((k) => ({ value: k, label: KIND[k].many, icon: KIND[k].icon }));
}

const TITLES = [['needs', 'Needs you'], ['next', 'Next'], ['events', 'When something happens'], ['paused', 'Paused']];

/**
 * groupsOf(items, {kind}) → [{key, title, items}], in order, empty ones left
 * out; title '' while everything there is stands under "Next" alone. kind: one
 * kind only ('' all).
 */
export function groupsOf(items, { kind = '' } = {}) {
  const by = new Map(TITLES.map(([k]) => [k, []]));
  for (const it of items) if (!kind || it.kind === kind) by.get(placeOf(it)).push(it);
  const name = (a, b) => line(a.name).localeCompare(line(b.name)) || a.id - b.id;
  const soon = (a, b) => (a.next || Infinity) - (b.next || Infinity) || name(a, b);
  const late = (a, b) => at(b) - at(a) || name(a, b);
  for (const [k, xs] of by) xs.sort(k === 'next' ? soon : k === 'paused' ? name : late);
  const out = TITLES.map(([key, title]) => ({ key, title, items: by.get(key) })).filter((g) => g.items.length);
  return out.length === 1 && out[0].key === 'next' ? [{ ...out[0], title: '' }] : out;
}

// lead(text) → its first sentence, where that is short enough to stand for it, and what follows
function lead(text) {
  const m = line(text).match(/^(.{8,70}?[.!?:])\s+(\S.*)$/);
  return m ? [m[1].replace(/[.:]$/, ''), m[2]] : [line(text).replace(/([^.])\.$/, '$1'), ''];
}

/**
 * runView(v, name) → a run of an automation's as a row says it, from the row
 * any conversation has (v: {title, sub, text, …}): the runs of one automation
 * share its name, so what a run came to is its title: its first sentence, the
 * rest under it.
 */
export function runView(v, name = '') {
  const title = plain(v.title);
  if (title && title !== plain(name)) return { ...v, title };
  if (!v.sub) return { ...v, title: 'No answer' };
  if (v.state) return { ...v, title: v.sub, sub: v.text, text: '' };
  const [first, rest] = lead(v.sub);
  return { ...v, title: first, sub: rest, text: '' };
}
