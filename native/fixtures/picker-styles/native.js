// picker-styles — a mail rule's form (D419): a folder picked from many in a
// sheet (sections, icons, a line under one, tones), labels — several at once
// — in a sheet and as chips, an inline choice with a line under each, days
// of the week ticked inline, and the hour on a drum.
import { html, render } from '/vendor/xb-native.js';

const FOLDERS = [
  { value: 'inbox', label: 'Inbox', icon: 'inbox', section: 'Mailboxes' },
  { value: 'archive', label: 'Archive', icon: 'archive', section: 'Mailboxes' },
  { value: 'junk', label: 'Junk', icon: 'spam', tone: 'danger', section: 'Mailboxes', detail: 'Deleted after 30 days' },
  ...['Bills', 'Contracts', 'Family', 'House', 'Insurance', 'Invoices', 'School', 'Travel', 'Work'].map((x) => ({ value: x.toLowerCase(), label: x, icon: 'folder', section: 'Folders' })),
  { value: 'lists', label: 'Newsletters', icon: 'folder', section: 'Folders', detail: 'Read on weekends' },
];
const LABELS = [
  { value: 'urgent', label: 'Urgent', tone: 'danger', icon: 'flag' },
  { value: 'later', label: 'Later', icon: 'clock' },
  { value: 'money', label: 'Money', tone: 'ok', icon: 'tag' },
  { value: 'waiting', label: 'Waiting for an answer', tone: 'warn', icon: 'waiting' },
  { value: 'private', label: 'Private', tone: 'accent', icon: 'lock' },
];
const DAYS = ['Monday', 'Tuesday', 'Wednesday'].map((d, i) => ({ value: i + 1, label: d }));
let rule = { folder: 'invoices', labels: ['money'], show: ['later'], notify: 'quiet', days: [1], hour: 9 };
const set = (k) => (e) => { rule = { ...rule, [k]: e.values ?? e.value }; paint(); };

const paint = () => render(html`
  <screen title="New rule" style="form">
    <section title="Move to">
      <picker label="Folder" style="sheet" value=${rule.folder} .options=${FOLDERS} @change=${set('folder')}/>
      <picker label="Labels" style="sheet" multiple .values=${rule.labels} .options=${LABELS} @select=${set('labels')}/>
    </section>
    <section title="Also show under">
      <picker style="chips" multiple .values=${rule.show} .options=${LABELS} @select=${set('show')}/>
    </section>
    <section title="Notifications">
      <picker style="inline" value=${rule.notify} .options=${[
        { value: 'all', label: 'All', detail: 'Sound and banner' },
        { value: 'quiet', label: 'Quiet', detail: 'In the list only' },
        { value: 'off', label: 'None' }]} @change=${set('notify')}/>
    </section>
    <section title="On">
      <picker style="inline" multiple .values=${rule.days} .options=${DAYS} @select=${set('days')}/>
    </section>
    <section>
      <picker label="At" style="wheel" value=${rule.hour} .options=${Array.from({ length: 24 }, (_, h) => ({ value: h, label: `${String(h).padStart(2, '0')}:00` }))} @change=${set('hour')}/>
    </section>
  </screen>`);
paint();
