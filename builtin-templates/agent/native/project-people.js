// native/project-people.js — who takes part in a project that can be shared:
// the Team part of its screen (native/project-board.js), and of a team
// project's board a screen of its own: 'project-people' {pid}. A person each, what
// they may do; the owner adds and removes them (removing has a way back) and
// says what everybody who can open the agent may do. The state is
// app.projects' membersOf (model/projects.js).
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx } from './ui.js';
import { toast } from './caps.js';
import { can } from '../model/projects.js';
import { projectApi } from '../model/project-api.js';
import { loadingRows } from './project-acts.js';

const pj = () => ctx.app.projects;
const MAY = { participant: 'Makes and steers tasks', viewer: 'Reads' };

ext.register({ screen: (s) => {
  if (s.kind !== 'project-people') return null;
  const pv = pj().find(s.pid);
  return html`<screen title="Team" subtitle=${pv ? pv.name : nothing} style="list">
    ${pj().err ? html`<notice tone="danger" text=${pj().err}/>` : nothing}${pv ? peopleTpl(s, pv) : loadingRows(3)}</screen>`;
} });

function read(s, pid) {
  if (s.people === pid) return;
  s.people = pid;
  projectApi(ctx.app, pid).members().then((m) => { pj().membersOf.set(pid, m); s.peopleErr = ''; }, (e) => { s.peopleErr = e.message; }).finally(() => ctx.paint());
}

/** peopleTpl(s, pv): the list. */
export function peopleTpl(s, pv) {
  const p = pj(), c = can(pv), me = ctx.app.me.user, m = p.membersOf.get(pv.id);
  read(s, pv.id);
  if (!m) return s.peopleErr ? html`<section><notice tone="danger" text=${s.peopleErr}/></section>` : loadingRows(3);
  const f = s.member = s.member || { user: '', role: 'participant' };
  const add = async () => {
    const user = f.user.trim(), role = f.role;
    if (!user) return;
    s.member = { user: '', role };
    await p.addMember(pv.id, user, role);
    if (!p.err) toast({ text: `Added ${user}`, icon: 'person-plus', undo: () => p.removeMember(pv.id, user) });
  };
  const remove = async (x) => {
    await p.removeMember(pv.id, x.user);
    if (!p.err) toast({ text: `Removed ${x.user}`, icon: 'person', undo: () => p.addMember(pv.id, x.user, x.role) });
  };
  return html`<list style="plain">
    <section>
      <row title=${m.owner || pv.owner} subtitle="Owner" avatar=${{ name: m.owner || pv.owner }}/>
      ${repeat(m.members || [], (x) => x.user, (x) => html`<row title=${x.user} subtitle=${MAY[x.role] || x.role} avatar=${{ name: x.user }}>
        ${x.user === me ? html`<actions menu="press"><button icon="xmark" role="destructive" confirm=${{ title: `Leave ${pv.name}?`, message: 'Only its owner can add you back.', label: 'Leave', destructive: true }} @tap=${() => p.removeMember(pv.id, x.user)}>Leave</button></actions>`
          : c.settings ? html`<actions menu="press"><button icon="xmark" role="destructive" @tap=${() => remove(x)}>Remove</button>
            <button icon=${x.role === 'viewer' ? 'pencil' : 'eye'} place="menu" @tap=${() => p.addMember(pv.id, x.user, x.role === 'viewer' ? 'participant' : 'viewer')}>${x.role === 'viewer' ? 'Let them steer tasks' : 'Let them read alone'}</button></actions>` : nothing}
      </row>`)}
    </section>
    ${c.settings ? html`<section title="Add a person">
      <field label="Name" inline align="start" placeholder="user id" autofill="username" capitalize="none" correct=${false} submit="done" value=${f.user} @input=${(e) => { const had = !!f.user.trim(); f.user = e.value; if (had !== !!e.value.trim()) ctx.paint(); }} @submit=${add}/>
      <picker label="They may" value=${f.role} options=${[{ value: 'participant', label: 'Make and steer tasks' }, { value: 'viewer', label: 'Read' }]} @change=${(e) => { f.role = e.value; ctx.paint(); }}/>
      <button icon="person-plus" ?disabled=${!f.user.trim()} @tap=${add}>Add</button></section>
    <section title="Everyone who can open this agent">
      <picker label="They may" value=${pv.visibility !== 'team' ? 'private' : pv.teamRole === 'participant' ? 'participant' : 'viewer'}
        options=${[{ value: 'private', label: 'Not see it' }, { value: 'viewer', label: 'Read' }, { value: 'participant', label: 'Make and steer tasks' }]}
        @change=${(e) => p.share(pv.id, e.value === 'private' ? 'private' : 'team', e.value === 'participant' ? 'participant' : 'viewer', pv.version)}/></section>` : nothing}
  </list>`;
}
