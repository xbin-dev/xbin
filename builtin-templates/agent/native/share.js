// native/share.js — the share sheet of a conversation (D83): who can see it
// (only the people you add, or everyone who can open this agent — to read,
// or to write too), the people it is shared with, invite links (shown once,
// handed to the share sheet) and, for someone it was shared with, Leave.
// Who may change what is model/rules.js (share); the calls are
// model/actions.js — the web's share.js draws the same dialog.
import { html, repeat, nothing, native } from '/vendor/xb-native.js';
import { ui, ctx } from './ui.js';
import { modern } from './caps.js';
import { peopleOf } from '../model/conv-search.js';
import { share as shareRules } from '../model/rules.js';
import { unshareWhy, keepsHome } from '../model/harness-homes.js';
import { shareExtraTpl } from './homes.js'; // a person's partition: copy, host, copy in (two homes)

const VIS = [
  { value: 'private', label: 'Only you and the people below' },
  { value: 'team-viewer', label: 'Everyone who can open this agent, to read' },
  { value: 'team-participant', label: 'Everyone who can open this agent, to read and write' },
];
const ROLES = [{ value: 'participant', label: 'can write' }, { value: 'viewer', label: 'can read' }];
const EXPIRY = [{ value: 604800, label: 'for 7 days' }, { value: 86400, label: 'for a day' }, { value: 0, label: 'no expiry' }];
// an invite link given out: what it lets one do and until when (the app words the day), how often it was used
const linkTitle = (l) => `${l.role === 'participant' ? 'Can write' : 'Can read'}${l.expires ? ' until {time}' : ''}`;
const usedWords = (l) => (!l.uses ? 'not used yet' : `used ${l.maxUses ? `${l.uses} of ${l.maxUses} times` : l.uses === 1 ? 'once' : `${l.uses} times`}`);
const roleWord = (r) => (r === 'participant' ? 'can write' : 'can read');

// linkFor: the address a join token is shared at — this tile's page, without
// the query (a frame token must never end up in something you paste).
export function linkFor(token) {
  const l = globalThis.location;
  return l ? `${l.protocol}//${l.host}${l.pathname}#join=${token}` : `#join=${token}`;
}

// load (re)reads who it is shared with.
async function load(st) {
  try { st.data = await ctx.app.actions.members(st.run.id); st.err = ''; } catch (e) { st.err = e.message; }
  ctx.paint();
}

async function act(st, fn) {
  st.err = '';
  try { await fn(); await load(st); ctx.app.convs.load().catch(() => {}); } catch (e) { st.err = e.message; ctx.paint(); }
}

export function shareSheet() {
  const st = ui.share;
  if (!st) return nothing;
  const app = ctx.app;
  const A = app.actions;
  if (!st.loading) { st.loading = true; Object.assign(st, { data: null, link: '', err: '', user: '', role: 'participant', linkRole: 'participant', linkExp: 604800 }); load(st); }
  const d = st.data;
  const { own, vis, leave } = shareRules(d, app.me);
  const done = () => { ui.share = null; ctx.paint(); };
  // a coding agent's conversation in the shared space is never left shared with no one — it would
  // move (model/harness-homes.js unshareWhy); a picker can't disable an option: picking it says why
  const stays = unshareWhy(st.run);
  const privWhy = stays && d && !d.members.length ? stays : '';
  const lastWhy = stays && d && vis === 'private' && d.members.length === 1 ? stays : '';
  const refuse = (why) => { st.err = why; ctx.paint(); };
  const setVis = (e) => (e.value === 'private' && privWhy ? refuse(privWhy) : act(st, () => A.setVisibility(st.run.id, e.value)));
  const press = modern() ? 'press' : nothing; // (an app from before keeps the row's ⋯)
  const add = () => { const u = st.user.trim().toLowerCase(); if (u) act(st, async () => { await A.setMember(st.run.id, u, st.role); st.user = ''; }); };
  // who one works with already: offered while a name is typed
  const known = own && d ? peopleOf([...app.convs.pinned, ...app.convs.items], app.me.user).filter((u) => u !== d.owner && !d.members.some((m) => m.user === u)) : [];
  const visOpts = privWhy ? VIS.map((o) => (o.value === 'private' ? { ...o, label: `${o.label} (it stays shared)` } : o)) : VIS;
  return html`<sheet open title=${`Share “${st.run.title || 'conversation'}”`} @dismiss=${done}>
    <screen title=${own || !d ? 'Share' : 'People'} subtitle=${st.run.title || nothing} style="form">
      ${st.err ? html`<section><notice tone="danger" text=${st.err}/></section>` : nothing}
      ${!d ? (st.err ? nothing : html`<section><skeleton kind="row"/><skeleton kind="row"/><skeleton kind="row"/></section>`) : html`
      <section title="Who can see it" footer=${own && stays ? stays : nothing}>${own
        ? html`<picker style="inline" value=${vis} options=${visOpts} @change=${setVis}/>`
        : repeat(VIS, (o) => o.value, (o) => html`<row title=${o.label} ?selected=${vis === o.value}/>`)}</section>
      <section title="People">
        ${d.owner ? html`<row title=${d.owner} avatar=${{ name: d.owner }} detail="owner"/>` : nothing}
        ${repeat(d.members, (m) => m.user, (m) => html`<row title=${m.user} avatar=${{ name: m.user }} detail=${roleWord(m.role)}>
          ${own ? html`<actions menu=${press}>
            <button icon=${m.role === 'participant' ? 'eye' : 'pencil'} tone="accent" @tap=${() => act(st, () => A.setMember(st.run.id, m.user, m.role === 'participant' ? 'viewer' : 'participant'))}>${m.role === 'participant' ? 'Make reader' : 'Make writer'}</button>
            <button icon="trash" role="destructive" @tap=${() => (lastWhy ? refuse(lastWhy) : act(st, () => A.removeMember(st.run.id, m.user)))}>Remove</button>
          </actions>` : nothing}</row>`)}
        ${own ? html`<field label="Add someone" placeholder="user id" value=${st.user} submit="done" autofill="none" capitalize="none" correct=${false}
            suggestions=${known.map((u) => ({ value: u, label: u, avatar: { name: u } }))} @input=${(e) => { st.user = e.value; ctx.paint(); }} @submit=${add}/>
          <picker label="Role" style="menu" value=${st.role} options=${ROLES} @change=${(e) => { st.role = e.value; ctx.paint(); }}/>
          <button icon="person-plus" ?disabled=${modern() && !st.user.trim()} @tap=${add}>Add</button>` : nothing}
      </section>
      ${own ? html`<section title="Invite link" tip=${{ text: 'Whoever has it and can open this agent joins.' }}>
        <picker label="Role" style="menu" value=${st.linkRole} options=${ROLES} @change=${(e) => { st.linkRole = e.value; ctx.paint(); }}/>
        <picker label="Valid" style="menu" value=${st.linkExp} options=${EXPIRY} @change=${(e) => { st.linkExp = +e.value; ctx.paint(); }}/>
        <button icon="link" @tap=${() => act(st, async () => { const r = await A.createLink(st.run.id, st.linkRole, st.linkExp); st.link = linkFor(r.token); })}>Create link</button>
        ${st.link ? html`<row title=${st.link} mono="title" subtitle="Shown once: copy it now">
          ${press === 'press' ? html`<stack axis="h" gap="s"><button icon="share" size="s" style="filled" @tap=${() => native.share({ url: st.link, text: st.run.title || '' })}>Share…</button>
            <button icon="copy" size="s" style="bordered" copy=${st.link}>Copy</button></stack>`
          : html`<actions><button icon="copy" copy=${st.link}>Copy</button>
            <button icon="share" @tap=${() => native.share({ url: st.link, text: st.run.title || '' })}>Share…</button></actions>`}</row>` : nothing}
        ${repeat(d.links || [], (l) => l.id, (l) => html`<row title=${linkTitle(l)} titleAt=${l.expires ? l.expires * 1000 : nothing} titleFormat=${l.expires ? 'date' : nothing} icon="link" subtitle=${usedWords(l)}>
          <actions menu=${press}><button icon="xmark" role="destructive" @tap=${() => act(st, () => A.revokeLink(st.run.id, l.id))}>Revoke</button></actions></row>`)}
      </section>` : leave ? html`<section>
        <button role="destructive" confirm=${{ title: 'Leave this conversation?', label: 'Leave', destructive: true }}
          @tap=${() => act(st, async () => { await A.removeMember(st.run.id, app.me.user); ui.share = null; app.convs.remove(st.run.id); if (app.root === st.run.id) app.home(); })}>Leave this conversation</button>
      </section>` : nothing}
      ${shareExtraTpl(st, d, keepsHome(st.run))}`}
    </screen>
  </sheet>`;
}
