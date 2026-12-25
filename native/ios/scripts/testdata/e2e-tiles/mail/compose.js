// A letter to write: people as tokens, a subject, a body that grows, files;
// a swipe down asks before it throws words away.
import { html, nothing, native } from '/vendor/xb-native.js';
import { PEOPLE } from './data.js';
import { s, set, hear, paint, token } from './state.js';

const edit = (o) => { Object.assign(s.compose, o); paint(); };
const looksRight = (x) => /^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(x);
const suggest = (q, have) => (!q ? [] : PEOPLE.filter((p) => !have.some((t) => t.id === p.email) && `${p.name} ${p.email}`.toLowerCase().includes(q.toLowerCase()))
  .map((p) => ({ value: p.email, label: p.name, detail: p.email, avatar: { name: p.name } })));

function people(c, key, label, focus) {
  const q = c[`${key}Q`] ?? '';
  const add = (e) => {
    const email = (e.value || e.text).trim();
    const t = looksRight(email) ? { ...token(email), ...(e.name ? { text: e.name } : {}) } : { id: email, text: email, tone: 'danger' };
    edit({ [key]: [...c[key].filter((x) => x.id !== t.id), t], [`${key}Q`]: '' });
  };
  return html`<tokenfield label=${label} kind="email" value=${c[key]} query=${q} contacts="email" focus=${focus ? `n${c.n}` : nothing}
    suggestions=${suggest(q, c[key])} @input=${(e) => edit({ [`${key}Q`]: e.value })} @add=${add} @remove=${(e) => edit({ [key]: c[key].filter((x) => x.id !== e.id) })}/>`;
}
const dirty = (c) => c.body !== c.first.body || c.subject !== c.first.subject || c.files.length > 0 || c.to.length !== c.first.to.length;

async function leave() {
  const c = s.compose;
  if (!dirty(c)) return set({ compose: null });
  const a = await native.choose({ title: 'This letter is not sent', options: [{ id: 'keep', label: 'Save draft', icon: 'save' }, { id: 'bin', label: 'Delete draft', role: 'destructive', icon: 'trash' }], cancel: 'Keep writing' });
  if (!a) return undefined;
  set({ compose: null });
  return hear(a === 'keep' ? 'draft saved' : 'draft deleted');
}
function send(when = '') {
  const c = s.compose;
  set({ compose: null });
  native.haptic('success');
  native.toast({ text: when ? `Goes out ${when}` : 'Sent', icon: 'send', seconds: 10, undo: () => { s.compose = c; hear('sending undone'); } }).catch(() => {});
}

export function compose() {
  const c = s.compose;
  if (!c) return html`<sheet open=${false} title="New message"/>`;
  const reply = c.kind === 'reply' || c.kind === 'all';
  const ready = c.to.length > 0 && c.to.every((t) => t.tone !== 'danger');
  return html`
    <sheet open title=${c.subject || 'New message'} detents="large" ?hold=${dirty(c)} @attempt=${leave} @dismiss=${() => set({ compose: null })}>
      <toolbar>
        <button role="plain" @tap=${leave}>Cancel</button>
        <button icon="paperclip" attach=${{ path: 'draft/files?name={name}', from: ['photos', 'camera', 'files', 'scan'] }}
          @uploaded=${(e) => edit({ files: [...c.files, { id: `u${c.files.length}`, name: e.name, src: e.response?.src, error: e.response?.error }] })}>Attach</button>
        <menu label="Send" icon="send" role="primary" style="filled" ?disabled=${!ready} @tap=${() => send()}>
          <button icon="clock" @tap=${() => send('tomorrow at 8:00')}>Tomorrow morning</button>
          <button icon="calendar" @tap=${() => send('on Monday at 8:00')}>Monday morning</button>
        </menu>
      </toolbar>
      <section>
        ${people(c, 'to', 'To', !reply)}
        ${c.more ? people(c, 'cc', 'Cc', false) : html`<button role="plain" @tap=${() => edit({ more: true })}>Cc and Bcc</button>`}
        <field label="Subject" inline align="start" value=${c.subject} capitalize="sentences" submit="next" @input=${(e) => edit({ subject: e.value })}/>
      </section>
      <section>
        <field kind="multiline" plain format="markdown" minLines="8" maxLines="0" value=${c.body} placeholder="Write…"
          focus=${reply ? `n${c.n}` : nothing} caret="start" @input=${(e) => edit({ body: e.value })}>
          <toolbar><button icon="sparkles" @tap=${() => set({ open: 'agent', compose: null })}>Ask the assistant</button></toolbar>
        </field>
      </section>
      ${c.files.length ? html`<section title="Files"><files style="chips" files=${c.files} @remove=${(e) => edit({ files: c.files.filter((f) => f.id !== e.id) })}/></section>` : nothing}
    </sheet>`;
}
