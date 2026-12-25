// mail-compose — a reply, written the way a phone's mail app writes one: whom
// it goes to as tokens, the subject right after its label, and a page to
// write on that grows with the text. It opens with the caret above the quoted
// letter and the keyboard up (`focus`, `caret="start"`); over the keyboard
// stand the tile's own buttons and the markdown marks. The draft is kept as
// one types. An app without tokens gets addresses in a line, with commas.
import { html, render, nothing, repeat } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let letter = null;
let to = [], cc = [], subject = '', body = '';
let typed = { to: '', cc: '' };
let showCc = false;
let snippet = null, snippets = 0;
const TOKENS = xbin.native.supports('tokenfield');
const KEYS = xbin.native.supports('field', 3); // (its own buttons over the keyboard)
const PEOPLE = { 'ada@analytical.example': { name: 'Ada Lovelace', src: 'people/ada.jpg', tone: 'accent' }, 'grace@navy.example': { name: 'Grace Hopper', tone: 'ok' } };

const ok = (a) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(a);
const token = (address, name) => ({ id: address, text: name || PEOPLE[address]?.name || address, detail: address,
  ...(PEOPLE[address] ? { avatar: PEOPLE[address] } : {}), ...(ok(address) ? {} : { tone: 'danger' }) });

async function load() {
  letter = await selfApi('/letters/42');
  to = [token(letter.from.address, letter.from.name)];
  cc = letter.cc.map((c) => token(c.address, c.name));
  showCc = cc.length > 0;
  subject = `Re: ${letter.subject}`;
  body = `\n\n> ${letter.text.split('\n').join('\n> ')}`;
  paint();
}

const add = (list, e) => { const t = token(e.value || e.text, e.name); return list.some((x) => x.id === t.id) ? list : [...list, t]; };
const line = (label, name, list, set) => (TOKENS ? html`
  <tokenfield label=${label} kind="email" contacts="email" value=${list} query=${typed[name]}
    @input=${(e) => { typed[name] = e.value; paint(); }} @add=${(e) => { set(add(list, e)); paint(); }}
    @remove=${(e) => { set(list.filter((t) => t.id !== e.id)); paint(); }}/>` : html`
  <field label=${label} kind="email" value=${list.map((t) => t.id).join(', ')}
    @change=${(e) => { set(e.value.split(',').map((s) => s.trim()).filter(Boolean).map((a) => token(a))); paint(); }}/>`);

const paint = () => render(!letter ? nothing : html`
  <screen title="Reply">
    <toolbar place="leading"><button label="Cancel" @tap=${() => {}}/></toolbar>
    <toolbar><button label="Send" role="primary" icon="send" ?disabled=${!to.length || to.some((t) => t.tone === 'danger')} @tap=${() => {}}/></toolbar>
    ${line('To', 'to', to, (v) => { to = v; })}
    <divider/>
    ${showCc ? html`${line('Cc', 'cc', cc, (v) => { cc = v; })}<divider/>` : nothing}
    <field label="Subject" inline align="start" plain capitalize="sentences" value=${subject} @input=${(e) => { subject = e.value; paint(); }}/>
    <divider/>
    <field kind="multiline" plain maxLines="0" minLines="8" format="markdown" caret="start" focus=${letter.id} insert=${snippet} value=${body}
      @input=${(e) => { body = e.value; paint(); }}>
      ${KEYS ? html`<toolbar>
        <button icon="paperclip" label="Attach" @tap=${() => {}}/>
        <menu icon="doc" label="Templates">${repeat(letter.templates, (t) => t.id, (t) => html`
          <button label=${t.label} @tap=${() => { snippet = { id: String(++snippets), text: t.text }; paint(); }}/>`)}</menu>
      </toolbar>` : nothing}
    </field>
  </screen>`);

load();
