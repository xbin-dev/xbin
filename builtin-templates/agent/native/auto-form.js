// native/auto-form.js — a schedule's or a watcher's form, in a sheet: what it
// does with the caret in it, when as picks (every so many minutes or hours,
// each day at a time, days of the week, a day of the month; a cron line of
// one's own under Custom, where a line the picks can't say opens), and the
// rest below. The picks are model/cadence.js: a time in them is the person's
// own, wherever xbin runs. It saves by the one button in its bar, there once
// there is something to save, and a sheet with something unsaved doesn't go by
// a swipe. The state is AutoPage's form (model/auto.js).
import { html, nothing, native } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { rev, since } from './caps.js';
import { UNITS, EVERY, pickOf, lineOf, switchUnit, check, words, nextRun, zoneWords, sameClock } from '../model/cadence.js';
import { choices, ofAutomation } from '../model/classes.js';
import { classPicker } from './classes.js';
import { WHERE } from './auto-parts.js';

const paint = () => ctx.paint();

/** menuPick, chipPick: a choice: a row that opens a menu; a line of chips, a menu where the app has none. */
export const menuPick = (label, value, options, pick, o = {}) => html`<picker label=${label} style="menu" value=${value} options=${options} tip=${o.tip || nothing} @change=${(e) => { pick(e.value); paint(); }}/>`;
export function chipPick(label, value, options, pick) {
  if (!rev('picker', 4)) return menuPick(label, value, options, pick);
  return html`<picker label=${label} style="chips" value=${value} options=${options} @change=${(e) => { pick(e.value); paint(); }}/>`;
}

/**
 * formSheet({title, save, saveLabel, ready, dirty, close, key}, body): a form
 * in a sheet: Cancel, the one button that saves, and what is unsaved held.
 */
export function formSheet({ title, save, saveLabel = 'Save', ready, dirty, close }, body) {
  const attempt = async () => {
    let what = 'drop';
    if (rev('choose')) {
      what = await native.choose({ title: 'Leave without saving?', options: [{ id: 'drop', label: 'Discard', role: 'destructive' }, { id: 'keep', label: 'Go on editing' }] }).catch(() => null);
    }
    if (what === 'drop') { close(); paint(); }
  };
  return html`<sheet open title=${title} ?hold=${dirty} @attempt=${attempt} @dismiss=${() => { close(); paint(); }}>
    <screen title=${title} style="form" large=${false}>
      ${rev('toolbar', 2) ? html`<toolbar place="leading"><button @tap=${dirty ? attempt : () => { close(); paint(); }}>Cancel</button></toolbar>` : nothing}
      <toolbar><button role="primary" style=${since('button', 3, 'filled')} ?disabled=${!ready} @tap=${save}>${saveLabel}</button></toolbar>
      ${body}
    </screen>
  </sheet>`;
}

/** modesOf(mode): which conversation the runs are in, as options (one of yours: only where it is that already). */
export const modesOf = (mode) => ['isolated', 'persistent', ...(mode === 'conversation' ? ['conversation'] : [])].map((value) => ({ value, label: WHERE[value] }));
export const VISIBLE = [{ value: 'private', label: 'You alone' }, { value: 'team', label: 'Everyone here' }];
const said = (f) => JSON.stringify([f.name, f.cron, f.goal, f.mode, f.class, f.visibility]);

const DAYS = [[1, 'Mon'], [2, 'Tue'], [3, 'Wed'], [4, 'Thu'], [5, 'Fri'], [6, 'Sat'], [0, 'Sun']];
const nth = (n) => `${n}${n % 100 > 10 && n % 100 < 14 ? 'th' : { 1: 'st', 2: 'nd', 3: 'rd' }[n % 10] || 'th'}`;

// whenTpl: the picks (f.pick) and the line they make (f.cron)
function whenTpl(p, f) {
  const clocks = p.clocks();
  const k = f.pick;
  const set = (patch) => { f.pick = { ...k, ...patch }; f.cron = lineOf(f.pick, clocks) || f.cron; };
  const custom = k.unit === 'custom';
  const why = custom ? check(f.cron) : '';
  const at = why ? 0 : nextRun(f.cron, { zone: clocks.zone, mine: clocks.mine });
  const timed = ['day', 'weekdays', 'week', 'month'].includes(k.unit);
  const other = k.zone && !sameClock(k.zone, clocks.mine); // the line has a clock of its own
  return html`<section title="When">
    ${chipPick('Repeats', k.unit, UNITS.map(([value, label]) => ({ value, label })), (unit) => { f.pick = switchUnit(k, String(unit)); f.cron = lineOf(f.pick, clocks) || f.cron; })}
    ${k.unit === 'minutes' ? menuPick('Every', k.every, EVERY.minutes.map((n) => ({ value: n, label: `${n} minutes` })), (v) => set({ every: Number(v) })) : nothing}
    ${k.unit === 'hours' ? html`${menuPick('Every', k.every, EVERY.hours.map((n) => ({ value: n, label: n === 1 ? 'hour' : `${n} hours` })), (v) => set({ every: Number(v) }))}
      ${menuPick('At', k.minute || 0, [...new Set([0, 15, 30, 45, k.minute || 0])].sort((a, b) => a - b).map((n) => ({ value: n, label: `:${String(n).padStart(2, '0')}` })), (v) => set({ minute: Number(v) }))}` : nothing}
    ${k.unit === 'week' ? daysTpl(k, set) : nothing}
    ${k.unit === 'month' ? menuPick('On the', k.date || 1, Array.from({ length: 31 }, (_, i) => ({ value: i + 1, label: nth(i + 1) })), (v) => set({ date: Number(v) })) : nothing}
    ${timed ? html`<field label=${other ? `At${zoneWords(k.zone)}` : 'At'} kind="time" inline value=${k.time} @change=${(e) => { if (/^\d\d:\d\d/.test(e.value)) { set({ time: e.value.slice(0, 5) }); paint(); } }}/>` : nothing}
    ${custom ? html`<field label="Cron" placeholder="0 9 * * *" value=${f.cron} error=${f.cron && why ? why : nothing} capitalize="none" correct=${false} autofill="none"
        @input=${(e) => { f.cron = e.value; paint(); }}/>
      ${why ? nothing : html`<row title=${words(f.cron, clocks)} icon="clock"/>`}` : nothing}
    ${at ? html`<row title="First run" detailAt=${at} detailFormat="datetime"/>` : nothing}
  </section>`;
}

// daysTpl: the days of the week, any number of them, one at least
function daysTpl(k, set) {
  const on = new Set(k.days || []);
  if (rev('picker', 4)) {
    return html`<picker label="Days" style="chips" multiple values=${[...on]} options=${DAYS.map(([value, label]) => ({ value, label }))}
      @select=${(e) => { const v = (e.values || []).map(Number); if (v.length) set({ days: v }); paint(); }}/>`;
  }
  return DAYS.map(([d, label]) => html`<toggle label=${label} value=${on.has(d)} @change=${(e) => { if (e.value) on.add(d); else if (on.size > 1) on.delete(d); set({ days: [...on] }); paint(); }}/>`);
}

/** scheduleSheet(p): the schedule or watcher being made or edited. */
export function scheduleSheet(p) {
  const f = p.form;
  if (!f.pick) { // just opened: the picks of its line; what it was, to tell a change by
    f.pick = pickOf(f.cron);
    if (!f.id) f.cron = lineOf(f.pick, p.clocks()) || f.cron; // a new one's time is the person's
    f.was = said(f);
  }
  const set = (k) => (e) => { f[k] = e.value; paint(); };
  const dirty = said(f) !== f.was;
  const what = f.watcher ? 'watcher' : 'schedule';
  return formSheet({ title: f.id ? `Edit ${what}` : `New ${what}`, saveLabel: f.id ? 'Save' : 'Create', dirty, ready: dirty && !!f.goal.trim() && !check(f.cron), save: () => p.save(), close: () => p.closeForm() }, html`
    ${p.err ? html`<section><notice tone="danger" text=${p.err}/></section>` : nothing}
    <section title=${f.watcher ? 'What to watch' : 'What to do'}>
      <field kind="multiline" minLines=${3} maxLines=${12} focus=${f.id ? nothing : 'new'} placeholder=${f.watcher ? 'The price of ACME' : 'Summarise what changed overnight'} value=${f.goal} @input=${set('goal')}/>
    </section>
    ${whenTpl(p, f)}
    <section>
      <field label="Name" inline placeholder="From its words" value=${f.name} @input=${set('name')}/>
      ${f.watcher ? nothing : menuPick('Conversation', f.mode, modesOf(f.mode), (v) => { f.mode = v; })}
      ${f.id ? html`<row title="Class" detail=${ofAutomation(p.classes(), f).name}/>` : classPicker('Class', choices(p.classes(), f.class), f.class, (v) => { f.class = v; paint(); })}
      ${menuPick('Seen by', f.visibility === 'team' ? 'team' : 'private', VISIBLE, (v) => { f.visibility = v; })}
    </section>`);
}
