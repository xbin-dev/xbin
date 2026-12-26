// native/project-new.js — a new project in the native view (API-projects.md
// §Projects in the UI, "A new project"). The web's is a wizard of six steps
// (project-new.js); here it is choosing a repo and Create, as everything
// else has a value that works — its name the repo's, a new sandbox of the
// manager's own size, three tasks at once, the first task its build:
//
//   'project-new' {}            the repos one can reach, a tap choosing one or
//                               more; the name; what else it will be in one row
//   'project-new' {step: 'more'} all of that to change: the sandbox, how it
//                               works, the starter work, setup scripts, who it is for
//
// Both over app.projects.form (model/projects.js); what keeps Create from
// going on is model/project-wizard.js's stepProblem, the web's.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, ui, push } from './ui.js';
import { rev } from './caps.js';
import { projectTeam } from '../model/project-team.js';
import { partitionState } from '../model/partition.js';
import { projectSandbox, sandboxChoices } from '../model/sandboxes.js';
import { wizardSteps, stepProblem, STARTER } from '../model/project-wizard.js';
import { signinTpl } from './project-settings.js';
import { openProject } from './projects.js';
import { loadingRows } from './project-acts.js';

const pj = () => ctx.app.projects;
const ENGINES = [{ value: 'auto', label: 'The coding agent you used last' }, { value: 'builtin', label: 'The built-in agent' }, { value: 'harness', label: 'A coding agent' }];
const PRS = [{ value: 'off', label: 'Opened by hand' }, { value: 'draft', label: 'A draft when a task rests' }, { value: 'ready', label: 'Ready when a task rests' }];

ext.register({ screen: (s) => (s.kind === 'project-new' ? newTpl(s) : null) });

function newTpl(s) {
  const app = ctx.app, p = pj(), f = p.form;
  if (!f) return html`<screen title="New project" style="form"><section><empty title="Closed"/></section></screen>`;
  app.sbx.ensure('', '');
  const list = app.sbx.listAt(''), state = partitionState();
  const team = state === 'global', teamDef = state === 'user' && !!f.teamDef;
  // the manager picked (else the first), its default image and size, and internet when it
  // offers it — the web's choice (model/sandboxes.js projectSandbox): a project clones and fetches
  const sb = projectSandbox(f.sandbox, list.managers);
  const mine = (list.sandboxes || []).filter((x) => x.mine && (x.visibility === 'team') === team && !['deleting', 'archived', 'error'].includes(x.state));
  const c = { p, f, sb, list, mine, provs: (p.scm && p.scm.providers) || [], team, teamDef, state, steps: wizardSteps(f, state).map((x) => x.key) };
  return s.step === 'more' ? moreTpl(c) : pickTpl(s, c);
}

const why = ({ p, f, sb, state, provs }) => stepProblem(f, 'review', { sb, state, providers: p.scm && !p.scm.error ? provs.length : undefined });

async function create(c) {
  const { p, f, sb, teamDef } = c;
  if (why(c)) return;
  if (!teamDef && f.sandbox.mode !== 'pick') f.sandbox = { ...f.sandbox, provider: sb.provider, image: sb.image, size: sb.size, egress: sb.egress };
  const r = teamDef ? await projectTeam(ctx.app).saveTeam(p) : await p.saveProject();
  if (r && r.project) {
    const at = ui.stack.findIndex((x) => x.kind === 'project-new');
    if (at >= 0) ui.stack.splice(at);
    openProject(r.project.id);
  }
}

function pickTpl(s, c) {
  const { p, f, provs, sb } = c, prov = p.provider(f.scm), chosen = f.repos.map((r) => r.repo), own = rev('list', 3);
  const nameOf = (r) => `${r.owner}/${r.name}`;
  // the chosen ones first, whatever is searched for; an archived one can't be worked in
  const found = f.results.filter((r) => !chosen.includes(nameOf(r)));
  const rows = [...f.repos.map((r) => ({ repo: r.repo, on: true, ...(f.results.find((x) => nameOf(x) === r.repo) || {}) })), ...found.map((r) => ({ ...r, repo: nameOf(r), on: false }))];
  const pick = (keys) => { for (const k of keys) if (!chosen.includes(k)) p.addFormRepo(k); for (const k of chosen) if (!keys.includes(k)) p.dropFormRepo(k); };
  const problem = why(c), blocked = chosen.length ? problem : '';
  return html`<screen title="New project" style="list" search=${f.q} searchPlaceholder="Find a repo" @search=${(e) => p.setRepoQuery(e.value || '')}>
    <toolbar><button role="primary" style="filled" ?busy=${f.busy} ?disabled=${!!problem} shortcut="cmd+return" @tap=${() => create(c)}>Create</button></toolbar>
    ${provs.length > 1 ? html`<picker style=${rev('picker', 4) ? 'chips' : 'menu'} value=${f.scm} options=${provs.map((x) => ({ value: x.scm, label: x.title || x.scm }))} @change=${(e) => { p.setForm('scm', e.value); p.searchRepos(); }}/>` : nothing}
    ${f.err ? html`<notice tone="danger" text=${f.err}/>` : blocked ? html`<notice tone="warn" text=${blocked}/>` : nothing}
    ${prov && prov.error ? html`<notice tone="danger" text=${prov.error}/>` : nothing}
    ${p.scm && !provs.length ? html`<empty icon="plug" title="No source control yet" text=${p.scm.error || 'Bind one to this agent\'s scm slot.'}/>` : nothing}
    ${chosen.length ? html`<section><field label="Name" inline align="start" plain capitalize="words" value=${f.name} @input=${(e) => p.setFormName(e.value || '')}/>
      <row title=${restWords(c)} titleLines="2" icon="sliders" nav @tap=${() => push({ kind: 'project-new', step: 'more' })}/></section>` : nothing}
    ${prov && !(prov.you && prov.you.person) ? html`<section>${signinTpl(p, prov)}</section>` : nothing}
    ${!p.scm || (f.loading && !rows.length) ? loadingRows(8) : rows.length ? html`<list style="plain" selecting=${own ? true : nothing} selected=${own ? chosen : nothing} @select=${(e) => pick(e.keys || [])} @selecting=${() => ctx.paint()}>
      ${repeat(rows, (r) => r.repo, (r) => html`<row key=${r.repo} title=${r.repo} titleLines="1" subtitle=${r.archived ? 'Archived, nothing can be pushed' : nothing} marks=${r.private ? [{ icon: 'lock', label: 'private' }] : nothing}
          icon=${own ? nothing : r.on ? 'check-square' : 'square'} ?disabled=${!!r.archived} @tap=${() => (r.on ? p.dropFormRepo(r.repo) : p.addFormRepo(r.repo))}/>`)}
      ${f.next ? html`<row title=${f.loading ? 'Loading' : 'More repos'} icon="expand" @tap=${() => p.searchRepos(true)}/>` : nothing}
    </list>` : f.scm && !f.err ? html`<empty icon="search" title=${f.q ? 'No repo matches' : 'No repos found'}/>` : nothing}
  </screen>`;
}

// what else it will be, in one line: the sandbox, how much at once, what it starts with
function restWords({ p, f, sb, list, team, teamDef, steps }) {
  const picked = f.sandbox.mode === 'pick' ? ((list.sandboxes || []).find((x) => x.ref === f.sandbox.ref) || {}).name || 'A sandbox of yours' : '';
  const box = !steps.includes('sandbox') || f.sandbox.mode === 'none' ? (team || teamDef ? 'A team project' : '') : picked || `A new sandbox${sb.size ? ` (${sb.size})` : ''}`;
  const offer = p.starterOffer(f), starts = steps.includes('start') && offer.build.ok && f.starter.build ? 'starts with a build' : '';
  return [box, `${f.policy.maxTasks} task${+f.policy.maxTasks === 1 ? '' : 's'} at once`, starts].filter(Boolean).join(', ');
}

/**
 * sandboxPickersTpl(sb, set): a project sandbox's pickers — the manager, its
 * image, size and network (model/sandboxes.js sandboxChoices over
 * projectSandbox's sb): the new project's, and Settings' Recreate sandbox
 * (native/project-settings.js). set(key, value): provider | image | size |
 * egress. A manager that lists no images or sizes has no picker for them; one
 * choice alone is none.
 */
export function sandboxPickersTpl(sb, set) {
  const c = sandboxChoices(sb);
  const pick = (label, field, opts, cur) => (opts.length > 1 || (opts.length && field !== 'provider') ? html`<picker label=${label} value=${cur} options=${opts} @change=${(e) => set(field, e.value)}/>` : nothing);
  return html`${pick('Manager', 'provider', c.managers, sb.provider)}${pick('Size', 'size', c.sizes, sb.size)}${pick('Image', 'image', c.images, sb.image)}${pick('Network', 'egress', c.egress, sb.egress)}`;
}

function moreTpl(c) {
  const { p, f, sb, mine, team, teamDef, state, steps } = c, offer = p.starterOffer(f), problem = why(c);
  const modes = [...(team ? [{ value: 'none', label: 'None' }] : []), { value: 'new', label: 'A new one' }, ...(mine.length ? [{ value: 'pick', label: 'One of yours' }] : [])];
  return html`<screen title="Project" subtitle=${f.name || nothing} style="form">
    ${problem ? html`<notice tone="warn" text=${problem}/>` : nothing}
    ${state === 'user' ? html`<section><picker style="segmented" value=${teamDef ? 'team' : 'mine'} options=${[{ value: 'mine', label: 'Just you' }, { value: 'team', label: 'A team project' }]} @change=${(e) => p.setForm('teamDef', e.value === 'team')}/></section>` : nothing}
    ${steps.includes('sandbox') ? html`<section title=${team ? 'Seed sandbox' : 'Sandbox'}>
      ${modes.length > 1 ? html`<picker style="segmented" value=${f.sandbox.mode} options=${modes} @change=${(e) => p.setFormPart('sandbox', 'mode', e.value)}/>` : nothing}
      ${f.sandbox.mode === 'pick' ? html`<picker label="Sandbox" value=${f.sandbox.ref} options=${[{ value: '', label: 'Pick one' }, ...mine.map((x) => ({ value: x.ref, label: `${x.name} (${x.state})` }))]} @change=${(e) => p.setFormPart('sandbox', 'ref', e.value)}/>`
        : f.sandbox.mode === 'new' ? sandboxPickersTpl(sb, (k, v) => p.setFormPart('sandbox', k, v)) : nothing}
      ${f.sandbox.mode === 'pick' && !team ? html`<text style="footnote" tone="warn">Your credentials go into it.</text>` : nothing}</section>` : nothing}
    <section title="How it works">
      <stepper label="Tasks at once" value=${Number(f.policy.maxTasks) || 3} min="1" max="16" @change=${(e) => p.setFormPart('policy', 'maxTasks', e.value)}/>
      <picker label="Works on tasks" value=${f.policy.engine} options=${ENGINES} @change=${(e) => p.setFormPart('policy', 'engine', e.value)}/>
      <picker label="Pull requests" value=${f.policy.autoPR} options=${PRS} @change=${(e) => p.setFormPart('policy', 'autoPR', e.value)}/>
      ${p.wikiRoute ? html`<toggle label="Tasks write what they learned to the wiki" value=${f.policy.dream !== false} @change=${(e) => p.setFormPart('policy', 'dream', !!e.value)}/>` : nothing}
      ${state === 'legacy' || team || teamDef ? html`<picker label="Who can see it" value=${f.share.visibility} options=${[{ value: 'private', label: team || teamDef ? 'The members you add' : 'Only you' }, { value: 'team', label: 'Everyone who can open this agent' }]} @change=${(e) => p.setFormPart('share', 'visibility', e.value)}/>` : nothing}
    </section>
    ${steps.includes('start') ? html`<section title="Starts with">${STARTER.map((x) => html`<toggle label=${x.label} value=${offer[x.key].ok && !!f.starter[x.key]} ?disabled=${!offer[x.key].ok} @change=${(e) => p.setFormPart('starter', x.key, !!e.value)}/>${offer[x.key].ok ? nothing : html`<text style="footnote" tone="muted">${offer[x.key].why}</text>`}`)}</section>` : nothing}
    ${repeat(f.repos, (r) => r.repo, (r) => html`<section title=${`Setup of ${r.repo}`}><field kind="multiline" minLines="2" placeholder="npm ci" capitalize="none" correct=${false} value=${r.setup} @input=${(e) => { r.setup = e.value; }}/></section>`)}
  </screen>`;
}
