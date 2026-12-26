// What a person types between a tile's render() and the frame that sends it
// (web/xb/rt-runtime.js `told`): the render was made before those keys, so its
// value is not a reset of them. An editor that renders only as "changed" turns
// true lost ". " of "Draft. " on an iPad (2026-12-26).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';
installHooks();
const { html, repeat, createRuntime } = await import(new URL('../web/xb-native.js', import.meta.url).href);

function mk() {
  const msgs = [];
  const rt = createRuntime({ post: (m) => msgs.push(m), schedule: () => {}, log: false });
  return { rt, msgs, key: (k, type, p, n) => rt.xbn.event(k, type, p, n) };
}

// an editor as the agent template's: a key is kept, and drawn only when "changed" changes — draw() is a tile's frame, flush() the runtime's
function editor(rt) {
  const st = { text: '# Q', draft: null, draws: 0, as: 'screen' };
  const draw = () => {
    const now = st.draft ?? st.text, dirty = now !== st.text;
    const field = html`<field kind="multiline" value=${now} @input=${(e) => { st.draft = e.value; if ((st.draft !== st.text) !== dirty) st.draws++; }}/>`;
    const save = html`<button ?disabled=${!dirty}>Save</button>`;
    rt.render(st.as === 'screen' ? html`<screen title="report.md"><toolbar>${save}</toolbar>${field}</screen>` : html`<vstack>${save}${field}</vstack>`);
  };
  draw();
  rt.flush();
  return { st, draw };
}
const field = (rt) => rt.tree.root.c.find((c) => c.t === 'field');

test('keys between a render and its frame stay', () => {
  const { rt, msgs, key } = mk();
  const { st, draw } = editor(rt);
  const k = field(rt).k;
  key(k, 'input', { value: 'Draft# Q' });
  draw();
  key(k, 'input', { value: 'Draft.# Q' });
  key(k, 'input', { value: 'Draft. # Q' });
  const m = rt.flush();
  assert.equal(m.ops.length, 1, 'Save, and not the text of a moment ago');
  assert.deepEqual(m.ops[0][2], { disabled: false });
  assert.equal(field(rt).p.value, 'Draft. # Q');
  assert.equal(st.draft, 'Draft. # Q');
  draw();
  assert.equal(rt.flush(), null, 'the next render has nothing to put right');
  assert.equal(msgs.filter((x) => x.op === 'patch').length, 1);
});

test('…and where the whole tree is sent anew', () => {
  const { rt, key } = mk();
  const { st, draw } = editor(rt);
  const k = field(rt).k;
  key(k, 'input', { value: 'a# Q' });
  st.as = 'vstack';
  draw();
  key(k, 'input', { value: 'ab# Q' });
  const m = rt.flush();
  assert.equal(m.op, 'mount');
  assert.deepEqual([m.root.c[1].k, m.root.c[1].p.value], [k, 'ab# Q']);
});

test('a render made after the key is the tile\'s word: a reset, a refusal', () => {
  const { rt, key } = mk();
  let draft = 'x', on = false;
  const view = () => html`<field value=${draft} @input=${(e) => { draft = e.value.slice(0, 3); paint(); }}/><toggle label="On" value=${on} @change=${() => paint()}/>`;
  const paint = () => rt.render(view());
  paint(); rt.flush();
  paint(); // (one that waits)
  key('r.0', 'input', { value: 'abcd' });
  key('r.1', 'change', { value: true });
  assert.deepEqual(rt.flush().ops, [['set', 'r.0', { value: 'abc' }], ['set', 'r.1', { value: false }]]);
  key('r.0', 'input', { value: 'abce' });
  key('r.0', 'input', { value: '' });
  assert.equal(rt.flush(), null);
});

test('a value nobody listens to is the tile\'s: the render that waits puts it back', () => {
  const { rt, key } = mk();
  const paint = () => rt.render(html`<screen title="T"><sheet open=${true} title="S"/></screen>`);
  paint(); rt.flush();
  paint();
  key('r.0', 'dismiss', {});
  assert.deepEqual(rt.flush().ops, [['set', 'r.0', { open: true }]]);
});

test('a key from before our own set stays stale; the next render says what the tile has', () => {
  const { rt, key } = mk();
  let draft = 'abc';
  const paint = () => rt.render(html`<field value=${draft} @input=${(e) => { draft = e.value; }}/>`);
  paint(); rt.flush();
  draft = ''; paint(); rt.flush(); // n 2
  paint();
  key('r', 'input', { value: 'abcd' }, 1);
  assert.equal(rt.flush(), null, 'the app shows our reset');
  paint();
  assert.deepEqual(rt.flush().ops, [['set', 'r', { value: 'abcd' }]]);
});

test('in a list\'s rows: only what else changed is sent, now and by the next render', () => {
  const { rt, key } = mk();
  const st = { a: '1', b: '2', n: 0 };
  const paint = () => rt.render(html`<list>${repeat(['a', 'b'], (x) => x, (x) => html`<field label=${x} value=${st[x]} @input=${(e) => { st[x] = e.value; }}/>`)}<text>${st.n}</text></list>`);
  const at = (label) => rt.tree.root.c.find((c) => c.p?.label === label);
  paint(); rt.flush();
  for (let i = 1; i < 4; i++) {
    st.n = i; paint();
    assert.equal(key(at('b').k, 'input', { value: `2${i}` }), true);
    const m = rt.flush();
    assert.equal(m.ops.length, 1);
    assert.notEqual(m.ops[0][1], at('b').k);
    assert.equal(at('b').p.value, `2${i}`);
  }
  assert.equal(st.b, '23');
});

test('another control that comes to stand in its place has its own value', () => {
  const { rt, key } = mk();
  const st = { name: 'n', note: 'x', more: false };
  const f = (label, k) => html`<field label=${label} value=${st[k]} @input=${(e) => { st[k] = e.value; }}/>`;
  const paint = () => rt.render(st.more ? html`<screen title="T">${f('Name', 'name')}${f('Note', 'note')}</screen>` : html`<screen title="T">${f('Note', 'note')}</screen>`);
  paint(); rt.flush();
  st.more = true; paint();
  key('r.0', 'input', { value: 'xy' });
  rt.flush();
  assert.deepEqual(rt.tree.root.c.map((c) => [c.p.label, c.p.value])[0], ['Name', 'n'], 'not what was typed into Note');
  assert.equal(st.note, 'xy');
});

// The app and the tile with messages under way in both directions, as they are: thousands of typings, none loses a key and none sends the text back.
test('however the frames and the messages fall, what is typed stays', () => {
  let seed = 7;
  const rnd = () => { seed = (Math.imul(seed, 1103515245) + 12345) & 0x7fffffff; return (seed >> 8) / 0x7fffff; };
  for (let round = 0; round < 1500; round++) {
    let t = 0, id = 0, up = 0, down = 0, queued = false;
    const q = [];
    const at = (dt, f) => q.push({ t: t + dt, id: id++, f });
    const frame = (f) => at(16 - (t % 16) || 16, f);
    const app = { text: '# Q', n: 0, key: null, over: 0 };
    const rt = createRuntime({ log: false, schedule: frame, post: (m) => {
      const c = JSON.parse(JSON.stringify(m));
      down = Math.max(down, t + rnd() * 30);
      at(down - t, () => {
        app.n = c.n ?? app.n;
        if (c.op === 'mount') app.key = c.root.c.find((x) => x.t === 'field').k;
        for (const o of c.ops ?? []) if (o[1] === app.key && o[2]?.value !== undefined && o[2].value !== app.text) { app.text = o[2].value; app.over++; }
      });
    } });
    const st = { text: '# Q', draft: null };
    const paint = () => { if (!queued) { queued = true; frame(() => { queued = false; draw(); }); } };
    const draw = () => {
      const now = st.draft ?? st.text, dirty = now !== st.text;
      rt.render(html`<screen title="r"><toolbar><button ?disabled=${!dirty}>Save</button></toolbar><field value=${now} @input=${(e) => { st.draft = e.value; if ((st.draft !== st.text) !== dirty) paint(); }}/></screen>`);
    };
    draw();
    let when = 100, typed = '';
    for (const c of 'Draft. ') {
      at(when, () => {
        typed += c;
        app.text = `${typed}# Q`;
        const v = app.text, n = app.n;
        up = Math.max(up, t + rnd() * 30);
        at(up - t, () => rt.xbn.event(app.key, 'input', { value: v }, n));
      });
      when += 10 + rnd() * 12;
    }
    while (q.length) { q.sort((a, b) => a.t - b.t || a.id - b.id); const e = q.shift(); t = e.t; e.f(); }
    assert.deepEqual([app.text, st.draft, app.over], ['Draft. # Q', 'Draft. # Q', 0], `round ${round}`);
  }
});
