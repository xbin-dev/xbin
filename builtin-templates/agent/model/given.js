// model/given.js — what a subagent was given of its parent's session files
// (D357; the backend's link view carries them as `files`:
// [{path, mode: ro | rw | copy, dir?, files?}]), as the words both views put
// on its card, an item each (separate elements: no "·" between them).
//
//   givenWords([{path:'docs', mode:'ro', dir:true}, {path:'out', mode:'rw', dir:true},
//               {path:'a.md', mode:'copy', files:1}, {path:'b', mode:'copy', dir:true, files:2}])
//     → ['3 files copied', 'docs/ read-only', 'out/ read-write']

const shown = (g) => (g.dir ? g.path + '/' : g.path);

/** givenWords(files): the card's items — copies counted first, then the shared paths by mode. */
export function givenWords(files) {
  if (!Array.isArray(files) || !files.length) return [];
  const ok = files.filter((g) => g && typeof g.path === 'string' && g.path);
  const copied = ok.filter((g) => g.mode === 'copy').reduce((n, g) => n + (Number(g.files) || 0), 0);
  const of = (mode) => ok.filter((g) => g.mode === mode).map(shown);
  const out = [];
  if (copied) out.push(`${copied} file${copied === 1 ? '' : 's'} copied`);
  const ro = of('ro'), rw = of('rw');
  if (ro.length) out.push(`${ro.join(', ')} read-only`);
  if (rw.length) out.push(`${rw.join(', ')} read-write`);
  return out;
}

/** givenTitle(files): the line's tooltip — what each word means for the subagent. */
export const givenTitle = (files) => (givenWords(files).length
  ? 'the session files this subagent was given: read-only and read-write ones are this conversation\'s own (what it writes there shows here at once); copies are its own'
  : '');
