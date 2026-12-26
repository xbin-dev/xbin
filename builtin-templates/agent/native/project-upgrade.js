// native/project-upgrade.js — "Make this a project…" in the app
// (API-projects.md §Big tasks, upgrades and pull requests): a conversation
// of yours with a sandbox becomes task 1 of a new project. The ⋯ item is
// native/project-task.js's; the 'project-upgrade' {run} screen: the
// sandbox's repos (those a provider serves picked; an ssh or credentialed
// remote switched to https), a name, the branch kept or a new one — Make
// it. The state is projectUpgrade(app) (model/project-upgrade.js).
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, push, ui } from './ui.js';
import { projectUpgrade } from '../model/project-upgrade.js';
import { openProjects } from './nav.js';

ext.register({ screen: (s) => (s.kind === 'project-upgrade' ? upgradeTpl(s) : null) });

export function openUpgrade(runId) {
  projectUpgrade(ctx.app).open(runId);
  push({ kind: 'project-upgrade', run: runId });
}

function upgradeTpl(s) {
  const app = ctx.app;
  const u = projectUpgrade(app);
  const f = u.form(s.run);
  if (!f) return html`<screen title="Make this a project" style="form"><section><progress label="Loading…"/></section></screen>`;
  const id = f.runId;
  const close = () => { const i = ui.stack.indexOf(s); if (i >= 0) ui.stack.splice(i); u.close(id); ctx.paint(); };
  if (f.done) {
    const pv = f.done.project;
    return html`<screen title="Made a project" style="form">
      <toolbar><button role="primary" @tap=${close}>Done</button></toolbar>
      <section><notice tone="ok" text=${`This conversation is task #${(f.done.task && f.done.task.n) || 1} of ${pv ? pv.name : 'the project'}.`}/>
        ${pv ? html`<row title=${`Open ${pv.name}`} icon="folder" nav @tap=${() => { close(); openProjects(pv.id); }}/>` : nothing}</section>
    </screen>`;
  }
  const picked = f.candidates.filter((c) => f.picked.has(c.path));
  return html`<screen title="Make this a project" subtitle=${f.sandbox || ''} style="form">
    <toolbar><button role="primary" ?busy=${f.busy} ?disabled=${f.loading || !picked.length} @tap=${() => u.submit(id)}>Make it</button></toolbar>
    ${f.err ? html`<section><notice tone="danger" text=${f.err}/></section>` : nothing}
    <section footer="Its tasks push with credentials of their own, never what a remote held.">
      ${f.loading ? html`<progress label="Reading the sandbox's repos…"/>` : nothing}
      ${!f.loading && !f.err && !f.candidates.length ? html`<empty icon="folder" title=${`No git repo in ${f.cwd || 'its working directory'}`}/>` : nothing}
    </section>
    ${f.candidates.length ? html`<section title="Repos">
      ${repeat(f.candidates, (c) => c.path, (c) => html`<toggle label=${c.title} value=${f.picked.has(c.path)} ?disabled=${!c.usable} @change=${() => u.toggle(id, c.path)}/>
        <text tone=${c.usable ? 'muted' : 'warn'} style="footnote">${[c.detail.join(', '), c.why].filter(Boolean).join('. ')}</text>
        ${c.https && f.picked.has(c.path) ? html`<toggle label="Switch its remote to https" value=${f.https.has(c.path)} @change=${() => u.toggleHttps(id, c.path)}/>` : nothing}`)}
    </section>` : nothing}
    ${picked.length ? html`<section title="The project">
      <field label="Name" value=${f.name} @input=${(e) => { f.name = e.value; }}/>
      <picker label="Its branch" value=${f.branch} options=${[{ value: 'keep', label: 'Keep the branch it is on' }, { value: 'new', label: 'A new branch' }]}
        @change=${(e) => u.set(id, 'branch', e.value)}/>
    </section>` : nothing}
  </screen>`;
}
