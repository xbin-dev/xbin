// native/auto-triggers.js — an event trigger on the Automations screens
// (D87): what starts it and whether that reaches it, what it still needs from
// outside with the very line to copy, its events and what became of each; its
// form in a sheet (the class and data-class firewall holds the button of a
// clash); and what was sent that no trigger took, with a way to make one. The
// state and the actions are model/auto-triggers.js — the web's
// auto-triggers.js draws the same.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { st, self, startForm, closeForm, firewall, save, wiring, status, REASONS } from '../model/auto-triggers.js';
import { whenWords, nameOf } from '../model/auto-list.js';
import { choices, ofAutomation } from '../model/classes.js';
import { classPicker } from './classes.js';
import { glance, factsTpl, seenBy, listTpl, WHERE } from './auto-parts.js';
import { formSheet, menuPick, VISIBLE } from './auto-form.js';
import { rev } from './caps.js';

// The page's `custom` while the trigger form is open (the web puts its form
// template there; here it says which sheet is).
export const TRIGGER_FORM = () => null;
export const startTrigger = (p, it, preset = {}) => { was = ''; startForm(p, it, preset, TRIGGER_FORM); };

// unmatchedTpl: what was sent and no trigger took: a tap makes one of it.
export function unmatchedTpl(p) {
  if (!st.unmatched.length) return nothing;
  const make = (u) => startTrigger(p, null, { name: u.name, source: 'push', sourceRef: u.from, match: u.name });
  return html`<section title="Nothing took these">${repeat(st.unmatched, (u) => `${u.from}:${u.name}`, (u) => html`
    <row title=${u.name || 'An event'} titleLines=${1} subtitle=${`From ${nameOf(u.from)}${u.count > 1 ? `, ${u.count} times` : ''}`} icon="inbox" detailAt=${u.at ? u.at * 1000 : nothing} detailPlace="title" @tap=${() => make(u)}>
      <actions menu="press"><button icon="plus" tone="accent" @tap=${() => make(u)}>Create a trigger</button></actions>
    </row>`)}</section>`;
}

// conn: whether what starts it reaches it
function conn(it) {
  const s = status(it);
  if (s === 'grant') return { label: 'Connection', word: 'No access', tone: 'warn' };
  if (s === 'error') return { label: 'Connection', word: 'Failed', tone: 'danger' };
  const heard = !!it.lastRunAt;
  if ((it.config || {}).source === 'bus' || heard) return { label: 'Connection', word: 'Connected', tone: 'ok' };
  return { label: 'Connection', word: 'Nothing yet', tone: 'muted' };
}

export function triggerTpl(p, it) {
  const c = it.config;
  const last = { label: 'Last event', at: (it.lastRunAt || 0) * 1000, none: 'None yet' };
  if (!c) return html`${glance([last, it.enabled ? conn(it) : { label: 'Connection', none: 'Paused' }])}${factsTpl([{ label: 'When', value: whenWords(it) }, seenBy(it)])}`; // a manager's view of another's
  const w = wiring(it);
  const cls = ofAutomation(p.classes(), c);
  return html`
    ${glance([last, it.enabled ? conn(it) : { label: 'Connection', none: 'Paused' }])}
    ${status(it) === 'error' ? html`<section><notice tone="danger" title="The bus can't be read" text=${String(it.lastStatus).replace(/^error:?\s*/, '')}/></section>` : nothing}
    ${w === 'grant' ? lineTpl('Allow it to read the bus', 'In the uses of this agent’s xbin.json, then approve it', `{ "target": "${c.sourceRef}", "role": "reader" }`)
      : w === 'push' && !it.lastRunAt ? lineTpl(`Connect ${nameOf(c.sourceRef)}`, nothing, `bx bind ${c.sourceRef} agents=${self()}`) : nothing}
    ${c.goal ? html`<section title="Does"><text selectable>${c.goal}</text></section>` : nothing}
    ${factsTpl([{ label: 'When', value: whenWords(it) }, { label: 'From', value: c.sourceRef, mono: true },
      { label: 'Takes', value: c.dataClass === 'public' ? 'Public data' : 'Private data' },
      { label: 'At most', value: `${c.maxPerHour} an hour` },
      { label: 'In', value: WHERE[c.mode] || WHERE.isolated }, { label: 'Class', value: cls.name, ...(cls.mixed ? { tone: 'warn' } : {}) },
      c.deliver ? { label: 'Announces to', value: chatOf(c.deliver) } : null, seenBy(it)])}
    ${c.mode === 'conversation' && c.targetRun ? html`<section><row title="Its conversation" icon="chat" nav @tap=${() => ctx.app.select(c.targetRun)}/></section>` : nothing}`;
}

const chatOf = (key) => (st.sessions.find((s) => s.key === key) || {}).label || key;

// lineTpl: what has to be done outside the agent, as the line to copy or send to who may
const lineTpl = (title, footer, text) => html`<section title=${title} footer=${footer}><code text=${text} copy wrap/>
  <button icon="share" action=${{ share: { text } }}>Share this line</button></section>`;

/** eventsTpl(): what came, and what became of each. */
export function eventsTpl(it) {
  return listTpl(`events:${it.id}`, 'Events', st.events, (e, i) => e.eventId || String(i), (e) => {
    const ran = !!(e.accepted && e.runId);
    const why = REASONS[e.reason] || e.reason || '';
    return html`<row title=${e.topic || 'An event'} titleLines=${1} subtitle=${e.accepted ? (ran ? 'Ran' : 'Taken') : why ? `Not run: ${why}` : 'Seen'} icon=${e.accepted ? 'check' : 'xmark'} tone=${e.accepted ? 'ok' : 'muted'}
      detailAt=${e.at * 1000} detailPlace="title" nav=${ran} @tap=${ran ? () => ctx.app.select(e.runId) : nothing}/>`;
  });
}

// --- its form --------------------------------------------------------------------------------------

let was = ''; // the form as it was opened, to tell a change by
const said = (f) => JSON.stringify([f.name, f.source, f.sourceRef, f.match, f.goal, f.mode, f.class, f.dataClass, f.deliver, String(f.maxPerHour), f.visibility]);
const RATES = [5, 10, 30, 60, 120];

export function triggerSheet(p) {
  const f = st.form;
  if (!f) return nothing;
  if (!was) was = said(f);
  const set = (k) => (e) => { f[k] = e.value; ctx.paint(); };
  const pick = (k) => (v) => { f[k] = v; };
  const { clash, why } = firewall(f, p.classes());
  const bus = f.source === 'bus';
  const sessions = [{ value: '', label: 'Nobody' }, ...st.sessions.map((s) => ({ value: s.key, label: s.label })),
    ...(f.deliver && !st.sessions.some((s) => s.key === f.deliver) ? [{ value: f.deliver, label: f.deliver }] : [])];
  const modes = ['isolated', 'persistent', ...(f.mode === 'conversation' ? ['conversation'] : [])].map((value) => ({ value, label: WHERE[value] }));
  const rate = Number(f.maxPerHour) || 30;
  const dirty = said(f) !== was || (!f.id && !!f.goal.trim());
  return formSheet({ title: f.id ? 'Edit trigger' : 'New trigger', saveLabel: f.id ? 'Save' : 'Create', dirty, ready: dirty && !clash && !!f.goal.trim() && !!f.sourceRef.trim() && !!f.name.trim(),
    save: () => save(p), close: () => closeForm(p) }, html`
    ${p.err ? html`<section><notice tone="danger" text=${p.err}/></section>` : nothing}
    ${clash ? html`<section><notice tone="danger" title="These don’t go together" text=${why}/></section>` : nothing}
    <section title="When">
      ${rev('picker', 4) ? html`<picker label="Starts on" style="segmented" value=${f.source} options=${[{ value: 'push', label: 'A tile sends' }, { value: 'bus', label: 'A bus event' }]} @change=${set('source')}/>`
        : menuPick('Starts on', f.source, [{ value: 'push', label: 'A tile sends' }, { value: 'bus', label: 'A bus event' }], pick('source'))}
      <field label=${bus ? 'Bus' : 'Tile'} inline placeholder=${bus ? 'res:apps/calendar/bus' : 'apps/webhooks'} value=${f.sourceRef} capitalize="none" correct=${false} @input=${set('sourceRef')}/>
      <field label="Topic starts with" inline placeholder="Any" value=${f.match} capitalize="none" correct=${false} @input=${set('match')}/>
      <field label="Name" inline placeholder="Deploys" value=${f.name} max=${80} @input=${set('name')}/>
    </section>
    <section title="What to do" tip=${{ text: '{{topic}} and {{text}} are the event\'s. Its data comes after, marked as data.' }}>
      <field kind="multiline" minLines=${3} maxLines=${12} focus=${f.id ? nothing : 'new'} placeholder="Check the {{topic}} deploy and say what changed" value=${f.goal} @input=${set('goal')}/>
    </section>
    <section>
      ${bus ? html`<row title="Takes" detail="Private data"/>` : menuPick('Takes', f.dataClass, [{ value: 'private', label: 'Private data' }, { value: 'public', label: 'Public data' }], pick('dataClass'),
        { tip: { text: 'Whether an event may hold what is internal. A webhook from outside is public.', doc: '/docs/agent-automations.md#triggers' } })}
      ${classPicker('Class', choices(p.classes(), f.class), f.class, (v) => { f.class = v; ctx.paint(); })}
      ${menuPick('Announces to', f.deliver, sessions, pick('deliver'))}
    </section>
    <section>
      ${menuPick('Runs in', f.mode, modes, pick('mode'))}
      ${menuPick('At most, an hour', rate, [...new Set([...RATES, rate])].sort((a, b) => a - b).map((n) => ({ value: n, label: String(n) })), (v) => { f.maxPerHour = Number(v); })}
      ${menuPick('Seen by', f.visibility, VISIBLE, pick('visibility'))}
    </section>`);
}

export { closeForm };
