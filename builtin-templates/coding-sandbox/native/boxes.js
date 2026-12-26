// native/boxes.js — the sandboxes: the list (yours, and for an operator
// everyone's behind a chip), in sections by what a person decides; a row
// says what works in it, when it was used and how full its memory is, and is
// swiped to start, stop or open a terminal. The rows are model/boxes.js's.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import * as B from '../model/boxes.js';
import { ui, ctx, act, said, select, blank, grey, can } from './ui.js';
import { openTerminal } from './term.js';
import { openSheet } from './sheets.js';

export const rows = () => B.all(ctx.app);
export const boxOf = (id) => rows().find((r) => r.id === id) || null;

// filter: whose the list shows: what the person chose, else theirs — or
// everyone's for an operator who has none.
export const filter = (list) => (ui.filter || (ctx.app.operator && !list.some((r) => r.here) ? 'all' : 'mine'));

// --- what a row (and a sandbox's screen) does ----------------------------------

const run = (r, what) => (r.here ? ctx.app.act(r.id, what) : ctx.app.opAct(r.id, what));
export const start = (r) => act(`start:${r.id}`, () => run(r, 'start'));
export async function stop(r) {
  if (await act(`stop:${r.id}`, () => run(r, 'stop'))) said(`${r.name} stopped`, 'stop', () => start(r));
}
export async function remove(r) {
  const ok = await act(`delete:${r.id}`, () => run(r, 'delete'));
  if (ok) { ui.stacks.boxes = ui.stacks.boxes.filter((s) => s.id !== r.id); said(`${r.name} deleted`, 'trash'); ctx.paint(); }
}

// openBox: its screen; and what runs in it is read at once.
export function openBox(r) { select({ kind: 'box', id: r.id }); if (r.here) ctx.app.lookAt(r.id).catch(() => {}); }

const row = (everyone, headed) => (r) => {
  const w = B.rowWords(r, { everyone, headed });
  return html`
  <row title=${r.name} titleLines="1" detailAt=${r.at || nothing} detailPlace="title" subtitle=${w.line} subtitleLines=${r.failed ? 2 : 1}
      text=${w.text || nothing} textLines="1" tone=${r.failed ? 'danger' : nothing} live=${r.live || nothing}
      icon=${r.failed ? 'warning' : 'box'} marks=${r.shared ? [{ icon: 'people', label: 'Shared' }] : nothing}
      selected=${ctx.selected === r.id} @tap=${() => openBox(r)}>
    ${r.canStart || r.canStop ? html`<actions edge="leading" full menu="press">
      ${r.canStart ? html`<button icon="play" tone="ok" @tap=${() => start(r)}>Start</button>`
        : html`<button icon="stop" tone="warn" confirm=${B.stopAsk(r)} @tap=${() => stop(r)}>Stop</button>`}
    </actions>` : nothing}
    ${r.canTerminal || r.canDelete ? html`<actions full=${r.canTerminal} menu="press">
      ${r.canTerminal ? html`<button icon="terminal" tone="accent" @tap=${() => openTerminal(r)}>Terminal</button>` : nothing}
      ${r.canFiles ? html`<button icon="folder" place="menu" @tap=${() => { openBox(r); ctx.openFiles(r); }}>Files</button>` : nothing}
      <button icon="copy" place="menu" copy=${r.id}>Copy its id</button>
      ${r.canDelete ? html`<button icon="trash" role="destructive" confirm=${B.deleteAsk(r)} @tap=${() => remove(r)}>Delete</button>` : nothing}
    </actions>` : nothing}
    ${B.tight(r) ? html`<meter value=${r.memory.value} label="Memory" detail=${r.memory.detail} tone=${r.memory.tone}/>` : nothing}
  </row>`;
};

// orphans: what the host keeps for this manager and it doesn't know (an operator's All).
const orphans = (list) => (list.length ? html`<section title="Unknown to this manager" badge=${String(list.length)}>
  ${repeat(list, (o) => o.name, (o) => html`<row title=${o.name} mono="title" subtitle=${B.WORDS[o.state] || o.state} detailAt=${o.created || nothing} detailPlace="title" icon="question">
    <actions full menu="press"><button icon="trash" role="destructive" confirm=${{ title: `Delete ${o.name}?`, message: 'The host\'s copy goes, files included.', label: 'Delete', destructive: true }}
      @tap=${async () => { if (await act('orphan', () => ctx.app.dropOrphan(o.name))) said('Deleted', 'trash'); }}>Delete</button></actions></row>`)}
</section>` : nothing);

// trouble: the manager can't be reached, or waits for an admin.
export function trouble() {
  const p = B.problem(ctx.app);
  if (!p) return nothing;
  const again = html`<button icon="refresh" ?busy=${ui.busy === 'refresh'} @tap=${() => act('refresh', () => ctx.app.load())}>${p.grant ? 'Check again' : 'Try again'}</button>`;
  return html`<notice tone=${p.grant ? 'warn' : 'danger'} title=${p.title} text=${p.text}>${can.notice() ? again : nothing}</notice>`;
}

export const newBox = () => openSheet('create');

function nothingHere(list, whose) {
  const app = ctx.app;
  if (ui.query) return blank('search', `Nothing for “${ui.query}”`);
  if (whose === 'all' && !list.length) return blank('box', 'No sandbox yet', 'Copy the command that binds a tile', null, { icon: 'copy', copy: `bx bind apps/agent sandboxes+=${app.self}` });
  if (app.createForm({}).cant) return blank('box', 'No sandbox here');
  return blank('box', 'No sandbox yet', 'New sandbox', newBox);
}

// listScreen: the place's root; `places` is the row of chips an iPad has in
// place of the tabs.
export function listScreen(places = nothing) {
  const app = ctx.app;
  const all = rows();
  const whose = filter(all);
  const list = B.shown(all, { filter: whose, query: ui.query });
  const parts = B.sections(list);
  const chips = B.filters(all, app.operator);
  const loading = !app.mine && !app.mineErr;
  const make = !app.createForm({}).cant;
  const extra = whose === 'all' && !ui.query ? (app.ops && app.ops.orphans) || [] : [];
  return html`
    <screen title="Sandboxes" subtitle=${app.readOnly ? 'Read only' : nothing} style="list" large refreshable refreshing=${ui.refreshing} @refresh=${ctx.refresh}
        search=${all.length > 6 || ui.query ? ui.query : nothing} searchPlaceholder="Name, image, owner" @search=${(e) => { ui.query = e.value; ctx.paint(); }}>
      ${make ? html`<toolbar><button icon="plus" style="filled" shortcut="cmd+n" @tap=${newBox}>New sandbox</button></toolbar>` : nothing}
      ${places}
      ${chips.length && !loading && places === nothing ? html`<picker style=${can.chips() ? 'chips' : 'segmented'} value=${whose} options=${chips} @change=${(e) => { ui.filter = e.value; ctx.paint(); }}/>` : nothing}
      ${!loading && !list.length && !ui.err && !extra.length ? (B.problem(app) ? html`<section>${trouble()}</section>` : nothingHere(all, whose)) : html`<list style="plain">
        ${ui.err ? html`<notice tone="danger" text=${ui.err} @dismiss=${() => { ui.err = ''; ctx.paint(); }}/>` : nothing}
        ${trouble()}
        ${loading ? html`<section>${grey(5)}</section>`
          : parts.length === 1 && parts[0].id !== 'look' ? repeat(list, (r) => r.id, row(whose === 'all', false))
          : repeat(parts, (p) => p.id, (p) => html`<section title=${p.title} badge=${String(p.rows.length)}>${repeat(p.rows, (r) => r.id, row(whose === 'all', true))}</section>`)}
        ${orphans(extra)}
      </list>`}
    </screen>`;
}
