// model/bridge.js — what the app's view says of the bridge, in words: the
// connection and what it still needs, a conversation as a row, a message in
// it and what became of it. From GET /status, /conversations and /messages
// (API.md). Pure functions: no DOM, no calls; card.js and native/ draw them.

// phaseOf: the connection's phase in words, with its glyph and tone; `short`,
// the words a half-width card's headline holds.
export function phaseOf(phase, detail = '') {
  switch (phase) {
    case 'connected': return { word: 'Connected', detail: '', icon: 'check', tone: 'ok' };
    case 'needs-agent': return { word: 'Not bound to an agent', short: 'No agent', detail: 'Bind its agent interface to an agent', icon: 'warning', tone: 'warn' };
    case 'needs-secrets': return { word: 'Needs its credentials', short: 'No credentials', detail: detail ? `${detail} is missing` : 'They are missing', icon: 'key', tone: 'warn' };
    case 'error': return { word: 'Not connected', detail, icon: 'error', tone: 'danger' };
    default: return { word: 'Connecting…', detail, icon: 'clock', tone: 'warn' };
  }
}

// The agent's reasons for not taking a message (docs/agent-inbox.md), in words.
const REASONS = {
  unclaimed: 'nobody has claimed this account on the agent yet', disabled: 'the account is switched off on the agent', bot: 'it is a bot\'s',
  'not-allowed': 'this person may not talk to the agent', pairing: 'they have to link their account first', 'link-required': 'they have to link their account first',
  'mention-required': 'it does not mention the bot', rate: 'too many in a minute',
};
export const reasonOf = (why) => REASONS[why] || why || 'the agent did not take it';

// plain: an answer's Markdown as one line of words, for a row.
export const plain = (t) => String(t || '').replace(/```[^\n]*\n?/g, '').replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/^\s*(?:#{1,6}|>|[-*+]|\d+\.)\s+/gm, '').replace(/[*_`~]{1,3}(\S(?:.*?\S)?)[*_`~]{1,3}/g, '$1').replace(/\s+/g, ' ').trim();

const isDM = (c) => !c.conversation.type || c.conversation.type === 'dm';

// row: a conversation as the list shows it: who or which channel, the last
// thing said, and what went wrong with it, if anything did.
export function row(c) {
  const dm = isDM(c), m = c.last;
  const said = m.hidden ? (m.dir === 'in' ? 'Wrote to the agent' : 'The agent answered')
    : [m.text ? (m.dir === 'out' ? plain(m.text) : m.text.replace(/\s+/g, ' ')) : (m.files || []).map((f) => f.name).join(', '), m.text && (m.files || []).length ? `(${m.files.length} ${m.files.length === 1 ? 'file' : 'files'})` : ''].filter(Boolean).join(' ');
  const by = m.hidden ? '' : m.dir === 'out' ? 'Agent: ' : dm ? '' : m.who ? `${m.who}: ` : '';
  const bad = m.state === 'failed' ? (m.dir === 'out' ? `Not sent: ${m.why}` : `Not delivered: ${m.why}`) : m.state === 'ignored' ? `Ignored: ${reasonOf(m.why)}` : m.state === 'sending' ? 'Being sent again' : '';
  return {
    key: `${c.account}|${c.conversation.id}`, title: dm ? c.peer || c.conversation.name || c.conversation.id : c.conversation.name || c.conversation.id,
    dm, icon: dm ? 'person' : c.conversation.type === 'group' ? 'people' : 'hash', at: m.at, line: bad || by + said, text: bad ? by + said : '',
    failed: m.state === 'failed', older: m.state === 'failed' ? c.failed - 1 : c.failed, retry: !!m.retry, last: m, live: m.state === 'sending' ? 'work' : '',
  };
}

// shown: the rows a search and a filter leave.
export function shown(list, { filter = 'all', query = '' } = {}) {
  const q = query.trim().toLowerCase();
  return list.filter((c) => (filter === 'all' || (filter === 'failed' ? c.failed > 0 : c.account === filter)))
    .map(row).filter((r) => !q || `${r.title} ${r.line} ${r.text}`.toLowerCase().includes(q));
}

// filters: what the chips over the list hold: failed ones when there are
// any, each account when there are several. None: no chips.
export function filters(list, accounts = []) {
  const failed = list.filter((c) => c.failed > 0).length;
  const more = [...(failed ? [{ value: 'failed', label: 'Failed', badge: String(failed), tone: 'danger' }] : []), ...(accounts.length > 1 ? accounts.map((a) => ({ value: a.id, label: a.name || a.id })) : [])];
  return more.length ? [{ value: 'all', label: 'All' }, ...more] : [];
}

// thread: a conversation's messages as a transcript draws them: a day
// before the first of it, each message with whether it is the first of its
// speaker's run, and under one that went wrong why.
export function thread(messages) {
  const out = [];
  let day = '', who = null;
  for (const m of messages) {
    const d = new Date(m.at).toDateString();
    if (d !== day) { day = d; who = null; out.push({ id: `day-${m.at}`, day: m.at }); }
    const by = m.dir === 'out' ? '' : m.who || 'Someone';
    out.push({
      id: m.id, m, out: m.dir === 'out', by, first: by !== who, text: m.hidden ? (m.dir === 'in' ? 'Its words are not kept' : 'The answer is not kept') : m.text || '', hidden: !!m.hidden,
      files: (m.files || []).map((f) => ({ name: f.name, mime: f.mime || '' })), status: m.state === 'failed' ? 'failed' : m.state === 'sending' ? 'sending' : '', retry: !!m.retry,
      why: m.state === 'failed' ? `Why: ${m.why}` : m.state === 'ignored' ? `Ignored: ${reasonOf(m.why)}` : '', bad: m.state === 'failed', kind: m.kind && m.kind !== 'answer' ? m.kind : '',
    });
    who = by;
  }
  return out;
}

// steps: what the bridge needs to work, in order, each done or not; the
// first that isn't is what a person does next.
export function steps(st, self) {
  const s = st.state || {}, info = st.info || {}, secrets = info.secrets || [];
  const real = (st.platforms || []).some((p) => p !== 'console');
  const missing = secrets.filter((f) => !(st.secretsSet || {})[f.name]);
  const accts = s.accounts || [];
  const out = [{ id: 'platform', done: real, title: real ? info.title || s.platform : 'No chat platform yet', text: real ? '' : 'It has a console to try it with' },
    { id: 'agent', done: !!st.agent, title: st.agent ? 'Bound to an agent' : 'Not bound to an agent', text: st.agent ? '' : `bx bind ${self} agent=apps/agent`, copy: `bx bind ${self} agent=apps/agent` }];
  if (secrets.length) out.push({ id: 'secrets', done: !missing.length, title: missing.length ? 'Credentials missing' : 'Credentials set', text: (missing.length ? missing : secrets).map((f) => f.label).join(', ') });
  if (st.agent && !missing.length) {
    const ok = s.phase === 'connected';
    out.push({ id: 'connect', done: ok, going: !ok && s.phase !== 'error', title: ok ? 'Connected' : s.phase === 'error' ? 'It can\'t connect' : 'Connecting', text: ok ? '' : s.detail || '',
      net: !ok && s.phase === 'error' && info.egress ? `bx bind ${self} net=${info.egress}` : '' });
  }
  for (const a of accts) {
    out.push({ id: `claim:${a.id}`, done: a.claimed === 'active', off: a.claimed === 'disabled', title: a.name || a.id,
      text: a.claimed === 'active' ? 'Claimed on the agent' : a.claimed === 'disabled' ? 'Switched off on the agent' : 'To be claimed on the agent: Automations' });
  }
  return out;
}

// next: the one thing in the way of messages, for the list's banner: null
// when there is none (a platform still to be added is no fault: the console works).
export function next(st, self) {
  const s = steps(st, self).find((x) => !x.done && !x.off && x.id !== 'platform');
  if (!s || s.going) return null;
  if (s.id === 'connect') { // refused for its credentials: another try with the same ones helps nobody
    const auth = /auth|token|credential|unauthori[sz]ed|forbidden|\b40[13]\b/i.test(s.text) && ((st.info || {}).secrets || []).length > 0;
    return { ...s, tone: 'danger', auth, do: auth ? 'Change the credentials' : 'Reconnect' };
  }
  return { ...s, tone: 'warn', do: { agent: 'Copy the command', secrets: 'Add them' }[s.id] || '' };
}

// ADD: what a coding agent in the tile's terminal is asked for a platform.
export const addPrompt = (name) => {
  const n = String(name || '').trim() || 'Slack';
  return `Add ${n} support to this messaging bridge: follow AGENTS.md — write _backend/platform_${n.toLowerCase().replace(/[^a-z0-9]+/g, '')}.go, test it against a fake, and tell me which credentials and egress it needs.`;
};

// secretError: a credential as typed that can't be right, before it is sent.
export const secretError = (f, v) => (v && f.prefix && !String(v).trim().startsWith(f.prefix) ? `It starts with ${f.prefix}` : '');
