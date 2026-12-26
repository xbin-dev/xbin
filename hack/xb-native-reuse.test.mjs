// A template a tile hands over again gives the nodes it gave before
// (web/xb/rt-build.js Built): what is sent to the app must be, message for
// message, what a runtime that builds everything each time sends.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';
installHooks();
const { html, repeat, nothing, createRuntime } = await import(new URL('../web/xb-native.js', import.meta.url).href);

let seed = 11;
const rnd = (n) => { seed = (Math.imul(seed, 1103515245) + 12345) & 0x7fffffff; return (seed >> 8) % n; };
const pick = (xs) => xs[rnd(xs.length)];

// a tile that keeps each row's template while the row stays the same
function tile(render) {
  const kept = new WeakMap(), heard = [];
  const st = { rows: [], tab: 'a', open: true, title: 'T' };
  const row = (r) => {
    let t = kept.get(r);
    if (!t) {
      t = html`<row key=${r.key ?? nothing} title=${r.title} ?unread=${r.unread} @tap=${() => heard.push(`tap ${r.id} ${r.title}`)}>
        <actions full><button icon="archive" @tap=${() => heard.push(`archive ${r.id}`)}>Archive</button></actions>
        ${r.toggle === undefined ? nothing : html`<toggle label="On" value=${r.toggle} @change=${(e) => heard.push(`toggle ${r.id} ${e.value}`)}/>`}
        ${r.md ? html`<markdown source=${r.md}/>` : nothing}</row>`;
      kept.set(r, t);
    }
    return t;
  };
  const twice = html`<notice text="said twice"/>`;
  const paint = () => render(html`<screen title=${st.title}>
    ${st.open ? twice : nothing}
    <list>${repeat(st.rows, (r) => r.id, row)}</list>
    <tabs selected=${st.tab} @change=${() => {}}><tab key="a" title="A">${twice}${repeat(st.rows.slice(0, 3), (r) => r.id, (r) => html`<text>${r.title}</text>`)}</tab><tab key="b" title="B"><list>${repeat(st.rows.slice(0, 5), (r) => r.id, row)}</list></tab></tabs></screen>`);
  return { st, paint, heard };
}

test('ten thousand changes: the same messages as a build from nothing', () => {
  const mk = (reuse) => {
    const sent = [];
    const rt = createRuntime({ post: (m) => sent.push(m), schedule: () => {}, log: false, reuse });
    return { rt, sent, t: tile((v) => { rt.render(v); rt.flush(); }) };
  };
  const a = mk(undefined), b = mk(false);
  let id = 0;
  const change = () => {
    const k = rnd(12), at = rnd(1e6), n = ++id;
    const word = pick(['one', 'two', 'three']) + rnd(50), tog = pick([undefined, true, false]), md = pick(['', '', `**b** ${rnd(9)}`]), un = !!rnd(2), key = rnd(40) === 0 ? 'same' : undefined;
    return (st) => {
      const i = st.rows.length ? at % st.rows.length : 0;
      if (k < 3 || !st.rows.length) st.rows.splice(i, 0, { id: n, title: word, toggle: tog, md, unread: un, key });
      else if (k < 6) st.rows[i] = { ...st.rows[i], title: word, toggle: tog, md };
      else if (k === 6) st.rows.splice(i, 1);
      else if (k === 7) st.rows.push(...st.rows.splice(i, 1));
      else if (k === 8) st.tab = st.tab === 'a' ? 'b' : 'a';
      else if (k === 9) st.open = !st.open;
      else if (k === 10) st.title = word;
      if (st.rows.length > 30) st.rows.length = 20;
    };
  };
  for (let i = 0; i < 10000; i++) {
    const f = change();
    // the app reports a value now and then, before or after the tile paints; what the tile does with it differs
    const what = rnd(4), which = rnd(1e6), v = !!rnd(2);
    for (const x of [a, b]) {
      f(x.t.st);
      x.t.paint();
      if (what === 0) {
        const on = [...JSON.stringify(x.rt.tree).matchAll(/"k":"([^"]+)","t":"toggle"/g)].map((m) => m[1]);
        if (on.length) { x.rt.xbn.event(on[which % on.length], 'change', { value: v }); if (which % 3) x.t.paint(); }
      } else if (what === 1) {
        const on = [...JSON.stringify(x.rt.tree).matchAll(/"k":"([^"]+)","t":"row"/g)].map((m) => m[1]);
        if (on.length) x.rt.xbn.event(on[which % on.length], 'tap', {});
      }
    }
    assert.deepEqual(a.sent.splice(0), b.sent.splice(0), `change ${i}`);
    assert.deepEqual(a.t.heard.splice(0), b.t.heard.splice(0), `heard after ${i}`);
    if (i % 200 === 0) assert.deepEqual(a.rt.tree, b.rt.tree);
  }
  assert.ok(a.rt.reused > 20000, `${a.rt.reused} templates given again`);
});

test('four hundred kept rows: one that changed costs one', () => {
  const rows = Array.from({ length: 400 }, (_, i) => ({ id: i, title: `Row ${i}`, unread: false }));
  const work = (reuse) => {
    const rt = createRuntime({ post: () => {}, schedule: () => {}, log: false, reuse });
    const t = tile((v) => { rt.render(v); rt.flush(); });
    t.st.rows = [...rows];
    for (let i = 0; i < 4; i++) t.paint();
    const at = process.cpuUsage();
    for (let i = 0; i < 40; i++) { t.st.rows[i] = { ...t.st.rows[i], title: `Row ${i} again` }; t.paint(); }
    const u = process.cpuUsage(at);
    return (u.user + u.system) / 40000;
  };
  const [all, some] = [work(false), work(undefined)];
  console.log(`a paint of 400 rows: ${all.toFixed(1)} ms built whole, ${some.toFixed(1)} ms with what is kept`);
  assert.ok(some < all, `${some} of ${all} ms`);
});
