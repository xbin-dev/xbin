// The rules of screens, menus and pickers that don't draw (D419):
// web/xb/controls-model.js answers native/spec/controls-vectors.json (the
// Swift side: ControlsModelTests), kit-format.js the `timer` ones — and the
// runtime drops a `shortcut` it can't read, saying so.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { installHooks } from './xbn/hooks.mjs';
import { runNative } from './xbn/node.mjs';

installHooks();
const { html, createRuntime } = await import(new URL('../web/xb-native.js', import.meta.url).href);
const { fullCaps } = await import('/vendor/xb/vocab.js');
const M = await import('/vendor/xb/controls-model.js');
const K = await import('/vendor/xb/kit-format.js');

const spec = (f) => JSON.parse(readFileSync(new URL(`../native/spec/${f}`, import.meta.url), 'utf8'));
const V = spec('controls-vectors.json');
const vals = (os) => os.map((o) => o.value);

test('shortcut vectors: what is read, what is refused, how it is shown', () => {
  for (const x of V.shortcuts) {
    const r = M.parseShortcut(x.keys);
    if (x.error) { assert.equal(r.error, x.error, x.keys); continue; }
    assert.ok(r.ok, `${x.keys}: ${r.error}`);
    assert.equal(M.shortcutId(r.ok), x.id, x.keys);
    assert.equal(M.shortcutWords(r.ok), x.words, x.keys);
  }
});

test('focus vectors: a first value fires, a change fires, "" and none do not', () => {
  for (const x of V.focus) {
    let last;
    const fires = x.values.map((v) => { const f = M.focusFires(last, v ?? undefined); last = v ?? undefined; return f; });
    assert.deepEqual(fires, x.fires, JSON.stringify(x.values));
  }
});

test('picker vectors: sections, a search, choosing several, their words', () => {
  assert.deepEqual(M.optionSections(V.options).map((s) => ({ title: s.title, values: vals(s.options) })), V.sections);
  for (const x of V.filter) assert.deepEqual(vals(M.filterOptions(V.options, x.query)), x.values, JSON.stringify(x.query));
  for (const x of V.toggle) assert.deepEqual(M.toggleValue(x.values, x.value, V.options), x.next, JSON.stringify(x));
  for (const x of V.chosen) assert.equal(M.chosenWords(V.options, x.values), x.words);
});

test('pager vectors: keys, the page in front, the marks under it, the pages built', () => {
  for (const x of V.tileKeys) assert.equal(M.tileKey(x.parent, x.child), x.key, x.child);
  for (const x of V.pagers) assert.equal(M.pagerIndex(x.keys, x.selected), x.index, String(x.selected));
  for (const x of V.marks) assert.equal(M.pagerMarks(x.count, x.dots), x.marks, JSON.stringify(x));
  assert.deepEqual([0, 1, 2, 3, 4, 5].filter((i) => M.pagerBuilt(i, 3)), [2, 3, 4]);
  assert.equal(M.pagerWords(1, 5), '2 of 5');
});

test('timer vectors: to a moment, at it, and since it', () => {
  for (const x of spec('kit-vectors.json').timer) {
    assert.equal(K.timerText(x.at, x.now), x.text, JSON.stringify(x));
    assert.equal(K.timerWords(x.at, x.now), x.words, JSON.stringify(x));
  }
});

test('the runtime drops a shortcut it cannot read and says what is wrong', () => {
  const msgs = [];
  const rt = createRuntime({ post: (m) => msgs.push(m), schedule: () => {}, log: false, caps: fullCaps() });
  rt.render(html`<screen><button label="Reply" shortcut="cmd+r"/><button label="Hide" shortcut="cmd+h"/><button label="Odd" shortcut="meta+r"/></screen>`);
  rt.flush();
  const buttons = msgs.find((m) => m.op === 'mount').root.c;
  assert.deepEqual(buttons.map((b) => b.p.shortcut), ['cmd+r', undefined, undefined]);
  const diags = msgs.filter((m) => m.op === 'diag');
  assert.deepEqual(diags.map((d) => [d.level, d.code]), [['warn', 'bad-value'], ['warn', 'bad-value']]);
  assert.match(diags[0].message, /cmd\+h belongs to the system or the app — dropped/);
  assert.match(diags[1].message, /unknown modifier "meta" \(cmd, shift, alt, ctrl\) — dropped/);
});

test('a picker of several with an action: the call carries them all as its value', async (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'xb-several-'));
  t.after(() => rmSync(dir, { recursive: true }));
  const entry = join(dir, 'native.js');
  writeFileSync(entry, `import { html, render } from '/vendor/xb-native.js';
    render(html\`<screen><picker style="chips" multiple .values=\${['a']} .options=\${[{ value: 'a' }, { value: 'b' }]} .action=\${{ call: { method: 'PUT', path: 'labels' } }}/></screen>\`);`);
  const r = await runNative({ entry, data: { self: 'apps/mail', routes: { 'PUT /api/apps/mail/labels': { json: {} } } },
    steps: [{ event: { k: 'r.0', type: 'select', payload: { values: ['a', 'b'] } } }] });
  assert.deepEqual(r.errors, []);
  assert.deepEqual(r.requests.map((q) => [q.method, q.url, q.body]), [['PUT', '/api/apps/mail/labels', { value: ['a', 'b'] }]]);
});
