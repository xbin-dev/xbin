// hack/chat-commands.test.mjs — xbin's own slash commands (web/chat/commands.js,
// D316): the table, the parse ("only an exact command is a command"), the
// clash rule with a coding agent's advertised commands, aliases, disabled
// reasons, picking a name and /help. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { COMMANDS, SAY, spec, runner, commandMenu, commandOf, typedCommand, pickName, helpOf, helpText } from '../web/chat/commands.js';

const offer = [{ name: 'compact' }, { name: 'clear' }, { name: 'stop', disabled: 'nothing is running' }, { name: 'model' }, { name: 'help' }];
const claude = [{ name: 'compact', description: 'Clear conversation history but keep a summary' }, { name: 'init', description: 'Write a CLAUDE.md' },
  { name: 'review', description: 'Review a pull request', input: { hint: 'pr number' } }];

test('the table: names are unique, aliases name nothing else, every row has words', () => {
  const all = COMMANDS.flatMap((c) => [c.name, ...c.aliases]);
  assert.equal(new Set(all).size, all.length);
  for (const c of COMMANDS) {
    assert.match(c.name, /^[a-z]+$/);
    assert.ok(c.description && !c.description.includes('·'), c.name);
    assert.ok(['none', 'name'].includes(c.args), c.name);
  }
  assert.equal(spec('/NEW').name, 'clear');
  assert.equal(spec('resume').name, 'retry');
  assert.equal(spec('compactly'), null);
  assert.ok(Object.isFrozen(COMMANDS) && Object.isFrozen(COMMANDS[0]));
});

test('commandOf: an exact command is run here, nothing is sent', () => {
  assert.deepEqual(commandOf('/clear', offer, []), { by: 'xbin', name: 'clear', alias: '', args: '', disabled: '' });
  assert.deepEqual(commandOf('/new', offer, []), { by: 'xbin', name: 'clear', alias: 'new', args: '', disabled: '' });
  assert.equal(commandOf('/CLEAR', offer, []).name, 'clear');
  assert.equal(commandOf('/clear ', offer, []).name, 'clear'); // what the menu's pick leaves
  assert.equal(commandOf('/clear \n', offer, []).name, 'clear'); // trailing blanks aside
  assert.deepEqual(commandOf('/model gpt-5.1', offer, []), { by: 'xbin', name: 'model', alias: '', args: 'gpt-5.1', disabled: '' });
  assert.equal(commandOf('/model', offer, []).args, '');
  assert.equal(commandOf('/stop', offer, []).disabled, 'nothing is running'); // listed, said why
});

test('commandOf: everything else is a message, as before', () => {
  for (const s of [
    '/etc/hosts is broken', '/etc/hosts', '/compactly', '/clear please', '/clear\nand then this', '/model which one is best for this?',
    '/model gpt 5', ' /clear', '//clear', '//compact', 'clear', '', '/', '/ clear', 'hi /clear', '/foo', '/learn', // learn: not offered here
    '/stop now', '/model\nsecond line',
  ]) assert.equal(commandOf(s, offer, []), null, JSON.stringify(s));
  assert.equal(commandOf(null, offer, []), null);
  assert.equal(commandOf('/clear', [], []), null); // a surface that offers nothing: today's behaviour
  assert.equal(commandOf('/clear', undefined, undefined), null);
});

test('the coding agent\'s own command wins a clash; xbin\'s is the fallback', () => {
  assert.deepEqual(commandOf('/compact', offer, claude), { by: 'agent', name: 'compact', args: '' });
  assert.deepEqual(commandOf('/compact focus on the tests', offer, claude), { by: 'agent', name: 'compact', args: 'focus on the tests' });
  assert.equal(commandOf('/compact', offer, []).by, 'xbin');
  assert.deepEqual(commandOf('/review 12', offer, claude), { by: 'agent', name: 'review', args: '12' });
  assert.equal(runner('compact', offer, claude), 'agent');
  assert.equal(runner('/clear', offer, claude), 'xbin');
  assert.equal(runner('learn', offer, claude), '');
  // an alias the agent advertises is its own; xbin's command keeps its name
  const oc = [{ name: 'new', description: 'start a new session' }];
  assert.equal(commandOf('/new', offer, oc).by, 'agent');
  assert.equal(commandOf('/clear', offer, oc).by, 'xbin');
  assert.equal(commandOf('/clear', offer, [{ name: '/Clear' }]).by, 'agent'); // its "/" and case aside
});

test('a control of the surface itself stays xbin\'s whatever the agent advertises', () => {
  const own = [{ name: 'stop', description: 'its own stop' }, { name: 'help', description: 'its own help' }, { name: 'model', description: 'its own model' }, { name: 'compact', description: 'its own compact' }];
  const has = ['compact', 'clear', 'stop', 'model', 'help'];
  // /stop must stop the turn now (an agent's own would wait in the queue behind it); /help lists every command here
  assert.equal(commandOf('/stop', has, own).by, 'xbin');
  assert.equal(commandOf('/help', has, own).by, 'xbin');
  assert.equal(commandOf('/stop', [{ name: 'stop', disabled: 'nothing is running' }], own).by, 'xbin'); // …also while it can't run: it says why
  // a picker is the surface's while it has one, the agent's own where it has none
  assert.equal(commandOf('/model', has, own).by, 'xbin');
  assert.deepEqual(commandOf('/model', ['compact', { name: 'model', disabled: 'it offers no model choice' }], own), { by: 'agent', name: 'model', args: '' });
  assert.deepEqual(commandOf('/model', ['compact'], own), { by: 'agent', name: 'model', args: '' }); // not offered here at all
  // what is done to the agent's own context stays the agent's
  assert.equal(commandOf('/compact', has, own).by, 'agent');
  // the menu: one row a name — xbin's for the controls, the agent's for its context; nothing listed twice
  const m = commandMenu(has, own);
  assert.deepEqual(m.map((r) => [r.name, r.xbin]), [['compact', false], ['clear', true], ['stop', true], ['model', true], ['help', true]]);
  const m2 = commandMenu(['compact', { name: 'model', disabled: 'it offers no model choice' }, 'help'], own);
  assert.deepEqual(m2.map((r) => [r.name, r.xbin]), [['compact', false], ['model', false], ['help', true], ['stop', false]]);
});

test('commandMenu: xbin\'s rows first in the table\'s order, the agent\'s in its place, then the agent\'s own', () => {
  const m = commandMenu(offer, claude, { thing: 'session' });
  assert.deepEqual(m.map((r) => [r.name, r.xbin]), [['compact', false], ['clear', true], ['stop', true], ['model', true], ['help', true], ['init', false], ['review', false]]);
  assert.equal(m[0].description, 'Clear conversation history but keep a summary'); // the agent's own words
  assert.equal(m[1].description, 'Start over in a new session with the same settings; this one is kept');
  assert.deepEqual(m[1].aliases, ['new']);
  assert.equal(m[2].disabled, 'nothing is running');
  assert.equal(m[6].hint, 'pr number'); // ACP's input.hint read
  assert.equal(commandMenu(offer, [], {}).find((r) => r.name === 'clear').description, 'Start over in a new conversation with the same settings; this one is kept');
  assert.deepEqual(commandMenu([], claude).map((r) => r.name), ['compact', 'init', 'review']); // nothing offered: the agent's, as before
  assert.deepEqual(commandMenu(['help', 'nope', { name: 'help', disabled: 'x' }], []).map((r) => [r.name, r.disabled]), [['help', '']]); // unknown names dropped, the first offer of a name kept
  assert.deepEqual(commandMenu(offer, [{ name: 'new' }]).find((r) => r.name === 'clear').aliases, []);
  assert.equal(commandMenu([{ name: 'compact', disabled: SAY.noCompact('Gemini') }], [])[0].disabled, 'Gemini has no /compact');
});

test('typedCommand: the xbin row a draft names in full', () => {
  const m = commandMenu(offer, claude);
  assert.equal(typedCommand(m, '/clear').name, 'clear');
  assert.equal(typedCommand(m, '/new ').name, 'clear');
  assert.equal(typedCommand(m, '/model gpt').name, 'model');
  assert.equal(typedCommand(m, '/clear now'), null);
  assert.equal(typedCommand(m, '/compact'), null); // the agent's own
  assert.equal(typedCommand(m, '/cle'), null);
});

test('pickName: exactly one choice, or several, or none', () => {
  const models = [{ value: 'anthropic/claude-sonnet-4-5', name: 'Claude Sonnet 4.5' }, { value: 'anthropic/claude-opus-4-5', name: 'Claude Opus 4.5' }, { value: 'openai/gpt-5.1', name: 'gpt-5.1' }];
  assert.equal(pickName(models, 'gpt-5.1').pick.value, 'openai/gpt-5.1');
  assert.equal(pickName(models, 'GPT_5.1').pick.value, 'openai/gpt-5.1');
  assert.equal(pickName(models, 'opus').pick.value, 'anthropic/claude-opus-4-5');
  assert.equal(pickName(models, 'claudesonnet4.5').pick.value, 'anthropic/claude-sonnet-4-5');
  assert.deepEqual(pickName(models, 'claude').many.map((c) => c.name), ['Claude Sonnet 4.5', 'Claude Opus 4.5']);
  assert.deepEqual(pickName(models, 'llama'), { none: true });
  assert.deepEqual(pickName(models, ''), { none: true });
  const modes = [{ value: 'default', name: 'Default' }, { value: 'acceptEdits', name: 'Accept Edits' }, { value: 'plan', name: 'Plan Mode' }];
  assert.equal(pickName(modes, 'accept-edits').pick.value, 'acceptEdits');
  assert.equal(pickName(modes, 'plan').pick.value, 'plan');
  assert.equal(pickName([{ value: 'x', name: 'Same' }, { value: 'x', name: 'Same' }], 'same').pick.value, 'x'); // one value listed twice is one
});

test('helpOf / helpText: one line each, whose it is, why one can\'t run, how to send a line as it is', () => {
  const h = helpOf(commandMenu(offer, claude), { agentName: 'Claude Code' });
  assert.equal(h.title, 'Commands here');
  assert.deepEqual(h.rows.map((r) => [r.name, r.by]), [['compact', 'Claude Code'], ['clear', 'xbin'], ['stop', 'xbin'], ['model', 'xbin'], ['help', 'xbin'], ['init', 'Claude Code'], ['review', 'Claude Code']]);
  assert.equal(h.rows[2].disabled, 'nothing is running');
  assert.match(h.escape, /\/\/ or a space/);
  const t = helpText(h);
  assert.match(t, /^Commands here\n/);
  assert.match(t, /\/clear \(or \/new\): Start over/);
  assert.match(t, /\/stop: Stop the running turn \(not now: nothing is running\)/);
  assert.match(t, /\/init: Write a CLAUDE.md \(Claude Code\)/);
  assert.ok(!t.includes('·'));
});
