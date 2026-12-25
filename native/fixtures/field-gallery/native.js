// field-gallery — `field` rev 3 besides a letter: a sign-up whose keyboard
// knows what it fills in, a one-time code, limits, a day and a time with
// bounds, the month in place, a colour.
import { html, render } from '/vendor/xb-native.js';

const v = { name: 'ada lovelace', email: '', tel: '+48 601 202 303', code: '4821', org: '', user: 'ada', pass: '', next: '', street: '', site: '', city: 'Lo', plate: 'WX 12345',
  bio: 'I write notes on engines, and what they might do besides counting. Poetical science, mostly.', note: 'Gate code 12, ring twice.',
  when: '2026-12-29T14:30', day: '2027-01-08', until: '', at: '09:30', colour: '#1f3dff' };
let heard = '';
const set = (k) => (e) => { v[k] = e.value; paint(); };
const CITIES = [
  { value: 'London', detail: 'United Kingdom', icon: 'location' },
  { value: 'Los Angeles', label: 'Los Angeles', detail: 'United States', avatar: { name: 'Los Angeles', tone: 'warn', src: 'cities/la.jpg' } },
  { value: 'Lodz', label: 'Łódź', detail: 'Poland', avatar: { name: 'Łódź', tone: 'ok' } },
  { value: 'Louvain', avatar: { name: 'Louvain', tone: 'accent' } }, { value: 'Lourdes', avatar: { name: 'Lourdes', tone: 'muted' } }, { value: 'Lobos', avatar: { name: 'Lobos', tone: 'danger' } }];

const paint = () => render(html`
  <screen title="Details" style="form">
    <section title="A visit">
      <field label="Starts" kind="datetime" value=${v.when} from="2026-12-28T09:00" to="2027-01-31T18:00" @change=${set('when')}/>
      <field label="Ends" kind="datetime" value=${v.until} placeholder="Not set" @change=${set('until')}/>
      <field label="Reminder" kind="time" value=${v.at} from="08:00" to="20:00" @change=${set('at')}/>
      <field label="Colour" kind="color" value=${v.colour} @input=${set('colour')} @change=${set('colour')}/>
      <field label="Day" kind="date" calendar value=${v.day} from="2027-01-04" to="2027-01-29" @change=${set('day')}/>
    </section>
    <section title="You">
      <field label="Name" inline align="start" capitalize="words" autofill="name" correct=${false} clear value=${v.name} @input=${set('name')}/>
      <field label="Number plate" inline align="end" capitalize="characters" autofill="none" value=${v.plate} @input=${set('plate')}/>
      <field label="City" value=${v.city} focus="city" caret="all" correct suggestions=${CITIES} hint=${heard}
        @input=${set('city')} @focus=${(e) => { heard = e.value ? '' : 'Left'; paint(); }} @suggestion=${(e) => { heard = `Chose ${e.value}`; paint(); }}/>
      <field label="Phone" kind="tel" autofill="tel" value=${v.tel} @input=${set('tel')}/>
      <field label="Email" kind="email" autofill="email" value=${v.email} placeholder="ada@analytical.example" @input=${set('email')}/>
      <field label="Address" autofill="address" capitalize="sentences" value=${v.street} @input=${set('street')}/>
      <field label="Organisation" autofill="organization" value=${v.org} @input=${set('org')}/>
      <field label="Website" kind="url" autofill="url" capitalize="none" value=${v.site} @input=${set('site')}/>
    </section>
    <section title="Signing in">
      <field label="User" autofill="username" value=${v.user} @input=${set('user')}/>
      <field label="Password" kind="secure" autofill="password" value=${v.pass} @input=${set('pass')}/>
      <field label="New password" kind="secure" autofill="new-password" value=${v.next} @input=${set('next')}/>
      <field label="Code" kind="code" autofill="one-time-code" max="6" value=${v.code} @input=${set('code')}/>
    </section>
    <section title="In words">
      <field label="About you" kind="multiline" minLines="2" maxLines="5" max="100" clear hint="Shown beside your name" value=${v.bio} @input=${set('bio')}/>
      <field label="For the driver" kind="multiline" format="plain" caret="end" max="25" value=${v.note} @input=${set('note')}/>
    </section>
  </screen>`);

paint();
