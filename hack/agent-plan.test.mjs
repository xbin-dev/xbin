// hack/agent-plan.test.mjs — the plan review's rules (web/agent-plan-words.js;
// docs/protocol/delegation.md §Plans): which lines start ticked, what a tick
// needs, what is an admin's, what a page that is older than xbind may do.
import test from 'node:test';
import assert from 'node:assert/strict';

const W = await import(new URL('../web/agent-plan-words.js', import.meta.url).href);
const C = await import(new URL('../web/agent-chrome-words.js', import.meta.url).href);

const dice = (o = {}) => ({ id: 'cs', plan: true, state: 'proposed', title: 't', items: [
  { n: 1, kind: 'tile.create', line: 'Create the tile apps/dice from the template Starter (starter) — yours' },
  { n: 2, kind: 'tile.create', line: 'Create the tile apps/assistant from the template AI Agent (agent) — yours' },
  { n: 3, kind: 'binding.set', line: "Bind apps/assistant's llm to xbin:llm", admin: true, deferred: true, needs: [2], warnings: ['SPEND: it spends the quota'] },
  { n: 4, kind: 'binding.set', line: "Bind apps/assistant's mcp to apps/dice", deferred: true, needs: [1, 2] },
  { n: 5, kind: 'agent.start', line: 'Start a tile agent in apps/dice — Codex, in its mode "default"', deferred: true, needs: [1],
    start: { tile: 'apps/dice', provider: 'codex', providerName: 'Codex', mode: 'default', asks: true, prompt: 'Goal: roll_dice.', net: '' } },
], ...o });

test('what starts ticked: never a warned line, an admin\'s line of one\'s own plan, or a line whose needed line is not ticked', () => {
  const cs = dice();
  assert.deepEqual(W.planTicks(cs), [1, 2, 4, 5]);
  // an admin's line is the person's to tick: no switch stands before it — ticking it is the consent
  assert.equal(W.lineState(cs.items[2]), 'ok');
  assert.equal(W.canTick(cs, [1, 2], cs.items[2]), true);
  assert.equal(W.canTick(cs, [1], cs.items[2]), false, 'not without the line it needs');
  assert.equal(W.lineNotes(cs, cs.items[2]).tag, 'admin');
  assert.equal(W.lineNotes(cs, cs.items[2]).why, 'An admin change — applied as you.');
  assert.equal(W.lineNotes(cs, cs.items[0]).why, '');
  // …an admin's line of another kind than a binding starts unticked with no warning too, with what needs it
  const plain = dice();
  plain.items[2] = { ...plain.items[2], kind: 'grant.add', line: 'Let apps/assistant use apps/x as reader', warnings: undefined };
  plain.items[3].needs = [1, 2, 3];
  assert.deepEqual(W.planTicks(plain), [1, 2, 5]);
  // …and an admin's binding with no warning starts ticked, like any line (D279): Apply's recent sign-in is the consent
  const bind = dice();
  bind.items[2].warnings = undefined;
  bind.items[3].needs = [1, 2, 3];
  assert.deepEqual(W.planTicks(bind), [1, 2, 3, 4, 5]);
  assert.equal(W.lineNotes(bind, bind.items[2]).why, 'An admin change — applied as you.', 'it keeps its admin note');
  // a warned creation: what needs it starts unticked with it
  const warned = dice();
  warned.items[0].warnings = ['PUBLIC: x'];
  assert.deepEqual(W.planTicks(warned), [2]);
  assert.equal('optIn' in W.planWords(cs, [1, 2, 4, 5]), false, 'the review offers no switch');
});

test('unticking a line unticks the lines that need it, and says so', () => {
  const cs = dice();
  assert.deepEqual(W.neededBy(cs, 1), [4, 5]);
  assert.deepEqual(W.neededBy(cs, 2), [3, 4]);
  assert.deepEqual(W.setTick(cs, [1, 2, 4, 5], 1, false), [2]);
  assert.deepEqual(W.setTick(cs, [1, 2, 3, 4, 5], 2, false), [1, 5]);
  assert.deepEqual(W.setTick(cs, [1, 2], 5, true), [1, 2, 5]);
  const n = W.lineNotes(cs, cs.items[0]);
  assert.equal(n.neededBy, 'Needed by line 4 and 5 — unticking this unticks them');
  assert.equal(W.lineNotes(cs, cs.items[3]).needs, 'Needs line 1 and 2 — checked again once that exists');
  // through another line
  const chain = { items: [{ n: 1, kind: 'tile.create' }, { n: 2, kind: 'binding.set', needs: [1] }, { n: 3, kind: 'agent.start', needs: [2] }] };
  assert.deepEqual(W.neededBy(chain, 1), [2, 3]);
  // ticks kept across a sign-in still obey the rules
  assert.deepEqual(W.keepTicks(cs, [3, 4, 5]), [], 'kept ticks without the lines they need are dropped');
  assert.deepEqual(W.keepTicks(cs, [1, 2, 3]), [1, 2, 3]);
});

test('anyone who is no admin is offered to ask one', () => {
  const cs = dice();
  const w = W.planWords(cs, [1, 2, 4, 5]);
  assert.equal(w.bar, 'xbin: plan');
  assert.equal(w.heading, 'Your agent proposes 5 changes');
  assert.equal(w.apply, 'Apply 4 changes…');
  assert.equal(w.ask, null);
  // a person who is no admin: the admin line needs one, and is asked once what it needs is applied
  const mine = dice();
  Object.assign(mine.items[2], { needsAdmin: true, warnings: undefined });
  assert.equal(W.lineState(mine.items[2]), 'needs-admin');
  assert.deepEqual(W.planTicks(mine), [1, 2, 4, 5]);
  assert.equal(W.lineNotes(mine, mine.items[2]).tag, 'needs an admin');
  assert.match(W.lineNotes(mine, mine.items[2]).why, /Not yours to apply/);
  let a = W.planWords(mine, [1, 2, 4, 5]);
  assert.equal(a.ask.text, '1 line needs an admin.');
  assert.equal(a.ask.can, false);
  assert.equal(a.ask.why, 'Apply line 2 first: what waits for an admin needs it.');
  mine.items[1].result = 'applied';
  a = W.planWords(mine, []);
  assert.equal(a.ask.can, true);
  assert.equal(a.ask.button, 'Ask an admin');
  mine.items[2].result = 'asked';
  assert.equal(W.planWords(mine, []).ask, null);
  assert.equal(W.askedWords(mine), "1 line was sent to the workspace's admins. You are told here when one of them decides.");
  assert.equal(C.resultOf(mine.items[2]).word, 'sent to an admin');
});

test('a request from another person says who asks; its lines start as any line does', () => {
  const cs = { id: 'a', plan: true, from: 'bob', state: 'proposed', items: [{ n: 1, of: 3, kind: 'binding.set', line: "Bind apps/helper's llm to xbin:llm", admin: true, warnings: ['SPEND: x'] }] };
  const w = W.planWords(cs, []);
  assert.equal(w.bar, 'xbin: request from bob');
  assert.equal(w.heading, 'bob asks for 1 admin change');
  assert.equal(w.reject, 'Decline');
  assert.equal(W.lineState(cs.items[0]), 'ok');
  assert.deepEqual(W.planTicks(cs), [], 'a warned line starts unticked for the admin too');
  assert.deepEqual(W.planTicks({ ...cs, items: [{ ...cs.items[0], warnings: [] }] }), [1], 'an admin opened a request to apply it: its lines start ticked');
  assert.equal(W.lineNotes(cs, cs.items[0]).why, 'An admin change — applied as you.');
  assert.equal(C.needChangeTitle(cs).title, 'bob asks for 1 admin change');
  assert.equal(C.needChangeTitle(dice()).title, 'A plan of 5 changes');
});

test('a kind this page does not know is shown and never ticked', () => {
  const cs = dice();
  cs.items.push({ n: 6, kind: 'tile.frobnicate', line: 'Frobnicate the tile apps/dice' });
  assert.equal(W.lineState(cs.items[5]), 'unknown');
  assert.equal(W.canTick(cs, [1, 2], cs.items[5]), false);
  assert.ok(!W.planTicks(cs).includes(6));
  assert.deepEqual(W.keepTicks(cs, [6]), []);
  assert.match(W.lineNotes(cs, cs.items[5]).why, /does not know this kind of change/);
  // a blocked line, and one already decided
  cs.items[0].blocked = 'a tile is there';
  assert.equal(W.lineState(cs.items[0]), 'blocked');
  assert.deepEqual(W.planTicks(cs), [2]);
});

test('a start line is drawn as the single start is: only xbind\'s word that the mode asks says it asks; either is a fact (D251)', () => {
  const cs = dice();
  let r = W.startRows(cs.items[4]);
  assert.equal(r.mode.tag, 'asks before acting');
  assert.equal(r.brief, 'Goal: roll_dice.');
  assert.match(r.agent, /^Codex/);
  cs.items[4].start.asks = 'yes';
  r = W.startRows(cs.items[4]);
  assert.equal(r.mode.tag, 'acts without asking');
  assert.equal(r.mode.tone, '', 'a fact, never a warning');
  assert.equal(W.startRows({}).brief, '');
  assert.equal(C.kindTag('agent.start'), 'tile agent');
  assert.equal(C.kindTag('tile.create'), 'new tile');
});

test('the review closes itself only when every chosen line was applied and nothing is left to do', () => {
  const done = (results, o = {}) => { const cs = dice({ state: 'applied', ...o }); results.forEach((r, i) => { cs.items[i].result = r; }); return cs; };
  assert.equal(W.closesItself(done(['applied', 'applied', 'applied', 'applied', 'applied']), [1, 2, 3, 4, 5]), true);
  assert.equal(W.closesItself(done(['applied', 'applied', 'rejected', 'applied', 'applied']), [1, 2, 4, 5]), true, 'a line left out by choice is no failure');
  assert.equal(W.closesItself(done(['applied', 'applied', 'rejected', 'applied', 'failed']), [1, 2, 4, 5]), false, 'a failure stays open');
  assert.equal(W.closesItself(done(['applied', 'stale', 'rejected', 'skipped', 'skipped']), [1, 2, 4, 5]), false);
  assert.equal(W.closesItself(done(['applied', 'applied', 'blocked', 'applied', 'applied']), [1, 2, 3, 4, 5]), false, 'a chosen line xbind blocked');
  const waits = done(['applied', 'applied', '', 'applied', 'applied']);
  Object.assign(waits.items[2], { needsAdmin: true, result: undefined });
  assert.equal(W.closesItself(waits, [1, 2, 4, 5]), false, 'a line still to send to an admin: Ask an admin is on the results');
  waits.items[2].result = 'asked';
  assert.equal(W.closesItself(waits, [1, 2, 4, 5]), true);
  assert.equal(W.closesItself(done(['applied', 'applied', 'applied', 'applied', 'applied'], { from: 'bob' }), [1, 2, 3, 4, 5]), false, 'a request from someone else has no card of the admin\'s to close into');
  assert.equal(W.closesItself(done(['applied', 'applied', 'applied', 'applied', 'applied'], { undoOf: 'x' }), [1, 2, 3, 4, 5]), false);
  assert.equal(W.closesItself({ id: 'x', state: 'applied', items: [{ n: 1, kind: 'grant.add', result: 'applied' }] }, [1]), false, 'an admin change set (no plan) keeps its Done');
  assert.equal(W.closesItself(done(['rejected', 'rejected', 'rejected', 'rejected', 'rejected']), []), false);
  assert.ok(W.PLAN_CLOSE_MS >= 1000);
});

test('a line that waits: approved, xbin\'s to apply — the review closes itself, the results and Needs you say what it waits for', () => {
  const cs = dice({ state: 'applied' });
  ['applied', 'applied', 'applied', 'waiting', 'applied'].forEach((r, i) => { cs.items[i].result = r; });
  cs.items[3].wait = { component: 'apps/assistant', slot: 'mcp', tile: 'apps/dice', kind: 'http', service: 'mcp', role: 'reader', until: '2026-11-17T10:00:00Z' };
  assert.equal(W.closesItself(cs, [1, 2, 3, 4, 5]), true, 'nothing is left for the person to do');
  assert.equal(W.waitingWords(cs), '1 line waits: xbin applies it by itself once the tile declares what you approved. Rejecting the plan from here cancels it.');
  assert.deepEqual([C.resultOf(cs.items[3]).word, C.resultOf(cs.items[3]).tone], ['waiting', 'warn']);
  assert.equal(C.resultOf(cs.items[3]).text, 'xbin applies it by itself once apps/dice provides mcp; nothing is bound until then.');
  const now = Date.parse('2026-11-16T10:00:00Z');
  const row = C.needs({ changesets: [cs] }, now)[0];
  assert.deepEqual([row.kind, row.waits, row.action], ['changeset', true, 'Open']);
  assert.match(row.title, /^Waiting: Bind apps\/assistant's mcp to apps\/dice$/);
  assert.equal(row.parts.length, 2);
  assert.equal(row.parts[0], 'xbin applies it once apps/dice provides mcp');
  assert.match(row.parts[1], /^lapses in /);
  // held: the tile declared something else than was approved
  cs.items[3].wait.held = 'apps/dice declares mcp for the role "writer": what you approved is the role reader';
  assert.match(C.resultOf(cs.items[3]).text, /^Not bound — apps\/dice declares mcp for the role "writer"/);
  const held = C.needs({ changesets: [cs] }, now)[0].parts;
  assert.equal(held[0], 'not bound — apps/dice declares mcp for the role "writer": what you approved is the role reader', 'the person reads the whole mismatch in Needs you');
  assert.match(held[1], /^lapses in /);
  // ended
  Object.assign(cs.items[3], { result: 'lapsed', error: 'apps/dice did not provide mcp within 24 hours of the plan being applied: nothing was bound' });
  assert.deepEqual([C.resultOf(cs.items[3]).word, C.resultOf(cs.items[3]).text], ['lapsed — never applied', cs.items[3].error]);
  assert.equal(C.needs({ changesets: [cs] }, now).length, 0);
  assert.equal(W.waitingWords(cs), '');
});

test('an admin\'s bindings start ticked, every other admin kind and every warned line unticked (D279)', () => {
  const line = (n, kind, o = {}) => ({ n, kind, line: `line ${n}`, admin: true, ...o });
  const cs = { id: 'a', plan: true, state: 'proposed', items: [
    line(1, 'binding.set'), line(2, 'binding.remove'), line(3, 'binding.set', { warnings: ['PUBLIC: x'] }), line(4, 'grant.add'), line(5, 'grant.revoke'),
    line(6, 'org.share'), line(7, 'limits.set'), line(8, 'access.set'), line(9, 'builtin.update'), line(10, 'binding.set', { needsAdmin: true }),
    line(11, 'binding.set', { needs: [4] }), line(12, 'tile.create', { admin: false }),
  ] };
  assert.deepEqual(W.planTicks(cs), [1, 2, 12], 'a binding that needs an unticked line waits for it; one that needs an admin is never ticked');
  assert.deepEqual([...W.ADMIN_TICKED], ['binding.set', 'binding.remove']);
  // a request from another person: all its lines start as any line does
  assert.deepEqual(W.planTicks({ ...cs, from: 'bob' }), [1, 2, 4, 5, 6, 7, 8, 9, 11, 12]);
});

test('what a waiting line waits for: a provide, or a slot its tile is still to declare (D279)', () => {
  const R = C;
  const until = '2026-12-06T10:00:00Z';
  const provide = { component: 'apps/assistant', slot: 'mcp', tile: 'apps/dice', kind: 'http', service: 'mcp', role: 'reader', until };
  const slot = { on: 'slot', component: 'apps/bot', slot: 'crm', tile: 'apps/crm', kind: 'http', service: '', role: 'reader', until };
  assert.equal(R.waitWhat(provide), 'apps/dice provides mcp');
  assert.equal(R.waitWhat(slot), 'apps/bot declares the slot crm');
  assert.equal(R.waitText({ result: 'waiting', wait: slot }), 'xbin applies it by itself once apps/bot declares the slot crm; nothing is bound until then.');
  assert.equal(R.waitText({ result: 'waiting', wait: { ...slot, held: 'apps/bot declares crm as a net slot: what you approved is an http slot bound to apps/crm' } }),
    'Not bound — apps/bot declares crm as a net slot: what you approved is an http slot bound to apps/crm. xbin applies it once apps/bot declares the slot crm as you approved it.');
  assert.equal(R.waitText({ result: 'waiting', wait: provide }), 'xbin applies it by itself once apps/dice provides mcp; nothing is bound until then.', 'a provide wait reads as before');
  const decided = { id: 'p', plan: true, state: 'applied', decided: '2026-12-05T10:00:00Z', created: '2026-12-05T09:00:00Z', items: [
    { n: 1, kind: 'binding.set', line: "Bind apps/assistant's mcp to apps/dice", result: 'waiting', wait: provide },
    { n: 2, kind: 'binding.set', line: "Bind apps/bot's crm to apps/crm", result: 'waiting', wait: slot }] };
  assert.equal(W.waitingWords(decided), '2 lines wait: xbin applies them by itself once the tile declares what you approved. Rejecting the plan from here cancels them.');
  assert.equal(W.waitingWords({ items: [decided.items[1]] }), '1 line waits: xbin applies it by itself once the tile declares what you approved. Rejecting the plan from here cancels it.');
  const now = Date.parse('2026-12-05T11:00:00Z');
  const rows = R.needs({ changesets: [decided] }, now);
  assert.deepEqual(rows.map((r) => [r.title, r.parts]), [
    ["Waiting: Bind apps/assistant's mcp to apps/dice", ['xbin applies it once apps/dice provides mcp', 'lapses in 23 h']],
    ["Waiting: Bind apps/bot's crm to apps/crm", ['xbin applies it once apps/bot declares the slot crm', 'lapses in 23 h']]]);
});

test('the person\'s pick of a binding\'s provider (D280): where it is offered, how a picked line is judged, what Apply sends, what is said', () => {
  const pk = (it = {}) => ({ n: 4, kind: 'binding.set', line: "Bind apps/assistant's mcp to apps/dice", deferred: true, needs: [1, 2], pickable: true,
    args: { component: 'apps/assistant', slot: 'mcp', provider: 'apps/dice' }, ...it });
  const cs = dice({ agent: 'xbin/wsagent' });
  cs.items[3] = pk();
  // offered on xbind's pickable line of the person's own plan, undecided — never a request from another person, an undo, a line of another kind
  assert.equal(W.pickable(cs, cs.items[3]), true);
  for (const [why, set, it] of [['a request', { ...cs, from: 'bob' }, cs.items[3]], ['an undo xbind made', { ...cs, agent: '' }, cs.items[3]], ['not a plan', { ...cs, plan: false }, cs.items[3]],
    ['not marked', cs, pk({ pickable: false })], ['decided', cs, pk({ result: 'applied' })], ['another kind', cs, { ...pk(), kind: 'binding.remove' }]]) assert.equal(W.pickable(set, it), false, why);
  // a picked line is judged as xbind described it with the picked tile: the tick stays, a warned or blocked one is unticked with what needs it
  const ticks = W.planTicks(cs);
  assert.deepEqual(ticks, [1, 2, 4, 5]);
  const fine = { provider: 'apps/dice2', pin: 'p1', item: pk({ line: "Bind apps/assistant's mcp to apps/dice2", args: { component: 'apps/assistant', slot: 'mcp', provider: 'apps/dice2' } }) };
  const warned = { provider: 'apps/pw', pin: 'p2', item: pk({ line: "Bind apps/assistant's mcp to apps/pw", warnings: ['apps/pw holds xbin: …'] }) };
  const blocked = { provider: 'apps/multi', pin: 'p3', item: pk({ line: "Bind apps/assistant's mcp to apps/multi", blocked: 'apps/multi provides several http services (a, b): …' }) };
  assert.deepEqual(W.pickedTicks(W.withPicks(cs, { 4: fine }), ticks, 4), [1, 2, 4, 5]);
  assert.deepEqual(W.pickedTicks(W.withPicks(cs, { 4: warned }), ticks, 4), [1, 2, 5]);
  assert.deepEqual(W.pickedTicks(W.withPicks(cs, { 4: blocked }), ticks, 4), [1, 2, 5]);
  assert.equal(W.canTick(W.withPicks(cs, { 4: blocked }), [1, 2], W.withPicks(cs, { 4: blocked }).items[3]), false);
  assert.deepEqual(W.pickedTicks(W.withPicks(cs, { 4: warned }), [1, 2, 5], 4), [1, 2, 5], 'an unticked line stays unticked');
  assert.deepEqual(W.pickedTicks(cs, ticks, 4, false), [1, 2, 4, 5], 'the proposed one put back keeps its tick');
  assert.equal(W.withPicks(cs, { 4: fine }).items[3].line, "Bind apps/assistant's mcp to apps/dice2");
  assert.equal(W.withPicks(cs, {}), cs);
  // what Apply sends: the ticked lines' picks, provider and pin
  assert.deepEqual(W.pickBody({ 4: fine }, [1, 2, 4, 5]), { 4: { provider: 'apps/dice2', pin: 'p1' } });
  assert.deepEqual(W.pickBody({ 4: fine }, [1, 2, 5]), {});
  // the list's rows: the marks are separate words; the proposed one marked
  assert.deepEqual(W.pickRow({ provider: 'apps/dice', line: 'Bind …' }, 'apps/dice').marks, ['proposed']);
  assert.deepEqual(W.pickRow({ provider: 'apps/x', line: 'Bind …', admin: true, waits: true }, 'apps/dice').marks, ['admin', 'waits']);
  assert.deepEqual(W.pickRow({ provider: 'apps/y', needsAdmin: true, admin: true, blocked: 'no' }, 'apps/dice').marks, ['needs an admin', 'can’t be applied']);
  // what is said of a picked line, on the web and in the app
  const done = pk({ result: 'applied', picked: true, line: "Bind apps/assistant's mcp to apps/dice2", args: { provider: 'apps/dice2' }, proposed: { component: 'apps/assistant', slot: 'mcp', provider: 'apps/dice' } });
  assert.equal(W.proposedOf(done), 'apps/dice');
  assert.equal(W.proposedOf(pk()), 'apps/dice');
  assert.equal(W.proposedOf(pk({ args: { providers: ['apps/one'] } })), 'apps/one');
  assert.equal(W.pickedLine(done), 'Changed by you — your agent proposed apps/dice');
  assert.equal(W.pickedLine(pk()), '');
  assert.equal(W.appPickWord(done), 'changed on the web');
  assert.equal(W.appPickFoot(cs), 'A binding can be changed on the web before you apply.');
  assert.equal(W.appPickFoot(dice()), '');
  assert.equal(W.PICK.change, 'Change…');
  assert.equal(W.PICK.use, 'Use the proposed one');
  // the log's row (What my agent did)
  assert.deepEqual(C.did({ class: 'changeset:binding.set', status: 200, picked: true, proposed: 'apps/dice' }).detail, ['binding', 'you changed it (your agent proposed apps/dice)']);
  assert.deepEqual(C.did({ class: 'changeset:binding.set', status: 200 }).detail, ['binding']);
  assert.deepEqual(C.did({ class: 'changeset:binding.set', status: 500 }).detail, ['binding', 'failed']);
});

test('the tiles an Apply created: its applied tile.create lines among those chosen (D281)', () => {
  const cs = dice({ items: [
    { n: 1, kind: 'tile.create', result: 'applied', out: { path: 'apps/dice' } },
    { n: 2, kind: 'tile.create', result: 'failed' },
    { n: 3, kind: 'tile.create', result: 'applied', out: { path: 'apps/old' } },
    { n: 4, kind: 'agent.start', result: 'applied', out: { session: 's1' } }] });
  assert.deepEqual(W.createdTiles(cs, [1, 2, 4]), ['apps/dice']);
  assert.deepEqual(W.createdTiles(cs, []), []);
});

// ---- imported tiles (D291): the five kinds as xbind words them (docs/protocol/delegation.md §Change sets) ----
const imports = (o = {}) => ({ id: 'pi', plan: true, state: 'proposed', title: 't', items: [
  { n: 1, kind: 'tile.import', args: { source: 'github.com/acme/tiles/calendar' }, line: "Import the tile apps/calendar from github.com/acme/tiles/calendar — it follows the repository's version tags, or its default branch when it has none",
    beforeText: 'nothing at apps/calendar', afterText: 'a new tile, yours', notes: ["CODE: it runs that repository's code, and its later versions as they are published"] },
  { n: 2, kind: 'import.update', args: { tile: 'apps/crm' }, line: 'Update apps/crm to v1.3.0', beforeText: 'runs v1.2.0', afterText: 'runs v1.3.0' },
  { n: 3, kind: 'import.settings', args: { tile: 'apps/crm', mode: 'notify' }, line: 'apps/crm: tell me about updates instead of installing them' },
  { n: 4, kind: 'import.attach', args: { tile: 'apps/notes', source: 'github.com/acme/mono/tiles/notes' }, line: "apps/notes follows github.com/acme/mono/tiles/notes from now on: main runs that repository's code, and updates with it",
    beforeText: 'runs its own code', notes: ["CODE: it runs that repository's code, and its later versions as they are published"] },
  { n: 5, kind: 'import.detach', args: { tile: 'apps/wiki' }, line: 'apps/wiki stops following github.com/acme/wiki; it keeps running v2.0.0', beforeText: 'follows github.com/acme/wiki, runs v2.0.0', afterText: 'an ordinary tile, runs v2.0.0' },
], ...o });

test('imported tiles (D291, D294): known kinds, their tags — and every line starts ticked: an import\'s CODE: is a note, not a warning', () => {
  const cs = imports();
  for (const it of cs.items) assert.equal(W.lineState(it), 'ok', it.kind);
  assert.deepEqual(cs.items.map((it) => C.kindTag(it.kind)), ['import', 'update', 'settings', 'follow', 'stop following']);
  assert.deepEqual(W.planTicks(cs), [1, 2, 3, 4, 5], 'preselected, one click is sacred: the import and the follow start ticked, their CODE: note shown');
  assert.equal(W.NEVER_TICKED, undefined, 'no kind is kept unticked for what it is');
  assert.deepEqual(W.planTicks({ ...cs, from: 'bob' }), [1, 2, 3, 4, 5], 'an admin\'s copy of another person\'s request: the same');
  // a client older than the notes, or an xbind that sends none: the line shows, ticked, without the note
  const bare = imports();
  bare.items[0] = { ...bare.items[0], notes: undefined };
  assert.deepEqual(W.planTicks(bare), [1, 2, 3, 4, 5]);
  // a warning still unticks — whatever the kind (an xbind's REVIEW: on an update, say)
  const warned = imports();
  warned.items[0] = { ...warned.items[0], warnings: ["CODE: it runs that repository's code"] };
  warned.items[1] = { ...warned.items[1], warnings: ['REVIEW: v1.3.0 asks for another partition mode — xbin didn\'t install it by itself for that reason'] };
  assert.deepEqual(W.planTicks(warned), [3, 4, 5]);
  // the person unticks one: the others stay, and only those are applied
  assert.deepEqual(W.setTick(cs, W.planTicks(cs), 1, false), [2, 3, 4, 5]);
  // a line the person can't apply is never ticked; an import's own refusal is said as xbind says it
  const st = imports();
  st.items[1] = { ...st.items[1], blocked: 'it is pinned: it never updates — change what it follows first' };
  st.items[2] = { ...st.items[2], admin: true, needsAdmin: true };
  st.items[4] = { ...st.items[4], admin: true, needsAdmin: true };
  assert.deepEqual([W.lineState(st.items[1]), W.lineState(st.items[2]), W.lineState(st.items[4])], ['blocked', 'needs-admin', 'needs-admin']);
  assert.deepEqual(W.planTicks(st), [1, 4], 'only the lines the person can apply');
  // their notes and warnings: caps tags with icons of the chrome's set
  assert.deepEqual(C.warning(cs.items[0].notes[0]), { tag: 'CODE', icon: 'code', text: "it runs that repository's code, and its later versions as they are published" });
  assert.deepEqual(C.warning('REVIEW: v1.3.0 asks for another partition mode — xbin didn\'t install it by itself for that reason'),
    { tag: 'REVIEW', icon: 'eye', text: 'v1.3.0 asks for another partition mode — xbin didn\'t install it by itself for that reason' });
});

test('imported tiles (D291), lines that disable or delete a tile (D353): an Apply names the newer kinds — one constant, the store sends it', async () => {
  assert.deepEqual([...W.NEWER_KINDS], ['access.set', 'builtin.update', 'tile.import', 'import.update', 'import.settings', 'import.attach', 'import.detach', 'tile.disable', 'tile.delete',
    'screen.new', 'screen.layout', 'screen.set']);
  for (const k of W.NEWER_KINDS) assert.ok(W.PLAN_KINDS.includes(k), `${k} is a kind this chrome draws`);
  const { readFile } = await import('node:fs/promises');
  const src = await readFile(new URL('../web/agent-chrome-store.js', import.meta.url), 'utf8');
  assert.match(src, /import \{ NEWER_KINDS \} from '\/vendor\/agent-plan-words\.js';/);
  assert.match(src, /knows: \[\.\.\.NEWER_KINDS, 'notes'\]/, 'the approve body takes the constant, never a list of its own — and says it shows notes (the review of 2026-12-07)');
  assert.doesNotMatch(src, /knows: \['access\.set'/);
});

test('screens (D362): the three kinds are drawn and ticked like any line — a shared screen\'s starts unticked; their tags and log rows', () => {
  const outline = 'Side by side:\n  apps/notes (size 2)\n  One above the other:\n    apps/crm\n    apps/mail';
  const cs = { id: 'cs_s', plan: true, state: 'proposed', items: [
    { n: 1, kind: 'tile.create', args: { path: 'apps/notes' }, line: 'Create the tile apps/notes', after: { path: 'apps/notes' } },
    { n: 2, kind: 'screen.new', args: { name: 'Sales', layout: { row: [] } }, line: 'Add the screen “Sales” to your screens: Tiled, 3 tiles', needs: [1], deferred: true,
      before: null, after: { tiles: ['apps/notes', 'apps/crm', 'apps/mail'] }, afterText: outline },
    { n: 3, kind: 'screen.layout', args: { screen: 'org/sales/s1', layout: [] }, line: 'Arrange the screen “Support” of Sales: adds apps/crm',
      warnings: ['SHARED: everyone in Sales sees this screen: the change is theirs too'], before: { tiles: [] }, after: { tiles: ['apps/crm'] }, afterText: 'apps/crm' },
    { n: 4, kind: 'screen.set', args: { screen: 'me/home', name: 'Start' }, line: 'Rename your screen “Home” to “Start”', before: { name: 'Home', mode: 'tiled' }, after: { name: 'Start', mode: 'tiled' } },
  ] };
  for (const k of ['screen.new', 'screen.layout', 'screen.set']) assert.ok(W.knownKind(k) && W.NEWER_KINDS.includes(k), `${k}: drawn, and named in an Apply's knows`);
  assert.deepEqual(cs.items.map(W.lineState), ['ok', 'ok', 'ok', 'ok']);
  assert.deepEqual(W.planTicks(cs), [1, 2, 4], 'the person\'s own screens start ticked; a line on a screen others see waits for its tick');
  assert.deepEqual(W.setTick(cs, W.planTicks(cs), 1, false), [4], 'unticking the new tile unticks the screen that places it');
  assert.equal(C.stateText(cs.items[1], 'after'), outline, 'the outline is xbind\'s, as it wrote it (the review keeps its line breaks, in monospace)');
  assert.equal(C.stateText(cs.items[3], 'after'), 'mode: "tiled", name: "Start"');
  assert.deepEqual(['screen.new', 'screen.layout', 'screen.set'].map(C.kindTag), ['new screen', 'screen layout', 'screen']);
  const row = C.did({ ts: '2026-12-18T10:00:00Z', method: 'PUT', path: '/api/xbin/prefs/layout', class: 'changeset:screen.new', status: 200 });
  assert.deepEqual([row.text, row.detail], ['Changed a screen as you', ['new screen']]);
  assert.equal(C.did({ ts: '2026-12-18T10:00:00Z', class: 'changeset:grant.add', status: 200 }).text, 'Applied an admin change as you');
  // a page from before these kinds shows the line and can't tick it — and says why
  const old = { ...cs.items[1], kind: 'screen.move' };
  assert.equal(W.lineState(old), 'unknown');
  assert.match(W.lineNotes(cs, old).why, /older than this xbin/);
});

test('screens (D362): what an Apply here made or arranged goes to the shell — its own applied lines only', () => {
  const cs = { items: [
    { n: 1, kind: 'tile.create', result: 'applied', out: { path: 'apps/notes' } },
    { n: 2, kind: 'screen.new', result: 'applied', out: { screen: 'me/s1' }, after: { tiles: ['apps/notes', 'apps/crm'] } },
    { n: 3, kind: 'screen.layout', result: 'applied', out: { screen: 'org/sales/o1' }, after: { tiles: ['apps/crm'], others: 2 } },
    { n: 4, kind: 'screen.set', result: 'applied', out: { screen: 'me/home' }, after: { name: 'Start', mode: 'tiled' } },
    { n: 5, kind: 'screen.layout', result: 'waiting', after: { tiles: ['apps/x'] } },
    { n: 6, kind: 'screen.new', result: 'applied', out: { screen: 'me/s9' }, after: { tiles: ['apps/y'] } },
  ] };
  assert.deepEqual(W.appliedScreens(cs, [1, 2, 3, 4, 5]), [{ ref: 'me/s1', tiles: ['apps/notes', 'apps/crm'] }, { ref: 'org/sales/o1', tiles: ['apps/crm'] }],
    'made or arranged (not a rename), applied by this Apply, chosen in it — never a line that waits, nor one another Apply chose');
  assert.deepEqual(W.createdTiles(cs, [1, 2]), ['apps/notes'], 'the created tile still goes too: a shell from before opens it on the screen in view (D281)');
  assert.deepEqual(W.appliedScreens({ items: [{ n: 1, kind: 'screen.new', result: 'applied', out: {} }] }, [1]), [], 'no ref, nothing to show');
});

test('imported tiles (D291): what an applied line made, from xbind\'s out — and the imported tile opens as a created one does', () => {
  const done = (it, out) => ({ ...it, result: 'applied', out });
  const cs = imports();
  const imp = done(cs.items[0], { path: 'apps/calendar' });
  assert.equal(C.resultOf(imp).text, 'Imported as apps/calendar.');
  assert.equal(C.resultOf(done(cs.items[0], { path: 'apps/calendar', pendingGrants: [{ from: 'apps/calendar', target: 'apps/contacts', role: 'reader' }] })).text,
    'Imported as apps/calendar. What its code asks for waits for an approval: apps/contacts as reader.');
  assert.equal(C.importText(done(cs.items[0], { path: 'apps/calendar', pendingGrants: [{ from: 'apps/calendar', target: 'apps/contacts', role: 'reader' },
    { from: 'apps/calendar', target: 'apps/mail', role: 'writer' }, { from: 'apps/calendar', target: 'apps/files', role: 'reader' }] })),
  'Imported as apps/calendar. What its code asks for waits for 3 approvals: apps/contacts as reader, apps/mail as writer and apps/files as reader.');
  assert.equal(C.resultOf(done(cs.items[1], { tile: 'apps/crm', deploy: 12, version: 'v1.3.0' })).text, 'Installing v1.3.0 in apps/crm (deploy 12): main moves to it once it is healthy.');
  assert.equal(C.resultOf(done(cs.items[1], { tile: 'apps/crm', deploy: 12, version: '3f2a1c9', held: true })).text, 'Rolling apps/crm back to 3f2a1c9 (deploy 12); updates are held there.');
  assert.equal(C.resultOf(done(cs.items[2], { tile: 'apps/crm' })).text, 'Changed how apps/crm is updated.');
  assert.equal(C.resultOf(done(cs.items[2], { tile: 'apps/crm' })).word, 'applied');
  assert.equal(C.resultOf(done(cs.items[3], { tile: 'apps/notes', deploy: 4 })).text,
    "apps/notes follows the repository now: its version is deploying to main (deploy 4), and apps/notes stays as it was if that deploy doesn't go through.");
  assert.equal(C.resultOf(done(cs.items[3], { tile: 'apps/notes' })).text, 'apps/notes follows the repository now.');
  assert.equal(C.resultOf(done(cs.items[4], { tile: 'apps/wiki' })).text, 'apps/wiki stopped following its repository: it keeps running the version it ran.');
  // nothing said that xbind didn't: no out, not applied, another kind, or an out that names nothing
  for (const it of [cs.items[0], { ...cs.items[1], result: 'failed', error: 'x', out: { tile: 'apps/crm', version: 'v1.3.0' } }, done(cs.items[2], null), done(cs.items[0], {}),
    done(cs.items[1], { tile: 'apps/crm' }), done({ n: 9, kind: 'tile.create' }, { path: 'apps/x' })]) assert.equal(C.importText(it), '', JSON.stringify(it));
  // the review hands the imported tile to the shell, as it does a created one (D281)
  const ap = imports({ items: [imp, { ...done(cs.items[1], { tile: 'apps/crm', deploy: 12, version: 'v1.3.0' }) }, { n: 3, kind: 'tile.create', result: 'applied', out: { path: 'apps/dice' } }] });
  assert.deepEqual(W.createdTiles(ap, [1, 2, 3]), ['apps/calendar', 'apps/dice']);
  assert.deepEqual(W.createdTiles(ap, [2]), [], 'an update opens nothing');
});
