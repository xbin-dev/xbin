// The Swift ports of what the app says of this release's agent and tile
// features (XbinCore: TraceSheet.swift, KeepRequests.swift,
// NoticeDismiss.swift, TileDeleteWords.swift) are held to the web's own
// modules by vectors: this test fails while a checked-in file differs from
// what the web says now — regenerate it (native/tools/app-words.mjs says
// how) and port the change to Swift in the same commit.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';

const R = '../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/';
for (const [name, flag, key, from] of [
  ['trace-words.json', '--trace', 'traceWords', 'web/trace/words.js'],
  ['keep-words.json', '--keep', 'keepWords', 'web/keep-requests.js'],
  ['dismiss-words.json', '--dismiss', 'dismissWords', 'web/bx-dismiss.js and agent-fold.js noticeOffer'],
  ['tile-delete-words.json', '--tile-delete', 'tileDeleteWords', 'web/tile-delete-words.js'],
]) {
  test(`the ${name} vectors are what ${from} says now`, async () => {
    const mod = await import('../native/tools/app-words.mjs');
    const file = new URL(R + name, import.meta.url);
    assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), JSON.parse(JSON.stringify(mod[key])),
      `run: node native/tools/app-words.mjs ${flag} > native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/${name}`);
  });
}
