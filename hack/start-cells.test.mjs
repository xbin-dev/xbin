// hack/start-cells.test.mjs — what the tile window's start screen says, as
// data (web/start-cells.js, D439): one line that tells a cell from its
// neighbours, why one isn't offered here in a few words (over xbind's own
// sentences), the order, and where an arrow key goes. What it looks like is
// the harness's startScreen pass.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { startCells, agentCell, shellCell, runsOn, whyShort, whyOff, kindKey, gridStep } from '../web/start-cells.js';

const P = (id, name, use, extra = {}) => ({ id, name, ...(use ? { llm: { use, connector: true } } : {}), ...extra });
const go = (f) => readFileSync(new URL(`../internal/${f}`, import.meta.url), 'utf8');

test('a cell: its name, one line of its own, all of it in its title', () => {
  assert.deepEqual(['connector', 'own-first', 'own', 'signin', 'x'].map((use) => runsOn({ llm: { use } })), ['workspace connector', 'sign-in or connector', 'your sign-in', 'needs a sign-in', '']);
  const c = agentCell(P('codex', 'Codex', 'own-first'), { vm: true, target: 'target: main', last: 'agent:codex' });
  assert.deepEqual([c.key, c.name, c.fact, c.last, c.off], ['agent:codex', 'Codex', 'sign-in or connector', true, '']);
  assert.equal(c.title, 'Codex: your sign-in, else offered: workspace connector, in a VM sandbox, target: main');
  assert.equal(shellCell({ target: 'target: dev' }).title, 'Bash: a shell in the sandbox, target: dev');
  assert.equal(agentCell(P('claude', 'Claude Code')).title, 'Claude Code');
  assert.ok(!startCells([P('a', 'A', 'own')], [], { vm: true, target: 'target: main' }).some((x) => /coding agent|·|VM|target/.test(x.fact)), 'what is the same on every cell is on none');
});

test('the grid: Bash, what can start, then what is not offered; Bash has a line where its neighbours do', () => {
  const off = { ...P('amp', 'Amp'), unavailable: 'This workspace allows these coding agents only: claude (not amp)' };
  const g = startCells([P('claude', 'Claude Code', 'own'), P('x', 'X', 'unavailable'), P('gemini', 'Gemini CLI', 'signin')], [off], { last: 'shell' });
  assert.deepEqual(g.map((c) => [c.name, !!c.off, c.last]), [['Bash', false, true], ['Claude Code', false, false], ['Gemini CLI', false, false], ['X', true, false], ['Amp', true, false]]);
  assert.equal(g[0].fact, 'shell');
  assert.equal(startCells([P('claude', 'Claude Code')], [off])[0].fact, '');
  assert.equal(startCells([], [], { lines: true })[0].fact, 'shell', 'while they load');
  assert.deepEqual(startCells([P('claude', 'Claude Code')], [], { shell: false }).map((c) => c.name), ['Claude Code']);
  assert.equal(agentCell(off, { last: 'agent:amp' }).last, false, 'what can\'t be started is not the one to start again');
});

test('why not: xbind\'s sentences in a few words, the sentence in the title', () => {
  const lead = "Finance allows private models only (this tile is under Finance by its share apps/*), so a coding agent here runs on the workspace's LLM connector — and gemini can't: its CLI speaks Google's wire only";
  const said = {
    [lead]: 'Finance: private models only',
    "Devs allows these models only: a, b, so a coding agent here runs on the workspace's LLM connector — and x can't: y": 'Devs: none of its models',
    'Finance allows no coding agents': 'not allowed by Finance',
    'apps/shop: Finance allows no coding agents': 'shop: not allowed by Finance',
    'This workspace allows these coding agents only: claude (not codex)': 'not allowed here',
    "This workspace runs coding agents on its LLM connector only — and claude can't: this xbind has no LLM connector set up": 'workspace connector only',
    "xbin Agent runs on the workspace's language models, and none is connected: an admin connects one in the admin console (workspace, then LLM) or with bx llm upstream add.": 'no model connected',
    "xbin Agent runs on the workspace's language models, and the LLM connector is switched off for coding agents: an admin switches it on with bx llm sessions agents=on.": 'models off for coding agents',
    "xbin Agent has no model to run on, as the workspace's LLM connector offers none you may use here: an admin sets one for coding agents with bx llm default set <model> --role harness.": 'no model you may use here',
    "xbin Agent isn't available: this xbind was built without it.": 'not available here',
    'something new': 'something new',
  };
  for (const [why, short] of Object.entries(said)) assert.equal(whyShort(why), short);
  assert.equal(agentCell({ ...P('gemini', 'Gemini CLI'), unavailable: lead }).title, `Gemini CLI isn’t offered here: ${lead}`);
  assert.equal(whyOff(P('x', 'X', 'unavailable', { llm: { use: 'unavailable', note: 'no model' } })), 'no model');
  // …and they are still what xbind says
  const src = go('agentpolicy/check.go') + go('term/agentprog.go');
  for (const s of ['allows no coding agents', 'allows these coding agents only: ', 'allows private models only', 'allows no models', 'allows these models only: ', 'This workspace runs coding agents on its LLM connector only',
    'and none is connected: ', 'the LLM connector is switched off for coding agents: ', ' has no model to run on, ', " isn't available: "]) assert.ok(src.includes(s), s);
});

test('the remembered choice names a cell', () => {
  assert.deepEqual([kindKey({ kind: 'shell' }), kindKey({ kind: 'agent', provider: 'codex' }), kindKey({ kind: 'agent' }), kindKey(null)], ['shell', 'agent:codex', '', '']);
});

test('the arrows: along the row and on, up and down to the nearest of the next row, no wrap', () => {
  const at = Array.from({ length: 7 }, (_, i) => ({ x: (i % 3) * 200, y: Math.floor(i / 3) * 56 })); // three columns, a last row of one
  const step = (i, k) => gridStep(at, i, k);
  assert.deepEqual([step(0, 'ArrowRight'), step(2, 'ArrowRight'), step(6, 'ArrowRight'), step(0, 'ArrowLeft')], [1, 3, -1, -1]);
  assert.deepEqual([step(1, 'ArrowDown'), step(5, 'ArrowDown'), step(6, 'ArrowUp'), step(1, 'ArrowUp'), step(6, 'ArrowDown')], [4, 6, 3, -1, -1]);
  assert.deepEqual([step(4, 'Home'), step(4, 'End'), step(0, 'Home'), step(4, 'a'), step(9, 'ArrowUp')], [0, 6, -1, -1, -1]);
});
