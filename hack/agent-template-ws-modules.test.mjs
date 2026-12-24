// hack/agent-template-ws-modules.test.mjs — the workspace agent's page is
// fetched all at once (D415): builtin-templates/agent/ws/modules.js names
// every module ws/page.js and ws/loading.js come to import, and no other.
// Without one of them the page still loads, a round trip later for each
// module that imports it — which nobody would notice here. Run by `make
// js-test`; after a change of the imports:
//
//   node hack/agent-template-ws-modules.test.mjs --write
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const ROOT = fileURLToPath(new URL('..', import.meta.url));
const TPL = path.join(ROOT, 'builtin-templates/agent');
const LIST = path.join(TPL, 'ws/modules.js');

// where a URL of the page's lies in this checkout (xbind serves web/ at /vendor/)
const file = (u) => (u.startsWith('/vendor/') ? path.join(ROOT, 'web', u.slice(8)) : path.join(TPL, u));
const source = (u) => {
  try { return readFileSync(file(u), 'utf8'); } catch (e) {
    if (!u.startsWith('/vendor/')) throw e;
    return readFileSync(path.join(ROOT, 'web/vendor', u.slice(8)), 'utf8'); // the pinned dependencies (lit, marked)
  }
};

/** imports(u): what module u imports as it loads — static imports, and an import() in a statement of the module's own (no
 * function's: a line that isn't indented) — as the page's URLs. */
function imports(u) {
  const src = source(u).replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');
  const specs = [...src.matchAll(/(?:^|[;\n])\s*(?:import|export)\s+(?:[^'";]*?\sfrom\s+)?['"]([^'"]+)['"]/g), ...src.matchAll(/^(?:\S.*?)?\bimport\(['"]([^'"]+)['"]\)/gm)].map((m) => m[1]);
  return specs.map((s) => (s.startsWith('/') ? s : s.startsWith('.') ? resolve(u, s) : null)).filter(Boolean);
}
const resolve = (from, spec) => (from.startsWith('/') ? path.posix.join(path.posix.dirname(from), spec) : path.posix.join(path.posix.dirname(from), spec));

function closure(entries) {
  const seen = new Set(), todo = [...entries];
  while (todo.length) {
    const u = todo.pop();
    if (seen.has(u)) continue;
    seen.add(u);
    todo.push(...imports(u));
  }
  return seen;
}

const want = [...closure(['ws/page.js', 'ws/loading.js'])].sort((a, b) => a.startsWith('/') - b.startsWith('/') || (a < b ? -1 : 1));

const text = `// ws/modules.js — every module the workspace agent's page loads (D415): boot.js
// has them fetched at once, beside the backend's first answer, instead of each
// when the one that imports it has come. Written by
// \`node hack/agent-template-ws-modules.test.mjs --write\`, whose test holds it
// to the imports. No middle step reads it: a name missing here is only slower.
export const MODULES = [
${want.map((u) => `  '${u}',`).join('\n')}
];
`;

if (process.argv.includes('--write')) writeFileSync(LIST, text);
else {
  test('ws/modules.js names what the page imports', async () => {
    const { MODULES } = await import(LIST);
    assert.deepEqual(MODULES, want, 'run: node hack/agent-template-ws-modules.test.mjs --write');
    assert.ok(want.includes('ws/store.js') && want.includes('/vendor/chat/composer.js') && want.length > 60, `only ${want.length} modules found: the search is broken`);
  });
}
