// native-tile.mjs — a tile that is the agent's native view over the fake
// backend, for the app's UI tests of Projects (native/ios/UITests/
// XbinAgentProjectsTests.swift): a project with weeks of work in it
// (projects-full.mjs), no provider, no sandbox, no backend — what one does
// changes what the page holds and nothing else.
//
//   node test/native-tile.mjs <dir>            (native/ios/scripts/e2e-xbind.sh: apps/projects)
//   node test/native-tile.mjs <dir> sandboxes  (apps/boxes: a conversation beside sandboxes, sandboxes-seed.mjs;
//       its terminals are the Go backend's that stands in <dir>, native/ios/scripts/testdata/e2e-tiles/boxes)
//
// <dir> gets the view's modules as they are (native/, model/, debug/), the
// stubs' functions in stub/ and a native.js that puts them in xbin.fetch's
// place before the view loads. hack/agent-template-native-tile.test.mjs runs it.
import { cpSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { STUB } from './backend.mjs';

const here = dirname(fileURLToPath(import.meta.url)), tpl = join(here, '..');

/** makeTile(dir, what): writes the tile: 'projects', or the view, the stub and native.js of 'sandboxes'. */
export function makeTile(dir, what = 'projects') {
  mkdirSync(join(dir, 'stub'), { recursive: true });
  for (const d of ['native', 'model', 'debug']) cpSync(join(tpl, d), join(dir, d), { recursive: true });
  cpSync(join(tpl, 'native.js'), join(dir, 'view.js'));
  // (backend.mjs also serves pages to a browser, from node: the app needs its STUB alone)
  writeFileSync(join(dir, 'stub', 'backend.js'), `export ${STUB.toString()}\n`);
  for (const f of what === 'projects' ? ['native-stub', 'native-projects-stub', 'projects-stub', 'projects-more-stub', 'projects-full'] : ['native-stub', 'sandboxes-seed']) {
    writeFileSync(join(dir, 'stub', `${f}.js`), readFileSync(join(here, `${f}.mjs`), 'utf8').replace(/(from '\.\/[\w-]+)\.mjs'/g, "$1.js'"));
  }
  writeFileSync(join(dir, 'native.js'), what === 'projects' ? ENTRY : SANDBOXES);
  if (what !== 'projects') return;
  writeFileSync(join(dir, 'index.html'), '<!doctype html>\n<meta charset="utf-8">\n<title>Projects</title>\n<p>A tile for the app\'s UI tests: open it in the app.</p>\n');
  writeFileSync(join(dir, 'xbin.json'), '{\n  // The agent\'s Projects over a fake backend, for the UI tests (XbinAgentProjectsTests).\n}\n');
}

const ENTRY = `// written by builtin-templates/agent/test/native-tile.mjs
import setup from './stub/native-projects-stub.js';
import { fullSeed } from './stub/projects-full.js';

globalThis.xbin = { ...globalThis.xbin }; // (xbind's is frozen)
const seed = fullSeed(Date.now());
setup({ data: { seed }, touch() {} });

// what a tap does stays done while the view is open: an answer takes its row away
const items = seed.needs, done = (run) => {
  const i = items.findIndex((n) => n.run.id === run);
  if (i >= 0) items.splice(i, 1);
  const t = globalThis.__proj.tasks[7].find((x) => x.run === run);
  if (t) Object.assign(t, { column: 'working', state: 'working', waitingFor: '', runStatus: 'running', now: 'Goes on with your answer' });
};
const say = (t) => globalThis.__push({ type: 'project', data: { id: 7, n: t, change: 'task' } });
for (const what of ['approve', 'message', 'answer']) {
  globalThis.__route('POST', new RegExp('/runs/(\\\\d+)/' + what + '$'), (m) => { done(+m[1]); say(+m[1] - 100); return globalThis.__json({ ok: true }); });
}

export const app = (await import('./view.js')).app;
`;

const SANDBOXES = `// written by builtin-templates/agent/test/native-tile.mjs
import setup from './stub/native-stub.js';
import { boxesSeed } from './stub/sandboxes-seed.js';

const self = globalThis.xbin.self;
globalThis.xbin = { ...globalThis.xbin }; // (xbind's is frozen)
setup({ data: { seed: boxesSeed(Date.now()) }, touch() {} });
globalThis.xbin.self = self;

export const app = (await import('./view.js')).app;
`;

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  if (!process.argv[2]) { console.error('usage: native-tile.mjs <dir> [sandboxes]'); process.exit(2); }
  makeTile(resolve(process.argv[2]), process.argv[3]);
}
