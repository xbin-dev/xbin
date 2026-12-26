// native/images.js — the operators' images: the list, each with its build
// (swiped to build again), and one image: what it holds, its script and the
// last build's output. Editing is a sheet (native/sheets.js).
import { html, nothing, repeat } from '/vendor/xb-native.js';
import * as E from '../model/edit.js';
import * as O from '../model/ops.js';
import { ui, ctx, act, said, select, banner, blank, grey } from './ui.js';
import { openSheet } from './sheets.js';
import { trouble } from './boxes.js';

const config = () => ctx.app.ops.config.images || [];
const build = (im) => act(`build:${im.id}`, () => ctx.app.build(im.id));
const edit = (im) => openSheet('image', im ? { id: im.id } : { fresh: true });

async function put(images, words, icon, was) {
  if (await act('image', () => ctx.app.saveConfig({ images }))) said(words, icon, was && (() => ctx.app.saveConfig({ images: was })));
}
function remove(im) {
  const was = config();
  const r = O.removeImage(was, im.id);
  if (r.error) { ui.err = 'A manager keeps at least one image'; ctx.paint(); return; }
  ui.stacks.images = [];
  put(r.images, `${im.title} removed`, 'trash', was);
}
const makeDefault = (im) => { const was = config(); put(E.makeDefault(was, im.id), `${im.title} is chosen by default`, 'check', was); };

const row = (im) => {
  const b = E.buildWord(im);
  return html`<row title=${im.title} titleLines="1" subtitle=${b.text} subtitleLines="2" text=${im.tools.join(', ') || nothing} textLines="1" icon=${b.tone === 'danger' ? 'warning' : 'archive'} tone=${b.tone === 'danger' ? 'danger' : nothing}
      badge=${im.default ? 'Default' : nothing} badgeTone="muted" live=${b.live || nothing} detailAt=${(im.built && im.built.built) || nothing} detailPlace="title" selected=${ctx.selected === im.id} @tap=${() => select({ kind: 'image', id: im.id })}>
    ${im.canBuild ? html`<actions edge="leading" full menu="press"><button icon="wrench" tone="accent" @tap=${() => build(im)}>${im.built ? 'Build again' : 'Build'}</button></actions>` : nothing}
    <actions menu="press">
      <button icon="pencil" @tap=${() => edit(im)}>Edit</button>
      ${im.default ? nothing : html`<button icon="check" place="menu" @tap=${() => makeDefault(im)}>Choose by default</button>`}
      <button icon="trash" role="destructive" @tap=${() => remove(im)}>Remove</button>
    </actions></row>`;
};

export function imagesScreen(places = nothing) {
  const app = ctx.app;
  const list = app.images();
  return html`<screen title="Images" style="list" large refreshable refreshing=${ui.refreshing} @refresh=${ctx.refresh}>
    ${app.ops ? html`<toolbar><button icon="plus" style="filled" @tap=${() => edit(null)}>New image</button></toolbar>` : nothing}
    ${places}
    <list style="plain">
      ${ui.err ? html`<notice tone="danger" text=${ui.err} @dismiss=${() => { ui.err = ''; ctx.paint(); }}/>` : nothing}
      ${trouble()}
      ${!app.ops && !app.opsErr ? html`<section>${grey(3)}</section>` : repeat(list, (im) => im.id, row)}
    </list>
  </screen>`;
}

export function imageScreen(s) {
  const app = ctx.app;
  const im = app.images().find((x) => x.id === s.id);
  if (!im) return html`<screen title="Image" style="form">${app.ops ? blank('archive', 'It is gone') : html`<section>${grey(3)}</section>`}</screen>`;
  const b = E.buildWord(im);
  const built = im.built || {};
  const failed = built.state === 'error';
  return html`<screen title=${im.title} subtitle=${im.default ? 'Default' : nothing} style="form" refreshable refreshing=${ui.refreshing} @refresh=${ctx.refresh}>
    <toolbar><button icon="pencil" @tap=${() => edit(im)}>Edit</button><menu icon="ellipsis" label="More">
      ${im.default ? nothing : html`<button icon="check" @tap=${() => makeDefault(im)}>Choose by default</button>`}
      <button icon="trash" role="destructive" @tap=${() => remove(im)}>Remove</button></menu></toolbar>
    ${im.setup ? html`<toolbar place="bottom"><text style="caption" tone="muted">${b.live ? b.text : ''}</text>
      <button style="filled" ?disabled=${!im.canBuild} ?busy=${ui.busy === `build:${im.id}`} @tap=${() => build(im)}>${im.built ? 'Build again' : 'Build'}</button></toolbar>` : nothing}
    ${banner()}
    ${failed ? html`<section><notice tone=${im.kept ? 'warn' : 'danger'} title=${im.kept ? 'The last build failed' : 'The build failed'} text=${[built.detail, im.kept].filter(Boolean).join('\n')}/></section>`
      : html`<section><row title=${b.text} icon=${b.live ? 'waiting' : im.setup && !im.built ? 'clock' : 'check-circle'} tone=${b.tone} live=${b.live || nothing} detailAt=${built.built || built.started || nothing}/></section>`}
    ${im.sudoWhy ? html`<section><notice tone="warn" title="Its sudo does nothing now" text=${im.sudoWhy}/></section>` : nothing}
    <section><stack><kv rows=${[{ label: 'Tools', value: im.tools.join(', ') }, { label: 'Coding agents', value: im.agents.join(', ') }, { label: 'Sudo', value: im.sudo ? 'Yes' : 'No' },
      { label: 'Offered', value: im.offered ? 'Yes' : 'No', tone: im.offered ? undefined : 'warn' }, { label: 'Id', value: im.id, mono: true, action: { copy: im.id } }].filter((x) => x.value)}/></stack></section>
    ${built.log ? html`<section title="Last build"><code wrap text=${built.log}/></section>` : nothing}
    ${im.setup ? html`<section title="Setup script"><code copy text=${im.setup}/></section>` : nothing}
  </screen>`;
}
