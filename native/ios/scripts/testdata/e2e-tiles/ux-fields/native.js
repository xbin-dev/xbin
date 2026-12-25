// Fields and writing (D419) for the UI tests: a reply in a sheet and on a
// pushed screen, recipients, the picked kinds, a page that grows. What the
// tile heard is on every screen, newest first, so the test reads it.
import { html, render, nothing } from '/vendor/xb-native.js';

let heard = [];
const hear = (words) => { heard = [words, ...heard].slice(0, 9); paint(); };
const Heard = () => html`<text style="caption" tone="muted">${`Heard: ${heard.join(' | ') || 'nothing'}`}</text>`;

let sheet = false, page = '', opened = 0, body = '', snippet = null, snippets = 0;
let to = [], query = '';
const v = { city: '', code: '', day: '', when: '', short: '', colour: '#1f3dff', long: '' };
const PEOPLE = [{ value: 'grace@navy.example', label: 'Grace Hopper', detail: 'grace@navy.example', avatar: { name: 'Grace Hopper' } },
  { value: 'greta@example.org', label: 'Greta', detail: 'greta@example.org' }];

const reply = () => { opened++; body = '\n\n> The engine might act upon other things.'; };
const Body = () => html`
  <field kind="multiline" plain maxLines="0" minLines="4" format="markdown" correct=${false} capitalize="none" focus=${`reply-${opened}`} caret="start" value=${body} insert=${snippet}
    @input=${(e) => { body = e.value; paint(); }} @focus=${(e) => hear(`focus ${e.value}`)}>
    <toolbar><button icon="doc" label="Template" @tap=${() => { snippet = { id: `s${++snippets}`, text: 'Kind regards' }; hear('template'); }}/></toolbar>
  </field>`;
const To = () => html`
  <tokenfield label="To" kind="email" contacts="email" value=${to} query=${query} suggestions=${query.length > 1 ? PEOPLE.filter((p) => p.label.toLowerCase().startsWith(query.toLowerCase())) : []}
    @input=${(e) => { query = e.value; paint(); }}
    @add=${(e) => { const a = e.value || e.text; to = [...to, { id: a, text: e.value ? e.text : e.name || e.text, detail: a, ...(a.includes('@') ? {} : { tone: 'danger' }) }]; hear(`add ${a}${e.name ? ` (${e.name})` : ''}`); }}
    @remove=${(e) => { to = to.filter((t) => t.id !== e.id); hear(`remove ${e.id}`); }} @tap=${(e) => hear(`tap ${e.id}`)}/>`;

const input = (k) => (e) => { v[k] = e.value; hear(`${k} ${e.value}`); };
const Kinds = () => html`
  <screen title="Kinds" style="form">
    <section>${Heard()}</section>
    <section>
      <field label="City" value=${v.city} clear suggestions=${v.city.length > 1 ? [{ value: 'Lodz', label: 'Łódź', detail: 'Poland' }, { value: 'London' }] : []}
        @input=${(e) => { v.city = e.value; paint(); }} @suggestion=${(e) => hear(`suggestion ${e.value}`)} @change=${(e) => hear(`change ${e.value}`)}/>
      <field label="Short" max="5" value=${v.short} @input=${input('short')}/>
      <field label="When" kind="datetime" placeholder="Not set" value=${v.when} @change=${input('when')}/>
      <field label="Colour" kind="color" value=${v.colour} @change=${input('colour')}/>
      <field label="Code" kind="code" value=${v.code} @input=${input('code')}/>
    </section>
    <section><field label="Day" kind="date" calendar value=${v.day} from="2027-03-04" to="2027-03-20" @change=${input('day')}/></section>
  </screen>`;
const Long = () => html`
  <screen title="Long">
    ${Heard()}
    <field label="Notes" kind="multiline" plain maxLines="0" minLines="6" correct=${false} focus="long" value=${v.long} @input=${(e) => { v.long = e.value; paint(); }}/>
    <text>The end of the page</text>
  </screen>`;
const PAGES = { reply: () => html`<screen title="Reply">${To()}<divider/>${Heard()}<divider/>${Body()}</screen>`,
  to: () => html`<screen title="Recipients">${To()}<divider/>${Heard()}<field label="Other" value=""/></screen>`, kinds: Kinds, long: Long };

const paint = () => render(html`
  <nav @pop=${() => { page = ''; paint(); }}>
    <screen title="Fields" style="list">
      <section>
        <button label="Reply in a sheet" @tap=${() => { sheet = true; reply(); paint(); }}/>
        <button label="Reply on a screen" @tap=${() => { page = 'reply'; reply(); paint(); }}/>
        <button label="Recipients" @tap=${() => { page = 'to'; paint(); }}/>
        <button label="Kinds" @tap=${() => { page = 'kinds'; paint(); }}/>
        <button label="Long" @tap=${() => { page = 'long'; paint(); }}/>
      </section>
      <section title="Heard">${Heard()}</section>
    </screen>
    ${page ? PAGES[page]() : nothing}
  </nav>
  <sheet open=${sheet} @dismiss=${() => { sheet = false; paint(); }}>
    <screen title="Reply">
      <toolbar place="leading"><button label="Close" @tap=${() => { sheet = false; paint(); }}/></toolbar>
      ${To()}<divider/>${Heard()}<divider/>${Body()}
    </screen>
  </sheet>`);
paint();
