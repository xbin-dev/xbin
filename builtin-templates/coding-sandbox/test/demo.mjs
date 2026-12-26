// demo.mjs — a manager as an operator with a day behind them has it: a
// dozen sandboxes of three tiles, one worked in by a coding agent, one
// failed, images built, building and failed, quotas partly used, an hour of
// readings. demo(now) is a seed for stub.mjs; the native fixtures and the
// app's stand-in tile (native/ios/scripts/testdata/e2e-tiles/sandboxes) use it.
const SELF = 'apps/coding-sandbox';
const MIN = 60e3, H = 60 * MIN, D = 24 * H, G = 2 ** 30;
const SIZES = [
  { id: 'small', title: 'Small', memMiB: 2048, vcpus: 2, diskGiB: 20, default: true },
  { id: 'medium', title: 'Medium', memMiB: 4096, vcpus: 4, diskGiB: 40 },
  { id: 'large', title: 'Large', memMiB: 16384, vcpus: 8, diskGiB: 120 },
];
const CAPS = ['exec', 'files', 'tar', 'tty', 'snapshots', 'clone', 'ports'];
const TITLES = { base: 'Ubuntu with git, Go, Node and Python', node: 'Node 24 and pnpm', rust: 'Rust', xbin: 'xbin development: sudo, podman, Node 24' };

export function demo(now = Date.now(), self = SELF) {
  const box = (id, name, o = {}) => {
    const s = SIZES.find((x) => x.id === (o.size || 'small'));
    const running = (o.state || 'running') === 'running';
    const mem = o.mem ?? 0.6;
    return {
      id, name, state: o.state || 'running', stateDetail: o.detail || '', image: { id: o.image || 'base', title: TITLES[o.image || 'base'] },
      size: { id: s.id, memMiB: s.memMiB, vcpus: s.vcpus, diskGiB: s.diskGiB }, isolation: 'vm', egress: o.egress || 'none', owner: { user: o.owner || 'ada', via: o.consumer || self },
      visibility: o.team ? 'team' : 'private', members: [], shares: o.shares || [], labels: {}, workdir: '/work', home: '/home/dev', user: 'dev', shell: '/bin/bash', caps: CAPS,
      created: now - 9 * D, lastActive: now - (o.ago ?? 5 * MIN), autoStopMin: 30, version: 3, consumer: o.consumer || self, runtime: `s${id.slice(3)}`, mode: 'vm', sudo: o.image === 'xbin',
      diskBytes: Math.round((o.disk ?? 0.8) * G), ...(running && o.execs ? { execsRunning: o.execs } : {}), base: { version: 'v7', outdated: false },
      ...(running ? { usage: { at: now - 20e3, cpuPct: o.cpu ?? 3, memBytes: Math.round(mem * G), memMaxBytes: s.memMiB * 2 ** 20, pids: 14 } } : {}),
    };
  };
  const mine = [
    box('sb-3f2a91c0d4', 'api-dev', { size: 'medium', egress: 'internet', execs: 3, cpu: 184, mem: 2.9, disk: 7.4, ago: 20e3, shares: [{ consumer: 'apps/agent', users: ['ada'] }] }),
    box('sb-77c1e0a9b2', 'web-preview', { image: 'node', egress: 'internet', execs: 1, cpu: 6, mem: 0.7, disk: 2.1, ago: 11 * MIN }),
    box('sb-5b0d2c7711', 'release-notes', { state: 'stopped', disk: 0.9, ago: 26 * H }),
    box('sb-9e4410aa3c', 'postgres-upgrade-rehearsal', { state: 'stopped', size: 'large', disk: 41, ago: 6 * D, team: true }),
  ];
  const others = [
    box('sb-0c9d4e1f88', 'crate-audit', { owner: 'bo', consumer: 'apps/agent', image: 'rust', state: 'error', detail: 'The image Rust did not build: the setup script exited 6', ago: 2 * H, disk: 0 }),
    box('sb-a41b7c3e90', 'docs-site', { owner: 'cleo', consumer: 'apps/agent', image: 'node', execs: 2, cpu: 71, mem: 1.7, disk: 3, ago: 40e3 }),
    box('sb-c55e01f2ab', 'load-test', { owner: 'cleo', consumer: 'apps/agent', size: 'large', state: 'creating', detail: 'copying the image', disk: 0, ago: 15e3 }),
    box('sb-e1f7a6b390', 'bo\'s shell', { owner: 'bo', consumer: 'apps/sandbox-terminal', mem: 0.3, disk: 1.2, ago: 48 * MIN }),
    box('sb-88d1c4e07f', 'invoices-parser', { owner: 'dmitri', consumer: 'apps/agent', state: 'stopped', disk: 5.5, ago: 3 * D }),
    box('sb-1b2c3d4e5f', 'xbin-checks', { owner: 'ada', consumer: 'apps/agent', image: 'xbin', size: 'large', state: 'stopped', disk: 62, ago: 9 * D }),
  ];
  const wave = (a, b, i) => a + b * Math.abs(Math.sin(i / 5) * Math.cos(i / 11));
  const series = Array.from({ length: 60 }, (_, i) => ({ t: now - (60 - i) * MIN, cpu: Math.round(wave(20, 190, i)), mem: Math.round(wave(1.6, 1.4, i) * G) }));
  const execs = [
    { id: 'e7', argv: ['claude-agent-acp'], cmd: '', label: 'harness', cwd: '/work/api', tty: false, state: 'running', started: now - 14 * MIN },
    { id: 'e8', argv: ['go', 'test', './...'], cmd: '', label: '', cwd: '/work/api', tty: false, state: 'running', started: now - 45e3 },
    { id: 'e5', argv: ['/bin/bash', '-l'], cmd: '', label: 'terminal', cwd: '/work', tty: true, state: 'running', started: now - 2 * H },
    { id: 'e4', argv: ['go', 'vet', './...'], cmd: '', label: '', cwd: '/work', tty: false, state: 'exited', exitCode: 0, started: now - 3 * H, ended: now - 3 * H + 9e3 },
  ];
  const file = (name, size, ago) => ({ name, type: 'file', size, mtimeMs: now - ago });
  const dir = (name, ago) => ({ name, type: 'dir', size: 0, mtimeMs: now - ago });
  const GO = 'package main\n\nimport (\n\t"log"\n\t"net/http"\n)\n\nfunc main() {\n\tmux := http.NewServeMux()\n\tmux.HandleFunc("GET /orders", orders)\n\tlog.Fatal(http.ListenAndServe(":8000", mux))\n}\n';
  const config = {
    mode: 'vm', autoStopMin: 30, mounts: [{ res: `res:${self}/cache`, path: 'go', at: '/cache/go' }],
    images: [
      { id: 'base', title: TITLES.base, default: true, tools: ['git', 'go', 'node', 'python3'], harnesses: [{ id: 'claude', title: 'Claude Code' }, { id: 'codex', title: 'Codex' }] },
      { id: 'node', title: TITLES.node, tools: ['git', 'node', 'pnpm'], setup: 'apt-get update\napt-get install -y nodejs\nnpm i -g pnpm', buildEgress: 'internet' },
      { id: 'xbin', title: TITLES.xbin, tools: ['git', 'go', 'podman', 'zstd'], setup: 'apt-get update\napt-get install -y podman fuse3 uidmap', buildEgress: 'internet', sudo: true },
      { id: 'rust', title: TITLES.rust, tools: ['cargo'], setup: 'curl https://sh.rustup.rs | sh -s -- -y' },
    ],
    sizes: SIZES, quotas: { consumer: { sandboxes: 20, running: 8, memMiB: 65536 }, person: { sandboxes: 6, running: 3 }, consumers: { 'apps/agent': { sandboxes: 6, running: 4, diskGiB: 400 } }, people: {} },
    layout: { workdir: '/work', home: '/home/dev', user: 'dev', uid: 1000, gid: 1000, shell: '/bin/bash' },
  };
  return {
    self, me: { user: 'ada', level: 'write', write: true, operator: true, self },
    hello: { protocol: 1, caps: CAPS, egress: ['none', 'internet'], images: config.images.map(({ id, title, tools, default: d }) => ({ id, title, tools, default: d })), sizes: SIZES, limits: { sandboxes: 6 }, notes: [] },
    mine: mine.map(({ consumer, runtime, mode, base, sudo, ...s }) => s),
    ops: {
      self, backend: { name: 'xbin', registered: ['xbin'] }, config,
      runtime: { enabled: true, isolation: true, users: 'any', modes: [{ mode: 'vm', accel: 'kvm' }, { mode: 'namespace' }], unavailable: [],
        egress: [{ class: 'none', reach: 'none' }, { class: 'class:internet', slot: 'internet', ref: 'internet', reach: 'internet' }, { class: 'class:open', slot: 'open', ref: '', reach: 'none' }],
        caps: CAPS, limits: { sandboxes: 32, running: 8, waitMaxSec: 120, perSandbox: { maxMemMiB: 32768, maxVCPUs: 16, maxDiskGiB: 400 } }, used: { sandboxes: 13, running: 5 } },
      offer: { caps: CAPS, egress: ['none', 'internet'], images: ['base', 'node', 'xbin', 'rust'], sizes: ['small', 'medium', 'large'], notes: [] },
      images: [
        { id: 'node', runtime: 'img-node', snapshot: 's-1', setupHash: 'x', mode: 'vm', state: 'ready', log: 'added 1 package in 2s\nsetup done', built: now - 2 * D },
        { id: 'xbin', runtime: 'img-xbin', setupHash: 'z', mode: 'vm', state: 'building', log: '', started: now - 3 * MIN },
        { id: 'rust', runtime: 'img-rust', setupHash: 'y', mode: 'vm', state: 'error', detail: 'The setup script exited 6: could not resolve host sh.rustup.rs', log: 'info: downloading installer\ncurl: (6) Could not resolve host: sh.rustup.rs', built: 0 },
      ],
      sandboxes: [...mine, ...others], orphans: [{ name: 's7f7f7f7f7f7f', state: 'stopped', labels: {}, created: now - 12 * D }],
      usage: {
        consumers: { 'apps/agent': { sandboxes: 6, running: 2, memMiB: 18432, vcpus: 10, diskGiB: 300 }, 'apps/sandbox-terminal': { sandboxes: 1, running: 1, memMiB: 2048, vcpus: 2, diskGiB: 20 }, [self]: { sandboxes: 4, running: 2, memMiB: 6144, vcpus: 6, diskGiB: 200 } },
        people: { ada: { sandboxes: 5, running: 2 }, bo: { sandboxes: 2, running: 1 }, cleo: { sandboxes: 2, running: 2 }, dmitri: { sandboxes: 1 } },
      },
    },
    execs: { 'sb-3f2a91c0d4': execs, 'sb-77c1e0a9b2': [{ id: 'e2', argv: [], cmd: 'pnpm dev', label: 'preview', cwd: '/work/web', tty: false, state: 'running', started: now - 5 * H }] },
    series: { 'sb-3f2a91c0d4': series },
    snaps: { 'sb-3f2a91c0d4': [{ id: 's-11', name: 'before the migration', created: now - 2 * D, bytes: 3.1 * G }, { id: 's-12', name: 'green tests', created: now - 5 * H, bytes: 0.4 * G }] },
    ports: { 'sb-e1f7a6b390': { offered: false, why: 'Its agent predates ports: restart it', restartNeeded: true } },
    files: {
      '/work': { entries: [dir('api', 40e3), dir('web', 6 * H), file('README.md', 1840, 2 * D), file('orders.csv', 3e6, 7 * H), file('plan.pdf', 217088, 3 * D), file('roof.jpg', 3250586, 4 * D), file('notes.txt', 412, 20 * MIN)] },
      '/work/api': { entries: [dir('store', 3 * H), file('go.mod', 143, 9 * D), file('main.go', GO.length, 40e3), file('main_test.go', 2210, 2 * MIN)] },
      '/work/api/main.go': { content: GO }, '/work/README.md': { content: '# Orders\n\nrun `make` to build.\n' }, '/work/notes.txt': { content: 'Ask Cleo about the staging database.\n' }, '/work/orders.csv': { content: 'id,when,total\n1,2026-12-01,14.20\n' },
      '/work/api/store': { entries: [] }, '/work/web': { entries: [] },
    },
  };
}
