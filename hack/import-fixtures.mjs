// hack/import-fixtures.mjs — imported tiles as GET /api/xbin/imports answers
// them (spec §3, §5; D290): one item per state of ui.md §B2's table, for a
// tile manager and for a person with write access only, and a resolve
// answer for the create dialog. hack/import-model.test.mjs and
// hack/deploy-import.test.mjs draw from them; the UI harness's interception
// (hack/ui-harness/import-fake.js) serves them to the browser. Not a test file.

export const NOW = Date.parse('2026-12-07T12:00:00Z');
export const at = (min) => new Date(NOW + min * 60000).toISOString(); // minutes from NOW (negative: before)
const H = 60, D = 24 * H;

export const C = {
  cur: '3f2a1c9e4b7d6a5f0e1d2c3b4a5968778695a4b3',
  next: '8c1d2aa07f3e9b1c5d4a6e8f0a2b4c6d8e0f1a3b',
  prev: '1e9d0aa5c3b2a1f0e9d8c7b6a5f4e3d2c1b0a998',
  newer: '9d2e3bb18f4fa0c2d6e5b7f9a1c3e5f7a9b1c3d5',
};

export const TILE = 'apps/calendar';
export const yes = true;
export const manager = { check: true, update: true, settings: true };
export const writer = { check: true, update: false, settings: false };
export const reader = { check: false, update: false, settings: false };
export const defaults = { mode: 'auto', wait: '24h', every: '24h' };

export const record = (over = {}) => ({
  spec: 'github.com/acme/tiles/calendar', url: 'https://github.com/acme/tiles', folder: 'calendar',
  follow: { kind: 'branch', name: 'main' }, policy: { mode: '', wait: '' },
  current: { commit: C.cur, subject: 'Fix the week view', committed: at(-3 * D), at: at(-2 * D), by: 'xbind' },
  ...over,
});

// item(over): one GET /imports item; `state` and `import` merge one level deep
export function item(over = {}) {
  const { import: imp, state, ...rest } = over;
  return {
    tile: TILE,
    import: record(imp),
    state: { seen: [], check: { last: at(-3 * H), next: at(14 * H + 40), error: '', failures: 0 }, ...state },
    effective: { ...defaults },
    can: { ...manager },
    ...rest,
  };
}

const seen = (commit, min, subject, tag = '') => ({ commit, tag, seen: at(min), subject });

// every state of ui.md §B2's table, as a tile manager sees it
export const STATES = {
  upToDate: () => item(),
  installing: () => item({ effective: { mode: 'auto', wait: '0s', every: '24h' }, state: { seen: [seen(C.next, -2, 'Add recurring events')] }, next: { commit: C.next } }),
  available: () => item({ state: { seen: [seen(C.next, -5 * H, 'Add recurring events')] }, next: { commit: C.next, installsAt: at(19 * H) } }),
  waiting: () => item({ import: { policy: { mode: 'notify', wait: '' } }, effective: { mode: 'notify', wait: '0s', every: '24h' },
    state: { seen: [seen(C.next, -5 * H, 'Add recurring events')] }, next: { commit: C.next } }),
  review: () => item({ state: { seen: [seen(C.next, -5 * H, 'Add recurring events')], review: { commit: C.next, why: 'asks for another partition mode' } }, next: { commit: C.next } }),
  failed: () => item({ state: { seen: [], failed: { commit: C.next, error: 'the backend didn\'t build', at: at(-H), deploy: 12 } } }),
  held: () => item({ import: { hold: { commit: C.cur, by: 'user:ana', at: '2026-12-04T09:10:00Z', why: 'rolled back' } } }),
  pinned: () => item({ import: { follow: { kind: 'pin', name: 'v1.2.0' }, current: { commit: C.cur, tag: 'v1.2.0', subject: 'Release 1.2.0', at: at(-2 * D), by: 'user:ana' } },
    newerTags: ['v1.3.0', 'v1.2.1'] }),
  checkFailed: () => item({ state: { check: { last: at(-3 * H), next: at(H), error: 'Couldn\'t reach github.com', failures: 1 } } }),
};

// the same, as a person with write access only (no tile manager)
export const asWriter = (it) => ({ ...it, can: { ...writer } });

// GET /imports answers
export const list = (...items) => ({ defaults: { ...defaults }, items });

// GET /imports/resolve: a folder of a repository, and a whole repository
export const resolveFolder = (over = {}) => ({
  source: { spec: 'github.com/acme/tiles/calendar', url: 'https://github.com/acme/tiles', folder: 'calendar', follow: { kind: 'branch', name: 'main' } },
  defaultBranch: 'main', tags: ['v1.3.0', 'v1.2.1', 'v1.2.0'],
  version: { commit: C.cur, subject: 'Fix the week view', committed: at(-3 * D) },
  tile: { title: 'Calendar', runtime: 'go', hasIndex: true, uses: ['apps/contacts', 'svc:mail'] },
  suggestedPath: 'apps/calendar', notes: [],
  ...over,
});
export const resolveRepo = (over = {}) => ({
  source: { spec: 'github.com/acme/notes', url: 'https://github.com/acme/notes', folder: '', follow: { kind: 'tags' } },
  defaultBranch: 'main', tags: ['v2.0.1', 'v2.0.0'],
  version: { commit: C.newer, tag: 'v2.0.1', subject: 'Release 2.0.1', committed: at(-6 * D) },
  tile: { title: '', runtime: 'static', hasIndex: true, uses: [] },
  suggestedPath: 'apps/notes', notes: ['A submodule, vendor/lib, was left out: imports never fetch submodules.'],
  ...over,
});
