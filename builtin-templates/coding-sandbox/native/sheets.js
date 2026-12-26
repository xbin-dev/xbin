// native/sheets.js — everything that is written on a sheet: a new sandbox,
// a folder, a share, a snapshot's name, an image, a size, a quota, the
// layout, a mount. One sheet at a time, as tall as what it holds, with one
// button that saves (off until there is something to save); a sheet with
// something unsaved asks before it goes.
import { html, nothing, native } from '/vendor/xb-native.js';
import * as B from '../model/boxes.js';
import * as E from '../model/edit.js';
import * as F from '../model/format.js';
import * as O from '../model/ops.js';
import { ui, ctx, act, ask, said, can, select } from './ui.js';

const KINDS = {};
const copy = (d) => JSON.parse(JSON.stringify(d));

export function openSheet(kind, args = {}) {
  const k = KINDS[kind];
  const draft = k.draft(args);
  ui.err = '';
  ui.sheet = { kind, args, draft, first: k.fresh ? null : copy(draft), n: (openSheet.n = (openSheet.n || 0) + 1) };
  ctx.paint();
}
const close = () => { ui.sheet = null; ui.err = ''; ctx.paint(); };
const set = (o) => { Object.assign(ui.sheet.draft, o); ctx.paint(); };
const on = (k) => (e) => set({ [k]: e.value });
// touched: a draft that holds something the person would lose.
const touched = (s) => (KINDS[s.kind].touched ? KINDS[s.kind].touched(s) : E.dirty(s.draft, s.first));

async function leave() {
  const s = ui.sheet;
  if (s && touched(s)) {
    const a = await ask({ title: 'Not saved', options: [{ id: 'drop', label: 'Discard', role: 'destructive', icon: 'trash' }], cancel: 'Keep editing' }, 'drop');
    if (a !== 'drop') return;
  }
  close();
}

// save: the sheet's one button: the draft is applied; it closes when that worked.
async function save() {
  const s = ui.sheet, k = KINDS[s.kind];
  const why = k.error?.(s.draft, s);
  if (why) { ui.err = why; ctx.paint(); return; }
  if (await act('sheet', () => k.save(s.draft, s.args, s)) && ui.sheet === s) close();
}

export function sheetTpl() {
  const s = ui.sheet;
  if (!s) return html`<sheet open=${false} title=""/>`;
  const k = KINDS[s.kind];
  const ready = !k.error?.(s.draft, s) && (k.fresh || s.args.fresh || E.dirty(s.draft, s.first));
  return html`<sheet open title=${typeof k.title === 'function' ? k.title(s) : k.title} detents=${k.tall ? 'large' : can.fit()} ?hold=${touched(s)} @attempt=${leave} @dismiss=${close}>
    <toolbar><button role="plain" @tap=${leave}>Cancel</button>
      <button role="primary" style="filled" ?disabled=${!ready} ?busy=${ui.busy === 'sheet'} shortcut="cmd+return" @tap=${save}>${k.does || 'Save'}</button></toolbar>
    ${ui.err ? html`<section><notice tone="danger" text=${ui.err}/></section>` : nothing}
    ${k.body(s.draft, s)}
  </sheet>`;
}
const name = (label, d, k, more = {}) => html`<field label=${label} inline value=${d[k] ?? ''} placeholder=${more.placeholder ?? nothing} kind=${more.kind ?? nothing} submit=${more.submit ?? 'done'}
  focus=${more.focus ? `s${ui.sheet.n}` : nothing} caret=${more.focus ? 'all' : nothing} capitalize=${more.code ? 'none' : nothing} correct=${more.code ? false : nothing} max=${more.max ?? nothing} @input=${on(k)} @submit=${more.go ?? nothing}/>`;

// --- a new sandbox ----------------------------------------------------------------

// What was chosen the last time is chosen again (kept on this phone).
let last = {};
export const remember = (v) => { if (v && typeof v === 'object') last = v; };

KINDS.create = {
  title: 'New sandbox', does: 'Create', fresh: true,
  draft: () => {
    const known = (list, v) => (list.some((o) => o.value === v) ? v : undefined);
    const vm = ctx.app.createForm({});
    const f = ctx.app.createForm({ name: B.suggestName(B.all(ctx.app)), image: known(vm.images, last.image), size: known(vm.sizes, last.size), egress: known(vm.egress, last.egress), visibility: last.visibility }).f;
    return { ...f, suggested: f.name };
  },
  touched: (s) => s.draft.name !== s.draft.suggested,
  error: (d) => (ctx.app.createForm(d).error ? 'A name, 64 characters at most' : ''),
  save: async (d) => {
    const s = await ctx.app.create(d, 2);
    last = { image: d.image, size: d.size, egress: d.egress, visibility: d.visibility };
    native.store?.set('create', last).catch(() => {});
    native.haptic?.('success');
    ui.place = 'boxes';
    select({ kind: 'box', id: s.id });
  },
  body: (d) => {
    const vm = ctx.app.createForm(d);
    const sizes = (ctx.app.hello && ctx.app.hello.sizes) || [];
    const size = sizes.find((s) => s.id === d.size);
    const two = vm.egress.length === 2 && vm.egress.every((e) => e.value === 'none' || e.value === 'internet');
    const built = (ctx.app.images() || []).find((im) => im.id === d.image);
    return html`<section>
        ${name('Name', d, 'name', { focus: true, code: true, submit: 'go', go: save, max: 64 })}
        <picker label="Image" style=${vm.images.length > 5 && can.chips() ? 'sheet' : 'menu'} value=${d.image} options=${vm.images.map(({ value, label, detail }) => ({ value, label, detail }))} @change=${on('image')}/>
        ${built && built.setup && !built.built ? html`<text style="footnote" tone="muted">The first sandbox of it waits while it is built</text>` : nothing}
        <picker label="Size" style=${sizes.length <= 4 ? 'segmented' : 'menu'} value=${d.size} options=${sizes.map((s) => ({ value: s.id, label: s.title || s.id }))} @change=${on('size')}/>
        ${size ? html`<text style="footnote" tone="muted">${F.sizeText(size)}</text>` : nothing}
      </section>
      <section>
        ${two ? html`<toggle label="Internet" value=${d.egress === 'internet'} @change=${(e) => set({ egress: e.value ? 'internet' : 'none' })}/>`
          : vm.egress.length > 1 ? html`<picker label="Network" value=${d.egress} options=${vm.egress} @change=${on('egress')}/>` : nothing}
        <picker label="Who may use it" value=${d.visibility} options=${[{ value: 'private', label: 'Only you' }, { value: 'team', label: 'Everyone here' }]} @change=${on('visibility')}/>
      </section>`;
  },
};

// --- small ones about one sandbox -----------------------------------------------------

KINDS.mkdir = {
  title: 'New folder', does: 'Make', draft: () => ({ name: '' }), error: (d) => (d.name.trim() ? '' : 'A name'),
  save: (d, a) => ctx.app.mkdir(a.id, F.joinPath(a.path, d.name.trim())),
  body: (d) => html`<section>${name('Name', d, 'name', { focus: true, code: true, submit: 'go', go: save })}</section>`,
};
KINDS.snapshot = {
  title: 'Snapshot', does: 'Take', fresh: true, draft: () => ({ name: '' }), touched: (s) => !!s.draft.name,
  save: async (d, a) => { await ctx.app.opSnapshot(a.id, d.name); said('Snapshot taken', 'camera'); },
  body: (d) => html`<section>${name('Name', d, 'name', { focus: true, submit: 'go', go: save, placeholder: 'The time, if none' })}</section>`,
};
KINDS.share = {
  title: 'Share with a tile', does: 'Share', draft: () => ({ consumer: '', everyone: true, users: '' }),
  error: (d) => (!d.consumer.trim() ? 'Which tile' : !d.everyone && !d.users.trim() ? 'Who' : ''),
  save: async (d, a) => {
    const r = O.shareWith((ctx.app.mySandbox(a.id) || {}).shares, d.consumer, d.everyone ? '*' : d.users);
    if (r.error) throw new Error(r.error);
    await ctx.app.setShares(a.id, r.shares);
    said(`Shared with ${d.consumer.trim()}`, 'people');
  },
  body: (d) => html`<section>
      ${name('Tile', d, 'consumer', { focus: true, code: true, placeholder: 'apps/agent' })}
      <toggle label="Everyone it serves" value=${d.everyone} @change=${on('everyone')}/>
      ${d.everyone ? nothing : name('People', d, 'users', { code: true, placeholder: 'alice, bob' })}
    </section>`,
};

// --- an image --------------------------------------------------------------------------------

const EGRESS = [{ value: '', label: 'Internet, where bound' }, { value: 'none', label: 'None' }, { value: 'internet', label: 'Internet' }, { value: 'open', label: 'Open network' }];
const images = () => ctx.app.ops.config.images || [];

KINDS.image = {
  title: (s) => (s.draft.was ? s.draft.title || s.draft.was : 'New image'), tall: true,
  draft: (a) => E.imageDraft(images().find((im) => im.id === a.id)),
  error: (d) => (String(d.title).trim() ? '' : 'An image needs a name'),
  save: async (d) => {
    const r = E.saveImage(images(), d);
    if (r.error) throw new Error(r.error);
    await ctx.app.saveConfig({ images: r.images });
    said('Saved', 'check');
  },
  body: (d) => html`<section>
      ${name('Name', d, 'title', { focus: !d.was, placeholder: 'Node 24 and pnpm' })}
      ${can.tokens() ? html`<tokenfield label="Tools" value=${d.tools.map((t) => ({ id: t, text: t }))} query=${d.tool} placeholder=${d.tools.length ? nothing : 'git, node'}
          @input=${(e) => set({ tool: e.value })} @add=${(e) => set({ tools: [...new Set([...d.tools, e.text.trim()])].filter(Boolean), tool: '' })} @remove=${(e) => set({ tools: d.tools.filter((t) => t !== e.id) })}/>`
        : html`<field label="Tools" inline value=${d.tools.join(', ')} @input=${(e) => set({ tools: e.value.split(/[\s,]+/).filter(Boolean) })}/>`}
      <toggle label="Chosen by default" value=${d.default} @change=${on('default')}/>
      <toggle label="Its user may sudo" value=${d.sudo} @change=${on('sudo')} tip=${{ text: 'In virtual machines on KVM alone. A sandbox made before keeps what it has.', doc: '/docs/sandbox-manager.md' }}/>
    </section>
    <section title="Setup script" tip=${{ text: 'Run once, as root, when the image is built. Without one the image is the host\'s base.' }}>
      <field kind="multiline" label="Script" placeholder="apt-get install -y nodejs" value=${d.setup} minLines="6" maxLines="0" capitalize="none" correct=${false} @input=${on('setup')}/>
      <picker label="Network while it is built" value=${d.buildEgress} options=${EGRESS} @change=${on('buildEgress')}/>
    </section>`,
};

// --- a size, a quota ----------------------------------------------------------------------------

const drop = (label, message, fn) => html`<section><button role="destructive" icon="trash" confirm=${{ title: `${label}?`, message, label: 'Remove', destructive: true }} @tap=${fn}>${label}</button></section>`;
const config = async (fields) => { if (fields.error) throw new Error(fields.error); await ctx.app.saveConfig(fields); };
async function removeWith(fields, words) { if (await act('sheet', () => config(fields))) { close(); said(words, 'trash'); } }
const steps = (label, d, k, o = {}) => html`<stepper label=${label} value=${d[k]} min=${o.min ?? 0} max=${o.max ?? 9999} step=${o.step ?? 1} unit=${o.unit ?? nothing} @change=${on(k)}/>`;

KINDS.size = {
  title: (s) => s.draft.title || 'New size',
  draft: (a) => E.sizeDraft((ctx.app.ops.config.sizes || []).find((x) => x.id === a.id)),
  error: (d) => (String(d.title).trim() ? '' : 'A size needs a name'),
  save: (d) => config(E.saveSize(ctx.app.ops.config.sizes, d)),
  body: (d) => {
    const m = E.sizeBounds(ctx.app.backend().limits);
    const last1 = (ctx.app.ops.config.sizes || []).length < 2;
    return html`<section>
        ${name('Name', d, 'title', { focus: !d.was })}
        ${steps('Memory', d, 'mem', { min: 0.5, step: d.mem < 2 ? 0.5 : 1, max: m.mem, unit: 'GiB' })}
        ${steps('Cores', d, 'vcpus', { min: 1, max: m.vcpus })}
        ${steps('Disk', d, 'disk', { min: d.disk % 10 ? 1 : 10, step: 10, max: m.disk, unit: 'GiB' })}
        <toggle label="Chosen by default" value=${d.default} @change=${on('default')}/>
      </section>
      ${d.was && !last1 ? drop('Remove this size', 'Its sandboxes keep what they have.', () => removeWith(E.saveSize(ctx.app.ops.config.sizes, d, true), 'Size removed')) : nothing}`;
  },
};

KINDS.quota = {
  title: (s) => (s.draft.fresh ? 'New quota' : E.quotaTitle(s.draft)),
  draft: (a) => (a.fresh ? E.quotaDraft({ kind: 'consumer', key: '', values: O.quotaRows(ctx.app.ops.config)[0].values }, true) : E.quotaDraft(a.row)),
  error: (d) => E.saveQuota(ctx.app.ops.config.quotas, d).error || '',
  save: (d) => config(E.saveQuota(ctx.app.ops.config.quotas, d)),
  body: (d) => html`
    ${d.fresh ? html`<section>
      <picker label="For" style="segmented" value=${d.kind} options=${[{ value: 'consumer', label: 'A tile' }, { value: 'person', label: 'A person' }]}
        @change=${(e) => set({ ...E.quotaDraft({ kind: e.value, key: '', values: O.quotaRows(ctx.app.ops.config).find((r) => r.kind === e.value && !r.key).values }, true), key: d.key })}/>
      ${name(d.kind === 'person' ? 'User' : 'Tile', d, 'key', { focus: true, code: true, placeholder: d.kind === 'person' ? 'alice' : 'apps/agent' })}</section>` : nothing}
    <section title="At most" tip=${{ text: '0 is no limit here. The host\'s own limits hold besides.' }}>
      ${steps('Sandboxes', d, 'sandboxes')}${steps('Running at once', d, 'running')}${steps('Memory', d, 'mem', { unit: 'GiB' })}${steps('Cores', d, 'vcpus')}${steps('Disk', d, 'disk', { step: 10, unit: 'GiB' })}
    </section>
    ${d.key && !d.fresh ? drop('Remove this quota', 'The one for everyone holds again.', () => removeWith(E.saveQuota(ctx.app.ops.config.quotas, d, true), 'Quota removed')) : nothing}`,
};

// --- where people work, a mount ----------------------------------------------------------------------

KINDS.layout = {
  title: 'Where people work', draft: () => E.layoutDraft(ctx.app.ops.config), error: E.layoutError,
  save: (d) => config({ layout: E.layoutOf(d) }),
  body: (d) => html`<section>
      ${name('Directory', d, 'workdir', { code: true })}${name('Home', d, 'home', { code: true })}${name('Shell', d, 'shell', { code: true })}
      ${name('User', d, 'user', { code: true })}${name('User id', d, 'uid', { kind: 'number' })}${name('Group id', d, 'gid', { kind: 'number' })}
    </section>`,
};
const mountOf = (d) => O.parseMount(`${d.res.trim()}${d.path.trim() ? `:${d.path.trim()}` : ''} ${d.at.trim()}${d.ro ? ' ro' : ''}`);
KINDS.mount = {
  title: 'New mount', does: 'Add', draft: () => ({ res: `res:${ctx.app.self}/`, path: '', at: '', ro: false }),
  error: (d) => (d.at.trim() ? mountOf(d).error || '' : 'Where it goes'),
  save: (d) => config({ mounts: [...(ctx.app.ops.config.mounts || []), mountOf(d).mount] }),
  body: (d) => html`<section>
      ${name('Resource', d, 'res', { focus: true, code: true })}${name('Directory in it', d, 'path', { code: true, placeholder: 'All of it' })}${name('Appears at', d, 'at', { code: true, placeholder: '/cache' })}
      <toggle label="Read only" value=${d.ro} @change=${on('ro')}/>
    </section>`,
};

