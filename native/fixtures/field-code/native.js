// field-code — a query on one line and a script over several: fixed-width
// type, Tab and the brackets as keys over the keyboard.
import { html, render } from '/vendor/xb-native.js';

const v = { when: 'status == "failed" && tries > 3', script: '#!/bin/sh\nfor f in *.log; do\n    gzip -9 "$f"\ndone\n', cron: '' };
const KEYS = [['Tab', '\t'], ['(', '(', ')'], ['[', '[', ']'], ['{', '{', '}'], ['"', '"', '"'], ['$', '$']];
const SPOKEN = { '(': 'Brackets', '[': 'Square brackets', '{': 'Braces', '"': 'Quotes', $: 'Dollar' };
let put, n = 0;

// the keys of one field: what one of them puts in goes to that field alone
const keys = (name) => html`<toolbar>${KEYS.map(([label, text, after]) => html`
  <button spoken=${SPOKEN[label]} @tap=${() => { put = { name, id: `k${++n}`, text, after }; paint(); }}>${label}</button>`)}</toolbar>`;
const insert = (name) => (put?.name === name ? { id: put.id, text: put.text, after: put.after } : undefined);
const set = (name) => (e) => { v[name] = e.value; paint(); };

const paint = () => render(html`
  <screen title="Rule" style="form">
    <section title="When">
      <field label="Condition" mono value=${v.when} insert=${insert('when')} @input=${set('when')}>${keys('when')}</field>
      <field label="Every" inline mono placeholder="0 3 * * *" value=${v.cron} @input=${set('cron')}/>
    </section>
    <section title="Then">
      <field label="Script" kind="multiline" mono maxLines="0" minLines="6" value=${v.script} insert=${insert('script')} @input=${set('script')}>${keys('script')}</field>
    </section>
  </screen>`);
paint();
