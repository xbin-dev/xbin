// hack/agent-draft.test.mjs — the unsent words of a tile agent's message box,
// kept per session in the browser (web/agent-draft.js). Run by `make
// js-test`. That they come back in the box after the shell unmounted its
// window is driven by hack/ui-harness (agentTab).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { PREFIX, MAX_CHARS, MAX_KEPT, MAX_AGE, draftKey, loadDraft, saveDraft } from '../web/agent-draft.js';

// a Storage as the module uses it: getItem, setItem, removeItem, key, length
function storage(init = {}) {
  const m = new Map(Object.entries(init));
  return {
    get length() { return m.size; },
    key: (i) => [...m.keys()][i] ?? null,
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => { m.set(k, String(v)); },
    removeItem: (k) => { m.delete(k); },
    map: m,
  };
}

test('a key per session, one per tile for a session not started, none without either', () => {
  assert.equal(draftKey('abc', 'apps/x'), 's:abc');
  assert.equal(draftKey('', 'apps/x'), 'new:apps/x');
  assert.equal(draftKey(undefined, 'apps/x'), 'new:apps/x');
  assert.equal(draftKey('', ''), '');
});

test('what was saved comes back, byte for byte; an empty save removes it', () => {
  const st = storage();
  const text = 'fix the header\n\n```js\nconst a = "| x |";\n```\n  trailing  ';
  saveDraft('s:abc', text, st, 1000);
  assert.equal(loadDraft('s:abc', st, 2000), text);
  assert.equal(loadDraft('s:other', st, 2000), '');
  saveDraft('s:abc', '', st, 3000);
  assert.equal(loadDraft('s:abc', st, 4000), '');
  assert.equal(st.map.size, 0);
});

test('nothing is kept without a key or without storage, and neither throws', () => {
  const st = storage();
  saveDraft('', 'words', st, 1);
  assert.equal(st.map.size, 0);
  assert.equal(loadDraft('', st, 1), '');
  saveDraft('s:a', 'words', null, 1);
  assert.equal(loadDraft('s:a', null, 1), '');
});

test('storage that refuses costs only the keeping', () => {
  const st = storage();
  st.setItem = () => { throw new Error('QuotaExceededError'); };
  assert.doesNotThrow(() => saveDraft('s:a', 'words', st, 1));
  st.getItem = () => { throw new Error('SecurityError'); };
  assert.equal(loadDraft('s:a', st, 1), '');
});

test('a draft is cut at MAX_CHARS', () => {
  const st = storage();
  saveDraft('s:a', 'x'.repeat(MAX_CHARS + 500), st, 1);
  assert.equal(loadDraft('s:a', st, 1).length, MAX_CHARS);
});

test('a draft past MAX_AGE is not brought back, and the next save drops it', () => {
  const st = storage();
  saveDraft('s:old', 'old words', st, 1000);
  assert.equal(loadDraft('s:old', st, 1000 + MAX_AGE + 1), '');
  saveDraft('s:new', 'new words', st, 1000 + MAX_AGE + 1);
  assert.deepEqual([...st.map.keys()], [PREFIX + 's:new']);
});

test('at most MAX_KEPT drafts: the oldest go; keys of anything else are never touched', () => {
  const st = storage({ 'xbin-grid-scale': '1.25', [PREFIX + 'junk']: 'not json' });
  for (let i = 0; i < MAX_KEPT + 5; i++) saveDraft('s:' + i, 'words ' + i, st, 1000 + i);
  const mine = [...st.map.keys()].filter((k) => k.startsWith(PREFIX));
  assert.equal(mine.length, MAX_KEPT);
  assert.equal(loadDraft('s:0', st, 2000), '');
  assert.equal(loadDraft('s:4', st, 2000), '');
  assert.equal(loadDraft('s:5', st, 2000), 'words 5');
  assert.equal(loadDraft('s:' + (MAX_KEPT + 4), st, 2000), 'words ' + (MAX_KEPT + 4));
  assert.equal(st.map.get('xbin-grid-scale'), '1.25');
  assert.equal(st.map.has(PREFIX + 'junk'), false); // an entry of ours that is no draft goes with the pruning
});
