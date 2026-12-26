// native/skills.js — the skill library in the app: a row for each (what the
// agent chooses it by, when it was written), and one to read and write: its
// name, its description, its text as a page. Save is there once there is
// something to save; a delete can be taken back. The web's half:
// settings-skills.js.
//
//   skillScreens   {skills, skill}, for native/tools.js's stack
import { html, repeat, nothing } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { docOf } from '../model/settings.js';
import { ctx, push } from './ui.js';
import { act, again, asks, can, drop, failed, load, offerUndo, stale, waiting } from './screen-kit.js';

const whose = (k) => (k.owner ? `${k.owner}'s` : k.lane === 'web' ? 'web' : k.lane ? 'internal' : '');

function skillsTpl(s) {
  load(s, async () => { s.skills = await actions.skills(); });
  const list = s.skills || [], rich = can('row', 5), press = can('actions', 3) ? 'press' : nothing;
  const remove = (k) => act(s, async () => {
    await actions.deleteSkill(k.name);
    s.skills = list.filter((x) => x !== k);
    offerUndo(s, `Deleted ${k.name}`, async () => { await actions.saveSkill({ name: k.name, description: k.description || '', content: k.content || '' }); s.loaded = false; }, 'trash');
  });
  return html`<screen title="Skills" style="list" refreshable @refresh=${again(s)}>
    <toolbar><button icon="plus" @tap=${() => push({ kind: 'skill', name: null })}>New skill</button></toolbar>
    ${failed(s, again(s))}
    ${!s.skills ? (s.err ? nothing : waiting(5)) : list.length ? html`<list style=${rich ? 'plain' : nothing}>${repeat(list, (k) => k.name, (k) => html`
      <row title=${k.name} mono="title" icon="book" subtitle=${k.description || nothing} subtitleLines=${can('row', 3) ? 2 : nothing} badge=${whose(k) || nothing} badgeTone=${rich ? 'muted' : nothing}
        detailAt=${k.updated ? k.updated * 1000 : nothing} detailPlace=${rich ? 'title' : nothing} nav @tap=${() => push({ kind: 'skill', name: k.name, skill: k })}>
        <actions full menu=${press}><button icon="trash" role="destructive" confirm=${asks({ title: `Delete the skill ${k.name}?`, label: 'Delete', destructive: true })} @tap=${remove(k)}>Delete</button></actions>
      </row>`)}</list>` : html`<empty icon="book" title="No skills yet">${can('empty', 2) ? html`<button icon="plus" @tap=${() => push({ kind: 'skill', name: null })}>New skill</button>` : nothing}</empty>`}
  </screen>`;
}

function skillTpl(s) {
  if (!s.form) { const k = s.skill || {}; s.form = { name: k.name || '', description: k.description || '', content: k.content || '' }; s.was = { ...s.form }; }
  const f = s.form, plain = can('field', 3);
  const ready = () => !!f.name.trim() && !!f.content.trim() && ['name', 'description', 'content'].some((k) => f[k] !== s.was[k]);
  const set = (k) => (e) => { const was = ready(); f[k] = e.value; if (ready() !== was) ctx.paint(); };
  const save = act(s, async () => {
    if (!ready()) return;
    await actions.saveSkill({ name: f.name.trim(), description: f.description.trim(), content: f.content });
    stale('skills');
    drop(s);
  });
  return html`<screen title=${s.name || 'New skill'} style="form">
    <toolbar><button role="primary" shortcut="cmd+s" ?disabled=${!ready()} @tap=${save}>Save</button></toolbar>
    ${failed(s)}
    <section>
      ${s.name ? nothing : html`<field label="Name" ?inline=${can('field', 2)} placeholder="weekly-report" capitalize="none" correct=${false} submit="next" focus="name" value=${f.name} @input=${set('name')}/>`}
      <field label="Description" tip=${{ text: 'What the agent chooses it by.', doc: docOf('skills') }} kind="multiline" minLines=${1} value=${f.description} @input=${set('description')}/>
    </section>
    <section title="What it says">
      <field kind="multiline" label=${plain ? nothing : 'Content'} ?plain=${plain} format="markdown" minLines=${12} maxLines=${plain ? 0 : nothing} value=${f.content} @input=${set('content')}/>
    </section>
  </screen>`;
}

export const skillScreens = { skills: skillsTpl, skill: skillTpl };
