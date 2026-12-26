// native/box.js — one sandbox: what it does now, its processor, memory and
// disk, what runs in it, its files, ports and snapshots, what it is made of
// and who may use it. What a person does with it stands at the foot, in
// reach of a thumb: Terminal (or Start), its files, Stop.
import { html, nothing, repeat } from '/vendor/xb-native.js';
import * as B from '../model/boxes.js';
import * as F from '../model/format.js';
import * as O from '../model/ops.js';
import { ui, ctx, act, said, push, banner, blank, grey } from './ui.js';
import { boxOf, start, stop, remove } from './boxes.js';
import { openTerminal } from './term.js';
import { openSheet } from './sheets.js';

export const openFiles = (r, path = r.workdir) => { push({ kind: 'files', id: r.id, path }); ctx.app.browse(r.id, path); };
ctx.openFiles = openFiles;

// figures: how full it is, and its last hour.
function figures(r, look) {
  const list = [['Processor', r.cpu], ['Memory', r.memory], ['Disk', r.disk]].filter(([, x]) => x);
  if (!list.length) return nothing;
  const hour = r.state === 'running' ? B.usageSeries(look && look.box) : null;
  return html`<section><stack gap="s">
    ${list.map(([label, x]) => html`<meter label=${label} value=${x.value} detail=${x.detail} tone=${x.tone}/>`)}
    ${hour ? html`<chart kind="line" x="time" y="percent" height="s" series=${hour}/><text style="caption" tone="muted">The last hour</text>` : nothing}
  </stack></section>`;
}

const running = (r, execs) => (execs.length ? html`<section title="Works in it now" badge=${String(execs.length)}>
  ${repeat(execs, (x) => x.id, (x) => html`<row title=${x.title} titleLines="1" subtitle=${x.detail || x.cwd} subtitleLines="1" mono="subtitle" icon=${x.icon} live=${x.live} detailAt=${x.started || nothing} detailPlace="title">
    ${r.readOnly ? nothing : html`<actions menu="press"><button icon="stop" role="destructive" confirm=${{ title: `End ${x.title}?`, message: x.detail || 'What it was doing is lost.', label: 'End', destructive: true }}
      @tap=${() => act('exec', () => ctx.app.endExec(r.id, x.id))}>End</button></actions>`}</row>`)}
</section>` : nothing);

const VIS = [{ value: 'private', label: 'Only you' }, { value: 'team', label: 'Everyone here' }];

function people(r) {
  const setShares = (shares, words, undo) => act('share', () => ctx.app.setShares(r.id, shares)).then((ok) => { if (ok) said(words, 'people', undo && (() => ctx.app.setShares(r.id, undo))); });
  const shares = repeat(r.shares, (x) => `${x.consumer}/${x.partitionId || ''}`, (x) => html`<row title=${F.consumerText(x.consumer, x.partitionId)} subtitle=${x.users === '*' ? 'Everyone it serves' : F.usersText(x.users)} icon="link">
    ${r.canShare ? html`<actions full menu="press"><button icon="xmark" role="destructive" @tap=${() => setShares(O.unshare(r.shares, x.consumer, x.partitionId), 'No longer shared', r.shares)}>Stop sharing</button></actions>` : nothing}</row>`);
  if (r.canShare) {
    return html`<section title="Who may use it">
      <picker label="On this page" value=${r.visibility} options=${VIS} @change=${(e) => act('vis', () => ctx.app.setVisibility(r.id, e.value))}/>
      ${shares}
      <button icon="plus" @tap=${() => openSheet('share', { id: r.id })}>Share with a tile</button>
    </section>`;
  }
  return html`<section title="Who may use it">
    <row title=${r.team ? 'Everyone its tile serves' : 'Its owner'} icon=${r.team ? 'people' : 'person'}/>
    ${r.members.length ? html`<row title=${r.members.join(', ')} subtitle="Members" icon="people"/>` : nothing}
    ${shares}
  </section>`;
}

const facts = (r) => html`<section title="Made of"><stack><kv rows=${[
  { label: 'Image', value: r.image }, { label: 'Size', value: r.sizeShort || r.size }, { label: 'Disk', value: r.diskMax }, { label: 'Network', value: r.egressText },
  { label: 'Isolation', value: r.isolation + (r.sudo ? ', with sudo' : '') }, { label: 'Directory', value: r.workdir, mono: true },
  { label: 'Owner', value: r.owner }, r.consumer && r.consumer !== ctx.app.self ? { label: 'Made by', value: r.consumer, mono: true } : null,
  { label: 'Id', value: r.id, mono: true, action: { copy: r.id } }].filter((x) => x && x.value && x.value !== '—')}/></stack></section>`;

const foot = (r) => {
  const busy = (k) => ui.busy === `${k}:${r.id}`;
  const files = html`<button icon="folder" ?disabled=${!r.canFiles} @tap=${() => openFiles(r)}>Files</button>`;
  if (r.canStop) {
    return html`<toolbar place="bottom">
      <button icon="stop" ?busy=${busy('stop')} confirm=${B.stopAsk(r)} @tap=${() => stop(r)}>Stop</button>${r.here ? files : nothing}
      ${r.here ? html`<button style="filled" ?busy=${busy('term')} ?disabled=${!r.canTerminal} @tap=${() => openTerminal(r)}>Terminal</button>` : nothing}</toolbar>`;
  }
  if (r.canStart) {
    return html`<toolbar place="bottom">${r.here ? files : nothing}
      ${r.canTerminal ? html`<button icon="terminal" ?busy=${busy('term')} @tap=${() => openTerminal(r)}>Terminal</button>` : nothing}
      <button style="filled" ?busy=${busy('start')} @tap=${() => start(r)}>Start</button></toolbar>`;
  }
  return r.canFiles ? html`<toolbar place="bottom">${files}</toolbar>` : nothing;
};

// boxScreen: a sandbox, yours or (an operator's) any.
export function boxScreen(s) {
  const app = ctx.app;
  const r = boxOf(s.id);
  if (!r) return html`<screen title="Sandbox" style="form">${app.loaded ? blank('box', 'It is gone') : html`<section>${grey(3)}</section>`}</screen>`;
  const look = app.look && app.look.id === r.id ? app.look : null;
  const execs = B.execRows(look && look.execs);
  return html`<screen title=${r.name} subtitle=${r.word} style="form" refreshable refreshing=${ui.refreshing} @refresh=${ctx.refresh} @appear=${() => { if (r.here) app.lookAt(r.id); }}>
    <toolbar><menu icon="ellipsis" label="More">
      <button icon="copy" copy=${r.id}>Copy its id</button>
      ${r.snapshots ? html`<button icon="camera" @tap=${() => openSheet('snapshot', { id: r.id })}>Take a snapshot</button>` : nothing}
      ${r.canDelete ? html`<divider/><button icon="trash" role="destructive" confirm=${B.deleteAsk(r)} @tap=${() => remove(r)}>Delete</button>` : nothing}
    </menu></toolbar>
    ${foot(r)}
    ${banner()}
    ${r.failed ? html`<section><notice tone="danger" title="It failed" text=${r.stateDetail || 'The host does not say why.'}>
        ${app.operator && /image/.test(r.stateDetail) ? html`<button @tap=${() => { ui.place = 'images'; ctx.paint(); }}>Its image</button>` : nothing}</notice></section>`
      : r.moving || !execs.length ? html`<section><row title=${r.line} icon=${r.state === 'running' ? 'check-circle' : r.moving ? 'waiting' : 'power'} tone=${r.state === 'running' ? 'ok' : 'muted'} live=${r.live || nothing}
          subtitle=${r.at ? nothing : 'Never used'} detailAt=${r.at || nothing}/></section>` : nothing}
    ${r.restartNeeded && r.canStop ? html`<section><notice tone="warn" title="A restart changes it" text=${r.stateDetail || r.egressText}/></section>` : nothing}
    ${running(r, execs)}
    ${figures(r, look)}
    ${r.here || r.snapshots || (r.op && r.state === 'running') ? html`<section>
      ${r.here ? html`<row title="Files" icon="folder" nav ?disabled=${!r.canFiles} subtitle=${r.canFiles ? r.workdir : r.filesWhy} mono=${r.canFiles ? 'subtitle' : nothing} @tap=${() => openFiles(r)}/>` : nothing}
      ${r.readOnly || r.state !== 'running' ? nothing : html`<row title="Ports" icon="globe" nav @tap=${() => { push({ kind: 'ports', id: r.id }); app.portsOf(r.id); }}/>`}
      ${r.snapshots ? html`<row title="Snapshots" icon="camera" nav @tap=${() => { push({ kind: 'snaps', id: r.id }); app.opSnapshots(r.id); }}/>` : nothing}
    </section>` : nothing}
    ${facts(r)}
    ${people(r)}
  </screen>`;
}

// snapsScreen: a sandbox's snapshots (an operator's): take one, go back to one, delete one.
export function snapsScreen(s) {
  const app = ctx.app;
  const r = boxOf(s.id);
  const name = r ? r.name : 'It';
  const sn = app.snaps && app.snaps.id === s.id ? app.snaps : null;
  const take = () => openSheet('snapshot', { id: s.id });
  return html`<screen title="Snapshots" subtitle=${name} style="list" refreshable @refresh=${() => app.opSnapshots(s.id)}>
    <toolbar><button icon="plus" style="filled" @tap=${take}>Take a snapshot</button></toolbar>
    <list style="plain">
      ${ui.err ? html`<notice tone="danger" text=${ui.err} @dismiss=${() => { ui.err = ''; ctx.paint(); }}/>` : nothing}
      ${sn && sn.err ? html`<notice tone="danger" text=${sn.err}/>` : !sn || !sn.list ? html`<section>${grey(3)}</section>`
        : !sn.list.length ? blank('camera', 'No snapshot yet', 'Take one', take)
        : repeat([...sn.list].reverse(), (x) => x.id, (x) => html`<row title=${x.name || x.id} titleLines="2" subtitle=${x.bytes ? F.bytes(x.bytes) : x.id} mono=${x.bytes ? nothing : 'subtitle'} detailAt=${x.created} detailPlace="title" icon="camera">
          <actions edge="leading" menu="press"><button icon="history" tone="warn" confirm=${{ title: `Take ${name} back?`, message: `To “${x.name || x.id}”. What changed since is lost, and what runs in it ends.`, label: 'Go back to it', destructive: true }}
            @tap=${async () => { if (await act('restore', () => app.opRestore(s.id, x.id))) said(`${name} is as it was`, 'history'); }}>Go back to it</button></actions>
          <actions menu="press"><button icon="trash" role="destructive" confirm=${{ title: 'Delete the snapshot?', message: x.name || x.id, label: 'Delete', destructive: true }}
            @tap=${async () => { if (await act('snapdel', () => app.opSnapDelete(s.id, x.id))) said('Snapshot deleted', 'trash'); }}>Delete</button></actions>
        </row>`)}
    </list>
  </screen>`;
}

// portsScreen: whether a page served in the sandbox can be reached, and a
// look at one port of it.
const COMMON = [3000, 5173, 8000, 8080];
export function portsScreen(s) {
  const app = ctx.app;
  const p = app.ports && app.ports.id === s.id ? app.ports : null;
  const probe = p && p.probe;
  const look = (port) => { s.port = String(port); ctx.paint(); app.probePort(s.id, port, s.path || '/'); };
  const off = p && p.info && !p.info.offered;
  return html`<screen title="Ports" subtitle=${(boxOf(s.id) || {}).name ?? nothing} style="form">
    ${p && p.err ? html`<section><notice tone="danger" text=${p.err}/></section>` : nothing}
    ${!p || (!p.info && !p.err) ? html`<section>${grey(2)}</section>` : nothing}
    ${off ? html`<section><notice tone="warn" title=${p.info.restartNeeded ? 'Restart it to reach its ports' : 'Its ports can\'t be reached'} text=${p.info.why || ''}/></section>` : nothing}
    ${p && p.info && !off ? html`<section>
        <stack axis="h" gap="s" wrap>${COMMON.map((n) => html`<button size="s" style=${s.port === String(n) ? 'filled' : 'bordered'} @tap=${() => look(n)}>${String(n)}</button>`)}</stack>
        <field label="Port" kind="number" inline value=${s.port || ''} submit="go" @input=${(e) => { s.port = e.value; ctx.paint(); }} @submit=${() => look(s.port)}/>
        <field label="Path" inline value=${s.path || '/'} capitalize="none" correct=${false} submit="go" @input=${(e) => { s.path = e.value; ctx.paint(); }} @submit=${() => look(s.port)}/>
        <button role="primary" ?disabled=${!(Number(s.port) > 0)} ?busy=${!!(probe && probe.busy)} @tap=${() => look(s.port)}>Look</button>
      </section>
      ${probe && !probe.busy ? html`<section title=${`Port ${s.port}`}>
        <row title=${probe.ok ? 'It answers' : probe.refusal === 'not-listening' ? 'Nothing listens there' : probe.refusal === 'state' ? 'It isn\'t running' : 'No answer'} icon=${probe.ok ? 'check-circle' : 'error'} tone=${probe.ok ? 'ok' : 'danger'}
          subtitle=${probe.ok ? [probe.status, (probe.contentType || '').split(';')[0]].filter(Boolean).join(', ') : probe.error || ''} detail=${probe.ms != null ? `${probe.ms} ms` : nothing}/></section>` : nothing}` : nothing}
  </screen>`;
}
