// native/project-forms.js — giving a project work (API-projects.md §Projects
// in the UI): the New task sheet over a project's list, and tasks from a
// repo's issues ('project-issues' {pid}: a screen of the stack).
//
// The sheet is the box to say it in, with the caret there, and one line of
// what is chosen for it — who works on it, where, what it delivers — each
// a menu that says its choice, preset by the project. The forms are
// app.projects' (model/projects.js taskForm, picker).
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, push, ui } from './ui.js';
import { rev, toast } from './caps.js';
import { agentChoices } from '../model/projects.js';
import { issueWords } from '../model/project-task.js';
import { hostName } from '../model/project-rows.js';
import { loadingRows, openTask } from './project-acts.js';
import { openUrl } from './projects.js';

const pj = () => ctx.app.projects;

ext.register({ screen: (s) => (s.kind === 'project-issues' ? issuesTpl(s) : null) });

// --- what a new task is given ------------------------------------------------------------------------

const SIZES = [{ value: 'small', label: 'In the project\'s sandbox', short: 'Shared sandbox', icon: 'folder' }, { value: 'big', label: 'In a sandbox of its own', short: 'Own sandbox', icon: 'box' }];
const DELIVER = [{ value: 'pr', label: 'A pull request', icon: 'branch' }, { value: 'answer', label: 'An answer', icon: 'chat' }];

function agents(pv) {
  const app = ctx.app;
  app.harness.ensure();
  const list = agentChoices(pv, app.harness.catalog.harnesses || []).filter((c) => !c.disabled);
  const named = (list[0].label.match(/default: (.*)$/) || [])[1] || '';
  // what the default comes to, in a word where there is one (model/projects.js agentChoices)
  const short = /^the built-in agent/.test(list[0].label) ? 'Built-in agent' : named && !/,/.test(named) ? named : 'As the project says';
  return list.map((c, i) => ({ value: c.value, label: i ? c.label : `${short}${short === 'As the project says' ? '' : ' (the project\'s)'}`, short: i ? c.label : short, icon: 'agent' }));
}

// one choice as a chip that opens its menu; an app whose menus hold no picker gets the picker itself
function choiceTpl(label, options, value, set, bar = false) {
  const cur = options.find((o) => o.value === value) || options[0];
  if (!rev('menu', 3)) return html`<picker label=${label} value=${cur.value} options=${options.map((o) => ({ value: o.value, label: o.label }))} @change=${(e) => set(e.value)}/>`;
  return html`<menu label=${cur.short || cur.label} icon=${bar ? nothing : cur.icon} style=${bar ? nothing : 'tinted'}><picker label=${label} style="inline" value=${cur.value} options=${options.map((o) => ({ value: o.value, label: o.label }))} @change=${(e) => set(e.value)}/></menu>`;
}

const optionsTpl = (pv, f, set, bar = false) => html`${choiceTpl('Who works on it', agents(pv), f.agent || '', (v) => set('agent', v), bar)}
  ${'deliver' in f ? choiceTpl('It delivers', DELIVER, f.deliver || 'pr', (v) => set('deliver', v)) : nothing}
  ${choiceTpl('Where', SIZES, f.size || 'small', (v) => set('size', v), bar)}`;

function reposTpl(pv, f) {
  const all = pv.repos || [];
  if (all.length < 2 || !Array.isArray(f.repos)) return nothing;
  const set = (list) => { if (list.length) pj().setTask('repos', all.map((r) => r.slug).filter((x) => list.includes(x))); };
  const words = f.repos.length === all.length ? 'All repos' : f.repos.length === 1 ? f.repos[0] : `${f.repos.length} repos`;
  return html`<menu label=${words} icon="code" style="tinted">${all.map((r) => html`<toggle label=${r.repo} value=${f.repos.includes(r.slug)} @change=${(e) => set(e.value ? [...f.repos, r.slug] : f.repos.filter((x) => x !== r.slug))}/>`)}</menu>`;
}

/** taskSheet(pv): New task, while its form is open on this project. */
export function taskSheet(pv) {
  const p = pj(), f = p.taskForm;
  if (!f || p.opened !== +pv.id) return nothing;
  f.id = f.id || `task-${pv.id}-${p.opens}`;
  const close = () => { p.closeTask(); };
  const submit = async () => {
    const r = await p.submitTask();
    if (!r) return;
    p.flash = '';
    const n = r.task && r.task.n;
    if (rev('toast')) globalThis.xbin.native.toast({ text: `Task #${n || '?'} made`, icon: 'check', ...(n ? { action: 'Open' } : {}) }).then((did) => { if (did === 'action') openTask(pv.id, n); });
  };
  const has = !!f.text.trim();
  return html`<sheet open title="New task" detents=${rev('sheet', 3) ? 'fit' : 'large'} hold=${has ? true : nothing} @dismiss=${close} @attempt=${async () => {
      const did = rev('choose') ? await globalThis.xbin.native.choose({ title: 'This task isn\'t made yet', options: [{ id: 'drop', label: 'Discard it', role: 'destructive' }] }) : 'drop';
      if (did === 'drop') close();
    }}>
    <screen title="New task" subtitle=${pv.name} style="scroll">
      <toolbar><button icon="arrow-up" role="primary" style="filled" ?busy=${f.busy} ?disabled=${!has} shortcut="cmd+return" @tap=${submit}>Create</button></toolbar>
      ${f.err ? html`<notice tone="danger" text=${f.err}/>` : nothing}
      ${f.title ? html`<field label="Title" inline align="start" plain value=${f.title} @input=${(e) => { f.title = e.value; }}/><divider/>` : nothing}
      <field kind="multiline" plain focus=${f.id} minLines="4" maxLines="14" placeholder="What to do" value=${f.text} @input=${(e) => { const had = !!f.text.trim(); f.text = e.value; if (had !== !!e.value.trim()) ctx.paint(); }}/>
      <stack axis="h" gap="s" scroll>${optionsTpl(pv, f, (k, v) => p.setTask(k, v))}${reposTpl(pv, f)}</stack>
    </screen>
  </sheet>`;
}

// --- tasks from issues ----------------------------------------------------------------------------------

/** openIssues(pv): the screen of a repo's issues to pick from. */
export function openIssues(pv) { pj().openPicker(); push({ kind: 'project-issues', pid: pv.id }); }

const MOST = 20;

function issuesTpl(s) {
  const p = pj(), pv = p.find(s.pid), k = p.picker;
  if (!k || !pv) return html`<screen title="Issues" style="list"><empty title="Closed"/></screen>`;
  const repos = (pv.repos || []).map((r) => r.repo), n = k.picked.size, host = hostName(pv);
  const leave = () => { const i = ui.stack.indexOf(s); if (i >= 0) ui.stack.splice(i); ctx.paint(); };
  const make = async () => {
    const r = await p.submitBatch();
    p.flash = '';
    if (r && !p.picker) { toast({ text: `${(r.tasks || []).length} task${(r.tasks || []).length === 1 ? '' : 's'} made`, icon: 'check' }); leave(); }
  };
  const words = new Map(k.items.map((i) => [issueWords(i).key, i]));
  const pick = (keys) => { // the app says the whole selection: what came and what went
    for (const key of keys) if (!k.picked.has(key) && k.picked.size < MOST && words.has(key)) p.togglePick(words.get(key));
    for (const key of [...k.picked.keys()]) if (!keys.includes(key) && words.has(key)) p.togglePick(words.get(key));
    ctx.paint();
  };
  const own = rev('list', 3);
  return html`<screen title=${n ? `${n} chosen` : 'Issues'} subtitle=${pv.name} style="list" search=${k.q} searchPlaceholder="Search issues" @search=${(e) => { p.setPicker('q', e.value || ''); p.searchIssues(); }}
      scopes=${[{ value: 'open', label: 'Open' }, { value: 'closed', label: 'Closed' }]} scope=${k.state} @scope=${(e) => { p.setPicker('state', e.value); p.searchIssues(); }}>
    <toolbar><button role="primary" style="filled" ?disabled=${!n || k.loading} ?busy=${k.loading && !!n} @tap=${make}>${n > 1 ? `Make ${n} tasks` : 'Make 1 task'}</button></toolbar>
    ${repos.length > 1 ? html`<picker style=${rev('picker', 4) ? 'chips' : 'menu'} value=${k.repo} options=${repos.map((r) => ({ value: r, label: r }))} @change=${(e) => { p.setPicker('repo', e.value); p.searchIssues(); }}/>` : nothing}
    ${k.err ? html`<notice tone="danger" text=${k.err}/>` : nothing}
    ${k.result ? html`<notice tone="warn" text=${k.result.errors.map((x) => `${x.issue && typeof x.issue === 'object' ? `${x.issue.repo}#${x.issue.number}` : x.issue}: ${x.error}`).join('\n')}/>` : nothing}
    ${k.loading && !k.items.length ? loadingRows(8) : !k.items.length ? html`<empty icon="flag" title="No issues"/>` : html`<list style="plain" selecting=${own ? true : nothing} selected=${own ? [...k.picked.keys()] : nothing} @select=${(e) => pick(e.keys || [])} @selecting=${() => ctx.paint()}>
      <section footer="Anyone may have written these.">${repeat(k.items, (i) => issueWords(i).key, (i) => {
        const w = issueWords(i), on = k.picked.has(w.key);
        return html`<row key=${w.key} title=${w.title} titleLines="2" subtitle=${`#${w.number}`} text=${w.body || nothing} textLines="2" chips=${w.labels.length ? w.labels.slice(0, 4).map((text) => ({ text })) : nothing}
            icon=${own ? nothing : on ? 'check-square' : 'square'} ?selected=${!own && on} ?disabled=${!on && n >= MOST} @tap=${() => p.togglePick(i)}>
          ${w.url ? html`<actions menu="press"><button icon="external" @tap=${() => openUrl(w.url)}>${`Open on ${host}`}</button></actions>` : nothing}
        </row>`;
      })}</section>
      ${k.next ? html`<row title=${k.loading ? 'Loading' : 'More issues'} icon="expand" @tap=${() => p.searchIssues(true)}/>` : nothing}
    </list>`}
    ${rev('toolbar', 3) ? html`<toolbar place="bottom">${rev('menu', 3) ? optionsTpl(pv, k, (key, v) => p.setPicker(key, v), true) : nothing}</toolbar>` : nothing}
  </screen>`;
}
