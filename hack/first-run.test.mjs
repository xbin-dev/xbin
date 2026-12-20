// hack/first-run.test.mjs — the first-run sheet's words and rules
// (web/first-run-words.js, D237, D276), run by `make js-test`: what the
// sheet asks in each state, whether page 2 (a language model) follows —
// never when the host's file (XBIN_LLM_CONFIG) brings a model —, what the
// last step does with the workspace agent, the checks before anything is
// sent, the generated passphrase, page 2's presets and the model it
// preselects, where a refusal is shown; and the host's locks as the agent
// chrome's setup draws them.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as F from '../web/first-run-words.js';
import * as W from '../web/agent-chrome-words.js';

const llm = { configured: true, host: true };
const none = { configured: false, host: false };
const never = { enabled: false, at: '0001-01-01T00:00:00Z', agent: 'xbin/wsagent', who: { everyone: false, entries: 0, chosen: false } };

test('page 1: a username (admin to start), no name; the one button', () => {
  assert.equal(F.DEFAULT_ID, 'admin');
  assert.equal(F.WORDS.username, 'Username');
  for (const k of ['name', 'nameHint', 'signsInAs', 'change', 'skip', 'quiet', 'primaryAgent']) assert.equal(F.WORDS[k], undefined, `no ${k} any more`);
  assert.equal(typeof F.signInName, 'undefined', 'no username made from a name');
  const p = F.plan({ vault: { mode: 'unconfigured' }, llm, ws: never });
  assert.equal(p.primary, 'Create my account');
  assert.equal(p.line, '', 'the agent turned on at the end needs no sentence on page 1');
});

test('the bootstrap install: two vault fields; the host\'s model: no page 2, the agent turned on at the end for me', () => {
  const p = F.plan({ vault: { mode: 'unconfigured' }, llm, ws: never, cfg: { configured: true, host: { active: true } } });
  assert.equal(p.vault, 'new');
  assert.equal(p.model, false, 'a model from the host\'s file: page 2 never shows');
  assert.deepEqual(p.agent, { kind: 'offer', body: { enabled: true, who: 'me' } });
});

test('no model in force: page 2 follows — unless the host\'s file holds the connector', () => {
  for (const cfg of [null, { configured: false, locks: {} }, { configured: false, host: { active: true }, locks: { 'quotas.default': { locked: true } } }]) {
    const p = F.plan({ vault: { mode: 'unsealed' }, llm: none, ws: never, cfg });
    assert.equal(p.model, true, `owed with ${JSON.stringify(cfg)}`);
    assert.deepEqual(p.agent, { kind: 'offer', body: { enabled: true, who: 'me' } }, 'the model page 2 brings counts: the agent is turned on at the end');
  }
  assert.equal(F.modelOwed(none, { configured: false, host: { active: true, lockAll: true } }), false, 'lockAll: the host\'s, not page 2\'s');
  assert.equal(F.modelOwed(none, { configured: false, locks: { '*': { locked: true } } }), false);
  assert.equal(F.modelOwed(none, { configured: false, enabled: false, locks: { enabled: { locked: true } } }), false, 'the host turned the connector off');
  assert.equal(F.modelOwed(none, { configured: false, enabled: true, locks: { enabled: { locked: true } } }), true, 'on by the host, no upstream: owed');
  assert.equal(F.modelOwed(null, null), false, 'unread: never a page nobody can pass');
  assert.equal(F.modelOwed({ configured: true }, null), false);
  assert.equal(F.modelOwed({}, null), false, 'an answer without configured: not owed');
});

test('the host unseals: no vault field; a locked vault: one, to unlock it; plaintext said', () => {
  assert.equal(F.plan({ vault: { mode: 'unsealed' }, llm, ws: never }).vault, '');
  const plain = F.plan({ vault: { mode: 'plaintext' }, llm, ws: never });
  assert.equal(plain.vault, '');
  assert.equal(plain.plain, true);
  assert.equal(F.plan({ vault: null, llm, ws: never }).vault, '', 'unread: nothing asked');
  assert.equal(F.plan({ vault: { mode: 'sealed' }, llm, ws: never }).vault, 'unlock');
});

test('the last step never turns the agent on where it was switched before, "everyone" never chosen', () => {
  const set = (x) => F.agentPlan(llm, { ...never, at: '2026-11-16T10:00:00Z', ...x });
  assert.equal(set({ enabled: false }).kind, 'set', 'an admin turned it off: left off');
  assert.equal(set({ enabled: true, who: { everyone: true, entries: 0, chosen: true } }).kind, 'set');
  assert.deepEqual(set({ enabled: true, who: { everyone: false, entries: 0, chosen: false } }), { kind: 'offer', body: { who: 'me' } }, 'on, nobody chosen: me');
  for (const ws of [never, { ...never, enabled: true, at: '2026-11-16T10:00:00Z' }]) {
    const a = F.agentPlan(llm, ws);
    assert.notEqual(a.body && a.body.who, 'everyone');
  }
  assert.equal(F.agentPlan(llm, { enabled: false }).kind, 'none', 'an xbind that ships no agent says nothing of one');
  assert.equal(F.agentPlan(llm, null).kind, 'none');
  assert.equal(F.agentPlan(none, never).kind, 'no-model', 'still no model (page 2 couldn\'t run): nothing turned on');
  assert.equal(F.plan({ vault: null, llm: none, ws: never, cfg: { configured: false, host: { lockAll: true } } }).agent.kind, 'no-model');
  assert.equal(F.plan({ vault: null, llm, ws: { ...never, enabled: true, at: '2026-11-16T10:00:00Z', who: { chosen: true } } }).line, F.WORDS.agentSet);
});

test('the host\'s preset: on for admins needs no click; on without who sends who: me; off says so', () => {
  const lock = { locked: true, reason: 'set by your host' };
  const on = (who) => ({ ...never, enabled: true, by: 'host', at: '2026-11-16T10:00:00Z', locks: who ? { enabled: lock, who: lock } : { enabled: lock } });
  const hostOn = F.plan({ vault: null, llm, ws: on(true) });
  assert.equal(hostOn.agent.kind, 'host-on');
  assert.match(hostOn.line, /Your host has turned on your workspace agent/);
  assert.doesNotMatch(hostOn.line, /opens/, 'nothing opens by itself any more (D276)');
  assert.deepEqual(F.plan({ vault: null, llm, ws: on(false) }).agent, { kind: 'offer', body: { who: 'me' } });
  const off = F.plan({ vault: null, llm, ws: { ...never, by: 'host', at: '2026-11-16T10:00:00Z', locks: { enabled: lock } } });
  assert.equal(off.agent.kind, 'host-off');
  assert.match(off.line, /host/);
  assert.equal(F.plan({ vault: null, llm: none, ws: on(true) }).agent.kind, 'host-on', 'the host\'s agent with page 2 to come');
});

test('a username: exactly what POST /users refuses of a new account', () => {
  for (const ok of ['admin', 'ada', 'a', 'x'.repeat(32), 'a.b-c_d', '0day']) assert.equal(F.idError(ok), '', ok);
  for (const bad of ['', '-ada', '.a', 'Ada', 'ada smith', 'x'.repeat(33), 'łukasz', '~preview', 'a/b']) assert.equal(F.idError(bad), F.WORDS.errors.id, JSON.stringify(bad));
  assert.equal(F.idError('owner'), F.WORDS.errors.reserved, 'the token\'s home (internal/users validID)');
  assert.equal(F.idError('root'), F.WORDS.errors.reserved, 'the token\'s preferences (internal/users NewIDRefusal)');
});

test('the checks before anything is sent: the same password rule as POST /users, the repeat, the username', () => {
  const p = F.plan({ vault: { mode: 'unconfigured' }, llm, ws: never });
  const ok = { id: 'admin', password: 'twelve chars', vault: 'v', repeat: 'v' };
  assert.deepEqual(F.check(ok, p), {});
  assert.deepEqual(F.check({ ...ok, id: ' ada ' }, p), {}, 'spaces around it are taken off when it is sent');
  assert.deepEqual(Object.keys(F.check({ ...ok, password: 'short' }, p)), ['password']);
  assert.deepEqual(Object.keys(F.check({ ...ok, password: '1234567' }, p)), ['password']);
  assert.deepEqual(F.check({ ...ok, password: 'ąęółśżźć' }, p), {}, 'eight characters, counted as characters');
  assert.deepEqual(Object.keys(F.check({ ...ok, repeat: 'w' }, p)), ['repeat']);
  assert.deepEqual(Object.keys(F.check({ ...ok, vault: '', repeat: '' }, p)), ['vault']);
  assert.deepEqual(Object.keys(F.check({ ...ok, id: '' }, p)), ['id']);
  assert.equal(F.check({ ...ok, id: 'root' }, p).id, F.WORDS.errors.reserved);
  assert.deepEqual(F.check({ ...ok, vault: '', repeat: '' }, F.plan({ vault: { mode: 'unsealed' } })), {}, 'no vault fields: nothing to check');
  // one field at a time (Enter in it)
  assert.deepEqual(F.check({ ...ok, password: 'x' }, p, 'id'), {});
  assert.deepEqual(Object.keys(F.check({ ...ok, password: 'x' }, p, 'password')), ['password']);
  assert.deepEqual(Object.keys(F.check({ ...ok, repeat: 'w' }, p, 'repeat')), ['repeat']);
  assert.deepEqual(Object.keys(F.check({ ...ok, vault: '' }, F.plan({ vault: { mode: 'sealed' } }), 'vault')), ['vault']);
});

test('Generate: five groups of four unambiguous letters, uniform, from the random bytes given', () => {
  assert.equal(F.PASS_ALPHABET.length, 31);
  for (const c of '01ilo') assert.ok(!F.PASS_ALPHABET.includes(c), `no ${c}`);
  assert.equal(new Set(F.PASS_ALPHABET).size, 31);
  assert.ok(F.PASS_BITS > 99 && F.PASS_BITS < 100, `≈99.1 bits (${F.PASS_BITS})`);
  for (let i = 0; i < 200; i++) {
    const s = F.newPassphrase();
    assert.match(s, /^[a-hjkmnp-z2-9]{4}(-[a-hjkmnp-z2-9]{4}){4}$/, s);
  }
  // a byte past the last whole multiple of 31 (248…255) is dropped, never folded onto the first letters
  let calls = 0;
  const bytes = (n) => { calls++; return Uint8Array.from({ length: n }, (_, i) => (calls === 1 ? 248 + (i % 8) : i)); };
  assert.equal(F.newPassphrase(bytes), 'abcd-efgh-jkmn-pqrs-tuvw', 'the first 32 bytes all dropped, then 0…19');
  // every letter equally likely: the bytes 0…247 (one a call, the rest of it dropped) give each letter 8 times
  const seen = {};
  let at = 0;
  const feed = (n) => { const out = new Uint8Array(n).fill(255); out[0] = at < 248 ? at : 0; at++; return out; };
  let letters = '';
  while (at < 248) letters += F.newPassphrase(feed).replace(/-/g, '');
  for (const ch of letters.slice(0, 248)) seen[ch] = (seen[ch] || 0) + 1;
  assert.ok(Object.values(seen).every((n) => n === 8) && Object.keys(seen).length === 31, JSON.stringify(seen));
});

test('page 2\'s presets: only the providers the connector is documented with, then Other', () => {
  assert.deepEqual(F.PROVIDERS.map((p) => p.id), ['openai', 'openrouter', 'other']);
  assert.equal(F.providerOf('openai').baseURL, 'https://api.openai.com/v1');
  assert.equal(F.providerOf('openrouter').baseURL, 'https://openrouter.ai/api/v1');
  assert.equal(F.providerOf('nope').id, 'openai');
  for (const [url, name] of [['https://api.deepseek.com/v1', 'deepseek'], ['https://openrouter.ai/api/v1', 'openrouter'], ['http://127.0.0.1:11434/v1', 'local'],
    ['http://localhost:8000', 'local'], ['http://[::1]:8000/v1', 'local'], ['https://www.example.co.uk/v1', 'example'], ['https://xbin.example/v1', 'provider'], ['nonsense', 'provider'],
    ['https://Gateway.Corp.example/v1', 'gateway']]) assert.equal(F.upstreamName(url), name, url);
});

test('page 2\'s checks: Other needs a base URL; a preset needs a key; the vault\'s fields when it must open first', () => {
  const p2 = { vault: '' };
  assert.deepEqual(F.checkModel({ provider: 'openai', key: 'sk-x' }, p2), {});
  assert.deepEqual(Object.keys(F.checkModel({ provider: 'openai', key: '  ' }, p2)), ['key']);
  assert.deepEqual(F.checkModel({ provider: 'other', url: 'http://127.0.0.1:9/v1', key: '' }, p2), {}, 'a server that needs no key');
  assert.match(F.checkModel({ provider: 'other', url: 'ftp://x', key: '' }, p2).url, /^An http\(s\) URL/);
  assert.ok(F.checkModel({ provider: 'other', url: '', key: '' }, p2).url);
  assert.deepEqual(Object.keys(F.checkModel({ provider: 'openai', key: 'k', vault: '' }, { vault: 'unlock' })), ['vault']);
  assert.deepEqual(Object.keys(F.checkModel({ provider: 'openai', key: 'k', vault: 'a', repeat: 'b' }, { vault: 'new' })), ['repeat']);
});

test('the model preselected: the preset\'s choice when listed, else the newest one chats with', () => {
  const list = { data: [{ id: 'openai/gpt-4o', created: 10 }, { id: 'openai/gpt-5', created: 20 }, { id: 'other/x' }, { id: 'xbin/default', owned_by: 'alias' }] };
  assert.deepEqual(F.modelsOf(list, 'openai'), [{ id: 'gpt-4o', created: 10 }, { id: 'gpt-5', created: 20 }]);
  assert.deepEqual(F.modelsOf(null, 'openai'), []);
  assert.equal(F.pickModel(F.modelsOf(list, 'openai'), F.providerOf('openai').prefer), 'gpt-5');
  const ms = [{ id: 'text-embedding-3', created: 99 }, { id: 'gpt-x-2025-08-07', created: 98 }, { id: 'whisper-1', created: 97 }, { id: 'chat-b', created: 5 }, { id: 'chat-a', created: 7 }];
  assert.equal(F.pickModel(ms, []), 'chat-a', 'no embeddings, speech or dated snapshots: the newest of the rest');
  assert.equal(F.pickModel([{ id: 'fake-chat' }, { id: 'gpt-5-fake' }], []), 'fake-chat', 'no dates: the list\'s first');
  assert.equal(F.pickModel([{ id: 'text-embedding-3' }], []), 'text-embedding-3', 'nothing else: what there is');
  assert.equal(F.pickModel([], ['gpt-5']), '');
});

test('page 2\'s refusals, in place and in words a person can act on', () => {
  const E = F.WORDS.errors;
  assert.deepEqual(F.connectError('models', { listError: '401 Unauthorized: Incorrect API key provided: sk-…' }, 'OpenAI'), { field: 'key', text: E.refused('OpenAI') });
  assert.equal(F.connectError('models', { listError: '403 Forbidden' }, 'OpenAI').field, 'key');
  const gone = F.connectError('models', { listError: 'Get "http://127.0.0.1:9/v1/models": dial tcp 127.0.0.1:9: connect: connection refused' }, '127.0.0.1:9', true);
  assert.equal(gone.field, 'url', 'Other: what is about the address goes under it');
  assert.match(gone.text, /couldn't reach 127\.0\.0\.1:9 \(.*connection refused\)/);
  assert.equal(F.connectError('models', { listError: 'dial tcp: lookup api.openai.com: no such host' }, 'OpenAI').field, 'form', 'a preset: nothing to correct but the network');
  assert.match(F.connectError('models', { listError: '404 Not Found' }, 'x.example', true).text, /didn't answer with a list of models \(404 Not Found\).*ending in \/v1/);
  assert.match(F.connectError('models', { listError: 'its /models answer is not a model list' }, 'x', true).text, /list of models/);
  assert.deepEqual(F.connectError('models', { empty: true }, 'x.example', true), { field: 'url', text: E.empty('x.example') });
  assert.deepEqual(F.connectError('models', { status: 0, error: 'offline' }, 'OpenAI'), { field: 'form', text: E.offline });
  assert.equal(F.connectError('upstream', { status: 409, error: 'the workspace vault is sealed: an admin unseals it …' }, 'OpenAI').field, 'vault');
  assert.equal(F.connectError('upstream', { status: 409, error: "the workspace vault isn't set up yet: …" }, 'OpenAI').field, 'vault');
  assert.equal(F.connectError('upstream', { status: 409, error: 'upstreams.openai: set by your host — …' }, 'OpenAI').field, 'form');
  assert.equal(F.connectError('upstream', { status: 400, error: 'upstream local: base URL: an http(s) URL' }, 'x', true).field, 'url');
  assert.equal(F.connectError('upstream', { status: 400, error: 'key: printable ASCII, no whitespace' }, 'x').field, 'key');
  assert.deepEqual(F.connectError('test', { result: { ok: false, status: 401, error: 'Incorrect API key' } }, 'OpenRouter'), { field: 'key', text: E.refused('OpenRouter') },
    'a router whose model list is open to all: the key is refused at the first call');
  const quota = F.connectError('test', { result: { ok: false, status: 429, error: 'insufficient_quota' }, model: 'openai/gpt-5' }, 'OpenAI');
  assert.equal(quota.field, 'model');
  assert.match(quota.text, /openai\/gpt-5 didn't answer \(insufficient_quota\)\. Choose another model, or check your account/);
  assert.equal(F.connectError('test', { result: { ok: false, status: 0, error: 'connection reset' }, model: 'm' }, 'x').field, 'model');
  assert.equal(F.connectError('test', { status: 403, error: 'over your quota', model: 'm' }, 'x').field, 'model');
});

test('this browser owes page 2 to the account it named, no other', () => {
  assert.equal(F.owes('ada', 'ada'), true);
  assert.equal(F.owes('ada', 'bob'), false);
  assert.equal(F.owes('', 'ada'), false);
  assert.equal(F.owes(null, 'ada'), false);
  assert.equal(F.owes('ada', ''), false);
  assert.notEqual(F.OWED_KEY, F.DONE_KEY);
  assert.equal(F.SKIP_KEY, 'xbin-first-run-skipped', 'the old mark keeps its name: shells from before D276 read it');
});

test('a refusal is shown next to its field', () => {
  assert.equal(F.fieldOf('account', 400, 'password too short (min 8 characters)'), 'password');
  assert.equal(F.fieldOf('account', 409, 'user already exists'), 'id');
  assert.equal(F.fieldOf('account', 400, 'invalid id "-x": 1–32 chars of a–z, …'), 'id');
  assert.equal(F.fieldOf('account', 400, 'id "owner" is reserved'), 'id');
  assert.equal(F.fieldOf('account', 0, "xbin can't be reached"), 'form');
  assert.equal(F.fieldOf('vault', 403, 'bad passphrase'), 'vault');
});

test('the sheet\'s directions name the admin console\'s real groups (tiles/admin GROUPS) and the chip\'s words', () => {
  assert.match(F.WORDS.token, /admin console, user management → sign-in\.$/);
  assert.match(F.WORDS.vaultLeft('x'), /admin console: vault\.$/);
  assert.match(F.WORDS.agentLeft('x'), /“set up workspace agent”/, 'the chip\'s label before setup (agent-chrome-words.js chip)');
});

test('the host\'s locks in the setup steps: "Set by your host", no buttons; off says the host did it', () => {
  const lock = { locked: true, reason: 'set by your host' };
  const steps = W.setupSteps({ llm: { configured: true, host: true }, state: { workspace: true, locks: { enabled: lock, who: lock }, who: { everyone: false, entries: 2, chosen: true } } });
  assert.equal(steps[1].tag, 'Set by your host');
  assert.equal(steps[1].action, '');
  assert.equal(steps[2].tag, 'Set by your host');
  assert.deepEqual(steps[2].choices, []);
  const notChosen = W.setupSteps({ llm: { configured: true }, state: { workspace: true, locks: { enabled: lock, who: lock }, who: { chosen: false } } });
  assert.deepEqual(notChosen[2].choices, [], 'who is the host\'s: no choice offered');
  const open = W.setupSteps({ llm: { configured: true }, state: { workspace: false } });
  assert.equal(open[1].action, 'Turn on', 'no lock: as before');
  assert.equal(open[1].tag, '');
  assert.equal(W.stateWords('off', { host: true }).title, 'Turned off by your host.');
  assert.equal(W.stateWords('off', {}).title, 'Turned off for this workspace.');
});

test('a lost answer to POST /users: the account is looked for before anything is said', () => {
  assert.equal(F.lostAccount({ status: 0, bootstrap: false, ids: ['ada'], id: 'ada' }), 'swap');
  assert.equal(F.lostAccount({ status: 409, bootstrap: false, ids: ['ada'], id: 'ada' }), 'swap');
  assert.equal(F.lostAccount({ status: 0, bootstrap: true, ids: null, id: 'ada' }), 'nothing');
  assert.equal(F.lostAccount({ status: 0, bootstrap: false, ids: ['bob'], id: 'ada' }), 'nothing');
  assert.equal(F.lostAccount({ status: 0, bootstrap: null, ids: null, id: 'ada' }), 'unknown');
  assert.equal(F.lostAccount({ status: 409, bootstrap: false, ids: ['bob'], id: 'ada' }), 'taken');
  assert.doesNotMatch(F.WORDS.errors.offline, /nothing was made/, 'a network error alone never says nothing was made');
  assert.match(F.WORDS.errors.nothingMade, /nothing was made/);
});

test('no "·" in the words, the bar\'s included', () => {
  const words = (o) => Object.entries(o).flatMap(([k, v]) => (typeof v === 'string' ? [[k, v]] : typeof v === 'function' ? [[k, String(v('x', 2))]] : v && typeof v === 'object' ? words(v) : []));
  for (const [k, v] of words(F.WORDS)) assert.ok(!v.includes('\u00b7'), `${k}: ${v}`);
  assert.equal(F.WORDS.bar, 'xbin: first run');
});

test('a temporary demo (XBIN_TEMP_DEMO): the vault is open and the host brought a model, so nothing is left to ask', () => {
  // what a demo's sheet reads: xbind opened the vault itself, the host's file brings the model
  const p = F.plan({ vault: { mode: 'unsealed' }, llm, ws: never, cfg: { configured: true, host: { active: true } } });
  assert.equal(p.vault, '', 'no passphrase to ask for');
  assert.equal(p.model, false, 'no page 2');
  assert.deepEqual(p.agent, { kind: 'offer', body: { enabled: true, who: 'me' } }, 'the workspace agent is turned on for the demo\'s account at the end');
  // a demo without a model still owes page 2: the knob brings no model
  assert.equal(F.plan({ vault: { mode: 'unsealed' }, llm: none, ws: never, cfg: null }).model, true);
  for (const k of ['demoTitle', 'demoLead', 'demoRetry']) {
    assert.equal(typeof F.WORDS[k], 'string', k);
    assert.ok(!F.WORDS[k].includes('·'), `${k}: no middot in new words`);
  }
  assert.equal(F.WORDS.busy.demo, "Making the demo's account…");
  assert.equal(F.WORDS.demoFailed('xbin answered 409'), "The demo couldn't be set up (xbin answered 409).");
});

test('a temporary demo whose vault xbind could not open: said as what is left, never passed over', () => {
  assert.equal(F.plan({ vault: { mode: 'sealed' }, llm, ws: never, cfg: { configured: true } }).vault, 'unlock');
  assert.equal(F.WORDS.vaultLockedLeft, 'The vault is locked. Open it in the admin console, under vault.');
  assert.equal(F.WORDS.vaultLeft(F.WORDS.noPassphrase), "The vault isn't set up (it has no passphrase yet). Set it up in the admin console: vault.");
  for (const k of ['vaultLockedLeft', 'noPassphrase']) assert.ok(!F.WORDS[k].includes('·'), `${k}: no middot in new words`);
});
