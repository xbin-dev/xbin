// hack/agent-plan-picture.test.mjs — a plan's line as a picture
// (web/agent-plan-picture.js, D471): what each kind draws, that nothing xbind
// says is lost on the way, that a warning is said in few words only where its
// sentence is known, and the plan by tile.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const P = await import(new URL('../web/agent-plan-picture.js', import.meta.url).href);
const W = await import(new URL('../web/agent-plan-words.js', import.meta.url).href);
const go = (f) => readFileSync(new URL(`../internal/broker/${f}`, import.meta.url), 'utf8');

const one = (it, rest = []) => P.picture({ n: 1, ...it }, { plan: true, items: [{ n: 1, ...it }, ...rest] });
const face = (es) => es.map((e) => `${e.dir || ''}${e.name}${e.sub || ''}`);
const bind = (o = {}) => ({ kind: 'binding.set', args: { component: 'apps/news', slot: 'net', provider: 'internet:a.example:443' }, line: "Bind apps/news's net to internet:a.example:443", before: { binding: [] }, after: { binding: [{ provider: 'internet:a.example:443' }] },
  beforeText: 'not bound', afterText: 'internet:a.example:443', ...o });

test('a binding: the tile, its slot, each host with its port; what was there only where something was', () => {
  const p = one(bind());
  assert.deepEqual([p.verb, face([p.from]), p.slot, face(p.was), face(p.to), p.states], ['Bind', ['apps/news'], 'net', [], ['a.example:443'], false]);
  assert.match(p.to[0].tip.text, /port 443 \(HTTPS\) only/);
  const many = one(bind({ args: { component: 'apps/news', slot: 'net', provider: 'internet:a.example:443,*.b.example,10.0.0.0/8:5432' }, before: { binding: [{ provider: 'internet' }] } }));
  assert.deepEqual([face(many.was), face(many.to)], [['the whole internet'], ['a.example:443', '*.b.example', '10.0.0.0/8:5432']]);
  assert.match(many.to[1].tip.text, /^Every name under b\.example, any port/);
  assert.deepEqual(face(one(bind({ args: { component: 'apps/news', slot: 'net', provider: 'lan:192.168.1.5:22' } })).to), ['192.168.1.5:22']);
  for (const [ref, name] of [['none', 'no network'], ['org', 'its org’s networks'], ['personal', 'its owner’s networks'], ['set:cdn', 'cdn'], ['xbin:llm', 'LLM connector'], ['apps/pg#main', 'apps/pg#main'], ['odd', 'odd']]) {
    assert.deepEqual(face(P.refEls(ref, null)), [name], ref);
  }
});

test('a public address, a port, several providers, one more beside those there, and what is taken away', () => {
  const pub = one(bind({ args: { component: 'apps/shop', slot: 'web', provider: 'apps/gw', host: 'shop.example.com' }, after: { binding: [{ provider: 'apps/gw', host: 'shop.example.com' }] } }));
  assert.deepEqual([face(pub.to), face(pub.through)], [['shop.example.com'], ['apps/gw']]);
  assert.deepEqual(face(one(bind({ args: { component: 'apps/shop', slot: 'tcp', provider: 'runtime', listen: '0.0.0.0:8443' } })).to), ['0.0.0.0:8443']);
  const a = { provider: 'apps/a' }, b = { provider: 'apps/b' };
  const more = one(bind({ args: { component: 'apps/x', slot: 'mcp', provider: 'apps/b', add: true }, before: { binding: [a] }, after: { binding: [a, b] } }));
  assert.deepEqual([more.verb, face(more.was), face(more.to), more.marks[0].text, more.marks[0].full], ['Also bind', [], ['apps/b'], 'beside 1 more', 'It stays bound to apps/a']);
  const off = P.picture({ n: 1, kind: 'binding.remove', args: { component: 'apps/x', slot: 'mcp', provider: 'apps/a' }, line: "Unbind apps/x's mcp from apps/a", before: { binding: [a, b] }, after: { binding: [b] } }, { items: [] });
  assert.deepEqual([off.verb, face(off.was), face(off.to)], ['Unbind', ['apps/a'], []]);
  // an admin's line of a person who is none: xbind says no state, the arguments still draw it
  assert.deepEqual(face(one(bind({ before: undefined, after: undefined, beforeText: undefined, afterText: undefined, needsAdmin: true })).to), ['a.example:443']);
});

test('the other kinds', () => {
  const draw = (kind, args, line, o = {}) => { const p = one({ kind, args, line, ...o }); return [p.verb, face([p.from].filter(Boolean)), face(p.was), face(p.to), p.role ? `${p.roleWas}>${p.role.name}` : '', p.facts.join('|'), p.plain]; };
  assert.deepEqual(draw('grant.add', { from: 'apps/a', target: 'apps/b', role: 'reader' }, 'Let apps/a use apps/b as reader', { before: [], beforeText: 'no access', afterText: 'reader' }), ['Allow', ['apps/a'], [], ['apps/b'], '>reader', '', '']);
  assert.deepEqual(draw('grant.revoke', { from: 'apps/a', target: 'cap:net-admin', role: 'use' }, "Take away apps/a's use access to cap:net-admin"), ['Take away', ['apps/a'], ['net-admin'], [], '>use', '', '']);
  assert.deepEqual(draw('org.share', { org: 'finance', tile: 'apps/a', level: 'write' }, 'Share apps/a with the org finance at write', { beforeText: 'shared at read', afterText: 'shared at write' }), ['Share', ['apps/a'], [], ['finance'], 'read>write', '', '']);
  assert.deepEqual(draw('org.share', { org: 'finance', tile: 'apps/a', level: '' }, 'Stop sharing apps/a with the org finance', { beforeText: 'shared at read', afterText: 'not shared' }), ['Stop sharing', ['apps/a'], ['finance'], [], '', '', '']);
  const who = one({ kind: 'access.set', args: { tile: 'apps/a', user: 'Dave Rossi', level: 'read' }, line: 'dave — “Dave Rossi”: no access → read by their own entry on apps/a', beforeText: 'no access', afterText: 'read by their own entry' });
  assert.deepEqual([who.from.name, who.from.sub, face(who.to), who.role.name, who.roleWas], ['dave', ' Dave Rossi', ['apps/a'], 'read', ''], 'the account, and beside it the name it gave itself');
  const gone = one({ kind: 'access.set', args: { tile: 'apps/a', user: 'dave', level: '' }, line: 'dave: none (excluded) → read through the org sales on apps/a', beforeText: 'none (excluded)', afterText: 'read through the org sales' });
  assert.deepEqual([gone.from.name, gone.roleWas, gone.role.name], ['dave', 'none (excluded)', 'read through the org sales'], 'an entry removed: what they have then');
  const lim = one({ kind: 'limits.set', args: { tile: 'apps/a', kind: 'memoryMiB', value: 1024 }, line: "Raise apps/a's memory limit to 1 GiB", before: { value: 512 }, after: { value: 1024 }, beforeText: '512 MiB (the default)', afterText: '1 GiB' });
  assert.deepEqual([lim.slot, face(lim.was), face(lim.to), lim.ratio], ['memory', ['512 MiB, the default'], ['1 GiB'], 0.5]);
  assert.deepEqual(draw('builtin.update', { id: 'tile:gw' }, 'Update the builtin tile gw (apps/gw) from v1 to v2: 1 file change — no file here was edited', { beforeText: 'v1', afterText: 'v2' }), ['Update', ['apps/gw'], ['v1'], ['v2'], '', '1 file change — no file here was edited', '']);
  const prop = one({ kind: 'builtin.update', args: { id: 'scaffold:tiles/apidocs' }, line: "Update the workspace's own page tiles/apidocs to this xbin's copy: 2 files change", beforeText: "this workspace's copy", afterText: "unchanged until the tile's coding agent applies the proposal" });
  assert.deepEqual([face(prop.to), prop.more.length, prop.facts], [[], 2, ['2 files change']], 'states that are no versions are no elements');
  assert.deepEqual(draw('screen.layout', { screen: 'me/1' }, 'Arrange your screen “Home”: adds apps/a'), ['Arrange', ['Home yours'], [], [], '', 'adds apps/a', '']);
  const made = one({ kind: 'screen.set', args: {}, line: 'Make your screen “Home” Tiled (it is a Canvas now)', beforeText: 'Canvas, “Home”', afterText: 'Tiled, “Home”' });
  assert.deepEqual([made.verb, face([made.from]), made.facts, made.states], ['Change screen', ['Home yours'], ['Tiled (it is a Canvas now)'], false]);
  assert.match(one({ kind: 'screen.set', args: {}, line: 'Make the screen “HQ” of Devs Tiled (it is a Canvas now)' }).plain, /of Devs/);
  assert.equal(one({ kind: 'screen.set', args: {}, line: 'Rename your screen “A” to “B”' }).plain, 'Rename your screen “A” to “B”');
});

test('a line it can\'t read is xbind\'s sentence, with both its states', () => {
  for (const it of [{ kind: 'binding.set', args: {} }, { kind: 'tile.frobnicate', args: { x: 1 } }, { kind: 'grant.add' }, { kind: 'limits.set', args: null }, { kind: 'agent.start', args: [] }]) {
    const p = one({ ...it, line: 'Do a thing', before: 'a', after: 'b' });
    assert.deepEqual([p.plain, p.said, p.states, p.from], ['Do a thing', 'Do a thing', true, null], it.kind);
  }
  assert.ok(W.PLAN_KINDS.every((k) => typeof one({ kind: k, line: 'x' }).verb === 'string'));
});

const WARN = [
  ["EGRESS: apps/a's code can reach x.example:443 on the internet — and send anything it can read there", 'can send what it reads there'],
  ["EGRESS: the sandboxes apps/a starts can reach the whole internet — and send anything it can read there", 'its sandboxes: can send what it reads to any site'],
  ["EGRESS: apps/a's code can reach 10.0.0.1 on this machine's local network", 'reaches into your local network'],
  ["EGRESS: apps/a's code can reach every network in the network set cdn, as that is set now and as it is changed later", 'reaches whatever is added to it later'],
  ["EGRESS: apps/a's code's traffic goes out through apps/vpn, wherever that tile sends it", 'its traffic goes wherever that tile sends it'],
  ['PUBLIC: anyone who can reach shop.example.com reaches apps/a\'s web endpoint, through apps/gw — without signing in to this workspace', 'open to anyone, with no sign-in'],
  ['OPEN PORT: 0.0.0.0:22 on this machine goes straight to apps/a\'s ssh endpoint — anyone who can reach that port reaches it, with no sign-in', 'open to anyone who reaches the port, with no sign-in'],
  ["SPEND: apps/a's calls to the LLM connector spend the workspace's LLM quota, on the models the connector serves — and send them whatever apps/a sends", 'spends the workspace’s LLM quota'],
  ['apps/pw holds xbin: whatever its API does with that, apps/a can now ask it to do', 'can ask it to use what it holds: xbin'],
  ["write level lets them change apps/a's code — and every tile inside it", 'they can change its code, and every tile inside it'],
];
test('a warning in few words where its sentence is known, whole where it is not', () => {
  for (const [w, text] of WARN) { const r = P.risk(w); assert.deepEqual([r.text, r.whole], [text, false], w); assert.ok(w.endsWith(r.full)); }
  for (const w of ['PUBLIC: its public hosts stop answering while it is off', 'NEWER: something', 'no tag here', "EGRESS: apps/a's code can reach x on the internet — and read what is there", 'SPEND: it spends the quota']) {
    const r = P.risk(w); assert.equal(r.whole, true, w); assert.equal(r.text, r.full);
  }
  // the sentences are xbind's: a change there shows a warning whole (never wrong), and is worth new words here
  const src = go('changeset.go') + go('plan.go') + go('accessline.go') + go('builtinline.go');
  for (const s of ['can reach the whole internet — and send anything it can read there', "on this machine's local network", 'as that is set now and as it is changed later', 'wherever that tile sends it', 'without signing in to this workspace',
    'anyone who can reach that port reaches it, with no sign-in', "spend the workspace's LLM quota, on the models the connector serves", 'whatever its API does with that, %s can now ask it to do', "'s code — and every tile inside it", 'updating it changes what everyone here sees',
    'can run code in %s and change it — and every tile inside it — and with it everything those tiles can reach', "'s code, and everyone who can change it, can call ", 'nothing is bound until then', 'it starts with nothing bound, and with no access to another tile']) assert.ok(src.includes(s) || go('plan_slotwait.go').includes(s), s);
});

test('nothing xbind says is lost: each effect and warning is on the line or behind it', () => {
  const effects = ["apps/news's backend restarts", "apps/news's code, and everyone who can change it, can call apps/b", 'apps/news may use up to 1 GiB of memory (now 512 MiB)', "it applies when apps/news's backend next starts", 'the 1 member(s) of finance get read on apps/news',
    'applies once apps/b provides mcp; nothing is bound until then', "xbin applies it by itself, as you, when apps/b's manifest declares mcp as an http interface for the role reader — and only that: if it declares anything else it is not bound, and you are told",
    'it waits at most 24 hours after you apply this plan, then lapses', "it is applied as you, with an admin's rights, only if you still have them then", 'a sentence nobody knows', "once bound: apps/news's backend restarts, and its code, and everyone who can change it, can call apps/b as reader"];
  for (const kind of [...W.PLAN_KINDS, 'new.kind']) for (const args of [{}, bind().args, { tile: 'apps/news', from: 'apps/news', target: 'apps/b', role: 'r', path: 'apps/news', source: 's', org: 'o', user: 'u', kind: 'k', level: 'read' }]) {
    const it = { kind, args, line: 'Update the tile (apps/news): “Home”: x', effects, warnings: WARN.map(([w]) => w) };
    const p = one(it), all = [...p.facts, ...p.more, ...p.marks.map((m) => m.full)].join('\n').toLowerCase();
    for (const e of effects) assert.ok(all.includes(e.toLowerCase()), `${kind}: ${e}`);
    assert.equal(p.risks.length, WARN.length); assert.ok(p.facts.includes('a sentence nobody knows'), kind);
    const shown = JSON.stringify(p); assert.ok(!shown.includes('·') && !shown.includes('[object'), kind);
  }
  assert.equal(one(bind({ effects })).marks.find((m) => m.id === 'wait').text, 'waits until apps/b provides mcp');
});

test('the contents: a row for each tile in the plan\'s order, each line with its state', () => {
  const cs = { plan: true, items: [
    { n: 1, kind: 'tile.create', args: { template: 'starter', path: 'apps/dice' }, line: 'Create the tile apps/dice from the template Starter (starter) — yours', after: { tile: 'apps/dice' }, afterText: 'a new tile, yours' },
    { n: 2, ...bind({ args: { component: 'apps/bot', slot: 'mcp', provider: 'apps/dice' }, needs: [1] }) },
    { n: 3, ...bind({ warnings: ['SPEND: x'] }), needsAdmin: true },
    { n: 4, kind: 'agent.start', args: { tile: 'apps/dice' }, line: 'Start', result: 'applied' },
    { n: 5, kind: 'screen.new', args: {}, line: 'Add the screen “Desk” to your screens: Tiled, 2 tiles' },
    { n: 6, kind: 'newer.kind', args: {}, line: 'Something newer' }] };
  assert.deepEqual(P.contents(cs, [1, 5]).map((r) => [r.tile || r.name, r.steps.map((s) => `${s.n}${s.label}:${s.state}${s.risks.length ? '!' : ''}`).join(' ')]),
    [['apps/dice', '1new:on 4agent:applied'], ['apps/bot', '2mcp:off'], ['apps/news', '3net:no!'], ['The workspace', '5new screen:on 6newer:no']]);
  const dice = P.picture(cs.items[1], cs).to[0];
  assert.equal(dice.tip.text, 'New: line 1 makes it. Also in line 4.');
});
