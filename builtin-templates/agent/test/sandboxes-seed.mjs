// sandboxes-seed.mjs — a manager with sandboxes of every state (two running,
// one stopped, one archived, a team's that is starting), and a conversation
// that works in one of them: for the pictures (native-shots-files.mjs) and
// the tile the app's UI tests open (native-tile.mjs, apps/boxes).
const MGR = 'apps/coding-sandbox', GIB = 1073741824;
const CODING = { id: 'coding', name: 'Coding', icon: 'box', toolsets: ['sandbox', 'web', 'files'], managers: 'all', sandboxEgress: ['none', 'internet'] };
const bound = (id, cwd = '/work') => ({ ref: `${MGR}|${id}`, name: id, cwd, manager: 'Coding sandboxes', egress: 'none', by: 'admin' });
const MANAGERS = [{ provider: MGR, title: 'Coding sandboxes', ok: true, caps: ['exec', 'files', 'tar', 'tty', 'ports'], egress: ['none', 'internet'],
  images: [{ id: 'go', title: 'Go', default: true }, { id: 'base', title: 'Debian' }],
  sizes: [{ id: 'small', memMiB: 2048, vcpus: 2, diskGiB: 20, default: true }, { id: 'large', memMiB: 8192, vcpus: 8, diskGiB: 80 }], limits: {} }];

/** sandboxesSeed(at): the sandboxes as they are at that moment (ms), and what names them. */
export function sandboxesSeed(at) {
  const box = (id, extra = {}) => ({ ref: `${MGR}|${id}`, provider: MGR, manager: 'Coding sandboxes', id, name: id, state: 'running', egress: 'none', visibility: 'private', owner: { user: 'admin' }, mine: true, canUse: true, canManage: true, canEdit: true, workdir: '/work',
    caps: ['exec', 'files', 'tar', 'archive', 'tty'], image: { id: 'go', title: 'Go' }, size: { id: 'small', memMiB: 2048, vcpus: 2, diskGiB: 20 }, lastActive: at - 60000, ...extra });
  const SANDBOXES = [box('api', { boundTo: [1], diskBytes: 7.2 * GIB, usage: { at: at - 20000, cpuPct: 63.5, memBytes: 1.4 * GIB, memMaxBytes: 2 * GIB, pids: 41 } }),
    box('web', { egress: 'internet', diskBytes: 18.6 * GIB, usage: { at: at - 20000, cpuPct: 0.4, memBytes: 0.3 * GIB, memMaxBytes: 2 * GIB, pids: 6 }, lastActive: at - 40 * 60000 }),
    box('docs', { state: 'stopped', diskBytes: 2.1 * GIB, lastActive: at - 5 * 3600000 }), box('ml-train', { state: 'archived', egress: 'internet', image: { id: 'base', title: 'Debian' }, lastActive: at - 9 * 86400000 }),
    box('team-box', { mine: false, owner: { user: 'carol' }, visibility: 'team', canManage: false, canEdit: false, state: 'starting', boundTo: [3, 5] })];
  return { MGR, CODING, SANDBOXES, MANAGERS, bound };
}

/** boxesSeed(at): the fake backend's seed: one conversation that works in `api`, `web` beside it. */
export function boxesSeed(at) {
  const { CODING: cls, SANDBOXES, bound: b } = sandboxesSeed(at), run = { id: 1, title: 'Clean up the orders', status: 'idle', parentId: 0, rootId: 1 };
  const said = (id, role, content) => ({ id, runId: 1, seq: id, role, content, created: at / 1000 - 600 + id * 5 });
  return { me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 }, runs: [{ id: 1, title: run.title, status: 'idle', activityMs: at - 60000, readMs: at }],
    views: { 1: { access: 'owner', class: cls, config: { sandbox: b('api', '/work/api'), attached: [b('api', '/work/api'), b('web')] }, memory: {}, files: [], run, messages: [said(1, 'user', 'Run the tests in the sandbox.'), said(2, 'assistant', 'They pass, all 41.')] } },
    sandboxes: SANDBOXES, sbxManagers: MANAGERS, routes: [['GET', '/runs/1/ports$', { previews: [] }], ['DELETE', '/terminals/', { ok: true }]] };
}
