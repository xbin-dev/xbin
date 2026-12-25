// One letter, and what the app does when the tile asks (D420–D422): Archive
// answers with a toast whose Undo a shake runs too, Snooze asks a choice,
// the attachments open in the system's viewer, To… picks from the person's
// contacts, Scan reads the code on a parcel, Add puts the invitation in the
// calendar; the sender's address, phone and messages are `link` actions.
// Each call is there only in an app that has it.
import { html, render, nothing, native } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let letter = null;
let archived = false;
let snooze = '';
let to = [];
let parcel = '';
let event = '';
let err = '';
const can = (x) => native.supports(x);
const paint = () => render(view());
const fail = (e) => { err = e.message; paint(); };

async function load() {
  letter = await selfApi('/letters/l-7');
  paint();
}

async function setArchived(on) {
  archived = on;
  paint();
  await selfApi('/letters/l-7', { method: 'PATCH', json: { archived: on } });
}

async function archive() {
  await setArchived(true);
  native.haptic('success');
  if (can('toast')) await native.toast({ text: 'Archived', icon: 'archive', undo: () => setArchived(false) });
}

async function later() {
  const id = await native.choose({
    title: 'Snooze until',
    options: [{ id: 'evening', label: 'This evening' }, { id: 'tomorrow', label: 'Tomorrow, 9:00' }, { id: 'spam', label: 'Report as spam', role: 'destructive' }],
  });
  if (!id) return;
  snooze = id;
  native.undo('Snooze', () => { snooze = ''; paint(); });
  paint();
}

const files = () => letter.files.map((f) => ({ src: `/api/apps/mail/letters/l-7/files/${f.id}`, name: f.name, mime: f.mime }));
const open = (i) => native.preview(files(), i).catch(fail);
const pick = () => native.contact({ kind: 'email', multiple: true }).then((l) => { to = l ?? to; paint(); }, fail);
const scan = () => native.scan().then((c) => { parcel = c ? c.text : parcel; paint(); }, fail);
const add = () => native.addEvent(letter.invite).then((how) => { event = how; paint(); }, fail);

const SNOOZED = { evening: 'This evening', tomorrow: 'Tomorrow, 9:00', spam: 'Spam' };
const view = () => (letter ? html`
  <screen title=${letter.subject} style="form">
    <toolbar>
      <button icon="archive" disabled=${archived} @tap=${archive}>Archive</button>
      ${can('choose') ? html`<button icon="clock" @tap=${() => later().catch(fail)}>Snooze</button>` : nothing}
    </toolbar>
    ${err ? html`<notice tone="danger" text=${err}/>` : nothing}
    <section title="From">
      <row title=${letter.from.name} subtitle=${letter.from.mail} icon="mail" action=${{ link: `mailto:${letter.from.mail}?subject=${encodeURIComponent(`Re: ${letter.subject}`)}` }}/>
      <row title="Call" detail=${letter.from.phone} icon="phone" action=${{ link: `tel:${letter.from.phone}` }}/>
      <row title="Message" detail=${letter.from.phone} icon="chat" action=${{ link: `sms:${letter.from.phone}` }}/>
      <row title="Archived" detail=${archived ? 'Yes' : 'No'}/>
      <row title="Snoozed" detail=${SNOOZED[snooze] ?? 'No'}/>
    </section>
    ${can('preview') ? html`<section title="Files">
      ${letter.files.map((f, i) => html`<row title=${f.name} icon="doc" nav @tap=${() => open(i)}/>`)}
    </section>` : nothing}
    <section title="Send it on">
      ${to.map((p) => html`<row title=${p.name} detail=${p.value}/>`)}
      ${can('contact') ? html`<button icon="person-plus" @tap=${pick}>To…</button>` : nothing}
      ${parcel ? html`<row title="Parcel" detail=${parcel} mono="detail"/>` : nothing}
      ${can('scan') ? html`<button icon="qr" @tap=${scan}>Scan the parcel</button>` : nothing}
    </section>
    ${can('addEvent') ? html`<section title="Invitation">
      <row title=${letter.invite.title} subtitle=${letter.invite.location} detail=${event ? 'In your calendar' : ''}/>
      <button icon="calendar" @tap=${add}>Add to calendar</button>
    </section>` : nothing}
  </screen>` : html`<screen title="Mail"><progress label="Loading"/></screen>`);

paint();
load().catch(fail);
