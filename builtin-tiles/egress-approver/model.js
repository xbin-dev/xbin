// model.js — what the egress approver's native view and card say, as pure
// functions of GET /state and GET /detail (API.md): no DOM, no calls.
// hack/tile-views.test.mjs pins them.
import { fmtBytes } from './fmt.js';

const PORTS = { 'tcp/443': 'HTTPS', 'udp/443': 'HTTPS', 'tcp/80': 'HTTP', 'udp/53': 'DNS', 'tcp/53': 'DNS', 'tcp/22': 'SSH',
  'tcp/25': 'Mail', 'tcp/465': 'Mail', 'tcp/587': 'Mail' };
// ports(v): what it was asked for, as a person reads it: ['HTTPS', 'port 8443'], several without a name in one:
// ['ports 8443, 9000'] (the backend's portWords).
export function ports(v) {
  const named = [...new Set((v.ports || []).map((p) => PORTS[p]).filter(Boolean))];
  const rest = [...new Set((v.ports || []).filter((p) => !PORTS[p]).map((p) => String(p).split('/')[1] || p))];
  return rest.length ? [...named, `port${rest.length > 1 ? 's' : ''} ${rest.join(', ')}`] : named;
}

// title(v): what a destination is called: the name a tile looked up. One
// nobody looked up is its address; what the address calls itself
// (claims(v)) is its owner's word, and never stands as the name.
export const title = (v) => v.name || v.ip;
export const claims = (v) => (v.rdns && v.rdns !== v.name ? v.rdns : '');

// asks(v): the second line of one that waits: where, and what for.
export const asks = (v) => [v.name ? v.ip : claims(v), ...ports(v)].filter(Boolean).join(', ');
// often(v): how much it wants it: '' for a single try of a single tile.
export function often(v) {
  const n = v.tries > 1 ? `Tried ${v.tries} times` : '';
  const by = v.tiles > 1 ? `${v.tiles} tiles` : '';
  return n && by ? `${n} by ${by}` : n || (by && `Asked for by ${by}`);
}

// traffic(v): '' for none.
export const traffic = (v) => (v.bytesOut || v.bytesIn ? `${size(v.bytesOut)} out, ${size(v.bytesIn)} in` : '');
const size = (n) => fmtBytes(n || 0).replace(/^([\d.]+)([KMGT]?)B?$/, (_, x, u) => `${x} ${u}B`);   // "1.5K" → "1.5 KB"

const hay = (v) => [v.name, v.ip, v.rdns, ...ports(v), v.by].filter(Boolean).join(' ').toLowerCase();
export const matches = (v, q) => !q.trim() || q.toLowerCase().trim().split(/\s+/).every((w) => hay(v).includes(w));

// lists(st, {query, show}): what the list shows. What waits comes first,
// whatever is chosen; show: 'all' | 'approved' | 'denied'.
export function lists(st, { query = '', show = 'all' } = {}) {
  const by = (l) => (l || []).filter((v) => matches(v, query));
  return {
    pending: by(st.pending).sort((a, b) => b.lastSeen - a.lastSeen),
    approved: show === 'denied' ? [] : by(st.approved),
    denied: show === 'approved' ? [] : by(st.denied),
  };
}
// chips(st): the filters of the rules: none while there is one kind.
export function chips(st) {
  const a = (st.approved || []).length, d = (st.denied || []).length;
  return a && d ? [{ value: 'all', label: 'All rules' }, { value: 'approved', label: 'Allowed', badge: String(a) }, { value: 'denied', label: 'Blocked', badge: String(d) }] : [];
}

export const find = (st, ip) => {
  for (const kind of ['pending', 'approved', 'denied']) {
    const v = (st[kind] || []).find((x) => x.ip === ip);
    if (v) return { v, kind };
  }
  return null;
};

// moved(st, ip, to, until): the state with ip in another list, at once, before
// the backend has said so. to: 'approved' | 'denied' | 'pending'.
export function moved(st, ip, to, until = 0) {
  const f = find(st, ip), v = { ...(f ? f.v : { ip, rdns: '' }), until: until || undefined };
  const out = { ...st };
  for (const k of ['pending', 'approved', 'denied']) out[k] = (st[k] || []).filter((x) => x.ip !== ip);
  out[to] = [v, ...out[to]];
  return out;
}

// LASTS: for how long, beside for good.
export const LASTS = [{ id: 'hour', label: 'For an hour', seconds: 3600 }, { id: 'day', label: 'For a day', seconds: 86400 }];

// owner(detail): whose address it is, from GET /detail: [{label, value}], and
// why there is nothing: the registry knows nobody (404), or didn't answer.
export function owner(d) {
  const w = d?.rdap || {};
  const rows = [['Owner', w.org], ['Network', w.name], ['Range', w.cidr], ['Country', w.country], ['Calls itself', d?.rdns]]
    .filter(([, x]) => x).map(([label, value]) => ({ label, value: String(value) }));
  return { rows, error: !w.error || w.org || w.name ? '' : /\b404\b/.test(w.error) ? 'Not known' : 'The registry didn\'t answer' };
}
