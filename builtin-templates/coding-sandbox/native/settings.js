// native/settings.js — the operators' settings: how sandboxes are kept
// apart, the networks they may have, the sizes, the quotas, where people
// work, when an idle one stops, the mounts — and, a screen each, what is
// used against the quotas and the host itself. A choice applies at once and
// can be taken back; what has several fields is a sheet (native/sheets.js).
import { html, nothing, repeat } from '/vendor/xb-native.js';
import * as B from '../model/boxes.js';
import * as E from '../model/edit.js';
import * as F from '../model/format.js';
import * as O from '../model/ops.js';
import { ui, ctx, act, said, select, banner, grey } from './ui.js';
import { openSheet } from './sheets.js';
import { trouble } from './boxes.js';

// apply: one setting, at once; Undo puts the one before back.
async function apply(fields, words) {
  const cfg = ctx.app.ops.config;
  const was = Object.fromEntries(Object.keys(fields).map((k) => [k, cfg[k] ?? null]));
  if (await act('apply', () => ctx.app.saveConfig(fields))) said(words, 'check', () => ctx.app.saveConfig(was));
}

const MODES = { auto: 'Whichever works', vm: 'Virtual machines', namespace: 'Namespaces' };

export function settingsScreen(places = nothing) {
  const app = ctx.app;
  const body = app.ops ? settings(app) : app.opsErr ? nothing : html`<section>${grey(4)}</section>`;
  return html`<screen title="Settings" style="form" large refreshable refreshing=${ui.refreshing} @refresh=${ctx.refresh}>
    ${places}
    ${B.problem(app) ? html`<section>${trouble()}</section>` : nothing}
    ${banner()}
    ${body}
  </screen>`;
}

function settings(app) {
  const m = app.mode();
  const b = app.backend();
  const cfg = app.ops.config;
  const usage = app.usage();
  const full = usage.filter((u) => u.full).length;
  const other = m.options.some((o) => o.value === m.value) ? [] : [{ value: m.value, label: m.value }];
  return html`
    <section title="Isolation">
      <picker label="Sandboxes are" value=${m.value} options=${[...m.options.map((o) => ({ value: o.value, label: MODES[o.value] + (o.why ? ', not here' : '') })), ...other]} @change=${(e) => apply({ mode: e.value }, 'For new sandboxes')}/>
      ${m.blocked ? html`<notice tone="danger" title="No sandbox can be made now" text=${m.blocked}/>` : nothing}
    </section>
    ${b.classes.length ? html`<section title="Networks">${repeat(b.classes, (c) => c.slot, (c) => html`<row title=${c.slot === 'internet' ? 'Internet' : c.slot === 'open' ? 'Open network' : c.slot} icon=${c.slot === 'internet' ? 'globe' : 'network'}
      subtitle=${c.ref ? `Bound to ${c.ref}` : c.bind} mono=${c.ref ? nothing : 'subtitle'} detail=${c.offered ? 'Offered' : 'Not bound'} detailPlace="title" action=${c.ref ? nothing : { copy: c.bind }}/>`)}</section>` : nothing}
    <section title="Sizes" more="Add" @more=${() => openSheet('size', { fresh: true })}>
      ${repeat(cfg.sizes || [], (s) => s.id, (s) => html`<row title=${s.title || s.id} subtitle=${F.sizeText(s)} badge=${s.default ? 'Default' : nothing} badgeTone="muted" nav @tap=${() => openSheet('size', { id: s.id })}/>`)}
    </section>
    <section title="Quotas" more="Add" @more=${() => openSheet('quota', { fresh: true })}>
      ${repeat(app.quotas(), (r) => `${r.kind}:${r.key}`, (r) => html`<row title=${E.quotaTitle(r)} mono=${r.key ? 'title' : nothing} subtitle=${E.quotaWords(r.values)} icon=${r.kind === 'person' ? 'person' : 'box'} nav @tap=${() => openSheet('quota', { row: r })}/>`)}
      <row title="In use" icon="chart" badge=${full ? `${full} full` : nothing} badgeTone="warn" nav @tap=${() => select({ kind: 'usage' })}/>
    </section>
    <section title="New sandboxes">
      <row title="Where people work" subtitle=${`${cfg.layout.user} in ${cfg.layout.workdir}`} icon="folder" nav @tap=${() => openSheet('layout')}/>
      <picker label="An idle one stops after" value=${cfg.autoStopMin || 0} options=${E.idleOptions(cfg.autoStopMin || 0)} @change=${(e) => apply({ autoStopMin: Number(e.value) }, 'For new sandboxes')}/>
    </section>
    <section title="Mounts" more="Add" @more=${() => openSheet('mount')}>
      ${(cfg.mounts || []).length ? repeat(cfg.mounts, (x) => x.res + x.at, (x, i) => html`<row title=${x.at} subtitle=${`${x.res}${x.path ? `/${x.path}` : ''}`} mono="all" detail=${x.ro ? 'Read only' : nothing} icon="database">
          <actions full menu="press"><button icon="trash" role="destructive" @tap=${() => apply({ mounts: cfg.mounts.filter((_, j) => j !== i) }, 'Mount removed')}>Remove</button></actions></row>`)
        : html`<row title="None" tone="muted"/>`}
    </section>
    <section title="This manager">
      <row title="The host" subtitle=${[b.name, ...b.modes.map((x) => (x.mode === 'vm' ? `virtual machines${x.accel === 'emulate' ? ', emulated' : ''}` : `${x.mode}s`))].join(', ')} icon="server" tone=${b.errors.length ? 'danger' : nothing} nav @tap=${() => select({ kind: 'host' })}/>
    </section>`;
}

const meters = (list) => list.map((x) => html`<meter label=${x.label} value=${x.value} detail=${x.detail} tone=${x.tone}/>`);

// usageScreen: what each tile and each person has, against its quota.
export function usageScreen() {
  const rows = ctx.app.usage();
  const part = (kind, title, icon) => {
    const of = rows.filter((r) => r.kind === kind);
    return of.length ? html`<section title=${title}>${repeat(of, (r) => r.who, (r) => {
      const u = B.usageMeters(r);
      return html`<row title=${r.who} mono=${kind === 'consumer' ? 'title' : nothing} icon=${icon} subtitle=${u.words || nothing} badge=${r.full ? 'Full' : nothing} badgeTone="warn">${u.meters.length ? html`<stack gap="s">${meters(u.meters)}</stack>` : nothing}</row>`;
    })}</section>` : nothing;
  };
  return html`<screen title="In use" style="form" refreshable refreshing=${ui.refreshing} @refresh=${ctx.refresh}>${part('consumer', 'Tiles', 'box')}${part('person', 'People', 'person')}
    ${rows.length ? nothing : html`<empty icon="chart" title="Nothing in use"/>`}</screen>`;
}

const CAPS = { exec: 'commands', files: 'files', tar: 'whole trees', tty: 'terminals', stdio: 'pipes', snapshots: 'snapshots', clone: 'clones', ports: 'ports', llm: 'the workspace model' };
// hostScreen: what runs the sandboxes: its errors, what it offers and what not, its own limits.
export function hostScreen() {
  const b = ctx.app.backend();
  const l = b.limits || {}, u = b.used || {};
  const own = [['sandboxes', 'Sandboxes'], ['running', 'Running']].filter(([k]) => l[k]).map(([k, label]) => ({ label, value: Math.min(1, (u[k] || 0) / l[k]), detail: `${u[k] || 0} of ${l[k]}`, tone: (u[k] || 0) >= l[k] ? 'warn' : 'accent' }));
  return html`<screen title="The host" subtitle=${b.name} style="form" refreshable refreshing=${ui.refreshing} @refresh=${ctx.refresh}>
    ${b.errors.length || b.notes.length ? html`<section>${b.errors.map((e) => html`<notice tone="danger" text=${e}/>`)}${b.notes.map((n) => html`<notice tone="info" text=${n}/>`)}</section>` : nothing}
    ${own.length ? html`<section title="Its own limits"><stack gap="m">${meters(own)}</stack></section>` : nothing}
    <section title="It offers"><stack><kv rows=${[
      { label: 'Isolation', value: b.modes.map((x) => x.mode + (x.accel ? ` (${x.accel})` : '')).join(', ') || 'nothing now', tone: b.modes.length ? undefined : 'danger' },
      { label: 'Networks', value: b.egress.map((e) => F.EGRESS[e] || e).join(', ') },
      { label: 'Other backends', value: ((ctx.app.ops.backend || {}).registered || []).filter((x) => x !== b.name).join(', ') }].filter((x) => x.value)}/></stack>
      ${b.caps.length ? html`<row title="In a sandbox" chips=${b.caps.map((c) => ({ text: CAPS[c] || c }))}/>` : nothing}</section>
    ${b.unavailable.length ? html`<section title="Not here">${b.unavailable.map((x) => html`<row title=${O.MODES.some((m) => m.value === x.mode) ? MODES[x.mode] : x.mode} subtitle=${x.reason} icon="minus" tone="muted"/>`)}</section>` : nothing}
  </screen>`;
}
