// model.js — what the webhooks tile's native view and card say, as pure
// functions of GET /hooks and GET /deliveries/{id} (API.md): no DOM, no
// calls. hack/tile-views.test.mjs pins them.

// Who sends to an endpoint, and what follows from it: how a call is checked
// and where the event's name and id are read.
export const SENDERS = {
  '': { label: 'Anything', eventIdFrom: '', topicFrom: '' },
  github: { label: 'GitHub', auth: 'hmac', eventIdFrom: 'header:X-GitHub-Delivery', topicFrom: 'header:X-GitHub-Event' },
  gitlab: { label: 'GitLab', auth: 'token', eventIdFrom: 'header:X-Gitlab-Event-UUID', topicFrom: 'json:object_kind' },
};

// senderOf(hook): which of them it was made for ('' when it is none of them).
export const senderOf = (h) => Object.keys(SENDERS).find((k) => k && SENDERS[k].topicFrom === (h.topicFrom || '')) || '';

// about(hook): what it is, beside its name.
export function about(h) {
  const s = senderOf(h);
  return `${s ? SENDERS[s].label : 'Anything'}, ${h.auth === 'hmac' ? 'signed' : 'with a token'}`;
}

// nameProblem(name, hooks): why an endpoint can't be called that ('' = it can;
// an empty name isn't said, the button just waits).
export function nameProblem(name, hooks = []) {
  const n = String(name || '').trim();
  if (!n) return '';
  if (/[\s/]/.test(n)) return 'No spaces or slashes';
  if (n.length > 60) return 'At most 60 characters';
  if (hooks.some((h) => h.name === n)) return 'There is one with this name';
  return '';
}

// short('apps/agent') → 'agent': a tile by its last name.
export const short = (path) => String(path || '').split('/').pop();

// state(delivery): what became of it. ok says it arrived, word is the mark's,
// text the whole of it.
export function state(d) {
  const to = String(d.result || '').replace(/^(delivered to|no trigger takes it on|try again:)\s*/, '').split(', ')
    .map((x) => short(x.replace(/ \(\d+\)$/, ''))).join(', ');
  switch (d.status) {
    case 202: return { ok: true, icon: 'check-circle', tone: 'ok', word: 'Delivered', text: to ? `Delivered to ${to}` : 'Delivered' };
    case 401: return { ok: false, icon: 'lock', tone: 'danger', word: 'Refused', text: 'Refused: wrong token or signature' };
    case 404: return { ok: false, icon: 'warning', tone: 'warn', word: 'Nothing takes it', text: to ? `No trigger takes it on ${to}` : 'No trigger takes it' };
    case 503: return { ok: false, icon: 'error', tone: 'danger', word: 'Not delivered',
      text: /^not bound/.test(d.result) ? 'Not delivered: no agent is connected' : `Not delivered: ${to || 'the agent'} didn't take it` };
    default: return { ok: d.status >= 200 && d.status < 300, icon: 'info', tone: 'muted', word: String(d.status), text: d.result || String(d.status) };
  }
}

// event(delivery, hook): what happened, out of its topic ("gh/push" → "push").
export function event(d, h) {
  const t = String(d.topic || '');
  const rest = h && t.startsWith(`${h.name}/`) ? t.slice(h.name.length + 1) : t.includes('/') ? t.slice(t.indexOf('/') + 1) : '';
  return rest.replace(/_/g, ' ');
}

// rows(st, filter): the deliveries a list shows, newest first. filter: 'all',
// 'failed' or a hook's id.
export function rows(st, filter = 'all') {
  const by = new Map((st?.hooks || []).map((h) => [h.id, h]));
  return (st?.deliveries || []).slice().reverse()
    .filter((d) => filter === 'all' || (filter === 'failed' ? !state(d).ok : d.hook === filter))
    .map((d) => {
      const h = by.get(d.hook), s = state(d), what = event(d, h);
      const name = h ? h.name : String(d.topic || d.hook).split('/')[0];
      return {
        id: d.id || `${d.at}:${d.hook}:${d.eventId || ''}`, d, hook: h, at: d.at * 1000, day: new Date(d.at * 1000).setHours(0, 0, 0, 0), state: s,
        name, what, title: what ? what[0].toUpperCase() + what.slice(1) : d.test ? 'Test' : name, text: d.summary || '',
      };
    });
}
export const failed = (st) => (st?.deliveries || []).filter((d) => !state(d).ok).length;

// chips(st): the list's filters: only those that would show something, and
// none at all while there is one kind of row.
export function chips(st) {
  const n = failed(st), all = (st?.deliveries || []).length;
  const seen = (st?.hooks || []).filter((h) => (st.deliveries || []).some((d) => d.hook === h.id));
  const out = [{ value: 'all', label: 'All' }];
  if (n && n < all) out.push({ value: 'failed', label: 'Failed', badge: String(n), tone: 'danger' });
  if (seen.length > 1) out.push(...seen.map((h) => ({ value: h.id, label: h.name })));
  return out.length > 1 ? out : [];
}

// lastOf(st, hook): its newest delivery, or null.
export const lastOf = (st, id) => (st?.deliveries || []).filter((d) => d.hook === id).at(-1) || null;

// address(st, hook): the URL a sender is given; '' while the tile isn't
// published (nobody can send anything there yet).
export const address = (st, h) => (st?.host ? `https://${st.host}/hook/${h.id}` : '');
export const withToken = (url, secret) => (url ? `${url}?token=${secret}` : '');

// setup(st, self): what is still missing before anything can arrive, first
// things first: [{id, title, text, cmd}].
export function setup(st, self) {
  const out = [];
  if (!(st?.agents || []).length) out.push({ id: 'agent', title: 'No agent connected', text: 'Deliveries have nowhere to go', cmd: `bx bind ${self} agents=apps/agent` });
  if (!st?.host) out.push({ id: 'host', title: 'Not public yet', text: 'Nobody outside can reach the addresses', cmd: `bx expose ${self} hooks=apps/traefik --host hooks.example.com` });
  return out;
}

// takers(triggers, hook): the agents' triggers that a delivery of the hook
// may run: GET /agent-triggers' {agent: [{name, match, enabled}]}. A match is
// the start of a topic, and a hook's topics are its name and <name>/<event>.
export function takers(triggers, h) {
  const out = [];
  for (const [agent, list] of Object.entries(triggers || {})) {
    if (h.agent && h.agent !== agent) continue;
    for (const t of list || []) {
      const m = String(t.match || '');
      if (!`${h.name}/`.startsWith(m) && !m.startsWith(`${h.name}/`)) continue;
      out.push({ id: `${agent}|${t.name}`, name: t.name, agent, on: t.enabled !== false, only: m.startsWith(`${h.name}/`) ? m.slice(h.name.length + 1).replace(/_/g, ' ') : '' });
    }
  }
  return out;
}

// unkept(st, row): what a delivery's screen says where what was sent isn't
// here: null (it is, or that is not this person's to know), or {why, offer}.
// offer: nothing is kept yet and this person may have it kept from now on; a
// refused delivery's body never is.
export function unkept(st, r) {
  if (r.d.kept || (st.keep && st.mayChange === false)) return null;
  return { why: st.keep && r.d.size > 65536 ? 'Over 64 KB' : '', offer: !st.keep && st.mayChange !== false && r.d.status !== 401 };
}
export const KEPT = 'The last 50, for 7 days';

// body(one): what was sent, readable: {text, kind}. GET /deliveries/{id}.
export function body(one) {
  if (!one) return { text: '', kind: '' };
  if (one.data !== undefined && one.data !== null) return { text: JSON.stringify(one.data, null, 2), kind: 'JSON' };
  return { text: one.text || '', kind: 'Text' };
}

export function size(n) {
  if (!n) return '';
  if (n < 1024) return `${n} bytes`;
  if (n < 1048576) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`;
  return `${(n / 1048576).toFixed(1)} MB`;
}

// from(userAgent): who sent it, in a word or two ("GitHub-Hookshot/0a1b" → "GitHub").
export function from(ua) {
  const s = String(ua || '');
  if (/^GitHub-Hookshot/i.test(s)) return 'GitHub';
  if (/^GitLab/i.test(s)) return 'GitLab';
  return s.split(/[ /(]/)[0];
}
