// native/auto.js — Automations, one of the view's four places (D424): what
// works without anyone typing, as one list — what needs its person first, then
// by when each runs next — and one automation: when, what came of the last
// run, what it does, its runs. What a row says is model/auto-list.js, a cron
// line in words model/cadence.js, what may be done to one auto-acts.js, a
// schedule's or watcher's form auto-form.js; a channel's and a trigger's own
// parts are auto-channels.js and auto-triggers.js. The state is the model's
// AutoPage (model/auto.js), which the web's automations.js draws too.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { rev } from './caps.js';
import { placesTpl } from './places.js';
import { convRow } from './conv-row.js';
import { rowView as convView } from '../model/conv-row.js';
import { KIND, groupsOf, kindsOf, rowView, runView, whenWords, failed } from '../model/auto-list.js';
import { ofAutomation } from '../model/classes.js';
import { actionsTpl, barTpl, runNow, can } from './auto-acts.js';
import { glance, lastCell, factsTpl, seenBy, WHERE } from './auto-parts.js';
import { scheduleSheet } from './auto-form.js';
import { channelTpl, afreshTpl, rulesSheet, connectSheet, openConnect } from './auto-channels.js';
import { triggerTpl, eventsTpl, unmatchedTpl, triggerSheet, startTrigger, TRIGGER_FORM } from './auto-triggers.js';

// autoScreens: the list, and the automation the model has open on it.
export function autoScreens() {
  const p = ctx.app.autos;
  const out = [{ key: 'auto', tpl: () => listTpl(p), back: () => { if (p.open) p.show(null); } }];
  const it = p.item();
  if (p.open && it) out.push({ key: `auto:${it.kind}:${it.id}`, tpl: () => itemTpl(p, it) });
  return out;
}

/** autoSheet(): the form that is open: a schedule's or watcher's, a trigger's, a channel's rules. */
export function autoSheet() {
  const p = ctx.app.autos;
  if (p.form) return scheduleSheet(p);
  if (p.custom === TRIGGER_FORM) return triggerSheet(p);
  return html`${rulesSheet(p)}${connectSheet()}`;
}

const errTpl = (p) => (p.err ? html`<notice tone="danger" text=${p.err} @dismiss=${() => { p.err = ''; ctx.paint(); }}/>` : nothing);

// --- the list -----------------------------------------------------------------------------------

let kind = ''; // the filter: one kind ('' all)
let refreshing = false;
async function refresh(p) {
  refreshing = true;
  ctx.paint();
  await p.load();
  refreshing = false;
  ctx.paint();
}

const newTpl = (p) => html`<menu icon="plus" label="New" style="filled">
  <button icon=${KIND.schedule.icon} @tap=${() => p.newSchedule(false)}>Schedule</button>
  <button icon=${KIND.watcher.icon} @tap=${() => p.newSchedule(true)}>Watcher</button>
  <button icon=${KIND.trigger.icon} @tap=${() => startTrigger(p, null)}>Trigger</button>
  <button icon=${KIND.channel.icon} @tap=${openConnect}>Channel</button>
</menu>`;

function listTpl(p) {
  const kinds = kindsOf(p.items);
  if (kind && !kinds.some((k) => k.value === kind)) kind = '';
  const groups = groupsOf(p.items, { kind });
  const missed = !kind || kind === 'trigger' ? unmatchedTpl(p) : nothing;
  const chips = kinds.length && rev('picker', 4) ? html`<picker style="chips" value=${kind || 'all'} options=${[{ value: 'all', label: 'All' }, ...kinds]}
    @change=${(e) => { kind = e.value === 'all' ? '' : String(e.value); ctx.paint(); }}/>` : nothing;
  return html`<screen title="Automations" style="list" large refreshable refreshing=${refreshing} @refresh=${() => refresh(p)}>
    <toolbar>${newTpl(p)}</toolbar>
    ${placesTpl()}
    ${errTpl(p)}
    ${chips}
    ${!p.loaded ? (p.err ? nothing : html`${[1, 2, 3, 4, 5].map(() => html`<skeleton kind="row"/>`)}`)
      : groups.length || missed !== nothing ? html`<list style="plain" density="compact">
          ${repeat(groups, (g) => g.key, (g) => html`<section title=${g.title || nothing}>${repeat(g.items, (it) => `${it.kind}:${it.id}`, (it) => rowTpl(p, it))}</section>`)}
          ${missed}
        </list>`
      : html`<empty icon="clock" title="No automations">${rev('empty', 2) ? html`<button @tap=${() => p.newSchedule(false)}>New schedule</button>` : nothing}</empty>`}
  </screen>`;
}

function rowTpl(p, it) {
  const v = rowView(it, p.clocks());
  const wide = ctx.app.autos.open && p.open.kind === it.kind && p.open.id === it.id;
  return html`<row title=${v.title} titleLines=${1} ?unread=${v.unread} live=${v.live || nothing} icon=${v.icon} tone=${v.tone === 'muted' ? 'muted' : nothing}
      detailAt=${v.at || nothing} detailPlace="title" subtitle=${v.sub} subtitleLines=${1} text=${v.text || nothing} textLines=${1}
      marks=${v.mark ? [v.mark] : nothing} ?selected=${wide} @tap=${() => p.show(it.kind, it.id)}>
    ${actionsTpl(p, it)}
  </row>`;
}

// --- one automation ------------------------------------------------------------------------------

function itemTpl(p, it) {
  const body = it.kind === 'channel' ? channelTpl(p, it) : it.kind === 'trigger' ? triggerTpl(p, it) : scheduleTpl(p, it);
  return html`<screen title=${it.name} subtitle=${it.enabled || it.access === 'claim' ? KIND[it.kind].one : `${KIND[it.kind].one}, paused`} style="list" refreshable refreshing=${refreshing} @refresh=${() => refresh(p)}>
    ${barTpl(p, it)}
    ${errTpl(p)}
    ${body}
    ${runsTpl(p, it)}
    ${it.kind === 'trigger' ? eventsTpl(it) : nothing}
  </screen>`;
}

/** failedTpl(p, it): why its last run failed, with a way to run it again. */
export function failedTpl(p, it) {
  const why = failed(it);
  if (!why || it.state) return nothing;
  return html`<section><notice tone="danger" title="The last run failed" text=${why === 'failed' ? nothing : why}>${rev('notice', 2) && can(it).run && it.kind !== 'trigger' ? html`<button @tap=${() => runNow(p, it)}>Run again</button>` : nothing}</notice></section>`;
}

function scheduleTpl(p, it) {
  const c = it.config;
  const cls = c ? ofAutomation(p.classes(), c) : null;
  const goal = c && c.goal ? c.goal : '';
  return html`
    ${glance([it.enabled ? { label: 'Next run', at: (it.next || 0) * 1000, none: 'Not known' } : { label: 'Next run', none: 'Paused' }, lastCell(it)])}
    ${failedTpl(p, it)}
    ${goal ? html`<section title=${it.kind === 'watcher' ? 'Watches' : 'Does'}><text selectable>${goal}</text></section>` : nothing}
    ${factsTpl([{ label: 'When', value: whenWords(it, p.clocks()) },
      it.kind === 'schedule' ? { label: 'In', value: WHERE[it.mode] || WHERE.isolated } : null,
      cls ? { label: 'Class', value: cls.name || cls.label, ...(cls.mixed ? { tone: 'warn' } : {}) } : null,
      seenBy(it)])}
    ${it.mode === 'conversation' && it.targetRun ? html`<section><row title="Its conversation" icon="chat" nav @tap=${() => ctx.app.select(it.targetRun)}/></section>` : nothing}`;
}

// --- its runs ---------------------------------------------------------------------------------------

// runsTpl: what it did, newest first: a run is what it came to, as they share the automation's name
function runsTpl(p, it) {
  const label = it.kind === 'channel' ? 'Conversations' : 'Runs';
  if (it.access === 'claim') return nothing;
  if (!p.runs.length) return !p.runsRead && it.runs ? html`<section title=${label}><skeleton kind="row"/><skeleton kind="row"/></section>` : nothing;
  const me = ctx.app.me;
  return html`<list style="plain" density="compact"><section title=${label}>${repeat(p.runs, (r) => String(r.id), (r) => convRow(r, {
    view: runView(convView(r, { me }), it.name), tap: () => ctx.app.select(r.id), actions: it.kind === 'channel' ? afreshTpl(p, it, r) : nothing }))}</section></list>
    ${p.next ? html`<button style="plain" @tap=${() => p.loadRuns(true)}>Earlier runs</button>` : nothing}`;
}
