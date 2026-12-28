// hack/emoji-model.test.mjs — the emoji picker's list, search and grid
// (web/vendor/emoji-data.js, web/emoji-model.js), and what makes the list
// (hack/gen-emoji-data.mjs), run by `make js-test`. xbind's side of "every
// emoji of the list may be a screen's icon" is TestValidScreenIconPicker
// (internal/broker).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, statSync } from 'node:fs';
import { GROUPS, VERSIONS } from '../web/vendor/emoji-data.js';
import { parseGroups, search, nameOf, recents, remember, RECENT_KEY, RECENT_MAX, gridOf, itemAt, boxOf, step } from '../web/emoji-model.js';
import { validIcon, iconText } from '../web/mobile-screens.js';
import { screenIcon, iconText as shellText } from '../workspace-template/shell/modes.js';
import { build, source } from './gen-emoji-data.mjs';

const groups = parseGroups(GROUPS), all = groups.flatMap((g) => g.items);
const found = (q, n = 8) => search(groups, q).slice(0, n).map((it) => it.e);

test('how the chrome writes one for its one-colour font: no U+FE0F, no skin tone, a flag as it is; the shell and xbind alike', () => {
  assert.deepEqual(['🛠️', '❤️\u200d🔥', '👍🏽', '👩🏿\u200d🚒', '#️⃣', '🏳️\u200d🌈', '🏴\u200d☠️', '🇵🇱', ''].map(iconText), ['🛠', '❤\u200d🔥', '👍', '👩\u200d🚒', '#⃣', '🏳️\u200d🌈', '🏴\u200d☠️', '🇵🇱', '']);
  const written = new Map();
  for (const it of all) {
    assert.equal(iconText(it.e), shellText(it.e), it.n);
    assert.ok(!written.has(iconText(it.e)), `${it.n} and ${written.get(iconText(it.e))} would be one`);
    written.set(iconText(it.e), it.n);
  }
  // the font is served with its licence, and theme.css asks for it by its own version (internal/server TestVendorFonts)
  const css = readFileSync(new URL('../web/theme.css', import.meta.url), 'utf8');
  assert.match(css, /--bx-emoji-font: "OpenMoji Black"/);
  assert.match(css, /font-family: "OpenMoji Black"[^}]*fonts\/openmoji-black\.woff2\?v=/);
  assert.match(readFileSync(new URL('../web/vendor/fonts/LICENSE-openmoji.txt', import.meta.url), 'utf8'), /changed copy of OpenMoji[\s\S]*CC BY-SA 4\.0[\s\S]*Attribution-ShareAlike 4\.0 International/);
});
test('the list: every emoji may be a screen\'s icon, once, named, without a skin tone', () => {
  assert.deepEqual(groups.map((g) => g.key), ['smileys', 'people', 'nature', 'food', 'travel', 'activities', 'objects', 'symbols', 'flags']);
  assert.ok(all.length > 1800, `${all.length} emoji`);
  for (const it of all) {
    assert.equal(validIcon(it.e), it.e, `${it.e} (${it.n}): the editor refuses it`);
    assert.equal(screenIcon({ icon: it.e }), it.e, `${it.e} (${it.n}): the shell refuses it`);
    assert.ok(it.n && !/[;|]/.test(it.n), `${it.e} has a name`);
    assert.ok(!/[\u{1F3FB}-\u{1F3FF}]/u.test(it.e), `${it.e}: base forms only`);
  }
  assert.equal(new Set(all.map((it) => it.e)).size, all.length, 'each once');
  for (const g of groups) assert.ok(g.items.some((it) => it.e === g.rep), `${g.label}: ${g.rep} is one of its own`);
});

test('the file: small, its versions and licence in its head, the licence beside it', () => {
  const url = new URL('../web/vendor/emoji-data.js', import.meta.url), head = readFileSync(url, 'utf8').slice(0, 1200);
  assert.ok(statSync(url).size < 150_000, `${statSync(url).size} bytes`);
  assert.ok(head.includes(`Unicode Emoji ${VERSIONS.emoji}`) && head.includes(`CLDR ${VERSIONS.cldr}`) && head.includes('Unicode License V3'));
  assert.match(readFileSync(new URL('../web/vendor/LICENSE-unicode.txt', import.meta.url), 'utf8'), /^UNICODE LICENSE V3/);
  const pins = readFileSync(new URL('./vendor.sh', import.meta.url), 'utf8');
  assert.ok(pins.includes(`\nEMOJI=${VERSIONS.emoji}\n`) && pins.includes(`\nCLDR=${VERSIONS.cldr}\n`), 'made from the versions hack/vendor.sh pins');
});

test('search: an exact name, a name that begins so, the words of a name, a keyword', () => {
  assert.equal(found('rocket')[0], '🚀');
  assert.equal(found('fire')[0], '🔥', 'the exact name before "fire engine"');
  assert.equal(found('FIRE  ')[0], '🔥');
  assert.equal(found('fire')[1], '🚒', '…which begins so');
  const car = search(groups, 'car'), at = (e) => car.findIndex((it) => it.e === e);
  assert.ok(at('🥕') < at('🚃') && at('🚃') < at('🚗'), 'carrot (begins so), railway car (has the word), automobile (a keyword)');
  assert.equal(found('red heart')[0], '❤️');
  assert.equal(found('traffic l').join(''), '🚥🚦', 'the last word half typed');
  assert.equal(found('tada')[0], '🎉', 'a keyword alone');
  assert.equal(found('+1')[0], '👍');
  assert.equal(found('poland')[0], '🇵🇱', 'a flag by its country');
  assert.ok(found('pl', 99).includes('🇵🇱'), '…and its letters');
  assert.equal(found('cote d’ivoire')[0], '🇨🇮', 'accents and apostrophes aside');
  assert.deepEqual(found('zzzz'), []);
  assert.deepEqual(found('   '), []);
});

test('search: an emoji finds itself, however it is spelled', () => {
  assert.deepEqual(found('🚦'), ['🚦']);
  assert.deepEqual(found(' 🚦 '), ['🚦']);
  assert.deepEqual(found('❤'), ['❤️'], 'without its presentation selector');
  assert.deepEqual(found('🚦🔧'), ['🚦', '🔧']);
  assert.deepEqual(found('👍🏽'), ['👍🏽', '👍'], 'in a skin tone: as pasted, then its base form');
  assert.deepEqual(search(groups, '🫆🫈').map((it) => it.e).slice(-1), ['🫈'], 'one newer than the list is offered as it is');
  assert.equal(nameOf(groups, '🚦'), 'vertical traffic light');
  assert.equal(nameOf(groups, '👍🏽'), 'thumbs up');
  assert.equal(nameOf(groups, 'x'), '');
});

test('the recent ones: newest first, once each, at most RECENT_MAX; anything else stored reads as none', () => {
  const m = new Map(), store = { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v) };
  assert.deepEqual(recents(store), []);
  for (const e of ['🚦', '🔥', '🚦']) remember(e, store);
  assert.deepEqual(recents(store), ['🚦', '🔥']);
  remember('nope', store); remember('', store);
  assert.deepEqual(recents(store), ['🚦', '🔥']);
  for (const it of all.slice(0, 40)) remember(it.e, store);
  assert.equal(recents(store).length, RECENT_MAX);
  assert.equal(recents(store)[0], all[39].e);
  for (const bad of ['{', '5', '{"a":1}', '["a",7,null,"🚦","🚦"]']) { m.set(RECENT_KEY, bad); assert.deepEqual(recents(store), bad.startsWith('[') ? ['🚦'] : []); }
  const off = { getItem() { throw new Error('denied'); }, setItem() { throw new Error('denied'); } };
  remember('🚦', off);
  assert.deepEqual(recents(off), []);
});

test('the grid: sections at known places; the arrows keep the column over a heading and end on a short row\'s last', () => {
  const items = (n) => Array.from({ length: n }, (_, i) => ({ e: String(i) }));
  const g = gridOf([{ key: 'a', label: 'A', items: items(7) }, { key: 'none', label: 'N', items: [] }, { key: 'b', label: 'B', items: items(5) }], { cols: 5, row: 28, head: 24 });
  assert.deepEqual(g.sections.map((s) => [s.key, s.at, s.top, s.rows, s.height]), [['a', 0, 0, 2, 80], ['b', 7, 80, 1, 52]], 'an empty one has no place');
  assert.equal(g.height, 132);
  assert.equal(itemAt(g, 8).e, '1');
  assert.equal(itemAt(g, 12), null);
  assert.deepEqual(boxOf(g, 6), { top: 52, bottom: 80, head: 24 });
  const go = (at, ...keys) => keys.reduce((i, k) => step(g, i, k), at);
  assert.equal(go(-1, 'ArrowDown'), 0);
  assert.equal(go(1, 'ArrowDown'), 6);
  assert.equal(go(4, 'ArrowDown'), 6, 'a short row: its last');
  assert.equal(go(1, 'ArrowDown', 'ArrowDown'), 8, 'over the heading, the same column');
  assert.equal(go(6, 'ArrowRight'), 7);
  assert.equal(go(7, 'ArrowLeft'), 6);
  assert.equal(go(0, 'ArrowUp'), 0);
  assert.equal(go(0, 'ArrowLeft'), 0);
  assert.equal(go(11, 'ArrowDown'), 11);
  assert.equal(go(3, 'End'), 11);
  assert.equal(go(3, 'Home'), 0);
  assert.equal(go(11, 'PageUp'), 4);
  assert.equal(step(gridOf([], { cols: 5, row: 28, head: 24 }), -1, 'ArrowDown'), -1);
});

test('gen-emoji-data: fully-qualified base forms, the keywords a name doesn\'t say, and nothing the rule refuses', () => {
  const src = `# Version: 1.0
# group: Smileys & Emotion
# subgroup: face-smiling
1F600                                                  ; fully-qualified     # 😀 E1.0 grinning face
263A FE0F                                              ; fully-qualified     # ☺️ E0.6 smiling face
263A                                                   ; unqualified         # ☺ E0.6 smiling face
# group: People & Body
# subgroup: hand
1F44B                                                  ; fully-qualified     # 👋 E0.6 waving hand
1F44B 1F3FB                                            ; fully-qualified     # 👋🏻 E1.0 waving hand: light skin tone
0041                                                   ; fully-qualified     # A E1.0 not an emoji
# group: Component
# subgroup: skin-tone
1F3FB                                                  ; component           # 🏻 E1.0 light skin tone
`;
  const built = build({ test: src, annotations: { '😀': { default: ['face', 'grin', 'Happy, very'], tts: ['grinning face'] }, '☺': { default: ['relaxed'] } }, derived: {} });
  assert.deepEqual(built.left, ['A']);
  assert.deepEqual(built.groups.map((g) => [g.key, g.rep, g.lines]), [['smileys', '😀', [['😀 grinning face;grin,happy very', '☺️ smiling face;relaxed']]], ['people', '👋', [['👋 waving hand']]]]);
  assert.match(source(built, { emoji: '1.0', cldr: '2' }), /3 of them/);
  assert.throws(() => build({ test: '# group: Something new\n', annotations: {}, derived: {} }), /no name for/);
});
