// hack/agent-template-native-screens.test.mjs — a stack's screens are made
// as they are when the view says them (builtin-templates/agent/native/
// screens.js): the runtime draws a moment after render(), and what a screen
// was made for may be gone by then. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { runNative } from './xbn/node.mjs';

const NATIVE = new URL('../builtin-templates/agent/native/', import.meta.url).pathname;

// A view that says its screens and loses what the second is made for before the frame, as Back does.
async function gap(children) {
  const dir = mkdtempSync(join(tmpdir(), 'xbin-screens-'));
  try {
    writeFileSync(join(dir, 'native.js'), `import { html, render, repeat } from '/vendor/xb-native.js';
import { screensTpl } from '${NATIVE}screens.js';
let open = { kind: 'schedule' };
const screens = [{ key: 'list', tpl: () => html\`<screen title="Automations"/>\` }, { key: 'one', tpl: () => html\`<screen title=\${open.kind}/>\` }];
render(html\`<nav>\${${children}}</nav>\`);
open = null;`);
    return await runNative({ entry: join(dir, 'native.js'), data: { self: 'apps/t' }, steps: [{ snapshot: 'end' }] });
  } finally { rmSync(dir, { recursive: true, force: true }); }
}

test('a screen whose subject goes before the frame is drawn as it was', async () => {
  const r = await gap('screensTpl(screens)');
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, []);
  const tree = r.snapshots.end.root || r.snapshots.end;
  assert.deepEqual(tree.c.map((s) => s.p.title), ['Automations', 'schedule']);
});

test('…made by repeat it takes the view with it: the app shows the web page', async () => {
  const r = await gap('repeat(screens, (s) => s.key, (s) => s.tpl())').catch((e) => ({ fatal: String(e) }));
  assert.match(JSON.stringify(r.fatal || r.errors), /null/);
});

test('no screens of the template are made by repeat', () => {
  for (const f of readdirSync(NATIVE).filter((n) => n.endsWith('.js') && n !== 'screens.js')) {
    const bad = readFileSync(NATIVE + f, 'utf8').split('\n').filter((l) => /repeat\(.*\(?\w+\)? => \w+\.tpl\(\)\)/.test(l));
    assert.deepEqual(bad, [], `${f}: screensTpl(…) makes them`);
  }
});
