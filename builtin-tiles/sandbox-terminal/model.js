// model.js — what sandbox-terminal's native view and card say beyond the
// words they share with the page (sbxterm.js), as pure functions of the same
// answers (API.md): no DOM, no calls. hack/tile-views.test.mjs pins them.
import * as T from './sbxterm.js';

const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
const n = (x, one, many) => `${x} ${x === 1 ? one : many}`;

// row(r): a sandbox on its line (r: a row of T.groups): its state and what
// runs in it, then whose it is and where it is from.
export function row(r) {
  return {
    icon: r.state === 'error' ? 'error' : r.state === 'archived' ? 'archive' : 'box', tone: r.state === 'running' ? 'ok' : r.state === 'error' ? 'danger' : 'muted',
    state: cap(r.stateLabel) + (r.running.length ? `, ${n(r.running.length, 'terminal', 'terminals')}` : ''),
    whose: r.owner === 'you' ? (r.visibility === 'team' ? 'Team' : '') : r.owner,
  };
}
// order(rows): what runs first, then what can start, the rest last.
const RANK = { running: 0, starting: 0, error: 1, stopped: 2, stopping: 2, creating: 1, thawing: 3, archiving: 3, archived: 3 };
export const order = (rows) => rows.slice().sort((a, b) => (RANK[a.state] ?? 4) - (RANK[b.state] ?? 4) || b.running.length - a.running.length || a.name.localeCompare(b.name));

export const matches = (r, q) => !q.trim() || `${r.name} ${r.login} ${r.owner} ${r.facts.join(' ')}`.toLowerCase().includes(q.trim().toLowerCase());

// facts(r, s): the rest of what is known of it, as lines.
export function facts(r) {
  const [, ...rest] = r.facts;
  const image = rest.find((f) => !/^(owner:|from )/.test(f) && !Object.values(T.EGRESS).includes(f));
  const net = rest.find((f) => Object.values(T.EGRESS).includes(f)), via = rest.find((f) => f.startsWith('from '));
  return [
    { label: 'For', value: r.visibility === 'team' ? 'The team' : r.owner && r.owner !== 'you' ? r.owner : 'You' },
    r.workdir && { label: 'Starts in', value: r.workdir, mono: true, action: { copy: r.workdir } },
    image && { label: 'Image', value: image }, net && { label: 'Network', value: cap(net) }, via && { label: 'Shared by', value: via.slice(5), mono: true },
    { label: 'Manager', value: r.provider, mono: true },
  ].filter(Boolean);
}

// closed(r): why no terminal opens onto it, in a few words ('' = one does).
export function closed(r) {
  const w = r.open.why;
  if (!w) return '';
  if (/^viewing/.test(w)) return 'Read only while viewing as someone';
  if (/offers no terminals/.test(w)) return 'Its manager offers no terminals';
  if (/not bound/.test(w)) return 'No longer connected to its manager';
  return r.state === 'archived' ? 'Thaw it in its manager' : cap(r.stateLabel);
}

// empty(list, self): nothing to show: {title, text?, cmd?}, or null.
export function empty(list, self) {
  if ((list?.sandboxes || []).length) return null;
  const ms = list?.managers || [];
  if (!ms.length) return { title: 'No sandbox manager yet', cmd: `bx bind ${self} sandboxes=<manager>` };
  if (ms.every((m) => m.error)) return { title: 'No manager answers', failed: true };
  return { title: 'Nothing shared with you here', text: `In the agent: Sandboxes, then share one with ${self}` };
}

// ssh(me): how logging in over SSH stands: {ready, title, cmd?}.
export function ssh(me, self) {
  const s = T.sshState(me?.ssh, { self, manager: !!me?.manager });
  if (s.ready) return { ready: true, tone: 'ok', title: T.sshTarget(me.ssh).host };
  if (me?.ssh && !me.ssh.listening) return { ready: false, tone: 'danger', title: 'The SSH server isn\'t running', text: me.ssh.error || '' };
  return { ready: false, tone: 'warn', title: 'SSH isn\'t published yet', cmd: s.expose };
}
export const addressOK = (a) => !a.trim() || /^(\[[0-9a-fA-F:]+\]|[A-Za-z0-9.-]+)(:\d{1,5})?$/.test(a.trim());

// key(k): a registered key on its line (k: of GET /keys).
export const key = (k, now = Date.now()) => {
  const r = T.keyRows([k], now)[0];
  return { ...r, short: r.fingerprint.replace(/^SHA256:/, '').slice(0, 16), off: !!r.inactive, usedAt: k.lastUsed || 0 };
};

// hostKeys(ssh): each host key as lines of the keys screen: its type and
// fingerprint, then its known_hosts line, both to copy.
export const hostKeys = (ssh) => T.hostKeys(ssh).map((k) => {
  const line = T.knownHosts(ssh, k);
  return [{ label: k.type, value: k.fingerprint.replace(/^SHA256:/, ''), mono: true, action: { copy: k.fingerprint } },
    line && { label: 'For known_hosts', value: line.split(' ').slice(0, 2).join(' '), mono: true, action: { copy: line } }].filter(Boolean);
});
