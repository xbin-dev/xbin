// auto-channels.js — chat channels on the Automations page (D86), as the web
// draws them (the state: model/auto-channels.js). A channel
// appears when an adapter tile bound to this agent (a messaging bridge) says
// hello. A manager claims it; its owner decides who may talk (pairing codes,
// allowlists), which lane its conversations run in, and sees its sessions and
// the replies that could not be delivered. The adapter side is
// /docs/agent-inbox.md.
import { html, nothing } from '/vendor/lit-all.min.js';
import { extendKind, ago } from './model/auto.js';
import { st, draftOf, channelCan, pendingPeers, knownPeers, codeMinutes, claim, save, toggle, pair, peer, forget, resetSession, retry,
  del as remove } from './model/auto-channels.js';
import { channelClasses } from './model/classes.js';
import { classFieldTpl } from './classes.js';
import { facts } from './facts.js'; // facts side by side, each its own element

// The channel's state and actions are model/auto-channels.js (shared with the
// native view); what is drawn here, and the "are you sure?" before a removal.
async function del(it, page) {
  if (!confirm(`Remove "${it.name}"? Its conversations stay; if its adapter is still bound it shows up again, unclaimed.`)) return;
  await remove(it, page);
}

// --- the card and the detail -------------------------------------------------

function card(p, it) {
  const c = it.config || {};
  const { live } = channelCan(it);
  return html`<div class="acard2 ${live ? '' : 'off'}" data-auto=${'channel:' + it.id} @click=${() => p.show('channel', it.id)}>
    <div class="ah"><span class="nm">${it.name}</span>
      ${it.access === 'claim' ? html`<span class="badge unread">new — claim it</span>` : nothing}
      ${c.pendingPeers ? html`<span class="badge unread">${c.pendingPeers} waiting to pair</span>` : nothing}
      ${c.failedDeliveries ? html`<span class="badge error">${c.failedDeliveries} not delivered</span>` : nothing}
      ${it.unread ? html`<span class="badge unread">${it.unread} new</span>` : nothing}
      ${live ? nothing : html`<span class="badge">off</span>`}
      <span style="flex:1"></span>
      ${it.access === 'oversee' ? html`<span class="muted small">${it.owner || 'managers'}'s</span>`
        : it.access !== 'owner' && it.owner ? html`<span class="muted small">by ${it.owner}</span>` : nothing}
    </div>
    <div class="as muted small">${facts([it.summary, c.lastSeen ? `heard from ${ago(c.lastSeen)}` : '', it.runs ? `${it.runs} conversation${it.runs === 1 ? '' : 's'}` : ''])}</div>
  </div>`;
}

function head(it, p) {
  if (!channelCan(it).manage) return nothing;
  return html`<label class="chk small"><input type="checkbox" .checked=${it.enabled} @change=${() => toggle(it, p)}> on</label>
    <button class="btn rm btnsm" @click=${() => del(it, p)}>Remove</button>`;
}

function detail(it, p) {
  const c = it.config || {};
  const { owner, claim: claiming } = channelCan(it);
  if (!st.draft || st.id !== it.id) st.draft = draftOf(it);
  const info = html`<div class="muted small">${facts([it.summary, c.botName ? `as ${c.botName}` : '', c.lastSeen ? `last heard from ${ago(c.lastSeen)}` : ''])}</div>
    ${st.note ? html`<div class="note small">${st.note}</div>` : nothing}`;
  if (claiming) {
    return html`${info}
      <p class="small">${c.adapter} connected this ${c.platform || 'chat'} account. Until someone claims it, the bot ignores every
        message. Claiming makes it yours: its conversations are yours (or your team's), under the rules below — you can change
        them any time.</p>
      ${rulesTpl(it, p, true)}`;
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
  return html`<h5>Pairing</h5>
    <div class="muted small">Someone new who messages the bot gets a code. If they have an account here they link it themselves
      (on <code>${(it.config || {}).adapter}</code>'s page); otherwise they tell you the code and you enter it here.</div>
    <div class="chadd"><input class="mono" placeholder="code" .value=${st.code} @input=${(e) => { st.code = e.target.value; }}
        @keydown=${(e) => { if (e.key === 'Enter') pair(it, p); }}>
      <button class="btn btnsm" @click=${() => pair(it, p)}>Approve</button></div>
    ${pending.map((x) => html`<div class="chrow" data-peer=${x.peerId}><span>${x.name || x.peerId}</span>
      <span class="muted small mono">${x.peerId}</span><span style="flex:1"></span>
      <span class="muted small">code valid for ${codeMinutes(x)} min</span>
      <button class="btn ghost btnsm" @click=${() => peer(it, p, x.peerId, { state: 'allowed' })}>Allow</button>
      <button class="btn ghost btnsm" @click=${() => peer(it, p, x.peerId, { state: 'blocked' })}>Block</button></div>`)}`;
}

function peopleTpl(it, p) {
  const known = knownPeers();
  return html`<h5>People</h5>
    ${known.length ? known.map((x) => html`<div class="chrow" data-peer=${x.peerId}><span>${x.name || x.peerId}</span>
      <span class="muted small mono">${x.peerId}</span>
      <span class="badge ${x.state === 'blocked' ? 'error' : ''}">${x.state}</span>
      ${x.xbinUser ? html`<span class="badge unread" title="linked ${ago(x.linkedAt)}">@${x.xbinUser}</span>
        <button class="btn ghost btnsm" title="they speak as themselves until unlinked" @click=${() => peer(it, p, x.peerId, { unlink: true })}>Unlink</button>` : nothing}
      <span style="flex:1"></span>
      ${st.draft.privateLane ? html`<label class="chk small" title="may reach internal systems (the private lane) and /approve tool calls">
        <input type="checkbox" .checked=${x.trusted} @change=${() => peer(it, p, x.peerId, { trusted: !x.trusted })}> trusted</label>` : nothing}
      <button class="btn ghost btnsm" @click=${() => peer(it, p, x.peerId, { state: x.state === 'blocked' ? 'allowed' : 'blocked' })}>
        ${x.state === 'blocked' ? 'Allow' : 'Block'}</button>
      <button class="btn ghost btnsm" title="they pair again next time" @click=${() => forget(it, p, x.peerId)}>Forget</button></div>`)
      : html`<div class="muted small empty-line">nobody yet</div>`}
    <div class="chadd"><input class="mono" placeholder="their ${(it.config || {}).platform || 'platform'} user id" .value=${st.add}
        @input=${(e) => { st.add = e.target.value; }}>
      <button class="btn ghost btnsm" @click=${() => { const id = st.add.trim(); st.add = ''; if (id) peer(it, p, id, { state: 'allowed' }); }}>Allow</button></div>`;
}

function sessionsTpl(it, p, owner) {
  return html`<h5>Sessions</h5>
    ${st.sessions.length ? st.sessions.map((s) => html`<div class="chrow">
      <a class="mono small" @click=${() => s.runId && p.on.select(s.runId)} title="open its conversation">${s.key}</a>
      <span style="flex:1"></span>
      <span class="muted small">${facts([s.lastIn ? ago(s.lastIn) : '', s.resets ? `started afresh ${s.resets}×` : ''])}</span>
      ${owner && s.runId ? html`<button class="btn ghost btnsm" @click=${() => resetSession(it, p, s.key)}>Start afresh</button>` : nothing}
    </div>`) : html`<div class="muted small empty-line">none yet — each DM and thread gets its own</div>`}`;
}

function failedTpl(it, p) {
  return html`<h5>Not delivered</h5>
    ${st.failed.map((o) => html`<div class="chrow"><span class="badge error">${o.kind}</span>
      <span class="small">${(o.body.text || '').slice(0, 120)}</span><span style="flex:1"></span>
      <span class="muted small" title=${o.error}>${(o.error || '').slice(0, 60)}</span>
      <button class="btn ghost btnsm" @click=${() => retry(it, p, o.id)}>Retry</button></div>`)}`;
}

function rulesTpl(it, p, claiming) {
  const d = st.draft;
  const set = (k) => (e) => { d[k] = e.target.type === 'checkbox' ? e.target.checked : e.target.value; p.changed(); };
  const opt = (k, v, label) => html`<option value=${v} ?selected=${d[k] === v}>${label}</option>`;
  return html`<h5>Rules</h5>
    <div class="row2">
      <div class="field"><label>Name</label><input .value=${d.name} @input=${set('name')}></div>
      <div class="field"><label>Who can read its conversations</label><select @change=${set('visibility')}>
        ${opt('visibility', 'private', 'only its owner')}${opt('visibility', 'team', 'everyone who can open this agent')}</select></div>
    </div>
    <div class="row2">
      <div class="field"><label>Direct messages</label><select @change=${set('dmPolicy')}>
        ${opt('dmPolicy', 'pairing', 'new people link their account, or pair with a code you approve')}
        ${opt('dmPolicy', 'linked', 'only people who linked their xbin account')}${opt('dmPolicy', 'allowlist', 'only people you allow')}
        ${opt('dmPolicy', 'open', 'anyone')}${opt('dmPolicy', 'disabled', 'off')}</select></div>
      <div class="field"><label>A conversation per</label><select @change=${set('dmScope')}>
        ${opt('dmScope', '', 'person')}${opt('dmScope', 'main', 'nobody — everyone shares one')}</select></div>
    </div>
    <div class="row2">
      <div class="field"><label>Groups and channels</label><select @change=${set('groupPolicy')}>
        ${opt('groupPolicy', 'allowlist', 'only the ones listed')}${opt('groupPolicy', 'open', 'any the bot is in')}
        ${opt('groupPolicy', 'disabled', 'off')}</select></div>
      ${d.groupPolicy === 'allowlist' ? html`<div class="field"><label>Listed (conversation ids)</label>
        <input class="mono" .value=${d.allow} @input=${set('allow')} placeholder="C0123, C0456"></div>` : nothing}
    </div>
    <div class="field">
      <label class="chk small"><input type="checkbox" .checked=${d.requireMention} @change=${set('requireMention')}> in groups, answer only when mentioned</label>
      <label class="chk small"><input type="checkbox" .checked=${d.followThreads} @change=${set('followThreads')}> …and keep following a thread it answered in</label>
      <label class="chk small"><input type="checkbox" .checked=${d.groupThreads === 'parent'}
        @change=${(e) => { d.groupThreads = e.target.checked ? 'parent' : ''; p.changed(); }}> one conversation per group, not per thread</label>
      <label class="chk small"><input type="checkbox" .checked=${d.linkedOnly} @change=${set('linkedOnly')}> in groups, only people who linked their xbin account</label>
    </div>
    <div class="field"><label class="chk small"><input type="checkbox" .checked=${d.privateLane} @change=${set('privateLane')}>
      trusted people and groups may reach internal systems (the private lane)</label>
      <div class="muted small">Otherwise every conversation here runs in the web lane: a reply leaves the workspace, so it never
        holds internal data. Trust people under People.</div>
      ${d.privateLane ? html`<input class="mono" .value=${d.trustedGroups} @input=${set('trustedGroups')} placeholder="trusted group ids">
        <label class="chk small"><input type="checkbox" .checked=${d.trustLinked} @change=${set('trustLinked')}> people who linked their xbin account count as trusted</label>` : nothing}
    </div>
    ${classesTpl(d, p)}
    <div class="row2">
      <div class="field"><label>Start a conversation afresh</label><select @change=${set('reset')}>
        ${opt('reset', '', 'never (send /new)')}${opt('reset', 'idle:3600', 'after an hour of quiet')}
        ${opt('reset', 'idle:86400', 'after a day of quiet')}${opt('reset', 'daily:4', 'every day at 4:00')}</select></div>
      <div class="field"><label>Messages per person per minute</label>
        <input type="number" min="1" .value=${String(d.ratePerMin || '')} @input=${set('ratePerMin')} placeholder="20"></div>
    </div>
    <div class="field"><label>Extra instructions</label>
      <textarea rows="2" .value=${d.system} @input=${set('system')} placeholder="e.g. answer in the language you are written to"></textarea></div>
    <div><button class="btn" @click=${() => (claiming ? claim(it, p) : save(it, p))}>${claiming ? 'Claim' : 'Save rules'}</button></div>`;
}

// classesTpl: the classes its conversations run in (D116) — everyone else's
// reaches outside with no internal reach; trusted people's, with the private lane.
function classesTpl(d, p) {
  const cls = channelClasses(p.classes(), d);
  const pick = (k) => (v) => { d[k] = v; p.changed(); };
  return html`<div class="row2">
    ${classFieldTpl('Everyone else\'s class', cls.web.rows, pick('webClass'), { name: 'webClass', title: 'a class that reaches outside and has no internal reach' })}
    ${d.privateLane ? classFieldTpl('Trusted people\'s class', cls.private.rows, pick('privateClass'), { name: 'privateClass' }) : nothing}
  </div>`;
}

extendKind('channel', { card, head, detail });
