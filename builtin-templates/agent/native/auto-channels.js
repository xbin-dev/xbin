// native/auto-channels.js — chat channels on the Automations screens (D86):
// a channel appears when an adapter tile bound to this agent (a messaging
// bridge) says hello; a manager claims it; its owner decides who may talk
// (pairing codes, allowlists), which lane its conversations run in, and sees
// its sessions and the replies that could not be delivered. The state and
// the actions are model/auto-channels.js — the web's auto-channels.js draws
// the same.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ago } from '../model/auto.js';
import { st, draftOf, channelCan, pendingPeers, knownPeers, codeMinutes, claim, save, toggle, pair, peer, forget, resetSession, retry,
  del } from '../model/auto-channels.js';
import { channelClasses } from '../model/classes.js';
import { classPicker } from './classes.js';

// a row's facts as the one line of text a subtitle is: whose first (a colon), the rest with commas
const said = (whose, xs) => (whose ? whose + ': ' : '') + xs.filter(Boolean).join(', ');
export function channelRow(p, it) {
  const c = it.config || {};
  const { live } = channelCan(it);
  const badge = it.access === 'claim' ? ['new', 'accent'] : c.failedDeliveries ? [`${c.failedDeliveries} not delivered`, 'danger']
    : c.pendingPeers ? [`${c.pendingPeers} waiting to pair`, 'accent'] : it.unread ? [`${it.unread} new`, 'accent'] : !live ? ['off', 'muted'] : null;
  const whose = it.access === 'oversee' ? `${it.owner || 'managers'}'s` : it.access !== 'owner' && it.owner ? `by ${it.owner}` : '';
  return html`<row title=${it.name} subtitle=${said(whose, [it.summary, c.lastSeen ? `heard from ${ago(c.lastSeen)}` : '', it.runs ? `${it.runs} conversation${it.runs === 1 ? '' : 's'}` : ''])}
    icon="chat" badge=${badge ? badge[0] : nothing} tone=${badge ? badge[1] : nothing} nav @tap=${() => p.show('channel', it.id)}/>`;
}

export function channelDetail(p, it) {
  const c = it.config || {};
  const { owner, manage, claim: claiming } = channelCan(it);
  if (!st.draft || st.id !== it.id) st.draft = draftOf(it);
  const info = html`<section>
    <row title=${it.summary || it.name} subtitle=${said('', [c.botName ? `as ${c.botName}` : '', c.lastSeen ? `last heard from ${ago(c.lastSeen)}` : '']) || nothing}/>
    ${st.note ? html`<notice tone="ok" text=${st.note}/>` : nothing}
    ${manage && !claiming ? html`<toggle label="On" value=${!!it.enabled} @change=${() => toggle(it, p)}/>
      <button icon="trash" role="destructive" confirm=${{ title: `Remove "${it.name}"?`, destructive: true, label: 'Remove',
        message: 'Its conversations stay; if its adapter is still bound it shows up again, unclaimed.' }} @tap=${() => del(it, p)}>Remove</button>` : nothing}
  </section>`;
  if (claiming) {
    return html`${info}<section>
      <text>${`${c.adapter} connected this ${c.platform || 'chat'} account. Until someone claims it, the bot ignores every message.`}</text>
    </section>${rulesTpl(it, p, true)}`;
  }
  return html`${info}
    ${owner ? pairingTpl(it, p) : nothing}
    ${owner ? peopleTpl(it, p) : nothing}
    ${sessionsTpl(it, p, owner)}
    ${owner && st.failed.length ? failedTpl(it, p) : nothing}
    ${owner ? rulesTpl(it, p, false) : nothing}`;
}

function pairingTpl(it, p) {
  const pending = pendingPeers();
  if (st.draft.dmPolicy !== 'pairing' && !pending.length) return nothing;
  return html`<section title="Pairing" tip=${{ text: `Someone new who messages the bot gets a code and tells it to you. With an account here they link it themselves, on ${(it.config || {}).adapter}'s page.` }}>
    <field label="Code" inline value=${st.code} submit="done" @input=${(e) => { st.code = e.value; }} @submit=${() => pair(it, p)}/>
    <button @tap=${() => pair(it, p)}>Approve</button>
    ${repeat(pending, (x) => x.peerId, (x) => html`<row title=${x.name || x.peerId} subtitle=${x.peerId} mono="subtitle" detail=${`code valid for ${codeMinutes(x)} min`}>
      <actions><button @tap=${() => peer(it, p, x.peerId, { state: 'allowed' })}>Allow</button>
        <button role="destructive" @tap=${() => peer(it, p, x.peerId, { state: 'blocked' })}>Block</button></actions></row>`)}
  </section>`;
}

function peopleTpl(it, p) {
  const known = knownPeers();
  return html`<section title="People">
    ${known.length ? repeat(known, (x) => x.peerId, (x) => html`<row title=${x.name || x.peerId}
        subtitle=${said('', [x.peerId, x.xbinUser ? `linked to @${x.xbinUser} ${ago(x.linkedAt)}` : '', x.trusted ? 'trusted' : ''])}
        badge=${x.state} tone=${x.state === 'blocked' ? 'danger' : nothing}>
      <actions>
        <button @tap=${() => peer(it, p, x.peerId, { state: x.state === 'blocked' ? 'allowed' : 'blocked' })}>${x.state === 'blocked' ? 'Allow' : 'Block'}</button>
        ${st.draft.privateLane ? html`<button @tap=${() => peer(it, p, x.peerId, { trusted: !x.trusted })}>${x.trusted ? 'Untrust' : 'Trust'}</button>` : nothing}
        ${x.xbinUser ? html`<button @tap=${() => peer(it, p, x.peerId, { unlink: true })}>Unlink</button>` : nothing}
        <button role="destructive" @tap=${() => forget(it, p, x.peerId)}>Forget</button>
      </actions></row>`) : html`<empty title="Nobody yet"/>`}
    <field label="Allow someone" placeholder=${`their ${(it.config || {}).platform || 'platform'} user id`} value=${st.add} @input=${(e) => { st.add = e.value; }}/>
    <button @tap=${() => { const id = st.add.trim(); st.add = ''; if (id) peer(it, p, id, { state: 'allowed' }); }}>Allow</button>
  </section>`;
}

function sessionsTpl(it, p, owner) {
  return html`<section title="Sessions">
    ${st.sessions.length ? repeat(st.sessions, (s) => s.key, (s) => html`<row title=${s.key} mono="title"
        subtitle=${s.resets ? `started afresh ${s.resets}×` : nothing} detail=${s.lastIn ? ago(s.lastIn) : nothing}
        nav=${!!s.runId} @tap=${s.runId ? () => p.on.select(s.runId) : nothing}>
      ${owner && s.runId ? html`<actions><button icon="refresh" @tap=${() => resetSession(it, p, s.key)}>Start afresh</button></actions>` : nothing}
    </row>`) : html`<empty title="None yet"/>`}
  </section>`;
}

function failedTpl(it, p) {
  return html`<section title="Not delivered">${repeat(st.failed, (o) => o.id, (o) => html`<row title=${((o.body || {}).text || '').slice(0, 120)}
      subtitle=${(o.error || '').slice(0, 60) || nothing} badge=${o.kind} tone="danger">
    <actions><button icon="refresh" @tap=${() => retry(it, p, o.id)}>Retry</button></actions></row>`)}</section>`;
}

const O = (pairs) => pairs.map(([value, label]) => ({ value, label }));

// classesTpl: the classes its conversations run in (D116) — everyone else's
// reaches outside with no internal reach; trusted people's, with the private lane.
function classesTpl(d, p) {
  const cls = channelClasses(p.classes(), d);
  const pick = (k) => (v) => { d[k] = v; p.changed(); };
  return html`<section title="Classes">
    ${classPicker('Everyone else\'s class', cls.web.rows, cls.web.value, pick('webClass'))}
    ${d.privateLane ? classPicker('Trusted people\'s class', cls.private.rows, cls.private.value, pick('privateClass')) : nothing}
  </section>`;
}

function rulesTpl(it, p, claiming) {
  const d = st.draft;
  const set = (k, paint = false) => (e) => { d[k] = e.value; if (paint) p.changed(); };
  return html`<section title="Rules">
      <field label="Name" value=${d.name} @input=${set('name')}/>
      <picker label="Who can read its conversations" style="menu" value=${d.visibility}
        options=${O([['private', 'Only its owner'], ['team', 'Everyone who can open this agent']])} @change=${set('visibility', true)}/>
      <picker label="Direct messages" style="menu" value=${d.dmPolicy} @change=${set('dmPolicy', true)} options=${O([
        ['pairing', 'Anyone who pairs or links an account'], ['linked', 'Only people who linked their account'],
        ['allowlist', 'Only people you allow'], ['open', 'Anyone'], ['disabled', 'Off']])}/>
      <picker label="A conversation per" style="menu" value=${d.dmScope} options=${O([['', 'Person'], ['main', 'Everyone shares one']])} @change=${set('dmScope', true)}/>
    </section>
    <section title="Groups and channels">
      <picker label="Groups" style="menu" value=${d.groupPolicy} @change=${set('groupPolicy', true)}
        options=${O([['allowlist', 'Only the ones listed'], ['open', 'Any the bot is in'], ['disabled', 'Off']])}/>
      ${d.groupPolicy === 'allowlist' ? html`<field label="Listed conversation ids" placeholder="C0123, C0456" value=${d.allow} @input=${set('allow')}/>` : nothing}
      <toggle label="Answer only when mentioned" value=${d.requireMention} @change=${set('requireMention', true)}/>
      <toggle label="Follow a thread it answered in" value=${d.followThreads} @change=${set('followThreads', true)}/>
      <toggle label="One conversation per group, not per thread" value=${d.groupThreads === 'parent'}
        @change=${(e) => { d.groupThreads = e.value ? 'parent' : ''; p.changed(); }}/>
      <toggle label="Only people who linked their account" value=${d.linkedOnly} @change=${set('linkedOnly', true)}/>
    </section>
    <section title="Internal systems" tip=${{ text: 'A reply leaves the workspace, so a conversation here holds no internal data. Trusted people\'s and groups\' may.' }}>
      <toggle label="Trusted people and groups may reach them" value=${d.privateLane} @change=${set('privateLane', true)}/>
      ${d.privateLane ? html`<field label="Trusted group ids" value=${d.trustedGroups} @input=${set('trustedGroups')}/>
        <toggle label="People who linked their account are trusted" value=${d.trustLinked} @change=${set('trustLinked', true)}/>` : nothing}
    </section>
    ${classesTpl(d, p)}
    <section>
      <picker label="Start a conversation afresh" style="menu" value=${d.reset} @change=${set('reset', true)}
        options=${O([['', 'Never'], ['idle:3600', 'After an hour of quiet'], ['idle:86400', 'After a day of quiet'], ['daily:4', 'Every day at 4:00']])}/>
      <field label="Messages per person per minute" kind="number" placeholder="20" value=${String(d.ratePerMin || '')} @input=${set('ratePerMin')}/>
      <field label="Extra instructions" kind="multiline" placeholder="e.g. answer in the language you are written to" value=${d.system} @input=${set('system')}/>
      <button role="primary" @tap=${() => (claiming ? claim(it, p) : save(it, p))}>${claiming ? 'Claim' : 'Save rules'}</button>
    </section>`;
}
