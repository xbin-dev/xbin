// hack/agent-parity.test.mjs — the Swift Agent tab's parity fixture is the
// web's output now: native/tools/agent-parity.mjs run over the captured
// sessions writes exactly the committed js-parity.json (XbinAgent's
// ParityTests, CommandsParityTests and AgentTabParityTests hold the port to
// it). A change to web/agent-tools.js, web/agent-slash.js, the Agent tab's
// fold, web/chat/commands.js or web/agent-commands.js fails here until the
// fixture is regenerated (and the Swift port follows):
//
//   node native/tools/agent-parity.mjs . native/ios/Packages/XbinAgent/Tests/XbinAgentTests/Fixtures
//
// Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const fixtures = path.join(repo, 'native/ios/Packages/XbinAgent/Tests/XbinAgentTests/Fixtures');

test('js-parity.json, workflow.json and workflow-views.json are what the parity generator writes from the web modules today', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'xbin-agent-parity-'));
  try {
    for (const f of fs.readdirSync(fixtures).filter((f) => f.endsWith('.json') && f !== 'js-parity.json')) fs.copyFileSync(path.join(fixtures, f), path.join(dir, f));
    execFileSync(process.execPath, [path.join(repo, 'native/tools/agent-parity.mjs'), repo, dir], { stdio: 'pipe' });
    const want = fs.readFileSync(path.join(dir, 'js-parity.json'), 'utf8');
    const have = fs.readFileSync(path.join(fixtures, 'js-parity.json'), 'utf8');
    if (want !== have) {
      const a = JSON.parse(want), b = JSON.parse(have);
      const stale = Object.keys(a).filter((k) => JSON.stringify(a[k]) !== JSON.stringify(b[k]));
      assert.fail(`js-parity.json is stale (sections ${stale.join(', ') || 'formatting'}): regenerate it — node native/tools/agent-parity.mjs . ${path.relative(repo, fixtures)} — and port the change to XbinAgent`);
    }
    for (const f of ['workflow.json', 'workflow-views.json']) {
      assert.equal(fs.readFileSync(path.join(dir, f), 'utf8') === fs.readFileSync(path.join(fixtures, f), 'utf8'), true, `${f} is stale: regenerate it — node native/tools/agent-parity.mjs . ${path.relative(repo, fixtures)} — and port the change to the app`);
    }
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
