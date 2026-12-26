// native/details.js — what there is to a conversation beyond its words
// (D425): a tap on its title. Its name, changed in place; what it runs on;
// how full its context is and what it has spent; its files, pictures, memory,
// runs; who sees it; where it comes from; and what ends it. The bar's ⋯ has
// the five things done most, this has everything. Who may do what is
// model/rules.js topBar; the seams' items (ext.menu) stand by what they do.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ui, ctx, guard, push } from './ui.js';
import { openAutos } from './nav.js';
import { choicesOf } from './head.js';
import { openPublish } from './homes.js';
import { mediaCount, openMedia } from './media.js';
import { nativeTraceReady, openTrace } from './debug.js';
import { spentBy } from '../model/fold.js';
import { flowKit } from '../model/flows.js';
import { hostingOf, readers } from '../model/hosted.js';
import { toast } from './caps.js';

const list = (x) => (Array.isArray(x) ? x.flat() : [x]).filter((y) => y && y !== nothing);
export const openDetails = (v) => () => { ui.details = { run: v.run.id, title: v.run.title || '' }; ctx.paint(); };
export const closeDetails = () => { ui.details = null; ctx.paint(); };
// a place of it: the sheet goes, its screen comes
const to = (fn) => () => { ui.details = null; fn(); };

// rename: at once, and back again by Undo
async function rename(id, title) {
  const app = ctx.app;
  const set = async (t) => {
    await app.actions.rename(app.convs, id, t);
    const v = app.session.views.get(id);
    if (v) v.run = { ...v.run, title: t };
    if (app.session.runs.has(id)) app.session.runs.set(id, { ...app.session.runs.get(id), title: t });
    ctx.paint();
  };
  const was = (app.session.runs.get(id) || {}).title || '', t = title.trim();
  if (!t || t === was) return;
  await set(t);
  toast({ text: 'Renamed', icon: 'pencil', undo: () => set(was).catch(() => {}) });
}

/** detailsSheet(v, t): the sheet of the open conversation, while it is asked for. */
export function detailsSheet(v, t) {
  const s = ui.details;
  if (!s || s.run !== v.run.id) return nothing;
  const app = ctx.app, id = v.run.id, r = v.run, K = flowKit();
  const theirs = (ctx.ext.menu(v, t) || []).map((x) => (x && (x.open || x.act || x.end) ? x : { act: x })), of = (k) => theirs.flatMap((x) => list(x[k]));
  const control = (what) => guard(async () => { await app.actions.control(id, what); toast({ text: what === 'compact' ? 'Summarising' : 'Learning a skill', icon: 'archive' }); });
  const media = mediaCount(id), gauge = ctx.ext.context(v), spent = K ? K.tokenWords(spentBy(r)) : '';
  const place = (icon, title, n, fn) => html`<row icon=${icon} title=${title} detail=${n ? String(n) : nothing} nav @tap=${to(fn)}/>`;
  const box = app.sbx.badge(v), host = hostingOf(v), count = t.task && t.task.count > 1 ? t.task.count : 0;
  const row = app.convs.find(t.shareRun.id);
  const archive = guard(async () => {
    ui.details = null;
    await app.actions.archive(app.convs, row);
    toast({ text: row.archivedAt ? 'Back in your chats' : 'Archived', icon: 'archive', undo: () => app.actions.archive(app.convs, app.convs.find(row.id) || { ...row, archivedAt: row.archivedAt ? 0 : 1 }).catch(() => {}) });
  });
  const ends = [...of('end'), row && !r.parentId ? html`<button icon="archive" @tap=${archive}>${row.archivedAt ? 'Unarchive' : 'Archive'}</button>` : null, t.del ? html`<button icon="trash" role="destructive" confirm=${{ title: 'Delete this conversation and its history?', label: 'Delete', destructive: true }}
    @tap=${guard(async () => { ui.details = null; await app.actions.deleteRun(id); app.session.runs.delete(id); app.home(); })}>Delete</button>` : null].filter(Boolean);
  const people = [
    t.sharing ? html`<row icon=${t.share.icon} title=${t.share.action} detail=${t.share.label.charAt(0).toUpperCase() + t.share.label.slice(1)} nav @tap=${to(() => { ui.share = { run: t.shareRun }; ctx.paint(); })}/>` : null,
    t.publish && t.own ? html`<row icon="people" title="Share a copy" nav @tap=${to(() => openPublish(t.shareRun))}/>` : null,
    ...(host ? readers(v.acl).map((x) => html`<row icon="eye" title=${x}/>`) : []),
    ...t.grants.map((g) => html`<row icon="unlock" title=${g.label}>${g.revoke ? html`<actions menu="press"><button icon="lock" tone="danger" @tap=${guard(() => app.session.revokeGrant(g.run, g.cap))}>Revoke</button></actions>` : nothing}</row>`)].filter(Boolean);
  const acts = [t.compact ? html`<button icon="archive" @tap=${control('compact')}>Compact</button>` : null, t.learn ? html`<button icon="book" @tap=${control('learn')}>Learn a skill from it</button>` : null, ...of('act')].filter(Boolean);
  const from = [t.crumb ? html`<row icon="clock" title="Its automation" nav @tap=${to(() => openAutos(t.crumb.kind, t.crumb.id))}/>` : null, ...of('open')].filter(Boolean);
  return html`<sheet open title="Details" detents=${['medium', 'large']} @dismiss=${closeDetails}><screen title="Details" style="form">
    <toolbar><button role="primary" @tap=${closeDetails}>Done</button></toolbar>
    <section>
      ${t.own && !r.parentId ? html`<field label="Title" inline value=${s.title} submit="done" @input=${(e) => { s.title = e.value; }} @change=${guard(() => rename(t.shareRun.id, s.title))} @submit=${guard(() => rename(t.shareRun.id, s.title))}/>`
        : html`<row title=${t.title}/>`}
      ${t.cls.name ? html`<row icon=${t.cls.nativeIcon || 'tag'} title="Class" subtitle=${t.cls.warn || nothing} detail=${t.cls.name.charAt(0).toUpperCase() + t.cls.name.slice(1)}/>` : nothing}
    </section>
    ${choicesTpl(v)}
    ${gauge || spent ? html`<section>
      ${gauge && gauge.known ? html`<meter kind="bar" label="Context" value=${gauge.share} detail=${gauge.figures} tone=${gauge.share >= 0.9 ? 'danger' : gauge.share >= 0.7 ? 'warn' : nothing}/>` : nothing}
      ${spent ? html`<row title="Tokens spent" detail=${spent}/>` : nothing}
      ${gauge && gauge.open ? html`<row title="Plan and changes" icon="list-checks" nav @tap=${to(gauge.open)}/>` : nothing}
    </section>` : nothing}
    <section>
      ${box ? html`<row icon=${box.broken ? 'warning' : 'box'} title="Sandbox" detail=${box.name} tone=${box.broken ? 'warn' : nothing} nav @tap=${to(() => push({ kind: 'sandbox' }))}/>` : nothing}
      ${place('folder', 'Files', t.files, () => push({ kind: 'files', run: id }))}
      ${media ? place('photo', 'Pictures', media, () => openMedia(id)) : nothing}
      ${t.memory != null ? place('database', 'Memory', t.memory, () => push({ kind: 'memory', run: id })) : nothing}
      ${t.tree ? place('branch', 'Runs', t.runs, () => push({ kind: 'tree', root: r.rootId || id })) : nothing}
      ${t.task ? place('pin', 'What was asked', count, () => push({ kind: 'task', run: id })) : nothing}
      ${nativeTraceReady() ? place('chart', 'Diagnose', 0, () => openTrace(id, r.title || '')) : nothing}
    </section>
    ${people.length ? html`<section title="Who sees it">${people}</section>` : nothing}
    ${from.length ? html`<section>${from}</section>` : nothing}
    ${acts.length ? html`<section>${acts}</section>` : nothing}
    ${ends.length ? html`<section>${ends}</section>` : nothing}
  </screen></sheet>`;
}

// what it runs on: the same choices as the box's row, with their names
function choicesTpl(v) {
  const rows = list(choicesOf(v));
  return rows.length ? html`<section title="Runs on">${repeat(rows, (x, i) => i, (x) => x)}</section>` : nothing;
}
