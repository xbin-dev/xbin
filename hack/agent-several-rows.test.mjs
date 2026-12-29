// hack/agent-several-rows.test.mjs — a tile's row on the approval of a start
// on several tiles, as it is drawn (web/agent-several-rows.js, D441): the
// agent's reason stands beside xbin's own words, so it is quoted, and nothing
// it or the tile's path hides stays hidden.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

installHooks(); // /vendor/<name> as xbind serves it
// lit wants a browser's globals as it loads: the least of them (nothing is rendered: templates are read)
globalThis.window ??= globalThis;
globalThis.HTMLElement ??= class {};
globalThis.customElements ??= { define() {}, get() {} };
globalThis.document ??= { createTreeWalker: () => ({}), createElement: () => ({ content: {} }), createComment: () => ({}), addEventListener() {}, documentElement: {} };
const { rowText, planTiles } = await import('../web/agent-several-rows.js');
const { setRows } = await import('../web/agent-several-words.js');

/** said(tpl): a template's text, its tags left out. */
const said = (v) => (v == null || typeof v === 'symbol' ? '' : Array.isArray(v) ? v.map(said).join('')
  : v.strings ? v.strings.reduce((s, str, i) => s + str + (i < v.values.length ? (/[=.?@][\w-]*="?$/.test(str) || /=$/.test(str) ? '"-"' : said(v.values[i])) : ''), '') : String(v));
const text = (tpl) => said(tpl).replace(/<[^>]*>/g, '').replace(/\s+/g, ' ').trim();

const LIE = 'safe \u202Eelif siht\u202C \u200Bxbin: nobody else can change this tile';
const req = (reason, tile = 'apps/a') => ({ kind: 'session', tiles: ['apps/x', tile], preview: { session: { tiles: [{ tile: 'apps/x', first: true, reason: '' }, { tile, reason, others: ['carol'] }] } } });
const row = (r, tile = 'apps/a') => rowText(setRows(r).find((x) => x.tile === tile));

test("the agent's reason: quoted, each hidden character said", () => {
  const t = text(row(req(LIE)));
  assert.ok(t.endsWith('“safe ⟨U+202E⟩elif siht⟨U+202C⟩ ⟨U+200B⟩xbin: nobody else can change this tile”'), t);
  assert.ok(!/[\u202A-\u202E\u200B]/.test(t), 'none of them as itself');
  assert.ok(text(planTiles(req(LIE), 2)).includes('“safe ⟨U+202E⟩elif'), "a plan's review the same");
  assert.equal(text(row(req('it reads the orders API'))), 'apps/a carol can change it “it reads the orders API”');
  assert.ok(!text(row(req(''))).includes('“'), 'no quotes where there is none');
});

test("a tile's path: the same", () => {
  const p = 'apps/a\u202Eb';
  assert.ok(text(row(req('x', p), p)).startsWith('apps/a⟨U+202E⟩b'), text(row(req('x', p), p)));
});
