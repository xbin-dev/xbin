// shell/row-builds.js — what the backends of the tiles that have no window
// are doing (D196), for the sidebar's rows. A tile's window hears its own
// build events (/vendor/frame-build.js); a row without one has what GET
// /components said when it was read last, which is only read again after a
// reload — so what the build events said since is kept here, until an answer
// that was asked for later. No lit, no DOM: hack/row-builds.test.mjs runs it.

// phaseOf(e) → what a build event says its tile's backend does from now on:
// 'compile' | 'env' | 'starting', '' for none; undefined for any other
// event. The person's own partition of a tile says it in a `partitions` one.
export function phaseOf(e) {
  let type = e?.type, text = e?.text;
  if (type === 'partitions') {
    if (e.data?.op !== 'state') return undefined;
    type = e.data.event; text = e.data.text;
  }
  return { 'build-start': text ? 'env' : 'compile', 'backend-starting': 'starting', 'build-ok': '', 'build-error': '' }[type];
}

export class RowBuilds {
  #said = new Map(); // tile → {phase, n}: its last build event, the page's nth
  #n = 0;

  // event(e) → whether it changed what a row shows
  event(e) {
    const phase = phaseOf(e);
    if (phase === undefined || !e.component) return false;
    const was = this.#said.get(e.component);
    this.#said.set(e.component, { phase, n: ++this.#n });
    return was?.phase !== phase;
  }

  // asked() before GET /components, answered(its value) with the answer: the
  // rows are at least as new as every event heard before they were asked for.
  asked() { return this.#n; }
  answered(n) { for (const [tile, s] of this.#said) if (s.n <= n) this.#said.delete(tile); }

  // of(row): the tile's phase, by the newer of the two
  of(row) {
    const s = this.#said.get(row?.path), st = row?.backend?.state;
    return s ? s.phase : st === 'building' ? 'compile' : st === 'starting' ? 'starting' : '';
  }
}
