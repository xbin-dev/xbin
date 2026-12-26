// native/sandboxes.js — coding sandboxes (D115) in the native view: the
// Sandbox picker in the composer's own row (native/head.js controlsTpl; an
// older app's bar; shown where the class — the open conversation's, or the
// next new chat's — has the sandbox toolset), the sandbox badge (a notice
// when the binding no longer resolves, and ⋯ → Sandbox:
// the working directory, switching among the attached ones, Detach,
// Manage… — a coding agent's conversation keeps its sandbox: its cwd
// read-only, no switch, no Detach), and the pushed Sandboxes screens: the
// list (each one's state, how full it is, where it is used), one of them
// (what it uses, a terminal, its ports, who may use it, what can be done to
// it), the create form, and sharing one with a terminal tile (the builtin
// sandbox-terminal, D121). What can be taken back happens at once with Undo;
// a stop asks where something runs in it, a delete always. What they say is
// model/sandboxes.js, what they do app.sbx (model/sandbox-store.js); the web
// draws the same from sandboxes.js. A terminal (a row's Terminal, the sandbox
// screen's Open terminal) is native/terminal.js's, through the tile's relay
// (app.sbx.tty = RELAY: the app's terminal dials only the tile's own routes).
import { html, repeat, nothing } from '/vendor/xb-native.js';
import * as S from '../model/sandboxes.js';
import { ctx, fail, guard, push, ui } from './ui.js';
import { act, again, asks, can, drop, failed, full, held, load, offerUndo, told, waiting } from './screen-kit.js';
import { openSandboxTerminal, shellsAt } from './terminal.js';
import { pickTpl } from './pick.js';

const NEW = '+new';
const MANAGE = '+manage';
const GROUP = { shared: 'shared', team: 'team' };

// openSandboxes pushes the Sandboxes screen (read afresh from the managers),
// with the create form over it when create is set.
export function openSandboxes({ create = false } = {}) {
  push({ kind: 'sandboxes' });
  if (create) push({ kind: 'sandboxNew', f: {}, bind: true });
}

// sandboxPickerTpl: the open conversation's sandbox from its next turn, or at
// home the next new chat's (model/sandboxes.js sandboxPicker). A picker
// cannot disable an option: one you may not use is marked, and picking it
// says why instead of binding it; a private one into a conversation other
// people are in is confirmed first (sandboxAskSheet).
export function sandboxPickerTpl(fold = false) {
  const app = ctx.app;
  const p = app.sbx.picker();
  if (!p.shown || p.disabled) return nothing;
  app.sbx.ensure();
  // short labels: the bar shows the current one beside the model's
  const rows = p.groups.flatMap((g) => g.rows.map((r) => {
    const aside = [r.state && r.state !== 'running' ? S.STATES[r.state] || r.state : '', GROUP[g.id] || ''].filter(Boolean).join(', ');
    return { ...r, label: r.name + (aside ? ` (${aside})` : '') };
  }));
  const options = [
    { value: '', label: p.none.label, icon: 'minus' },
    ...rows.map((r) => ({ value: r.value, label: r.disabled || r.why ? `${r.label} (unavailable)` : r.label,
      icon: r.disabled ? 'lock' : r.why ? 'warning' : 'box' })),
    ...p.actions.map((a) => ({ value: a.id === 'new' ? NEW : MANAGE, label: a.label, icon: a.id === 'new' ? 'plus' : 'list' })),
  ];
  const change = (e) => {
    const to = e.value;
    if (to === MANAGE) return openSandboxes();
    if (to === NEW) {
      const a = p.actions.find((x) => x.id === 'new');
      return a.disabled && a.why ? fail(a.why) : openSandboxes({ create: true });
    }
    const r = rows.find((x) => x.value === to);
    if (r && r.disabled) return fail(`${r.name}: ${r.why}`);
    const ask = app.sbx.confirmBind(to);
    if (ask) { ui.sbxAsk = { ref: to, name: r ? r.name : S.splitRef(to).id, text: ask }; return ctx.paint(); }
    return guard(() => app.sbx.choose(to))();
  };
  return pickTpl({ label: 'Sandbox', icon: 'box', fold, value: p.value, options, change });
}

// sandboxAskSheet: the picker's confirmation — a private sandbox into a
// conversation other people are in (model/sandboxes.js bindConfirm; the
// web's confirm()). Use it here binds it; dismissing it binds nothing.
export function sandboxAskSheet() {
  const a = ui.sbxAsk;
  if (!a) return nothing;
  const done = () => { ui.sbxAsk = null; ctx.paint(); };
  const use = guard(async () => { ui.sbxAsk = null; await ctx.app.sbx.choose(a.ref); });
  return html`<sheet open title=${`Use “${a.name}” here?`} detents="medium" @dismiss=${done}>
    <screen title=${`Use “${a.name}” here?`} style="form">
      <toolbar><button role="plain" @tap=${done}>Cancel</button><button role="primary" @tap=${use}>Use it here</button></toolbar>
      <section><notice tone="warn" text=${a.text}/></section>
    </screen>
  </sheet>`;
}

// brokenTpl: why the binding no longer resolves, said in the transcript.
export function brokenTpl(v) {
  const b = ctx.app.sbx.badge(v);
  if (!b || !b.broken) return nothing;
  return html`<notice tone="warn" title=${`Sandbox ${b.name}`} text=${`${b.broken}: ${b.advice}.`}/>`;
}

// sandboxMenuTpl: the run menu's way to the badge's screen.
export function sandboxMenuTpl(v) {
  const b = ctx.app.sbx.badge(v);
  if (!b) return nothing;
  ctx.app.sbx.ensure();
  return html`<button icon=${b.broken ? 'warning' : 'box'} @tap=${() => push({ kind: 'sandbox' })}>${`Sandbox ${b.name}${b.broken ? ' (broken)' : ''}`}</button>`;
}

// --- the screens ---------------------------------------------------------------------

const upper = (t) => (t ? t[0].toUpperCase() + t.slice(1).replace(/…$/, '') : '');
const TONE = { running: 'ok', error: 'danger' };
const rawOf = (ref) => ctx.app.sbx.list.sandboxes.find((x) => x.ref === ref) || null;
const visible = () => (globalThis.document?.visibilityState ?? 'visible') === 'visible';

// fresh(s): while the screen is open its sandboxes are read again: soon while one is on its way to a state, else now and then
function fresh(s, moving) {
  const every = moving ? 2500 : 30000;
  if (s.tick && s.every <= every) return;
  clearTimeout(s.tick);
  s.every = every;
  s.tick = setTimeout(() => {
    s.tick = null;
    if (!ui.stack.includes(s)) return;
    if (ui.stack[ui.stack.length - 1] !== s || !visible()) { ctx.paint(); return; }
    ctx.app.sbx.load(true).catch(() => {}).finally(() => ctx.paint());
  }, every);
}

const ACT_ICON = { use: 'check', start: 'play', stop: 'stop', thaw: 'sun', archive: 'archive', terminal: 'terminal', team: 'people', private: 'lock', shareTerm: 'link', delete: 'trash' };
const ACT_TONE = { start: 'ok', thaw: 'ok', stop: 'warn', use: 'accent', terminal: 'accent' };
const BACK = { team: 'private', private: 'team' };

// doIt(s, r, a): one of a sandbox's actions (model/sandboxes.js sandboxRows): done, said, and offered back where it can be
const doIt = (s, r, a) => act(s, async () => {
  const sbx = ctx.app.sbx, conv = ctx.app.session.current();
  if (a.id === 'shareTerm') { push({ kind: 'sandboxShare', ref: r.ref, f: {} }); return; }
  if (a.id === 'terminal') { openSandboxTerminal(r.ref, a.cwd); return; }
  const was = a.id === 'use' ? (conv ? S.bindingOf(conv) : sbx.pick) : null;
  s.busy = r.ref; ctx.paint();
  let said = '';
  try { said = await sbx.perform(r.ref, a.id, r.name); } finally { s.busy = ''; }
  const again_ = () => { s.loaded = false; };
  switch (a.id) {
    case 'use': return offerUndo(s, conv ? `${r.name} from the next turn on` : `${r.name} for your next chat`, () => sbx.choose(was ? was.ref : '', was ? was.cwd : ''), 'box');
    case 'team': case 'private': return offerUndo(s, a.id === 'team' ? 'Shared with the team' : 'Private again', () => sbx.perform(r.ref, BACK[a.id], r.name), a.id === 'team' ? 'people' : 'lock');
    case 'stop': return offerUndo(s, `Stopped ${r.name}`, async () => { await sbx.perform(r.ref, 'start', r.name); again_(); }, 'stop');
    case 'delete': told(`Deleted ${r.name}`, 'trash'); for (const x of [...ui.stack]) if (x.kind === 'sandboxOne' && x.ref === r.ref) drop(x); return undefined;
  }
  if (said && !can('toast')) s.msg = said;
  return undefined;
});
const confirmOf = (r, a) => (a.id === 'stop' ? S.stopConfirm(rawOf(r.ref)) || asks({ title: `Stop ${r.name}?`, label: 'Stop' })
  : a.confirm ? { title: a.confirm, label: a.label, destructive: !!a.danger } : nothing);
const actTpl = (s, r, a) => html`<button icon=${ACT_ICON[a.id]} role=${a.danger ? 'destructive' : nothing} tone=${ACT_TONE[a.id] || nothing} ?disabled=${!!s.busy}
  confirm=${confirmOf(r, a)} @tap=${doIt(s, r, a)}>${a.label}</button>`;

const meterTpl = (label, m) => (m ? html`<meter label=${label} value=${m.value} detail=${m.detail} tone=${m.tone || nothing}/>` : nothing);
const metersTpl = (x) => {
  const m = can('meter') ? S.metersOf(x) : {};
  if (!m.memory && !m.disk) return nothing;
  return m.memory && m.disk && can('grid') ? html`<grid columns=${2} gap="m">${meterTpl('Memory', m.memory)}${meterTpl('Disk', m.disk)}</grid>` : html`${meterTpl('Memory', m.memory)}${meterTpl('Disk', m.disk)}`;
};

// sandboxes: every sandbox you may see (model/sandboxes.js sandboxRows): its
// state and where it is used, what it is, how full it is; a swipe starts or
// stops it, the other deletes it, a tap opens it.
function listTpl(s) {
  const app = ctx.app;
  load(s, async () => { await app.sbx.load(true); });
  const L = app.sbx.list;
  // the rows keep the order they were first shown in while the screen is open
  const rows = app.sbx.rows(s.order);
  s.order = rows.map((r) => r.ref);
  fresh(s, rows.some((r) => r.busy));
  const cant = app.sbx.createWhy(), rich = can('row', 5), managers = L.managers.length > 1;
  const create = () => push({ kind: 'sandboxNew', f: {}, bind: true });
  const row = (r) => {
    const by = (id) => r.actions.find((a) => a.id === id), turn = by('start') || by('stop') || by('thaw'), del = by('delete');
    const state = s.busy === r.ref ? 'Working' : [upper(r.stateLabel), r.where].filter(Boolean).join(', ');
    const x = rawOf(r.ref), size = (rich && x && x.size && x.size.id) || r.size; // (its figures: on its own screen)
    const what = [r.stateDetail, r.image, size, r.egressLabel, managers && r.manager, !r.mine && `${r.owner}'s`, r.bound && !r.where ? `in ${r.bound} conversation${r.bound === 1 ? '' : 's'}` : ''].filter(Boolean).join(', ');
    return html`<row title=${r.name} icon="box" tone=${TONE[r.state] || 'muted'} live=${r.busy || s.busy === r.ref || S.inUse(x) ? 'work' : nothing} subtitle=${rich ? state : `${state}, ${what}`} text=${what || nothing} ?selected=${r.active && !rich}
      marks=${[r.visibility === 'team' && { icon: 'people', label: 'shared with the team' }, r.sharedWith.length && { icon: 'link', label: `shared with ${r.sharedWith.join(', ')}` }].filter(Boolean)}
      detailAt=${r.lastActive || nothing} detailPlace=${rich ? 'title' : nothing} nav @tap=${() => push({ kind: 'sandboxOne', ref: r.ref })}>
      ${turn && can('actions', 2) ? html`<actions edge="leading" full menu=${held()}>${actTpl(s, r, turn)}</actions>` : nothing}
      <actions menu=${held()}>
        ${turn && !can('actions', 2) ? actTpl(s, r, turn) : nothing}
        ${del ? actTpl(s, r, del) : nothing}
        ${by('terminal') ? actTpl(s, r, by('terminal')) : nothing}
        ${can('button', 6) && can('actions', 3) ? html`<divider/>${r.actions.filter((a) => ![turn, del, by('terminal')].includes(a)).map((a) => html`<button place="menu" icon=${ACT_ICON[a.id]} ?disabled=${!!s.busy} confirm=${confirmOf(r, a)} @tap=${doIt(s, r, a)}>${a.label}</button>`)}` : nothing}
      </actions>
      ${metersTpl(x)}
    </row>`;
  };
  return html`<screen title="Sandboxes" style="list" refreshable @refresh=${again(s)}>
    <toolbar><button icon="plus" ?disabled=${!!cant} @tap=${create}>New sandbox</button></toolbar>
    ${app.sbx.error ? html`<notice tone="danger" text=${app.sbx.error}>${can('notice', 2) ? html`<button @tap=${again(s)}>Try again</button>` : nothing}</notice>` : nothing}
    ${cant === S.VIEW_ONLY ? html`<notice tone="info" text=${S.sentence(cant)}/>` : nothing}
    ${repeat(L.managers.filter((m) => m.ok === false), (m) => m.provider, (m) => html`<notice tone="warn"
      title=${m.title || m.provider} text=${m.error || 'unavailable'}/>`)}
    ${L.loaded && !L.managers.length ? html`<notice tone="info" title="No sandbox manager is bound"
      text="Bind one to this agent's sandboxes slot."/>` : nothing}
    ${s.msg ? html`<notice tone="ok" text=${s.msg}/>` : nothing}
    ${failed(s)}
    ${!L.loaded && !app.sbx.error ? waiting(4) : rows.length ? html`<list style=${rich ? 'plain' : nothing}>${repeat(rows, (r) => r.ref, row)}</list>`
      : L.loaded ? html`<empty icon="box" title="No sandboxes yet">${!cant && can('empty', 2) ? html`<button icon="plus" @tap=${create}>New sandbox</button>` : nothing}</empty>` : nothing}
  </screen>`;
}

// boxTpl: one sandbox: what it is doing and how full it is, a terminal, its
// ports, what this conversation does with it (its working directory, the
// others it has attached, Detach), what it is and who may use it; Start or
// Stop in the bar, the rest behind the ⋯. The badge's screen (kind
// 'sandbox': the web's popover) is the open conversation's own.
function boxTpl(s) {
  const app = ctx.app, b = app.sbx.badge();
  app.sbx.ensure();
  const ref = s.kind === 'sandbox' ? b && b.ref : s.ref, here = !!b && b.ref === ref;
  if (!ref) return html`<screen title="Sandbox" style="form"><empty icon="box" title="No sandbox">${can('empty', 2) ? html`<button @tap=${() => push({ kind: 'sandboxes' })}>Sandboxes</button>` : nothing}</empty></screen>`;
  const r = app.sbx.rows([]).find((x) => x.ref === ref) || null, x = rawOf(ref), L = app.sbx.list;
  if (!r && !here) return html`<screen title="Sandbox" style="form">${L.loaded ? html`<empty icon="box" title="Not there any more"/>` : waiting(4)}</screen>`;
  fresh(s, !!(r && r.busy));
  if (here && s.cwdOf !== `${ref} ${b.cwd}`) { s.cwdOf = `${ref} ${b.cwd}`; s.cwd = b.cwd; }
  const name = r ? r.name : b.name, by = (id) => r && r.actions.find((a) => a.id === id), turn = by('start') || by('stop') || by('thaw');
  const rest = r ? r.actions.filter((a) => a !== turn && !['terminal', 'team', 'private', 'delete', 'use'].includes(a.id)) : [];
  const setCwd = act(s, async () => { await app.sbx.setCwd(s.cwd); s.cwd = S.bindingOf(app.session.current())?.cwd ?? s.cwd; });
  const detach = act(s, async () => {
    const was = b.attached.find((a) => a.ref === ref) || b;
    await app.sbx.detach(ref);
    if (s.kind === 'sandbox') drop(s);
    offerUndo(s, `Detached ${name}`, () => app.sbx.choose(was.ref, was.cwd), 'box');
  });
  const cwd = here ? b.cwd : (S.attachedOf(app.session.current()).find((a) => a.ref === ref) || {}).cwd || '';
  const tt = app.sbx.terminal(ref, cwd), m = S.metersOf(x);
  const facts = r ? [['Image', r.image], ['Size', r.size], ['Network', r.egressLabel], ['Owner', r.owner], ['Manager', r.manager], ['Conversations', r.bound ? String(r.bound) : ''], ['Processor', m.cpu]].filter(([, v]) => v).map(([label, value]) => ({ label, value: String(value) })) : [];
  const bare = facts.filter((f) => f.value.length <= 26), wordy = facts.filter((f) => f.value.length > 26);
  const team = by('team') || by('private');
  return html`<screen title=${name} subtitle=${here ? 'This conversation' : nothing} style="form" refreshable @refresh=${() => { app.sbx.load(true).finally(() => ctx.paint()); }}>
    ${r && (turn || rest.length || by('delete')) ? html`<toolbar>
      ${turn ? html`<button role=${turn.id === 'stop' ? nothing : 'primary'} ?busy=${s.busy === ref} confirm=${confirmOf(r, turn)} @tap=${doIt(s, r, turn)}>${turn.label}</button>` : nothing}
      ${rest.length || by('delete') ? html`<menu icon="ellipsis" label="More">${rest.map((a) => actTpl(s, r, a))}${by('delete') ? html`<divider/>${actTpl(s, r, by('delete'))}` : nothing}</menu>` : nothing}
    </toolbar>` : nothing}
    ${here && b.broken ? html`<section><notice tone="warn" text=${`${upper(b.broken)}. ${upper(b.advice)}.`}/></section>` : nothing}
    ${failed(s)}
    ${r ? html`<section>
      <row title=${upper(r.stateLabel)} icon="box" tone=${TONE[r.state] || 'muted'} live=${r.busy || S.inUse(x) ? 'work' : nothing} subtitle=${r.stateDetail || (x && x.execsRunning ? `${x.execsRunning} ${x.execsRunning === 1 ? 'command' : 'commands'} running` : nothing)} detailAt=${r.lastActive || nothing}/>
      ${can('meter') ? html`${meterTpl('Memory', m.memory)}${meterTpl('Disk', m.disk)}` : nothing}
    </section>` : nothing}
    ${tt.shown || (here && b.talk && app.sel != null) ? html`<section>
      ${tt.shown ? html`<row title="Terminal" icon="terminal" nav ?disabled=${!!tt.why} subtitle=${tt.why ? upper(tt.why) : nothing} detail=${!tt.why && shellsAt(ref, tt.cwd).length ? `${shellsAt(ref, tt.cwd).length} open` : nothing} @tap=${tt.why ? nothing : () => openSandboxTerminal(ref, cwd)}/>` : nothing}
      ${here && b.talk && app.sel != null ? html`<row title="Ports" icon="network" nav @tap=${() => push({ kind: 'ports', run: app.sel, ref, name })}/>` : nothing}
    </section>` : nothing}
    ${here ? html`<section title="In this conversation">
      ${b.fixed || !b.canChange ? html`<row title="Working directory" subtitle=${b.cwd || 'its own'} mono="subtitle" icon="folder"/>`
        : html`<field label="Works in" ?inline=${can('field', 2)} placeholder=${(x && x.workdir) || '/work'} value=${s.cwd} capitalize="none" correct=${false} submit="done"
            @input=${(e) => { const was = s.cwd !== b.cwd; s.cwd = e.value; if ((s.cwd !== b.cwd) !== was) ctx.paint(); }} @submit=${setCwd}/>
          ${s.cwd !== b.cwd ? html`<button role="primary" @tap=${setCwd}>Set</button>` : nothing}`}
      ${b.attached.length > 1 && !b.fixed ? repeat(b.attached.filter((a) => !a.on), (a) => a.ref, (a) => html`<row title=${a.name} subtitle=${a.broken || a.cwd || nothing} mono=${a.broken ? nothing : 'subtitle'} icon="box" tone=${a.broken ? 'warn' : nothing}
          @tap=${b.canChange ? act(s, async () => { await app.sbx.choose(a.ref, a.cwd); offerUndo(s, `${a.name} from the next turn on`, () => app.sbx.choose(b.ref, b.cwd), 'box'); }) : nothing} detail=${b.canChange ? 'Switch to it' : nothing}/>`) : nothing}
      ${b.fixed || !b.canChange ? nothing : html`<button role="destructive" @tap=${detach} confirm=${asks({ title: `Detach ${name}?`, label: 'Detach', destructive: true })}>Detach</button>`}
    </section>` : by('use') ? html`<section>${actTpl(s, r, by('use'))}</section>` : nothing}
    ${team ? html`<section><toggle label="The team may use it" value=${r.visibility === 'team'} ?disabled=${!!s.busy} @change=${doIt(s, r, team)}/>
      ${r.sharedWith.length ? html`<row title="Terminal tiles" subtitle=${r.sharedWith.join(', ')} mono="subtitle" icon="link" nav @tap=${() => push({ kind: 'sandboxShare', ref, f: {} })}/>` : nothing}</section>` : nothing}
    ${facts.length ? html`<section title="The machine">${can('kv') ? html`<kv rows=${bare}/>` : bare.map((f) => html`<row title=${f.label} detail=${f.value}/>`)}${wordy.map((f) => html`<row title=${f.label} subtitle=${f.value}/>`)}</section>` : nothing}
    ${s.kind === 'sandbox' ? html`<section><row title="All sandboxes" icon="list" nav @tap=${() => push({ kind: 'sandboxes' })}/></section>` : nothing}
  </screen>`;
}

// sandboxNew: the create form (model/sandboxes.js createForm) — for the open
// conversation's class, and bound there; at home the next new chat's.
function newTpl(s) {
  const app = ctx.app;
  app.sbx.ensure();
  const vm = app.sbx.form(s.f);
  const f = vm.f;
  const here = !!app.session.current();
  const set = (k) => (e) => { s.f = { ...vm.f, ...s.f, [k]: e.value }; ctx.paint(); };
  // a picker cannot disable an option: one the class does not allow says why
  const pick = (k, list) => (e) => {
    const o = list.find((x) => x.value === e.value);
    if (o && o.disabled) { s.err = o.why; ctx.paint(); return; }
    s.err = '';
    set(k)(e);
  };
  const opts = (list) => list.map((o) => ({ value: o.value, label: o.disabled ? `${o.label} (not in this class)` : o.label }));
  const create = async () => {
    const now = app.sbx.form(s.f);
    s.err = now.error;
    if (s.err) return ctx.paint();
    s.busy = true;
    ctx.paint();
    try {
      const bind = s.bind !== false;
      const made = await app.sbx.create(now.f, { bind });
      const msg = app.sbx.created(made, bind);
      drop(s);
      if (can('toast')) told(msg, 'box');
      else for (const x of ui.stack) if (x.kind === 'sandboxes') x.msg = msg;
    } catch (e) { s.err = e.message; }
    s.busy = false;
    ctx.paint();
  };
  return html`<screen title="New sandbox" subtitle=${here ? 'for this conversation' : 'for your next new chat'} style="form">
    <toolbar><button role="primary" ?busy=${!!s.busy} ?disabled=${!String(f.name).trim()} @tap=${create}>Create</button></toolbar>
    ${failed(s)}
    <section>
      ${vm.many ? html`<picker label="Manager" style="menu" value=${f.provider} options=${opts(vm.managers)} @change=${pick('provider', vm.managers)}/>` : nothing}
      <field label="Name" ?inline=${can('field', 2)} placeholder="api-dev" value=${f.name} focus="name" capitalize="none" correct=${false} submit="next" @input=${set('name')}/>
      <field label="Works in" ?inline=${can('field', 2)} placeholder="/work" value=${f.cwd} capitalize="none" correct=${false} @input=${set('cwd')}/>
    </section>
    <section title="The machine">
      ${vm.images.length ? html`<picker label="Image" style="menu" value=${f.image} options=${opts(vm.images)} @change=${pick('image', vm.images)}/>` : nothing}
      ${vm.sizes.length ? html`<picker label="Size" style="menu" value=${f.size} options=${opts(vm.sizes)} @change=${pick('size', vm.sizes)}/>` : nothing}
      <picker label="Network" style="menu" value=${f.egress} options=${opts(vm.egress)} @change=${pick('egress', vm.egress)}/>
    </section>
    <section title="Who may use it">
      <picker style="segmented" value=${f.visibility}
        options=${[{ value: 'private', label: 'Private' }, { value: 'team', label: 'The team' }]} @change=${set('visibility')}/>
      <toggle label=${here ? 'Use it in this conversation' : 'Start your next new chat in it'} value=${s.bind !== false}
        @change=${(e) => { s.bind = e.value; ctx.paint(); }}/>
    </section>
  </screen>`;
}

// sandboxShare: "Share with a terminal tile…" (model/sandboxes.js
// shareForm) — the tile's path, who it is for, the shares it has now (Stop
// sharing, confirmed); Share says so on the Sandboxes screen.
function shareTpl(s) {
  const app = ctx.app;
  const box = app.sbx.list.sandboxes.find((x) => x.ref === s.ref);
  const name = (box && box.name) || S.splitRef(s.ref).id;
  const vm = app.sbx.shareForm(s.ref, s.f);
  const share = async () => {
    s.busy = true; s.err = ''; ctx.paint();
    try {
      const msg = await app.sbx.shareTerminal(s.ref, s.f);
      drop(s);
      if (can('toast')) told(msg, 'link');
      else for (const x of ui.stack) if (x.kind === 'sandboxes') x.msg = msg;
    } catch (e) { s.err = e.message; }
    s.busy = false; ctx.paint();
  };
  const stop = (c) => async () => {
    s.err = ''; ctx.paint();
    try { await app.sbx.unshare(s.ref, c.consumer); } catch (e) { s.err = e.message; }
    ctx.paint();
  };
  return html`<screen title="Share with a terminal tile" subtitle=${`Sandbox ${name}`} style="form">
    <toolbar><button role="primary" ?busy=${!!s.busy} ?disabled=${!vm.ok} @tap=${share}>Share</button></toolbar>
    ${s.err || (vm.error && vm.tile) ? html`<section><notice tone="danger" text=${s.err || vm.error}/></section>` : nothing}
    <section>
      <field label="The terminal tile's path" capitalize="none" correct=${false} placeholder=${S.TERMINAL_TILE} value=${vm.tile} @input=${(e) => { s.f = { tile: e.value }; ctx.paint(); }}/>
      <row title="For" detail=${vm.usersLabel}/>
    </section>
    ${vm.current.length ? html`<section title="Shared with now">${repeat(vm.current, (c) => c.consumer, (c) => html`
      <row title=${c.consumer} mono="title" subtitle=${c.usersLabel} icon="terminal">
        <actions full=${full()} menu=${held()}><button role="destructive" icon="xmark"
          confirm=${{ title: `Stop sharing “${name}” with ${c.consumer}?`, message: 'Its terminals there can\'t be opened again.', label: 'Stop sharing', destructive: true }}
          @tap=${stop(c)}>Stop sharing</button></actions>
      </row>`)}</section>` : nothing}
  </screen>`;
}

export const sandboxScreens = { sandbox: boxTpl, sandboxOne: boxTpl, sandboxes: listTpl, sandboxNew: newTpl, sandboxShare: shareTpl };
