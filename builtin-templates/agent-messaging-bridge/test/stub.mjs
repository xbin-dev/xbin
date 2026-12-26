// stub.mjs — the bridge's backend, played: stub(seed) replaces xbin.fetch
// (and xbin.iface('agent')) for this tile's own routes (API.md) and the
// agent's /adapter/link*, and keeps what is changed. In globalThis.__calls:
// what the view sent. demo(now) is a bridge to Slack with a week behind it.
// The tests (hack/messaging-bridge-native.test.mjs), the fixtures and the
// app's stand-in tile (native/ios/scripts/testdata/e2e-tiles/bridge) use it.
const MIN = 60e3, H = 60 * MIN, D = 24 * H;

export function demo(now = Date.now()) {
  let n = 0;
  const m = (conv, ago, dir, text, o = {}) => ({ id: `m${++n}`, at: now - ago, dir, account: o.account || 'T1', conversation: conv, text, state: 'ok', ...(dir === 'out' ? { kind: 'answer' } : {}), ...o });
  const support = { id: 'C1', type: 'channel', name: 'support' }, ops = { id: 'C2', type: 'channel', name: 'ops' }, uma = { id: 'D1', type: 'dm' }, cy = { id: 'D2', type: 'dm' }, labs = { id: 'C7', type: 'channel', name: 'lab-notes' }, trio = { id: 'G1', type: 'group', name: 'Lena, Bo and the bot' };
  return {
    status: {
      state: { platform: 'slack', phase: 'connected', since: Math.round((now - 3 * D) / 1000), accounts: [{ id: 'T1', name: 'Harbour Works', channelId: 7, claimed: 'active' }, { id: 'T2', name: 'Harbour Labs', channelId: 8, claimed: 'active' }] },
      info: { name: 'slack', title: 'Slack', egress: 'internet:*.slack.com:443', secrets: [{ name: 'app-token', label: 'App token', prefix: 'xapp-', hint: 'Basic Information, App-Level Tokens' }, { name: 'bot-token', label: 'Bot token', prefix: 'xoxb-', hint: 'OAuth and Permissions' }], setup: [] },
      secretsSet: { 'app-token': true, 'bot-token': true }, platforms: ['slack', 'console'], agent: true, keep: true,
      events: [{ at: Math.round((now - 3 * D) / 1000), kind: 'note', text: 'socket mode: connected to T1, T2' }, { at: Math.round((now - 2 * H) / 1000), kind: 'error', where: 'C2', text: 'couldn\'t post a reply: not_in_channel' }, { at: Math.round((now - 4 * MIN) / 1000), kind: 'in', where: 'support', who: 'Lena Ortiz', text: 'Is the order export slow for anyone else?', verdict: 'accepted' }],
    },
    messages: [
      m(trio, 5 * D, 'in', 'Can you book the small room for Friday?', { who: 'Lena Ortiz' }), m(trio, 5 * D - MIN, 'out', 'Booked, **10:00 to 11:00**.'),
      m(cy, 30 * H, 'in', '', { who: 'Cyril Moreau', state: 'ignored', why: 'link-required', hidden: true }),
      m(labs, 26 * H, 'in', 'New centrifuge arrived', { who: 'Mina Park', account: 'T2', state: 'ignored', why: 'mention-required' }),
      m(uma, 9 * H, 'in', '', { who: 'Uma Lind', hidden: true }), m(uma, 9 * H - MIN, 'out', '', { hidden: true }),
      m(support, 25 * H, 'in', 'The invoice PDF has last year\'s address on it. Who can change that?', { who: 'Bo Tanaka', files: [{ name: 'invoice-2041.pdf', mime: 'application/pdf', size: 217088 }] }),
      m(support, 25 * H - 2 * MIN, 'out', 'It comes from the company profile. I changed it and rendered the invoice again; the new one is attached.\n\n1. The address is *Quay 4*\n2. Nothing else moved', { files: [{ name: 'invoice-2041.pdf', mime: 'application/pdf', size: 217090 }] }),
      m(support, 25 * H - 4 * MIN, 'in', 'Perfect, thank you!', { who: 'Bo Tanaka' }),
      m(ops, 2 * H + MIN, 'in', 'Deploy the staging branch?', { who: 'Bo Tanaka' }),
      m(ops, 2 * H, 'out', 'Staging is at `4f1c2e9`, all 212 tests passed. Shall I deploy it?', { state: 'failed', why: 'not_in_channel', retry: true, kind: 'question' }),
      m(support, 6 * MIN, 'in', 'Is the order export slow for anyone else?', { who: 'Lena Ortiz' }),
      m(support, 5 * MIN, 'in', 'It took four minutes just now', { who: 'Lena Ortiz' }),
      m(support, 3 * MIN, 'out', 'Yes: since 09:40 it waits for a lock the nightly report still holds. I can end the report now, it will run again tonight.', { kind: 'question' }),
    ],
    links: [{ channelId: 7, platform: 'slack', account: 'Harbour Works', peerId: 'U777', name: 'Ada Okafor' }],
  };
}

// playing: a copy as it comes: the console, nothing said yet.
export function playing(now = Date.now()) {
  return { status: { state: { platform: 'console', phase: 'connected', since: Math.round(now / 1000) - 60, accounts: [{ id: 'console', name: 'try-out', channelId: 7, claimed: 'active' }] }, info: { name: 'console', title: 'Console', secrets: [], setup: [] },
    secretsSet: {}, platforms: ['console'], agent: true, keep: true, events: [] }, messages: [], links: [] };
}

export function stub(seed, { self = xbin.self, later = (fn) => setTimeout(fn, 600) } = {}) {
  const st = JSON.parse(JSON.stringify(seed));
  const calls = globalThis.__calls = [];
  const json = (v, status = 200) => new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } });
  const tell = () => globalThis.xbn?.changed?.({ keys: ['messages'] });
  const talks = () => {
    const by = new Map();
    for (const m of st.messages) {
      const k = `${m.account}|${m.conversation.id}`, c = by.get(k) || { account: m.account, conversation: m.conversation, count: 0, failed: 0, ignored: 0 };
      Object.assign(c, { last: m, count: c.count + 1, failed: c.failed + (m.state === 'failed'), ignored: c.ignored + (m.state === 'ignored') });
      if (m.dir === 'in' && m.conversation.type === 'dm') c.peer = m.who;
      by.set(k, c);
    }
    return [...by.values()].sort((a, b) => b.last.at - a.last.at);
  };
  let n = 100;
  const add = (m) => { st.messages.push({ id: `n${++n}`, at: Date.now(), state: 'ok', ...m }); tell(); };
  const routes = {
    'GET /status': () => json(st.status), 'GET /conversations': () => json({ conversations: talks() }),
    'GET /card': () => json({ platform: st.status.state.platform, title: st.status.info.title, phase: st.status.state.phase, detail: st.status.state.detail || '', since: st.status.state.since * 1000, accounts: st.status.state.accounts.length, claimed: st.status.state.accounts.filter((a) => a.claimed === 'active').length,
      unclaimed: st.status.state.accounts.filter((a) => a.claimed === 'unclaimed').length, in: st.messages.filter((m) => m.dir === 'in').length, out: st.messages.filter((m) => m.dir === 'out').length, failed: st.messages.filter((m) => m.state === 'failed').length, agent: st.status.agent }),
    'GET /messages': (q) => json({ messages: st.messages.filter((m) => m.account === q.get('account') && m.conversation.id === q.get('conversation')) }),
    'POST /reconnect': () => { Object.assign(st.status.state, { phase: 'connected', detail: '' }); return json({ ok: 'true' }); },
    'PUT /config': (q, b) => { if ('keep' in b) st.status.keep = b.keep; if (b.platform) st.status.state.platform = b.platform; return json(b); },
    'PUT /config/secrets': (q, b) => {
      for (const [k, v] of Object.entries(b)) { const f = st.status.info.secrets.find((x) => x.name === k); if (v && f.prefix && !v.startsWith(f.prefix)) return json({ error: `${f.label} starts with ${f.prefix}` }, 400); st.status.secretsSet[k] = !!v; }
      if (st.status.info.secrets.every((f) => st.status.secretsSet[f.name])) Object.assign(st.status.state, { phase: 'connected', detail: '', since: Math.round(Date.now() / 1000), accounts: st.accounts || st.status.state.accounts });
      return json({ ok: 'true' });
    },
    'POST /test': (q, b) => { const c = talks().find((x) => x.account === b.account && x.conversation.id === b.conversation); if (!c) return json({ error: 'the bridge hasn\'t heard from that conversation' }, 404); add({ dir: 'out', kind: 'notice', account: b.account, conversation: c.conversation, text: 'This is a test from xbin: the bridge can post here.' }); return json({ ok: 'true' }); },
    'POST /console/send': (q, b) => {
      add({ dir: 'in', account: 'console', conversation: b.conversation, who: b.as.name, text: b.text });
      later(() => add({ dir: 'out', kind: 'answer', account: 'console', conversation: b.conversation, text: `You said: **${b.text}**` }));
      return json({ messageId: 'x' });
    },
  };
  const agent = `/api/apps/agent`;
  xbin.iface = (slot) => (slot === 'agent' && st.status.agent ? { url: agent } : null);
  xbin.fetch = async (url, o = {}) => {
    const u = new URL(String(url), 'http://t'), method = (o.method || 'GET').toUpperCase(), body = o.body ? JSON.parse(o.body) : null;
    calls.push({ method, url: u.pathname + u.search, body });
    if (u.pathname === `${agent}/adapter/links`) return json({ links: st.links });
    if (u.pathname === `${agent}/adapter/link`) {
      if (body.code.length !== 8) return json({ error: 'that code is not one of this agent\'s, or it has expired' }, 404);
      st.links.push({ channelId: 7, platform: st.status.state.platform, account: 'Harbour Works', peerId: 'U900', name: 'Ada (phone)' });
      return json({ name: 'Ada (phone)', platform: 'slack' });
    }
    if (u.pathname.startsWith(`${agent}/adapter/links/`)) { st.links = st.links.filter((l) => !u.pathname.endsWith(`/${l.channelId}/${l.peerId}`)); return json({ ok: true }); }
    const path = u.pathname.slice(`/api/${self}`.length);
    const again = /^\/messages\/([^/]+)\/retry$/.exec(path);
    if (again) {
      const m = st.messages.find((x) => x.id === again[1]);
      if (!m) return json({ error: 'no such message' }, 404);
      m.state = 'sending';
      later(() => { Object.assign(m, { state: 'ok', why: '', retry: false, at: Date.now() }); tell(); });
      return json({ state: 'sending' }, 202);
    }
    const fn = routes[`${method} ${path}`];
    return fn ? fn(u.searchParams, body) : json({ error: `no route ${method} ${path}` }, 404);
  };
  return st;
}
