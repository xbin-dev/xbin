// The Swift port of the workspace agent chrome's words (XbinCore:
// DelegationWords.swift, D233) is held to the web's own
// (web/agent-chrome-words.js) by vectors: this test fails while the
// checked-in vectors differ from what the web's module says now —
// regenerate them (native/tools/delegation-words.mjs says how) and port the
// change to Swift in the same commit.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';

test('the delegation words vectors are what agent-chrome-words.js says now', async () => {
  const { default: out } = await import('../native/tools/delegation-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/delegation-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(out)),
    'run: node native/tools/delegation-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/delegation-words.json');
});

test('the start words vectors are what agent-start-words.js says now', async () => {
  const { startWords } = await import('../native/tools/delegation-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/start-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(startWords)),
    'run: node native/tools/delegation-words.mjs --start-words > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/start-words.json');
});

test('the end words vectors are what agent-end-words.js and the page\'s ws/words.js say now', async () => {
  const { endWords } = await import('../native/tools/delegation-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/end-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(endWords)),
    'run: node native/tools/delegation-words.mjs --end-words > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/end-words.json');
});

test('the danger words vectors are what agent-danger-words.js says now (D353)', async () => {
  const { dangerWords } = await import('../native/tools/delegation-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/danger-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(dangerWords)),
    'run: node native/tools/delegation-words.mjs --danger-words > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/danger-words.json');
});

test("the log's vectors are what agent-chrome-words.js says of each audit row now", async () => {
  const { auditWords } = await import('../native/tools/delegation-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/audit-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(auditWords)),
    'run: node native/tools/delegation-words.mjs --audit-words > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/audit-words.json');
});

test('the plan pictures are what agent-plan-picture.js draws of each line now (D471)', async () => {
  const { planPictures } = await import('../native/tools/delegation-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/plan-pictures.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(planPictures)),
    'run: node native/tools/delegation-words.mjs --plan-pictures > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/plan-pictures.json');
});

test('the screen words vectors are what the web says of screen lines now (D362)', async () => {
  const { screenWords } = await import('../native/tools/screen-words.mjs');
  const file = new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/screen-words.json', import.meta.url);
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(screenWords)),
    'run: node native/tools/screen-words.mjs > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/screen-words.json');
});

test("the app's Debug demo data is that corpus, as generated now", async () => {
  const { demoSwift } = await import('../native/tools/delegation-words.mjs');
  const file = new URL('../native/ios/App/Model/AgentDemoData.swift', import.meta.url);
  assert.equal(fs.readFileSync(file, 'utf8'), demoSwift(),
    'run: node native/tools/delegation-words.mjs --demo-swift > native/ios/App/Model/AgentDemoData.swift');
});
