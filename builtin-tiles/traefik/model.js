// model.js — what the public HTTPS tile's native view and card say, as pure
// functions of GET /state (API.md): no DOM, no calls. hack/tile-views.test.mjs
// pins them.
const DAY = 86400000;

// why(text): what traefik (or Let's Encrypt) said, in a few words; the text
// itself stands where there is room for it.
export function why(text) {
  const s = String(text || '');
  if (/NXDOMAIN|no valid A records|DNS problem/i.test(s)) return 'Its name doesn\'t lead here';
  if (/rateLimited|too many (certificates|failed|new orders)/i.test(s)) return 'Let\'s Encrypt\'s limit is reached';
  if (/Timeout during connect|firewall/i.test(s)) return 'Not reachable from outside';
  if (/connection refused/i.test(s)) return 'Nothing answers from outside';
  if (/unauthorized|Cannot negotiate ALPN|Incorrect validation/i.test(s)) return 'Another server answers there';
  if (/CAA/.test(s)) return 'Its DNS allows another authority only';
  if (/invalidContact|(contact|email)\b.*(invalid|forbidden|unable|not valid)|(invalid|unable)\b.*(contact|email)/i.test(s)) return 'The account email isn\'t accepted';
  if (/address already in use/i.test(s)) return 'The port is taken';
  if (/executable file not found/i.test(s)) return 'Traefik isn\'t installed';
  return 'It failed';
}

// certFor(st, host): the host's certificate, the one that lasts longest.
export const certFor = (st, host) => (st.certs || []).filter((c) => c.hosts.includes(host)).sort((a, b) => b.until - a.until)[0] || null;

// routes(st, now): each host with how it is: {host, tile, slot, state: {ok,
// icon, tone, word}, until, trouble}; what fails first, then by when their
// certificates end (Let's Encrypt's are renewed 30 days before: under 20
// something is wrong).
export function routes(st, now = Date.now()) {
  const tls = !(st.settings || {}).noTls && !!(st.settings || {}).email;
  const rank = (r) => (r.state.ok ? 2 : r.state.tone === 'danger' ? 0 : 1);
  return (st.routes || []).map((r) => {
    const c = certFor(st, r.host), t = (st.troubles || []).find((x) => x.host === r.host) || null;
    const left = c ? Math.floor((c.until - now) / DAY) : 0;
    let state;
    if (!tls) state = { ok: (st.settings || {}).noTls, icon: 'globe', tone: st.settings?.noTls ? 'muted' : 'warn', word: st.settings?.noTls ? '' : 'Without HTTPS' };
    else if (c && left < 0) state = { ok: false, icon: 'error', tone: 'danger', word: 'Certificate has ended' };
    else if (c && c.test) state = { ok: false, icon: 'warning', tone: 'warn', word: 'Test certificate' };
    else if (c && left < 20) state = { ok: false, icon: 'warning', tone: 'warn', word: left === 0 ? 'Ends today' : `Ends in ${left} ${left === 1 ? 'day' : 'days'}` };
    else if (c) state = { ok: true, icon: 'lock', tone: 'ok', word: '' };
    else if (t) state = { ok: false, icon: 'error', tone: 'danger', word: 'No certificate' };
    else state = { ok: false, icon: 'timer', tone: 'warn', word: 'Waits for a certificate' };
    return { host: r.host, tile: r.component, slot: r.slot, zone: r.zone || '', state, cert: c, trouble: t };
  }).sort((a, b) => rank(a) - rank(b) || (a.cert?.until || 0) - (b.cert?.until || 0) || a.host.localeCompare(b.host));
}

// left(route): how long its certificate lasts, in words.
export function left(r, now = Date.now()) {
  if (!r.cert) return '';
  const d = Math.max(0, Math.floor((r.cert.until - now) / DAY));
  return d === 1 ? '1 day left' : `${d} days left`;
}

export const matches = (r, q) => !q.trim() || `${r.host} ${r.tile} ${r.zone}`.toLowerCase().includes(q.trim().toLowerCase());

// late(st): what isn't installed yet, '' when all is. A backend that doesn't say
// its version is the one from before this page, which goes on until its update's
// setup has run.
export const late = (st) => (st.wanted ? `${st.wanted} isn't installed yet` : st.version === undefined ? 'The update isn\'t installed yet' : '');

// overall(st): the whole of it in a line: {tone, icon, title, text, fix?}.
// fix: 'email' where the settings can put it right.
export function overall(st, now = Date.now()) {
  const rs = routes(st, now), bad = rs.filter((r) => !r.state.ok).length, n = rs.length;
  const email = !st.settings?.noTls && !st.settings?.email;
  // what it said last is why; that HTTPS waits for an email (its own note, before it has started) is no fault
  const said = loose(st)[0]?.text || (email && /^TLS is OFF/.test(st.error) ? '' : st.error) || '';
  if (!st.running && (said || !email)) {
    return { ok: false, tone: 'danger', icon: 'error', title: 'Not running', text: why(said) === 'It failed' ? said : why(said) };
  }
  if (email) return { ok: false, tone: 'warn', icon: 'unlock', title: 'HTTPS is off', text: 'Certificates need an email address', fix: 'email' };
  if (st.error) return { ok: false, tone: 'danger', icon: 'error', title: 'Something is wrong', text: st.error };
  if (st.settings?.noTls) return { ok: true, tone: 'ok', icon: 'globe', title: 'Up, plain HTTP', text: 'HTTPS ends in front of it' };
  if (bad) return { ok: false, tone: 'warn', icon: 'warning', title: `${bad} of ${n} ${n === 1 ? 'site' : 'sites'} not right`, text: '' };
  if (late(st)) return { ok: false, tone: 'warn', icon: 'warning', title: st.version ? `Up, with Traefik ${st.version}` : 'Up, with the old Traefik', text: late(st) };
  return { ok: true, tone: 'ok', icon: 'lock', title: 'Up, with HTTPS', text: st.settings?.staging ? 'With test certificates' : '' };
}

// loose(st): what failed and belongs to no site on the list.
export const loose = (st) => (st.troubles || []).filter((t) => !t.host || !(st.routes || []).some((r) => r.host === t.host));

export const mode = (s) => (s?.noTls ? 'plain' : s?.staging ? 'staging' : 'https');
export const settingsOf = (m, email) => ({ email: email.trim(), staging: m === 'staging', noTls: m === 'plain' });
export const emailOK = (m, email) => m === 'plain' || /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim());
