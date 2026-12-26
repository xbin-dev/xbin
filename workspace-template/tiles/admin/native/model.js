// tiles/admin/native/model.js — what the admin console's view in the xbin app says, from xbind's own answers: plain
// functions (hack/admin-native.test.mjs).

// Targets a grant of which is a power over the workspace, not a tile using another: read closely, never swiped away.
export const heavy = (g) => g.target === 'xbin' || g.target.startsWith('cap:');
const ROLE = { reader: 'read', writer: 'read and change', admin: 'administer' };
const CAP = { 'cap:open-links': 'open links outside the app', 'cap:containers': 'run containers', 'cap:sandboxes': 'run sandboxes', 'cap:media': 'use the camera and the microphone', 'cap:net-admin': 'manage networks of its own' };
// "Read apps/calendar", "Administer this workspace", "Open links outside the app"
export function grantWords(g) {
  const s = g.target === 'xbin' ? (g.role === 'admin' ? 'administer this workspace' : `use xbind as ${g.role}`)
    : g.target.startsWith('cap:') ? CAP[g.target] ?? g.target.slice(4)
    : `${ROLE[g.role] ?? `use as ${g.role}`} ${g.target.replace(/^res:/, '')}`;
  return s[0].toUpperCase() + s.slice(1);
}
const LEVEL = { read: 'open', write: 'change', terminal: 'open a terminal in' };
export const requestWords = (q) => `Wants to ${LEVEL[q.level] ?? q.level} ${q.tile}`;
export const LEVELS = [{ value: 'read', label: 'Open it' }, { value: 'write', label: 'Change it' }, { value: 'terminal', label: 'Open a terminal in it' }];

// What waits for a decision, the newest first: people asking for a tile, tiles asking for a grant.
export function waiting({ requests = [], pending = [] }) {
  return [...requests.filter((q) => q.manage).map((q) => ({ id: `r:${q.user}:${q.tile}`, kind: 'request', at: ms(q.created), ...q })).sort((a, b) => b.at - a.at),
    ...pending.map((g) => ({ id: `g:${g.from}:${g.target}:${g.role}`, kind: 'grant', ...g }))];
}
export const ms = (t) => (!t ? 0 : typeof t === 'number' ? (t < 1e12 ? t * 1000 : t) : Date.parse(t) || 0);

// The tiles, what is wrong first: {path, state, words, tone, error?, off, at?}
const STATE = { failed: ['Does not start', 'danger'], loop: ['Keeps crashing', 'danger'], manifest: ['Its xbin.json is not readable', 'danger'],
  building: ['Starting', 'accent'], healthy: ['Running', 'ok'], idle: ['Asleep until it is asked', 'muted'], page: ['A page', 'muted'],
  disabled: ['Switched off', 'muted'], hidden: ['Hidden', 'muted'], offloaded: ['Archived', 'muted'], 'offloaded-full': ['Archived', 'muted'] };
const RANK = { failed: 0, loop: 0, manifest: 0, building: 1, disabled: 3, hidden: 3, offloaded: 3, 'offloaded-full': 3 };
export function tiles(components = [], backends = []) {
  const by = new Map(backends.map((b) => [b.path, b]));
  return components.filter((c) => !['root', 'shell'].includes(c.path)).map((c) => {
    const b = by.get(c.path);
    const state = c.state && c.state !== 'enabled' ? c.state : c.manifestError ? 'manifest' : b?.crashLoop ? 'loop' : b?.state ?? (c.runtime ? 'idle' : 'page');
    const [words, tone] = STATE[state] ?? [state, 'muted'];
    return { path: c.path, title: c.title || '', state, words, tone, down: tone === 'danger', off: !!c.state && c.state !== 'enabled', live: state === 'building',
      error: gist(c.manifestError || b?.error || b?.lastExit?.message), mem: b?.rssKb ? b.rssKb * 1024 : 0, uptime: b?.uptimeSec ?? 0, restarts: b?.restarts ?? 0, hasBackend: !!c.runtime };
  }).sort((a, b) => (RANK[a.state] ?? 2) - (RANK[b.state] ?? 2) || (a.path < b.path ? -1 : 1));
}

export function personWords(u) {
  return [u.role === 'admin' ? 'Admin' : 'Member', u.disabled ? 'switched off' : u.invitePending ? 'invited' : u.lastLogin === 0 ? 'never signed in' : ''].filter(Boolean).join(', ');
}
// The line of an error that says it: the compiler's, else the first with words.
export function gist(error) {
  const lines = String(error ?? '').split('\n').map((l) => l.trim()).filter(Boolean);
  return lines.find((l) => /:\d+(:\d+)?: /.test(l)) ?? lines[0] ?? '';
}
export const PEOPLE = { all: () => true, admins: (u) => u.role === 'admin', invited: (u) => !!u.invitePending, off: (u) => !!u.disabled };

// An alert's first words, as the card has them: what it says before xbind's explanation.
export const alertWords = (a) => String(a.message ?? '').split(' — ')[0];
export const bytes = (n) => (n >= 2 ** 30 ? `${(n / 2 ** 30).toFixed(1)} GB` : `${Math.round(n / 2 ** 20)} MB`);
export const spell = (s) => (s < 90 ? `${Math.round(s)} s` : s < 5400 ? `${Math.round(s / 60)} min` : s < 172800 ? `${Math.round(s / 3600)} h` : `${Math.round(s / 86400)} days`);

// The console's tabs that have no screen here, by name: a link to one says so.
export const TABS = { components: 'Components', resources: 'Resources', sandboxes: 'Sandboxes', deployments: 'Deployments', limits: 'Limits', partitions: 'Partitions', deleted: 'Deleted tiles', backup: 'Backup',
  cron: 'Cron', 'sign-in': 'Sign-in', sessions: 'Sessions', orgs: 'Organisations', permsets: 'Permission sets', netsets: 'Network sets', map: 'Access map', vault: 'Vault', roles: 'Roles',
  grants: 'Grants', providers: 'Interface providers', wiring: 'Binding', endpoints: 'Endpoints', expose: 'Services', branding: 'Branding', nativeapp: 'xbin app', llm: 'LLM', 'coding-agents': 'Coding agents', settings: 'Settings' };
