// native/project-settings.js — a project's settings in the native view
// (API-projects.md §Projects in the UI), the web's project-settings.js with the
// app's primitives — the pushed screen 'project-settings' {pid}:
//
//   its name   changed in place, with a way back
//   Repos      a row each: how it stands; a tap opens 'project-repo' {pid,
//              slug}: its checkout, its setup script, Remove (again, with
//              force, when open tasks use it). Add repo
//   How it works  a row for each group of the policy (model/projects.js
//              POLICY), its keys behind: 'project-policy' {pid, group}; Save in
//              the bar once something changed, with the version the edit began at
//   Workspace  the sandbox and its settings (manager, image, size, network),
//              what warns, credentials (whose, until when, why one is blocked
//              — never the token), jobs; Warm; a workspace that could not be
//              made, with Retry (the same settings) and Change settings…;
//              Recreate sandbox… — the pushed 'project-resandbox' {pid}: those
//              settings, from the ones it has (the wizard's pickers), what
//              goes and what stays, one Recreate (model/project-resandbox.js);
//              your sign-in to the provider (its device code shown to you only
//              — in your own partition, as the provider lets you) and Forget
//   the end    Archive with a way back; Delete, confirmed (its sandbox kept,
//              or deleted too when the project made it)
//
// Who takes part is the project's Team (native/project-people.js).
// signinTpl is shared with the new-project screen.
// Everyone who may see the project reads it; only its owner changes it.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, ui, push } from './ui.js';
import { toast } from './caps.js';
import { clock } from '../model/when.js';
import { POLICY, policyGet, fieldValue, fieldText, can, canSignin, taskClassChoices } from '../model/projects.js';
import { resandboxForm, sandboxSettingsWords } from '../model/project-resandbox.js';
import { openUrl } from './projects.js';
import { sandboxPickersTpl } from './project-new.js';

const pj = () => ctx.app.projects;

ext.register({ screen: (s) => (s.kind === 'project-settings' ? settingsTpl(s) : s.kind === 'project-resandbox' ? resandboxTpl(s) : s.kind === 'project-repo' ? repoTpl(s) : s.kind === 'project-policy' ? groupTpl(s) : null) });

const until = (ms) => (!ms ? '' : ms < Date.now() ? 'expired' : `until ${clock(ms)}`);
const prot = (b) => (b === true ? 'protected' : b === false ? 'not protected' : 'protection unknown');
const cap = (t) => (t ? t.charAt(0).toUpperCase() + t.slice(1) : '');

function settingsTpl(s) {
  const p = pj();
  const pv = p.find(s.pid);
  if (!pv) return html`<screen title="Settings" style="form"><section>${[1, 2, 3].map(() => html`<skeleton shape="row"/>`)}</section></screen>`;
  const c = can(pv);
  if (!s.loaded) {
    s.loaded = true;
    p.loadSettings(pv.id).catch(() => {});
    p.providers().then(() => { if (canSignin(p.provider(pv.scm))) p.signinState(pv.scm); }).catch(() => {});
  }
  const d = draftOf(p, pv);
  return html`<screen title="Settings" subtitle=${pv.name} style="form" refreshable @refresh=${() => p.loadSettings(pv.id)}>
    ${saveTpl(p, pv, c, d)}
    ${p.err || (d && d.err) ? html`<section><notice tone="danger" text=${p.err || d.err}/></section>` : nothing}
    ${nameTpl(s, p, pv, c)}
    ${reposTpl(s, p, pv, c)}
    ${policyTpl(pv)}
    ${statusTpl(s, p, pv, c)}
    ${endTpl(p, pv, c)}
  </screen>`;
}

// its name, changed where it stands
function nameTpl(s, p, pv, c) {
  if (!c.settings) return nothing;
  const name = s.name && s.name.pid === pv.id ? s.name : null;
  const rename = async () => {
    const cur = s.name, was = pv.name;
    if (!cur || !cur.text.trim() || cur.text.trim() === was) { s.name = null; ctx.paint(); return; }
    if (cur.going) return; // (Done says it, then leaving the field)
    cur.going = true;
    const r = await p.rename(pv.id, cur.text.trim(), cur.version);
    const now = p.find(pv.id);
    s.name = r || !now ? null : { ...cur, going: false, version: now.version };
    if (r) toast({ text: 'Renamed', icon: 'pencil', undo: () => p.rename(pv.id, was, (p.find(pv.id) || pv).version) });
    ctx.paint();
  };
  return html`<section><field label="Name" inline submit="done" value=${name ? name.text : pv.name}
    @input=${(e) => { s.name = { pid: pv.id, text: e.value, version: name ? name.version : pv.version }; }} @submit=${rename} @change=${rename}/></section>`;
}

// --- the workspace -------------------------------------------------------------------------------------

function statusTpl(s, p, pv, c) {
  const st = p.statusOf.get(pv.id);
  const prov = p.provider(pv.scm);
  if (!st) return html`<section title="Workspace">${[1, 2].map(() => html`<skeleton shape="row"/>`)}</section>`;
  const sb = st.sandbox || {};
  ctx.app.sbx.ensure('', '');
  const set = sandboxSettingsWords(sb, ctx.app.sbx.listAt('').managers);
  const failed = !!(st.workspace && st.workspace.failed && !sb.ref), jobs = st.jobs || [], bad = jobs.filter((j) => j.state === 'failed'), box = String(sb.ref || '').split('|').pop();
  return html`<section title="Workspace" badge=${st.slots ? `${st.slots.used} of ${st.slots.max} at work` : ''}>
    ${(st.warnings || []).map((w) => html`<notice tone="warn" title=${w.repo || nothing} text=${cap(w.text)}/>`)}
    <row title="Sandbox" subtitle=${sb.ref ? [sb.name || sb.ref, pv.dir || sb.workdir, sb.shared ? 'shared, so no credentials go in' : ''].filter(Boolean).join(', ') : 'None yet'} detail=${(sb.ref && sb.state) || nothing} icon="box" tone=${sb.gone ? 'danger' : nothing}/>
    ${failed ? html`<notice tone="danger" title="Workspace" text=${st.workspace.text}/>
      ${c.settings ? html`<button icon="refresh" role="primary" @tap=${() => p.recreateSandbox(pv.id, false)}>Retry</button>
        <button icon="box" @tap=${() => openResandbox(pv.id)}>Change settings…</button>` : html`<text tone="muted">Its owner can retry.</text>`}
      ${st.workspace.detail ? html`<disclosure title="Details"><text tone="muted">${st.workspace.detail}</text></disclosure>` : nothing}` : nothing}
    ${set.length ? html`<disclosure title="Its settings" ?open=${!!s.setOpen} @toggle=${(e) => { s.setOpen = !!e.open; ctx.paint(); }}>
      ${set.map((x) => html`<row title=${x.label} subtitle=${x.text}/>`)}</disclosure>` : nothing}
    ${sb.gone ? html`<notice tone="warn" text=${c.settings ? 'The project\'s sandbox is gone. Recreate it to carry on from the pushed branches.' : 'The project\'s sandbox is gone. Its owner can recreate it.'}/>` : nothing}
    ${(st.creds || []).length ? repeat(st.creds, (k) => `${k.host} ${k.sandbox}`, (k) => html`<row title=${k.host}
      subtitle=${[k.identity === 'bot' ? `The bot${k.login ? ` (${k.login})` : ''}` : k.login || 'You', until(k.expiresMs), String(k.sandbox || '').split('|').pop() !== box ? `in ${k.sandbox}` : '', k.why].filter(Boolean).join(', ')} detail=${k.state || nothing} icon="key"/>`)
      : html`<row title="No credentials written yet" icon="key"/>`}
    ${jobs.length ? html`<disclosure title=${bad.length ? `${bad.length} of ${jobs.length} jobs failed` : 'Lately'} ?open=${s.jobsOpen ?? !!bad.length} @toggle=${(e) => { s.jobsOpen = !!e.open; ctx.paint(); }}>
      ${repeat(jobs, (j) => j.id, (j) => html`<row title=${cap(`${j.kind}${j.repo ? ` ${j.repo}` : ''}${j.task ? ' (task)' : ''}`)}
        subtitle=${[cap(j.state) + (j.attempts > 1 ? ` (try ${j.attempts})` : ''), j.step, j.error].filter(Boolean).join(', ')} detailAt=${j.updated || nothing} icon="clock" tone=${j.state === 'failed' ? 'danger' : nothing}/>`)}</disclosure>` : nothing}
    ${c.act && !failed ? html`<button icon="bolt" @tap=${() => p.warm(pv.id)}>Warm</button>` : nothing}
    ${c.settings && !failed ? html`<button icon="box" @tap=${() => openResandbox(pv.id)}>Recreate sandbox…</button>` : nothing}
    ${canSignin(prov) ? signinTpl(p, prov) : nothing}
  </section>`;
}

// openResandbox: the Recreate sandbox screen, its form from the sandbox's settings now.
function openResandbox(pid) {
  pj().openResandbox(pid).then(() => push({ kind: 'project-resandbox', pid }), () => {});
}

// resandboxTpl: the pushed 'project-resandbox' {pid} — the new sandbox's
// manager, image, size and network (the wizard's pickers), from the ones it
// has; what goes and what stays; then one Recreate in the toolbar (force
// where the words say the old one stays). Done: back to Settings.
function resandboxTpl(s) {
  const p = pj();
  const pv = p.find(s.pid);
  const r = p.resbx;
  if (!pv || !r || r.pid !== pv.id) return html`<screen title="Recreate the sandbox" style="form"><section><empty title="Closed"/></section></screen>`;
  ctx.app.sbx.ensure('', '');
  const list = ctx.app.sbx.listAt('');
  const fm = resandboxForm(r.f, r.start, list, p.statusOf.get(pv.id), { force: r.force });
  const go = async () => {
    if (!(await p.submitResandbox(list))) return;
    const i = ui.stack.indexOf(s);
    if (i >= 0) ui.stack.splice(i);
    ctx.paint();
  };
  return html`<screen title=${fm.title} subtitle=${pv.name} style="form">
    <toolbar><button role="primary" ?busy=${r.busy} ?disabled=${!!fm.error} @tap=${go}>${fm.short}</button></toolbar>
    ${r.err ? html`<section><notice tone="danger" text=${r.err}/></section>` : nothing}
    <section title="The new sandbox" footer=${fm.notes.length ? fm.notes.join(' ') : nothing}>
      ${fm.sb.usable.length ? sandboxPickersTpl(fm.sb, (k, v) => p.setResandbox(k, v)) : html`<notice tone="muted" text=${fm.error}/>`}
    </section>
    <section><notice tone=${fm.standing === 'none' ? 'info' : 'warn'} title=${fm.standing === 'gone' ? 'The old sandbox is gone' : fm.standing === 'there' ? 'The old sandbox stays' : nothing} text=${fm.lost}/></section>
  </screen>`;
}

/**
 * signinTpl(p, provider): signing in to a provider — Sign in, then its page
 * (a link) and the device code (yours only: your own sign-in, read from your
 * own space), its state while pending, and Forget once signed in. Nothing
 * where you may not sign in (model/projects.js canSignin).
 */
export function signinTpl(p, prov) {
  if (!canSignin(prov)) return nothing;
  const scm = prov.scm;
  const name = prov.title || scm;
  const s = p.signinOf(scm);
  if (s && s.state === 'pending' && s.signin) {
    const url = /^https:/i.test(s.signin.url || '') ? s.signin.url : '';
    return html`<row title=${`Enter ${s.signin.userCode}`} subtitle=${`at ${url || 'the sign-in page'}. Only you see this code.`} icon="key" tone="accent"
      ?nav=${!!url} @tap=${() => openUrl(url)}>
      <actions><button icon="copy" copy=${s.signin.userCode}>Copy the code</button></actions></row>`;
  }
  if ((s && s.state === 'done') || (prov.you && prov.you.person)) {
    const login = (s && s.identity && s.identity.login) || (prov.you && prov.you.person && prov.you.person.login) || '';
    return html`<row title=${`Signed in to ${name}${login ? ` as ${login}` : ''}`} icon="check" tone="ok">
      <actions><button icon="xmark" role="destructive" confirm=${{ title: `Forget your sign-in to ${name}?`, message: 'Your projects\' credentials are removed from their sandboxes first.', label: 'Forget', destructive: true }}
        @tap=${() => p.forget(scm)}>Forget</button></actions></row>`;
  }
  const why = s && (s.err || s.error) ? s.err || s.error : s && ['denied', 'expired'].includes(s.state) ? `The sign-in was ${s.state}.` : '';
  return html`${why ? html`<notice tone="danger" text=${why}/>` : nothing}<button icon="key" @tap=${() => p.signin(scm)}>${`Sign in to ${name}`}</button>`;
}

// --- repos ------------------------------------------------------------------------------------------

// how a repo's base clone stands, from the project's status (its own row of the project says only its name and state)
function baseOf(p, pv, r) {
  const st = p.statusOf.get(pv.id), b = ((st && st.repos) || []).find((x) => x.slug === r.slug) || {};
  return { state: b.state || r.state, error: b.error || r.error, fetched: b.fetchedMs || 0, head: (b.head || '').slice(0, 9), prot: 'protected' in b ? prot(b.protected) : '', open: b.protected === false };
}

function reposTpl(s, p, pv, c) {
  const add = async () => { const r = String(s.newRepo || '').trim(); if (!r) return; s.newRepo = ''; await p.addRepo(pv.id, r); };
  return html`<section title="Repos">
    ${repeat(pv.repos || [], (r) => r.slug, (r) => {
      const b = baseOf(p, pv, r);
      return html`<row title=${r.repo} subtitle=${[r.defaultBranch, b.prot, r.mode === 'adopted' ? 'adopted' : ''].filter(Boolean).join(', ') || nothing} text=${b.error || nothing} icon="folder" tone=${b.error ? 'danger' : b.open ? 'warn' : nothing}
        detail=${b.state === 'ready' ? nothing : b.state || nothing} nav @tap=${() => push({ kind: 'project-repo', pid: pv.id, slug: r.slug })}/>`;
    })}
    ${c.settings ? html`<field label="Add" inline placeholder="owner/name" submit="done" value=${s.newRepo || ''} @input=${(e) => { s.newRepo = e.value; ctx.paint(); }} @submit=${add}/>
      ${String(s.newRepo || '').trim() ? html`<button icon="plus" @tap=${add}>Add repo</button>` : nothing}` : nothing}
  </section>`;
}

// repoTpl: 'project-repo' {pid, slug} — one repo of the project
function repoTpl(s) {
  const p = pj(), pv = p.find(s.pid), r = pv && (pv.repos || []).find((x) => x.slug === s.slug);
  if (!r) return html`<screen title=${s.slug} style="form"><section><empty icon="folder" title="Not in the project any more"/></section></screen>`;
  const c = can(pv), b = baseOf(p, pv, r), edit = s.setup ?? r.setup ?? '';
  const remove = (force) => async () => {
    const res = await p.removeRepo(pv.id, r.slug, force);
    s.busy = (res && res.busy) || '';
    if (!s.busy && !p.err) ui.stack = ui.stack.filter((x) => x !== s);
    ctx.paint();
  };
  const save = async () => { await p.setSetup(pv.id, r.slug, edit); if (!p.err) { s.setup = undefined; toast({ text: 'Saved', icon: 'check' }); } ctx.paint(); };
  return html`<screen title=${r.repo} subtitle=${pv.name} style="form">
    ${c.settings && edit !== (r.setup || '') ? html`<toolbar><button role="primary" @tap=${save}>Save</button></toolbar>` : nothing}
    ${p.err ? html`<section><notice tone="danger" text=${p.err}/></section>` : nothing}
    <section>
      <row title=${cap(b.state) || 'Not cloned yet'} subtitle=${[b.head, b.prot].filter(Boolean).join(', ') || nothing} text=${b.error || nothing} icon="folder" tone=${b.error ? 'danger' : nothing} detailAt=${b.fetched || nothing}/>
      <row title="Branch" detail=${r.defaultBranch || nothing}/>
      ${c.settings ? html`<picker label="Checkout" value=${r.checkout === 'clone' ? 'clone' : 'worktree'} options=${[{ value: 'worktree', label: 'A git worktree' }, { value: 'clone', label: 'A clone' }]}
        @change=${(e) => p.setCheckout(pv.id, r.slug, e.value)}/>` : nothing}
    </section>
    <section title="Setup"><field kind="multiline" label=${`Setup for ${r.slug}`} placeholder="npm ci" value=${edit} ?disabled=${!c.settings} @input=${(e) => { s.setup = e.value; ctx.paint(); }}/></section>
    ${c.settings ? html`<section>${s.busy ? html`<notice tone="warn" text=${s.busy}/>
        <button icon="trash" role="destructive" confirm=${{ title: `Remove ${r.repo} anyway?`, message: 'Open tasks that use it lose their checkout.', label: 'Remove anyway', destructive: true }} @tap=${remove(true)}>Remove anyway</button>`
      : html`<button icon="trash" role="destructive" confirm=${{ title: `Remove ${r.repo} from the project?`, message: 'Its base clone goes; tasks\' branches stay on the remote.', label: 'Remove', destructive: true }} @tap=${remove(false)}>Remove from the project</button>`}</section>` : nothing}
  </screen>`;
}

// --- the policy ---------------------------------------------------------------------------------------

function fieldTpl(p, f, val, editable) {
  const set = (raw) => p.setPolicy(f.path, fieldValue(f, raw));
  const tip = f.hint ? { text: f.hint, doc: f.doc } : nothing;
  if (f.type === 'bool') return html`<toggle label=${f.label} tip=${tip} value=${!!val} ?disabled=${!editable} @change=${(e) => set(e.value)}/>`;
  if (f.type === 'select' || f.type === 'class' || f.type === 'harness') {
    const opts = f.type === 'select' ? f.options.map(([value, label]) => ({ value, label }))
      : f.type === 'class' ? taskClassChoices(ctx.app.classes, val).map((o) => ({ value: o.value, label: o.name + (o.label.match(/ \([^()]*\)$/) || [''])[0], icon: o.mixed ? 'warning' : o.nativeIcon })) // (its label's sign is an icon here; what warns of it stays)
        : [{ value: '', label: 'The one you used last' }, ...(ctx.app.harness.catalog.harnesses || []).map((h) => ({ value: h.id, label: h.name }))];
    const v = val == null && !opts.some((o) => o.value === '') && opts.length ? opts[0].value : val ?? ''; // (never set: the first, as the page's select shows)
    const all = opts.some((o) => o.value === v) ? opts : [{ value: v, label: String(v) }, ...opts];
    // what a pick lets happen stands by it (warn, by value)
    return html`<picker label=${f.label} tip=${tip} value=${v} options=${all} @change=${(e) => { if (editable) set(e.value); }}/>
      ${f.warn && f.warn[v] ? html`<text style="footnote" tone="warn">${f.warn[v]}</text>` : nothing}`;
  }
  const kind = f.type === 'area' || f.type === 'lines' ? 'multiline' : f.type === 'number' ? 'number' : 'text';
  return html`<field kind=${kind} ?inline=${kind === 'number'} label=${f.label} tip=${tip} placeholder=${f.placeholder || nothing} value=${fieldText(f, val)} ?disabled=${!editable} @change=${(e) => set(e.value)}/>`;
}

// a row for each group of it, its fields behind
function policyTpl(pv) {
  return html`<section title="How it works">${repeat(POLICY, (g) => g.key, (g) => html`<row title=${g.title} nav @tap=${() => push({ kind: 'project-policy', pid: pv.id, group: g.key })}/>`)}</section>`;
}

// saveTpl: what was changed and isn't saved yet, on the settings and on each group's screen
function saveTpl(p, pv, c, d) {
  return c.settings && d && d.dirty ? html`<toolbar><button @tap=${() => p.editPolicy(pv.id)}>Undo</button>
    <button role="primary" @tap=${async () => { await p.savePolicy(); if (p.draft && p.draft.saved) toast({ text: 'Saved', icon: 'check' }); }}>Save</button></toolbar>` : nothing;
}
const draftOf = (p, pv) => (p.draft && p.draft.pid === pv.id ? p.draft : null);

// groupTpl: 'project-policy' {pid, group} — one group of the policy
function groupTpl(s) {
  const p = pj(), pv = p.find(s.pid), g = POLICY.find((x) => x.key === s.group);
  if (!pv || !g) return html`<screen title="Settings" style="form"><section><empty title="Closed"/></section></screen>`;
  const c = can(pv), d = draftOf(p, pv), pol = d ? d.policy : pv.policy || {};
  if (c.settings) ctx.app.harness.ensure();
  return html`<screen title=${g.title} subtitle=${pv.name} style="form">
    ${saveTpl(p, pv, c, d)}
    ${d && d.err ? html`<section><notice tone="danger" text=${d.err}/></section>` : nothing}
    <section>${repeat(g.fields, (f) => f.path, (f) => fieldTpl(p, f, policyGet(pol, f.path), c.settings))}</section>
  </screen>`;
}

// --- the end of it ---------------------------------------------------------------------------------------

function endTpl(p, pv, c) {
  if (!c.settings) return nothing;
  const archived = pv.state === 'archived';
  const archive = async () => {
    if (await p.archive(pv.id, !archived)) toast({ text: archived ? `${pv.name} is back` : `Archived ${pv.name}`, icon: 'archive', undo: () => p.archive(pv.id, archived) });
  };
  const del = (sbx) => async () => {
    const ok = await p.remove(pv.id, sbx);
    // the project's screens leave the stack (back to where it was opened from)
    if (ok) { const i = ui.stack.findIndex((x) => (x.kind === 'project' || x.kind === 'project-team') && x.pid === pv.id); if (i >= 0) ui.stack.length = i; ctx.paint(); }
  };
  const gone = 'Its task conversations are deleted, their workspaces cleaned up.';
  return html`<section>
    <button icon="archive" @tap=${archive}>${archived ? 'Bring back' : 'Archive'}</button>
    <button icon="trash" role="destructive" confirm=${{ title: `Delete "${pv.name}"?`, message: pv.sandboxMade ? `${gone} Its sandbox stays.` : gone, label: 'Delete project', destructive: true }} @tap=${del('keep')}>Delete project</button>
    ${pv.sandboxMade ? html`<button icon="trash" role="destructive" confirm=${{ title: `Delete "${pv.name}" and its sandbox?`, message: gone, label: 'Delete both', destructive: true }} @tap=${del('delete')}>Delete it and its sandbox</button>` : nothing}
  </section>`;
}
