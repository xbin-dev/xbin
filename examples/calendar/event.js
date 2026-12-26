// examples/calendar/event.js — one event, and the form that makes or changes one.
import { html, nothing, native } from '/vendor/xb-native.js';
import { selfApi, jbody } from '/vendor/bx-kit.js';
import { isoDay, isoTime, dayTitle, dayOf, endOf, lasts, presets, draftOf, bodyOf } from './model.js';

let draft = null, first = '', starts = [], busy = false, failed = '', n = 0;
let paint = () => {};
const undoable = native.supports('toast');
const said = (o) => { if (undoable) native.toast(o).catch(() => {}); };

// write({day} | {at} | {event}): the form, for a new event on a day or at a time, or for one there is
export function write({ day, at, event }) {
  const start = at ? { at } : { day };
  draft = event ? draftOf(event, Date.now()) : { ...draftOf(start, Date.now()), id: null };
  if (!event && day === isoDay(new Date())) draft.start = presets(day, Date.now())[0].value; // today: what comes next, not this morning
  starts = presets(draft.start.slice(0, 10), Date.now());  // (as it opened: they stay put under the finger)
  first = JSON.stringify(draft); failed = ''; n++;
  paint();
}
const edit = (o) => { Object.assign(draft, o); paint(); };
const close = () => { draft = null; paint(); };

async function save() {
  busy = true; paint();
  try {
    await selfApi(draft.id ? `/events/${draft.id}` : '/events', jbody(bodyOf(draft), draft.id ? 'PUT' : 'POST'));
    native.haptic('success');
    draft = null;
  } catch (e) { failed = String(e.message ?? e); }
  busy = false;
  paint();                                                    // (the list comes with the backend's `changed`)
}
async function leave() {
  if (await native.choose({ title: 'This event is not saved', options: [{ id: 'drop', label: 'Discard changes', role: 'destructive' }], cancel: 'Keep editing' })) close();
}
// remove: at once, with a way back
export async function remove(e) {
  try { await selfApi(`/events/${e.id}`, { method: 'DELETE' }); } catch (x) { said({ text: String(x.message ?? x), tone: 'danger' }); return; }
  said({ text: 'Event deleted', undo: () => selfApi('/events', jbody(e.at ? e : { ...e, at: undefined }, 'POST')) });
}
// toPhone: the system's own sheet for a new entry, filled in; the person adds it or doesn't
export const toPhone = (e) => native.addEvent({ title: e.title, location: e.place, notes: e.notes,
  ...(e.at ? { start: e.at, end: endOf(e) ?? e.at + 36e5 } : { start: e.day, allDay: true }) }).catch(() => {});

export function eventScreen(e) {
  if (!e) return html`<screen title=""><empty icon="calendar" title="No event open"/></screen>`;
  return html`
    <screen title=${e.title} style="form" large=${false}>
      <toolbar><button @tap=${() => write({ event: e })}>Edit</button></toolbar>
      <toolbar place="bottom">
        <button icon="trash" role="destructive" @tap=${() => remove(e)}>Delete</button>
        <button icon="calendar-plus" style="filled" @tap=${() => toPhone(e)}>Add to this phone's calendar</button>
      </toolbar>
      <section>
        <stack gap="xs">
          <text style="title2">${e.title}</text>
          <text>${dayTitle(dayOf(e))}</text>
          ${e.at ? html`<stack axis="h" gap="xs" wrap><time at=${e.at} format="time"/>${e.minutes ? html`<text>to</text><time at=${endOf(e)} format="time"/>` : nothing}</stack>
            <time at=${e.at} tone="muted"/>` : html`<text tone="muted">All day</text>`}
        </stack>
        ${e.place ? html`<row icon="location" title=${e.place}/>` : nothing}
        ${e.notes ? html`<stack><text links selectable>${e.notes}</text></stack>` : nothing}
      </section>
    </screen>`;
}

const LENGTHS = [15, 30, 45, 60, 90, 120];
export function eventForm(repaint) {
  paint = repaint;
  if (!draft) return html`<sheet open=${false}/>`;
  const d = draft;
  return html`
    <sheet open title=${d.id ? 'Event' : 'New event'} detents="large" ?hold=${JSON.stringify(d) !== first} @attempt=${leave} @dismiss=${close}>
      <toolbar><button role="primary" ?busy=${busy} ?disabled=${!d.title.trim() || JSON.stringify(d) === first} @tap=${save}>${d.id ? 'Save' : 'Add'}</button></toolbar>
      ${failed ? html`<notice tone="danger" text=${failed}/>` : nothing}
      <section>
        <field label="Title" placeholder="What" value=${d.title} capitalize="sentences" submit="done" focus=${d.id ? nothing : `new-${n}`} @input=${(e) => edit({ title: e.value })}/>
      </section>
      <section>
        ${d.id || d.allDay ? nothing : html`<picker style="chips" value=${starts.find((p) => p.value === d.start)?.value ?? ''} options=${starts} @change=${(e) => edit({ start: e.value })}/>`}
        <toggle label="All day" value=${d.allDay} @change=${(e) => edit({ allDay: e.value })}/>
        <field label=${d.allDay ? 'Day' : 'Starts'} kind=${d.allDay ? 'date' : 'datetime'} value=${d.allDay ? d.start.slice(0, 10) : d.start}
          @change=${(e) => edit({ start: d.allDay ? `${e.value}T${d.start.slice(11)}` : e.value })}/>
        ${d.allDay ? nothing : html`<picker label="Lasts" value=${d.minutes} options=${[...new Set([...LENGTHS, d.minutes])].sort((a, b) => a - b).map((m) => ({ value: m, label: lasts(m) }))} @change=${(e) => edit({ minutes: e.value })}/>`}
      </section>
      <section>
        <field label="Place" value=${d.place} autofill="address" @input=${(e) => edit({ place: e.value })}/>
        <field label="Notes" kind="multiline" value=${d.notes} maxLines="0" @input=${(e) => edit({ notes: e.value })}/>
      </section>
    </sheet>`;
}
