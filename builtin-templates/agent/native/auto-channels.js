// native/auto-channels.js — a chat channel on the Automations screens (D86):
// whether its bridge is connected and when it last heard something; who waits
// to be let in and what was not delivered, answerable from the row; its
// conversations; the people it knows, a screen of their own; its rules in a
// sheet, which is also how one that just appeared is claimed. How a channel
// comes to be (a bridge tile bound to this agent) is the sheet New › Channel
// opens. The state and the actions are model/auto-channels.js — the web's
// auto-channels.js draws the same.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx, push } from './ui.js';
import { ext } from './ext.js';
import { toast, rev, since } from './caps.js';
import { st, draftOf, channelCan, pendingPeers, knownPeers, codeMinutes, claim, save, pair, peer, forget, resetSession, retry } from '../model/auto-channels.js';
import { self } from '../model/auto-triggers.js';
import { channelClasses } from '../model/classes.js';
import { classPicker } from './classes.js';
import { glance, factsTpl, seenBy, listTpl } from './auto-parts.js';
import { formSheet, menuPick, VISIBLE } from './auto-form.js';

const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);

// said: the model's note after an act, as a word that it worked
async function act(p, fn, text = '') {
  await fn();
  const note = text || st.note;
  st.note = '';
  if (!p.err && note) toast({ text: note.replace(/\.$/, ''), icon: 'check' });
  ctx.paint();
}

export function channelTpl(p, it) {
  const c = it.config || {};
  const { owner, claim: claiming } = channelCan(it);
  const heard = (c.lastSeen || 0) * 1000;
  const link = !it.enabled && !claiming ? { label: 'Connection', none: 'Paused' } : c.connected === undefined ? { label: 'Last heard from', at: heard, none: 'Never' }
    : c.connected ? { label: 'Connection', word: 'Connected' } : { label: 'Connection', word: 'Not connected', tone: 'warn', at: heard };
  const facts = [{ label: 'On', value: [cap(c.platform), c.accountName || c.accountId].filter(Boolean).join(', ') || it.summary }, c.botName ? { label: 'As', value: c.botName } : null,
    c.adapter ? { label: 'Bridge', value: c.adapter, mono: true } : null, claiming ? null : seenBy(it)];
  if (claiming) {
    return { top: html`<notice tone="warn" title="Not claimed yet" text="Until someone claims it, the bot answers nobody.">${rev('notice', 2) ? html`<button @tap=${() => openRules(it)}>Claim…</button>` : nothing}</notice>
      ${rev('notice', 2) ? nothing : html`<section><button role="primary" @tap=${() => openRules(it)}>Claim…</button></section>`}
      ${glance([link, { label: 'Last heard from', at: heard, none: 'Never' }])}`, end: factsTpl(facts) };
  }
  return { top: html`${glance([link, { label: 'Last message', at: it.last ? it.last.ms : 0, none: 'None yet' }])}
    ${owner ? pairingTpl(p, it) : nothing}
    ${owner ? failedTpl(p, it) : nothing}`, end: html`
    ${owner ? html`<section title="Access"><row title="People" icon="people" detail=${knownPeers().length ? String(knownPeers().length) : nothing} nav @tap=${() => push({ kind: 'auto-people', id: it.id })}/></section>` : nothing}
    ${factsTpl(facts)}` };
}

// --- who may talk ------------------------------------------------------------------------------------

const who = (x) => x.name || x.peerId;
const let_ = (p, it, x, state) => act(p, () => peer(it, p, x.peerId, { state }), state === 'allowed' ? `${who(x)} may talk to it` : `${who(x)} is blocked`);

// pairingTpl: who waits to be let in, answered on the row; the code someone tells you instead
function pairingTpl(p, it) {
  const pending = pendingPeers();
  if (!pending.length) return nothing;
  return html`<section title="Wants to talk to it">${repeat(pending, (x) => x.peerId, (x) => html`
    <row avatar=${{ name: who(x) }} title=${who(x)} titleLines=${1} live="needs" subtitle=${x.name ? x.peerId : nothing} text=${`Code valid for ${codeMinutes(x)} min`}>
      ${rev('actions', 2) ? html`<actions edge="leading" menu="press"><button icon="check" tone="ok" @tap=${() => let_(p, it, x, 'allowed')}>Allow</button></actions>` : nothing}
      <actions menu="press"><button icon="xmark" tone="danger" @tap=${() => let_(p, it, x, 'blocked')}>Block</button></actions>
      <stack axis="h" gap="s"><button size=${since('button', 3, 's')} style=${since('button', 3, 'filled')} @tap=${() => let_(p, it, x, 'allowed')}>Allow</button><button size=${since('button', 3, 's')} style=${since('button', 3, 'bordered')} @tap=${() => let_(p, it, x, 'blocked')}>Block</button></stack>
    </row>`)}</section>`;
}

// the people a channel knows, a screen of its own over the channel's
function peopleScreen(s) {
  const p = ctx.app.autos;
  const it = p.items.find((i) => i.kind === 'channel' && i.id === s.id);
  if (!it) return html`<screen title="People"><empty icon="people" title="This channel is gone"/></screen>`;
  const known = knownPeers();
  const lane = !!((it.config || {}).policy || {}).privateLane;
  const add = () => { const id = st.add.trim(); if (!id) return; st.add = ''; act(p, () => peer(it, p, id, { state: 'allowed' }), `${id} may talk to it`); };
  const useCode = () => { if (st.code.trim()) act(p, () => pair(it, p)); };
  return html`<screen title="People" subtitle=${it.name} style="list" refreshable @refresh=${() => p.load()}>
    <list style="plain" density="compact">
    ${p.err ? html`<notice tone="danger" text=${p.err}/>` : nothing}
    ${pairingTpl(p, it)}
    ${known.length ? html`<section title=${pendingPeers().length ? 'Known' : nothing}>${repeat(known, (x) => x.peerId, (x) => html`
      <row avatar=${{ name: who(x) }} title=${who(x)} titleLines=${1} subtitle=${[x.state === 'blocked' ? 'Blocked' : '', x.xbinUser ? `@${x.xbinUser}` : '', x.name ? x.peerId : ''].filter(Boolean).join(', ') || nothing}
          tone=${x.state === 'blocked' ? 'danger' : nothing} marks=${x.trusted ? [{ icon: 'shield', label: 'trusted' }] : nothing} detailAt=${x.linkedAt ? x.linkedAt * 1000 : nothing} detailPlace="title">
        <actions menu="press">
          ${x.state === 'blocked' ? html`<button icon="check" tone="ok" @tap=${() => let_(p, it, x, 'allowed')}>Allow</button>` : html`<button icon="xmark" tone="danger" @tap=${() => let_(p, it, x, 'blocked')}>Block</button>`}
          ${lane ? html`<button icon="shield" place="menu" @tap=${() => act(p, () => peer(it, p, x.peerId, { trusted: !x.trusted }))}>${x.trusted ? 'Don’t trust' : 'Trust'}</button>` : nothing}
          ${x.xbinUser ? html`<button icon="link" place="menu" @tap=${() => act(p, () => peer(it, p, x.peerId, { unlink: true }))}>Unlink the account</button>` : nothing}
          <button icon="trash" role="destructive" place="menu" @tap=${() => act(p, () => forget(it, p, x.peerId))}>Forget</button>
        </actions>
      </row>`)}</section>` : pendingPeers().length ? nothing : html`<empty icon="people" title="Nobody yet"/>`}
    <section title="Let someone in">
      <field label="Their code" inline value=${st.code} submit="done" capitalize="characters" correct=${false} @input=${(e) => { st.code = e.value; ctx.paint(); }} @submit=${useCode}/>
      ${st.code.trim() ? html`<button role="primary" @tap=${useCode}>Allow by code</button>` : nothing}
      <field label=${`${cap((it.config || {}).platform) || 'Platform'} id`} inline value=${st.add} submit="done" capitalize="none" correct=${false} @input=${(e) => { st.add = e.value; ctx.paint(); }} @submit=${add}/>
      ${st.add.trim() ? html`<button role="primary" @tap=${add}>Allow by id</button>` : nothing}
    </section>
    </list>
  </screen>`;
}
ext.register({ screen: (s) => (s.kind === 'auto-people' ? peopleScreen(s) : null) });

// failedTpl: replies the platform refused, each sent again from its row
const failedTpl = (p, it) => listTpl(`failed:${it.id}`, 'Not delivered', st.failed, (o) => String(o.id), (o) => {
  const again = () => act(p, () => retry(it, p, o.id));
  return html`<row title=${((o.body || {}).text || cap(o.kind) || 'A reply').slice(0, 160)} titleLines=${2} subtitle=${(o.error || '').slice(0, 120) || nothing} subtitleLines=${1} icon="warning" tone="danger">
    <actions full=${since('actions', 2, true)} menu="press"><button icon="refresh" tone="accent" @tap=${again}>Send again</button></actions>
    <stack axis="h"><button size=${since('button', 3, 's')} style=${since('button', 3, 'bordered')} @tap=${again}>Send again</button></stack></row>`;
});

/** afreshTpl(p, it, r): a conversation's row: its session starts afresh with the next message. */
export function afreshTpl(p, it, r) {
  const s = channelCan(it).owner && st.sessions.find((x) => x.runId === r.id);
  return s ? html`<actions menu="press"><button icon="refresh" tone="warn" @tap=${() => act(p, () => resetSession(it, p, s.key), 'It starts afresh with the next message')}>Start afresh</button></actions>` : nothing;
}

// --- its rules, in a sheet ------------------------------------------------------------------------------

let rules = null; // the channel whose rules are open: {id, was}
export function openRules(it) {
  st.draft = draftOf(it);
  rules = { id: it.id, was: JSON.stringify(st.draft) };
  ctx.paint();
}

const DM = [['pairing', 'Anyone who pairs or links'], ['linked', 'People who linked their account'], ['allowlist', 'People you allow'], ['open', 'Anyone'], ['disabled', 'Nobody']];
const GROUPS = [['allowlist', 'The ones listed'], ['open', 'Any it is in'], ['disabled', 'None']];
const FRESH = [['', 'Never'], ['idle:3600', 'After an hour of quiet'], ['idle:86400', 'After a day of quiet'], ['daily:4', 'Every day at 04:00']];
const RATES = [5, 10, 20, 60];
const O = (pairs) => pairs.map(([value, label]) => ({ value, label }));

export function rulesSheet(p) {
  const it = rules && p.items.find((i) => i.kind === 'channel' && i.id === rules.id);
  if (!it || !st.draft) return nothing;
  const d = st.draft;
  const claiming = it.access === 'claim';
  const dirty = JSON.stringify(d) !== rules.was;
  const close = () => { rules = null; st.draft = null; };
  const set = (k) => (e) => { d[k] = e.value; ctx.paint(); };
  const pick = (k) => (v) => { d[k] = v; };
  const send = async () => {
    await (claiming ? claim(it, p) : save(it, p));
    if (p.err) return;
    st.note = '';
    close();
    toast({ text: claiming ? 'It is yours now' : 'Saved', icon: 'check' });
    ctx.paint();
  };
  const cls = channelClasses(p.classes(), d);
  const rate = Number(d.ratePerMin) || 20;
  return formSheet({ title: claiming ? 'Claim' : 'Rules', saveLabel: claiming ? 'Claim' : 'Save', dirty, ready: claiming || dirty, save: send, close }, html`
    ${p.err ? html`<section><notice tone="danger" text=${p.err}/></section>` : nothing}
    <section>
      <field label="Name" inline value=${d.name} @input=${set('name')}/>
      ${menuPick('Seen by', d.visibility, VISIBLE, pick('visibility'))}
    </section>
    <section title="Direct messages">
      ${menuPick('From', d.dmPolicy, O(DM), pick('dmPolicy'))}
      ${menuPick('A conversation for', d.dmScope, O([['', 'Each person'], ['main', 'All of them']]), pick('dmScope'))}
    </section>
    <section title="Groups">
      ${menuPick('In', d.groupPolicy, O(GROUPS), pick('groupPolicy'))}
      ${d.groupPolicy === 'allowlist' ? html`<field label="Ids" inline placeholder="C0123, C0456" value=${d.allow} capitalize="none" correct=${false} @input=${set('allow')}/>` : nothing}
      ${d.groupPolicy === 'disabled' ? nothing : html`
        <toggle label="Only when mentioned" value=${d.requireMention} @change=${set('requireMention')}/>
        <toggle label="Follow a thread it answered in" value=${d.followThreads} @change=${set('followThreads')}/>
        <toggle label="One conversation a group" value=${d.groupThreads === 'parent'} @change=${(e) => { d.groupThreads = e.value ? 'parent' : ''; ctx.paint(); }}/>
        <toggle label="Linked accounts only" value=${d.linkedOnly} @change=${set('linkedOnly')}/>`}
    </section>
    <section title="Internal systems" tip=${{ text: 'A reply leaves the workspace, so a conversation here holds no internal data. Trusted people\'s and groups\' may.', doc: '/docs/agent-automations.md#channels' }}>
      <toggle label="Trusted people and groups" value=${d.privateLane} @change=${set('privateLane')}/>
      ${d.privateLane ? html`<toggle label="Trust linked accounts" value=${d.trustLinked} @change=${set('trustLinked')}/>
        <field label="Trusted groups" inline placeholder="C0123" value=${d.trustedGroups} capitalize="none" correct=${false} @input=${set('trustedGroups')}/>` : nothing}
    </section>
    <section title="Class">
      ${classPicker(d.privateLane ? 'Everyone else' : 'Everyone', cls.web.rows, cls.web.value, (v) => { d.webClass = v; ctx.paint(); })}
      ${d.privateLane ? classPicker('Trusted', cls.private.rows, cls.private.value, (v) => { d.privateClass = v; ctx.paint(); }) : nothing}
    </section>
    <section>
      ${menuPick('Starts afresh', d.reset, O(FRESH), pick('reset'))}
      ${menuPick('Messages a minute, each', rate, [...new Set([...RATES, rate])].sort((a, b) => a - b).map((n) => ({ value: n, label: String(n) })), (v) => { d.ratePerMin = Number(v) === 20 && !((d.orig || {}).ratePerMin) ? '' : Number(v); })}
    </section>
    <section title="Instructions"><field kind="multiline" minLines=${2} maxLines=${10} placeholder="Answer in the language you are written to" value=${d.system} @input=${set('system')}/></section>`);
}

// --- how a channel comes to be ----------------------------------------------------------------------------

let connecting = false;
export const openConnect = () => { connecting = true; ctx.paint(); };
export function connectSheet() {
  if (!connecting) return nothing;
  const text = `bx bind apps/my-bridge agent=${self()}`;
  const close = () => { connecting = false; ctx.paint(); };
  return html`<sheet open title="New channel" detents=${rev('sheet', 3) ? 'fit' : 'medium'} @dismiss=${close}>
    <screen title="New channel" style="form" large=${false}>
      <toolbar><button role="primary" @tap=${close}>Done</button></toolbar>
      <section title="1. Make a bridge" tip=${{ text: 'A tile that speaks for a chat app: Slack, Discord, Telegram. A coding agent fits it to yours.', doc: '/docs/agent-automations.md#channels' }}>
        <row title="agent-messaging-bridge" mono="title" subtitle="Template" icon="box"/>
      </section>
      <section title="2. Bind it to this agent"><code text=${text} copy wrap/><button icon="share" action=${{ share: { text } }}>Share this line</button></section>
      <section title="3. Claim it here"><row title="It shows under Needs you" icon="chat"/></section>
    </screen>
  </sheet>`;
}
