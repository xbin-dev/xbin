// native/ws-uses.js — what a workspace agent's session uses, in the app
// (D412): its scope, its model and its context, three controls in the
// composer's own row, each opening a sheet of its own — the web's row of
// controls and pop-overs (ws/head.js, ws/scope.js), over the same words
// (ws/head-words.js) and the same store. The tile agents at work stand
// first there, whatever the scroll (D313).
//
//   usesTpl(o)     the composer's `toolbar` (composer rev 3)
//   lineTpl()      an app from before it: the connection line over the
//                  conversation, or (before that) badges in the bar
//   scopeSheet()   the tiles: orgs unfolding, their states and the org's
//                  reason, ticks staged until Apply
//   modelSheet()   the models, and what a switch would change first; a
//                  change the conversation's data refuses
//   contextSheet() the bar to the budget, its figures, Summarise now
//
// Scope is focus, not permission: a blocked tile can't be ticked. Nothing
// here grants, pauses or resumes.
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ctx } from './ui.js';
import { has, compact, ico, tone } from './ws-chat.js';
import { barTpl } from './ws-panels.js';
import { modelName } from '/vendor/chat/model-name.js';
import { share, toneOf } from '/vendor/chat/gauge-model.js';
import { agentsSaid } from '../ws/words.js';
import { DOCS, TIPS, scopeFacts, reachFacts, scopeSaid, modelSaid, windowSaid, contextSaid } from '../ws/head-words.js';
import { STATES, tree, staged } from '../ws/scope-model.js';

let st = null;
export function bind(store) { st = store; }

const close = () => { st.S.pop = ''; ctx.paint(); };
const tip = (k) => ({ text: TIPS[k], doc: DOCS[k] });

/** inComposer(): the app's composer holds its own controls. */
export const inComposer = () => has('composer', 3);

const said = () => {
  const s = st.current();
  return { s, scope: scopeSaid(st.counts()), model: modelSaid(s && s.model, st.models(), st.isPrivate()), context: contextSaid(st.budget()) };
};

/** agentsTpl(): the session's tile agents, what waits first; nothing when none is active. */
export function agentsTpl() {
  const ag = st.activeAgents();
  if (!ag.needs && !ag.working) return nothing;
  return html`<button role=${ag.needs ? 'primary' : nothing} icon=${inComposer() ? 'box' : nothing} spoken=${`Tile agents: ${agentsSaid(ag)}`}
    @tap=${() => { st.S.pop = 'agents'; ctx.paint(); }}>${inComposer() ? (ag.needs ? agentsSaid({ needs: ag.needs }) : agentsSaid({ working: ag.working })) : agentsSaid(ag)}</button>`;
}

/** usesTpl(): the composer's own row. */
export function usesTpl() {
  if (!inComposer()) return nothing;
  const { s, scope, model, context } = said();
  if (!s) return nothing;
  const c = st.counts() || {}, all = scope.n + (c.notConnected || 0);
  return html`<toolbar>
    ${agentsTpl()}
    <button icon="plug" spoken=${scope.label} @tap=${() => st.openScope({})}>${all > scope.n ? `${scope.n} of ${all}` : String(scope.n)}</button>
    <button icon=${model.private ? 'lock' : 'cpu'} spoken=${model.label} @tap=${() => st.openScope({ models: true })}>${model.name}</button>
    ${context ? html`<button icon="chart" gauge=${gaugeOf(context)} @tap=${() => st.openContext()}>${`Context ${context.tip}${context.state ? `, window ${windowSaid(st.budget()).text}` : ''}`}</button>` : nothing}
  </toolbar>`;
}
// the ring: how much of the budget is used; the window not listed or not known yet is the warning's
const gaugeOf = (c) => ({ value: share(c.gauge), ...(c.state ? { tone: 'warn' } : {}) });

/** lineTpl(): the same three facts where the app's composer has no row: {line, badges}. */
export function lineTpl() {
  const { s, scope, model, context } = said();
  if (inComposer() || !s) return { line: nothing, badges: nothing };
  const not = (st.counts() || {}).notConnected || 0;
  const uses = [context ? context.tip : '', model.name].filter(Boolean).join(', ');
  if (!has('connection')) return { line: nothing, badges: html`<badge>${scope.title}</badge>` };
  return { badges: nothing, line: html`<connection connected=${compact() ? `${scope.n} connected` : scope.title} not=${not ? `${not} not` : nothing} model=${uses || nothing} ?private=${model.private}
    label=${[scope.label, model.label, context ? `Context: ${context.tip}` : ''].filter(Boolean).join('. ')} @tap=${() => st.openScope({})} @model=${() => st.openScope({ models: true })}/>` };
}

// ---- the scope -------------------------------------------------------------------------------------

// a tick box's three states as icons (D233's; an app from before them: a check, a minus, nothing)
const BOX = { on: ['check-square', 'check'], mixed: ['minus-square', 'minus'], off: ['square', ''], disabled: ['lock', 'lock'] };
const box = (state) => { const [now, before] = BOX[state] || BOX.off; return (has('card') || has('connection') ? now : before) || nothing; };
// what isn't connected and the tools that reach out, a fact a row (ws/head-words.js)
const FACT = { blocked: 'lock', hidden: 'eye-slash', noAccess: 'person', web: 'globe', mcp: 'network' };

export function scopeSheet() {
  const S = st.S, sc = S.scope;
  if (S.pop !== 'scope' || sc.view !== 'tree') return nothing;
  const s = st.current(), act = st.scope;
  const c = st.counts() || {};
  const rows = S.full ? tree(S.full, sc.ticks, sc.filter) : [];
  const stg = S.full ? staged(S.full, sc.ticks) : { any: false };
  const err = sc.err || (S.full ? '' : S.fullErr);
  const n = (x) => (compact() ? '' : ` ${x}`); // (a phone's three segments are narrow; the rows above count them)
  const filters = [{ value: 'all', label: `All${n((c.tiles || 0) + (c.notConnected || 0))}` }, { value: 'connected', label: `Connected${n(c.tiles || 0)}` }, { value: 'not', label: `Not connected${n(c.notConnected || 0)}` }];
  const facts = [...scopeFacts(c).map((f) => ({ key: f.key, title: f.text })), ...reachFacts(s && s.reach).map((f) => ({ key: f.key, title: f.name, detail: f.value }))];
  return html`<sheet open title="Scope" detents="large" @dismiss=${close}><screen title="Scope" style="list">
    ${barTpl(html`<button role="plain" @tap=${close}>Cancel</button>`, html`<button role="primary" ?disabled=${!stg.any || sc.busy} ?busy=${sc.busy} @tap=${() => act.apply()}>Apply</button>`)}
    <section title=${scopeSaid(c).title} tip=${tip('scope')}>
      ${facts.map((f) => html`<row icon=${FACT[f.key]} title=${f.title} detail=${f.detail || nothing} tone=${f.key === 'blocked' ? 'warn' : nothing}/>`)}
      ${S.full ? html`<picker label="Show" style="segmented" value=${sc.filter} options=${filters} @change=${(e) => act.filter(String(e.value))}/>
        <button role="plain" @tap=${() => act.selectAll()}>Select all allowed</button>` : nothing}
    </section>
    ${err ? html`<notice tone="danger" text=${err}/>` : nothing}
    ${S.full ? repeat(rows, (o) => o.id, orgTpl) : err ? nothing : html`<progress label="Loading…"/>`}
  </screen></sheet>`;
}

// an org: its own tick (all its allowed tiles, or none; a mixed box means some), its reason once, its tiles
function orgTpl(o) {
  const sc = st.S.scope, act = st.scope;
  const open = sc.expanded.has(o.id);
  const word = o.state && STATES[o.state] ? STATES[o.state] : null;
  const blocked = o.tiles.some((t) => t.state === 'blocked');
  // (the tiles in no org: xbind's own name for them says so)
  return html`<section title=${o.name} badge=${`${o.ticked} of ${o.of}`}
      collapsible collapsed=${!open} @toggle=${(e) => { if (!!e.collapsed === open) act.expand(o.id); }}>
    <row icon=${box(o.box)} title=${`All of ${o.name}`} subtitle=${o.box === 'mixed' ? 'partly selected' : nothing}
      detail=${word && word.word ? word.word : nothing} tone=${word ? tone(word.tone) : nothing}
      ?disabled=${o.box === 'disabled'} @tap=${() => act.tickOrg(o.id)}/>
    ${o.reason && blocked ? html`<notice tone="warn" text=${`${o.reason}${o.pinned && !/pinned/.test(o.reason) ? ' (pinned by a workspace admin)' : ''}.`}/>
      ${o.rule === 'models' ? html`<button role="plain" @tap=${() => act.models()}>See what a private model would connect…</button>` : nothing}` : nothing}
    ${repeat(o.tiles, (t) => t.tile, tileTpl)}
  </section>`;
}

// a tile: connected, hidden by you, blocked (its box locked: ticking would not connect it) or no access
function tileTpl(t) {
  const w = STATES[t.state] || { word: t.state, tone: '' };
  return html`<row icon=${box(t.tickable ? (t.ticked ? 'on' : 'off') : t.state === 'blocked' ? 'disabled' : 'off')} title=${t.name}
    subtitle=${t.via ? `Under ${t.by || 'this org'} by its share ${t.via}` : nothing} detail=${w.word} tone=${tone(w.tone)}
    ?disabled=${!t.tickable} @tap=${() => st.scope.tickTile(t.tile)}/>`;
}

// ---- the model -------------------------------------------------------------------------------------

export function modelSheet() {
  const S = st.S, sc = S.scope;
  if (S.pop !== 'scope' || sc.view === 'tree') return nothing;
  return html`<sheet open title="Model" detents="large" @dismiss=${close}>${sc.view === 'refused' && sc.refused ? refusedScreen(sc.refused) : modelsScreen()}</sheet>`;
}

// the models, and what a switch would change before anything changes
function modelsScreen() {
  const sc = st.S.scope, s = st.current(), act = st.scope;
  const model = s && s.model;
  const list = st.models(), ids = list.map((m) => m.id);
  const w = sc.what;
  const picked = sc.pick && sc.pick !== model;
  const row = (m) => {
    const win = windowSaid(m), on = (sc.pick || model) === m.id;
    return html`<row title=${m.name && m.name !== m.id ? m.name : modelName(m.id, ids)} subtitle=${[m.id === model ? 'current' : '', m.private ? 'private' : '', m.where || m.upstream].filter(Boolean).join(', ') || nothing}
      detail=${win ? win.text : nothing} icon=${m.private ? 'lock' : 'cpu'} tone=${win && win.state ? 'warn' : nothing} ?selected=${on} @tap=${() => act.pick(m.id)}/>`;
  };
  return html`<screen title="Model" style="list">
    ${barTpl(html`<button role="plain" @tap=${close}>Cancel</button>`,
      html`<button role="primary" ?disabled=${!w || !picked || sc.busy} ?busy=${sc.busy} @tap=${() => act.switchModel()}>${w && w.allowed ? w.button : 'Switch model'}</button>`)}
    <section title="Models" tip=${tip('model')}>
      ${repeat(list, (m) => m.id, row)}
      ${list.length ? nothing : html`<text tone="muted">No other model is open to you</text>`}
    </section>
    ${picked ? (w ? html`<section title=${`If you switch to ${modelName(w.model || sc.pick, ids)}${w.private ? ' (private)' : ''}`}>
        <row icon="plus" tone="ok" title=${w.connectsWords} subtitle=${w.connects.length ? w.connects.join(', ') : nothing}/>
        <row icon="xmark" tone=${w.disconnects.length ? 'warn' : nothing} title=${w.disconnectsWords}/>
        ${w.disconnects.map((d) => html`<row title=${d.name} subtitle=${d.reason || nothing}/>`)}
        ${w.summary ? html`<text style="headline">${w.summary}</text>` : nothing}
      </section>` : sc.err ? html`<notice tone="danger" text=${sc.err}/>` : html`<progress label="Asking xbin what would change…"/>`) : nothing}
  </screen>`;
}

// a change the conversation's data doesn't allow: a new session on that model is the way forward
function refusedScreen(r) {
  return html`<screen title=${r.title} style="scroll">
    <notice tone="warn" title=${r.title} text=${r.body}/>
    <text>${r.after}</text>
    ${st.S.scope.err ? html`<notice tone="danger" text=${st.S.scope.err}/>` : nothing}
    <button role="primary" @tap=${() => st.scope.newOn(r.model)}>${r.start}</button>
    <button @tap=${close}>${r.stay}</button>
  </screen>`;
}

// ---- the context ----------------------------------------------------------------------------------

/** contextSheet(can): the bar to the budget, its one mark the agent's own part; the figures; can: there is something to summarise. */
export function contextSheet(can) {
  const S = st.S;
  if (S.pop !== 'context') return nothing;
  const c = contextSaid(st.budget());
  if (!c) return nothing;
  const x = S.ctx || {}, g = c.gauge;
  const summarise = async () => { if (await st.summarise()) close(); };
  return html`<sheet open title="Context" detents=${['medium', 'large']} @dismiss=${close}><screen title="Context" style="list">
    <section title=${g.of ? 'Used' : 'In use'} tip=${tip('context')}>
      ${has('meter') ? html`<meter kind="bar" label="Context" detail=${c.tip} value=${g.of ? g.used : 0} max=${g.of || 1} tone=${METER[toneOf(g)] || nothing}
        marks=${g.of && g.marks.length ? g.marks : nothing}/>` : html`<row title="Context" detail=${c.tip}/>`}
      ${c.rows.map((r) => html`<row title=${r.name} detail=${r.value} icon=${r.state ? 'warning' : nothing} tone=${r.state ? 'warn' : nothing} subtitle=${r.state ? r.tip : nothing}/>`)}
    </section>
    ${x.err ? html`<notice tone="danger" text=${x.err}/>` : nothing}
    <section><button icon="archive" ?disabled=${!can || !!x.busy} ?busy=${x.busy === 'sending'} @tap=${summarise}>${x.busy === 'queued' ? 'After this turn' : x.busy ? 'Summarising…' : 'Summarise now'}</button></section>
  </screen></sheet>`;
}
// the kit's tones as the vocabulary's; the accent is the bar's own
const METER = { warn: 'warn', bad: 'danger' };
