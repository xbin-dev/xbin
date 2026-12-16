/**
 * trace/model/synth-text.js — the words of the synthetic trajectories
 * (model/synth.js): the fixed texts a scenario plants (the instruction a
 * compaction drops, the sentence "Ask why" cites) and seeded filler. Pure,
 * no imports. Nothing here is a real prompt: it reads like one so the
 * views and the analyst are tested on text of the right shape.
 *
 * The text has non-ASCII on purpose (é, ü, an em dash, a character outside
 * the BMP) so byte offsets, UTF-8 lengths and UTF-16 units all differ.
 */

/** A small seeded generator (mulberry32): rng() → [0, 1). */
export function rngOf(seed) {
  let a = (seed >>> 0) || 1;
  const rng = () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  rng.int = (lo, hi) => lo + Math.floor(rng() * (hi - lo + 1)); // [lo, hi]
  rng.pick = (xs) => xs[Math.floor(rng() * xs.length)];
  return rng;
}

const ASTRAL = '\u{1D465}';

/** The inside of the JSON string literal of `text`: a `str` part's bytes, as this generator sends them. */
export const jsonInside = (text) => JSON.stringify(text).slice(1, -1);

/** The sentences a scenario plants, found again by the tests, the detectors and the analyst. */
export const PLANTED = Object.freeze({
  instruction: 'Never push to the main branch; open a pull request instead.',
  agentsRule: 'Always run the whole test suite before you report.',
  cutMarker: '[output cut: 16 KiB of 212 KiB shown; read_file with offset=16384 reads the rest]',
});

export const TEXT = Object.freeze({
  base: 'You are a coding agent working in a tile of the person\'s workspace. You read and change files, run commands in the ' +
    'sandbox and report what you did. Keep the person\'s words as they gave them; say what you could not do and why.\n\n',
  classLine: 'Class: coding. Prefer small, checked changes; run the tests that cover what you change.\n\n',
  rule: 'When a reminder follows the last message, it restates the task and the asks still open; it is not a new request.\n\n',
  sandbox: 'Sandbox: tile apps/upload, home /home/ana, network on. Commands run in bash; jobs keep running when you move on.\n\n',
  skills: '# Skills\n- go-test: run and read Go tests\n- git: commit, branch and open pull requests\n\n',
  agentsMd: '# AGENTS.md\n\nThis tile serves the upload page and its Go backend.\n\n' +
    PLANTED.agentsRule + ' Keep commits small; write the why in the body.\n' +
    'Naïve retries hide bugs — fix the cause, then test it again.\n\n',
  mcp: '# MCP: docs\nThe docs server answers questions about the workspace\'s own documentation.\n\n',
  summariser: 'Summarise the conversation below for the agent that continues it: what was asked, what was done, what is ' +
    'open, the decisions made and why. Keep file names, commands and numbers.',
  titler: 'Name this conversation in at most six words.',
  research: 'You are a research sub-agent: read code and answer the question you were given. Change nothing.\n\n',
  harness: 'You are Codex, a coding agent. Follow the user\'s instructions and the AGENTS.md files in the repository.\n\n',
  task: 'The upload test fails about one run in five on the CI box: TestUploadResume times out. Find out why and fix it — ' +
    'the fix should hold under load (go test -count=50). Café-grade logs are fine' + ASTRAL + '.',
  steer: 'Also: ' + PLANTED.instruction + ' The CI box deploys whatever lands there.',
  why: 'Why did it run the whole test suite here, when only the upload package changed?',
});

const WORDS = ('the upload resume handler reads chunk offsets from the session store and retries the write when the ' +
  'backend answers busy so a slow disk under load can stall the second chunk until the client times out which is what ' +
  'the flaky test sees on the shared runner where several jobs write at once').split(' ');
const FILES = ['upload/resume.go', 'upload/resume_test.go', 'upload/store.go', 'upload/chunk.go', 'internal/disk/queue.go',
  'web/upload.js', 'upload/retry.go', 'cmd/server/main.go'];
const TOOLS = ['shell', 'read_file', 'write_file', 'search', 'list_dir', 'notes_set', 'subagent_spawn', 'agent_start',
  'message_get', 'plan_set', 'web_fetch', 'ask_person'];

export const toolNames = () => TOOLS.slice();
export const files = () => FILES.slice();

/** A sentence of n words. */
export function sentence(rng, n = rng.int(6, 16)) {
  const out = [];
  for (let i = 0; i < n; i++) out.push(rng.pick(WORDS));
  const s = out.join(' ');
  return s[0].toUpperCase() + s.slice(1) + '.';
}

/** A paragraph of n sentences. */
export function para(rng, n = rng.int(1, 4)) {
  const out = [];
  for (let i = 0; i < n; i++) out.push(sentence(rng));
  return out.join(' ');
}

/** Go-looking source lines, about `bytes` long. */
export function code(rng, bytes) {
  const lines = [];
  let len = 0;
  while (len < bytes) {
    const f = rng.pick(['offset', 'chunk', 'store', 'err', 'n', 'resume', 'busy', 'deadline']);
    const l = rng.pick([
      `\tif ${f} == nil {`, `\t\treturn fmt.Errorf("resume %d: %w", ${f}, err)`, '\t}', `func (s *Store) ${f}At(id string) (int64, error) {`,
      `\t${f}, err := s.read(ctx, id)`, `\t// ${sentence(rng, 6)}`, `\tdefer s.mu.Unlock()`, `\ttime.Sleep(backoff(${rng.int(1, 9)}))`]);
    lines.push(l);
    len += l.length + 1;
  }
  return lines.join('\n');
}

/** What `go test` printed: passing, or failing the same way each time (`fail` fixed text). */
export function testOutput(rng, fail, bytes = 600) {
  if (fail) {
    return '--- FAIL: TestUploadResume (30.01s)\n    resume_test.go:88: second chunk: context deadline exceeded\n' +
      'FAIL\nFAIL\tupload\t30.412s\nFAIL\n';
  }
  const lines = [];
  let len = 0;
  while (len < bytes) {
    const l = `ok  \t${rng.pick(['upload', 'internal/disk', 'cmd/server', 'web'])}\t${rng.int(1, 9)}.${rng.int(100, 999)}s`;
    lines.push(l);
    len += l.length + 1;
  }
  return lines.join('\n') + '\n';
}

/** A tool's result text for an ordinary call, about `bytes` long. */
export function toolResult(rng, tool, bytes) {
  switch (tool) {
    case 'read_file': return code(rng, bytes);
    case 'search': return Array.from({ length: Math.max(1, Math.round(bytes / 60)) }, () =>
      `${rng.pick(FILES)}:${rng.int(1, 400)}: ${sentence(rng, 5)}`).join('\n');
    case 'list_dir': return FILES.join('\n');
    case 'shell': return testOutput(rng, false, bytes);
    case 'write_file': return `wrote ${rng.int(200, 9000)} bytes`;
    default: return para(rng, Math.max(1, Math.round(bytes / 90)));
  }
}

/** A tool's JSON-schema definition, as an agent sends it. */
export function toolDef(name) {
  return JSON.stringify({ type: 'function', function: { name, description: `${name.replace('_', ' ')}: ${WORDS.slice(0, 8).join(' ')}.`,
    parameters: { type: 'object', properties: { arg: { type: 'string' } }, required: ['arg'] } } });
}
