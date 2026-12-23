// A repeating animation in the app never goes through `withAnimation` (D402):
// it takes along whatever else is laid out in the same update — a working
// line in the navigation bar kept Home's icon and name sliding for as long
// as it ran, and the UI tests, which freeze the marks, saw nothing.
// `.animation(_:body:)` on the one property, or Core Animation (LiveLine).
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';

const ios = new URL('../ios/', import.meta.url).pathname;
const files = (dir) => readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
  e.name === '.build' ? [] : e.isDirectory() ? files(join(dir, e.name)) : e.name.endsWith('.swift') ? [join(dir, e.name)] : []);

test('no withAnimation repeats for ever', () => {
  const bad = [];
  let seen = 0;
  for (const dir of ['App', 'Widgets', 'Shared', 'Packages/XbinRenderer/Sources']) {
    for (const f of files(join(ios, dir))) {
      seen++;
      const code = readFileSync(f, 'utf8').replace(/\/\/.*$/gm, '');
      for (const m of code.matchAll(/withAnimation\s*\(/g)) {
        let i = m.index + m[0].length;
        for (let depth = 1; depth && i < code.length; i++) depth += code[i] === '(' ? 1 : code[i] === ')' ? -1 : 0;
        if (code.slice(m.index, i).includes('repeat')) bad.push(`${f.slice(ios.length)}:${code.slice(0, m.index).split('\n').length}`);
      }
    }
  }
  assert.ok(seen > 100, `read ${seen} files`);
  assert.deepEqual(bad, []);
});
