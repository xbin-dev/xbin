// native/main.js — the LLM gateway in the app. On top today's figures and a
// bar for each of the last days; then the providers, each with how it is;
// what failed; the model each job gets; the models. A provider's key and
// address are changed here too. The words are ../model.js's, the calls
// API.md's.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { selfApi as api, cachedApi, peekCached, jbody } from '/vendor/bx-kit.js';
import * as M from '../model.js';

let o = null, cfg = null, models = null, stats = null, err = '', refreshing = false;
let figure = '', query = '', stack = [];       // stack: {kind: 'models' | 'pick' | 'model' | 'backend' | 'callers', id}
let edit = null, adding = null;                // a provider being changed; the New provider sheet
const enc = encodeURIComponent;

const say = (text, icon = 'check', tone, undo) => { if (native.supports('toast')) native.toast({ text, icon, tone, undo }); };
async function load(all = true) {
  try { o = (await cachedApi('/overview')).data; err = ''; native.ready(); } catch (e) { err = String(e.message ?? e); }
  refreshing = false; paint();
  if (!all) return;
  await Promise.all([
    cachedApi('/config').then((r) => { cfg = r.data; }, () => {}),
    api('/stats').then((r) => { stats = r; }, () => {}),
    cachedApi('/v1/models').then((r) => { models = r.data; }, (e) => { models ||= { data: [], error: String(e.message ?? e) }; }),
  ]);
  paint();
}
async function act(fn, done, undo) {
  try { await fn(); native.haptic('success'); if (done) say(done, 'check', undefined, undo); return true; } catch (e) {
    native.haptic('error'); say(String(e.message ?? e), 'error', 'danger'); return false;
  } finally { load(); }
}

// ── where one is ────────────────────────────────────────────────────────────
const push = (kind, id = '') => { stack = [...stack, { kind, id }]; at(); };
const popTo = (k) => { stack = stack.slice(0, k); at(); };
function at() {
  const s = stack.at(-1);
  query = '';
  const b = s?.kind === 'backend' && (cfg?.backends || o?.backends || []).find((x) => x.name === s.id);
  edit = b ? { name: b.name, was: b.baseURL, baseURL: b.baseURL, token: '', busy: false } : null;
  try { native.saveState({ stack, figure }); } catch { /* no app */ }
  paint();
}
function linked() {
  const h = location.hash.slice(1), q = new URLSearchParams(h);
  if (h === 'models') stack = [{ kind: 'models', id: '' }];
  else if (q.get('b')) stack = [{ kind: 'backend', id: q.get('b') }];
  else return false;
  at();
  return true;
}

// ── what is done ────────────────────────────────────────────────────────────
async function prefer(use, model) {
  const was = cfg.preferred[use] || '';
  cfg = { ...cfg, preferred: { ...cfg.preferred, [use]: model } }; paint();
  await act(() => api('/config/preferred', jbody({ use, model }, 'PUT')), `${M.use(use)}: ${model ? M.shortModel(model) : 'none'}`, () => prefer(use, was));
}
async function useFor(m) {
  const uses = cfg?.useTypes || [];
  const u = await native.choose({ title: M.shortModel(m.id), options: uses.map((x) => ({ id: x, label: M.use(x), icon: cfg.preferred[x] === m.id ? 'check' : undefined })) });
  if (u) prefer(u, m.id);
}
const saveAliases = (aliases, done, undo) => { cfg = { ...cfg, aliases }; return act(() => api('/config', jbody({ aliases }, 'PUT')), done, undo); };
function dropAlias(id) {
  const was = { ...cfg.aliases }, next = { ...was }; delete next[id];
  models = { ...models, data: models.data.filter((m) => m.id !== id) };
  saveAliases(next, `Removed ${id}`, () => saveAliases(was, 'It is back'));
}
let aliasing = null;                            // {target, name}
async function addAlias() {
  const a = aliasing, name = a.name.trim();
  aliasing = null;
  await saveAliases({ ...cfg.aliases, [name]: a.target }, `${name} stands for ${M.shortModel(a.target)}`);
}
async function saveBackend() {
  const e = edit; e.busy = true; paint();
  const ok = await act(async () => {
    if (e.baseURL.trim() !== e.was) await api('/config/backend', jbody({ name: e.name, baseURL: e.baseURL.trim(), token: e.token.trim() }, 'PUT'));
    else await api(`/config/backend/${enc(e.name)}/token`, jbody({ token: e.token.trim() }, 'PUT'));
  }, 'Saved');
  e.busy = false;
  if (ok && edit === e) popTo(stack.length - 1); else paint();
}
async function add() {
  const a = adding; a.busy = true; paint();
  const ok = await act(() => api('/config/backend', jbody({ name: a.name.trim(), baseURL: a.baseURL.trim(), token: a.token.trim() }, 'PUT')), `Added ${a.name}`);
  a.busy = false;
  if (ok) adding = null;
  paint();
}
const removeBackend = (name) => act(async () => { await api(`/config/backend/${enc(name)}`, { method: 'DELETE' }); stack = []; at(); }, `Removed ${name}`);

// ── the first screen ────────────────────────────────────────────────────────
const backendRow = (b) => {
  const s = M.state(b, models && (models.errors || {})), many = b.active > 1;
  return html`
    <row icon=${s.icon} tone=${s.tone} title=${b.name} titleLines="1" subtitle=${b.active ? `${b.active} ${many ? 'calls' : 'call'} running` : b.host} subtitleLines="1"
         detail=${M.requests(b.reqs)} chips=${s.ok ? nothing : [{ text: s.word, tone: s.tone }]} live=${b.active ? 'work' : nothing} nav @tap=${() => push('backend', b.name)}/>`;
};
const problemRow = (p) => {
  const x = M.problem(p);
  return html`<row key=${x.id} icon=${x.icon} tone=${x.tone} title=${x.title} titleLines="1" subtitle=${x.where} subtitleLines="1" detailAt=${x.at} detailPlace="title"
    badge=${x.times || nothing} badgeTone=${x.tone}/>`;
};

function home() {
  if (!o) {
    return err ? html`<screen title="LLM Gateway" style="list" large>
        <empty icon="cloud" title="Not loaded" text=${err}><button role="primary" icon="refresh" @tap=${() => load()}>Try again</button></empty></screen>`
      : html`<screen title="LLM Gateway" style="scroll" large><stack gap="l"><grid columns="3">${[1, 2, 3].map(() => html`<skeleton kind="stat"/>`)}</grid><skeleton kind="chart"/>
          ${[1, 2, 3, 4].map(() => html`<skeleton kind="row"/>`)}</stack></screen>`;
  }
  const t = M.today(o), kinds = M.figures(o), kind = kinds.includes(figure) ? figure : kinds[0], g = M.series(o, kind);
  const running = o.backends.reduce((a, b) => a + b.active, 0), may = o.mayChange, who = M.callers(stats);
  const jobs = (cfg?.useTypes || []), all = (models?.data || []).filter((m) => !m.alias_of).length;
  const used = o.backends.some((b) => b.reqs), keyless = !o.backends.some((b) => b.hasToken);
  return html`
    <screen title="LLM Gateway" style="list" large refreshable refreshing=${refreshing} @refresh=${() => { refreshing = true; paint(); load(); }}>
      ${may ? html`<toolbar><button icon="plus" @tap=${() => { adding = { name: '', baseURL: '', token: '', busy: false }; paint(); }}>New provider</button></toolbar>` : nothing}
      ${err ? html`<notice tone="danger" title="Not up to date" text=${err}><button @tap=${() => load()}>Try again</button></notice>` : nothing}
      ${keyless ? html`<notice tone="warn" title="No provider has a key">${may ? html`<button icon="key" @tap=${() => push('backend', o.backends[0].name)}>Set the key</button>` : nothing}</notice>` : nothing}
      ${used ? html`<section title="Today">
        <grid columns="3" gap="m">
          ${kinds.includes('cost') ? html`<stat label="Cost" value=${M.money(t.cost)}/>` : html`<stat label="Running" value=${String(running)} valueTone=${running ? 'accent' : nothing}/>`}
          <stat label="Requests" value=${M.count(t.reqs)}/>
          <stat label="Tokens" value=${M.count(t.tokIn + t.tokOut)}/>
        </grid>
      </section>` : nothing}
      ${(o.days || []).length ? html`<section title="Last 14 days" badge=${g.sum}>
        ${kinds.length > 1 ? html`<picker style="segmented" value=${kind} options=${kinds.map((k) => ({ value: k, label: M.FIGURES[k].label }))} @change=${(e) => { figure = e.value; paint(); }}/>` : nothing}
        <chart kind="bar" x="category" height="m" series=${[{ name: M.FIGURES[kind].label, points: g.points }]}/>
      </section>` : nothing}
      <section title="Providers">${repeat(o.backends, (b) => b.name, backendRow)}</section>
      ${o.problems.length ? html`<section title="Failed calls">${o.problems.slice(0, 5).map(problemRow)}
        ${o.problems.length > 5 ? html`<row title="All of them" detail=${String(o.problems.length)} nav @tap=${() => push('problems')}/>` : nothing}</section>` : nothing}
      <section><row title="Models" detail=${models ? String(all) : '…'} nav @tap=${() => push('models')}/></section>
      ${jobs.length && all ? html`<section title="Used for">
        ${jobs.map((u) => html`<row key=${u} title=${M.use(u)} detail=${cfg.preferred[u] ? M.shortModel(cfg.preferred[u]) : 'None'} ?nav=${may} @tap=${may ? () => push('pick', u) : nothing}/>`)}
      </section>` : nothing}
      ${who.length ? html`<section title="Used by">${repeat(who.slice(0, 6), (r) => r.id, callerRow)}
        ${who.length > 6 ? html`<row title="All of them" detail=${String(who.length)} nav @tap=${() => push('callers')}/>` : nothing}</section>` : nothing}
      ${stats?.canManage ? html`<section title="Fair share"><stepper label="Calls at once for one person" value=${cfg?.partitionLimit || 0} min=${0} max=${64}
        @change=${(e) => { cfg = { ...cfg, partitionLimit: e.value }; paint(); act(() => api('/config', jbody({ partitionLimit: e.value }, 'PUT')), e.value ? `At most ${e.value} at once` : 'No limit'); }}/></section>` : nothing}
    </screen>`;
}
const callerRow = (r) => html`<row title=${r.tile} titleLines="1" subtitle=${`${r.who}, ${M.requests(r.reqs)}`} detail=${r.cost ? M.money(r.cost) : `${M.count(r.tokens)} tokens`} live=${r.active ? 'work' : nothing}/>`;

// ── models ──────────────────────────────────────────────────────────────────
function modelsScreen(pick) {
  const groups = models ? M.models(models.data, cfg, query) : [], cur = pick ? cfg?.preferred[pick] : '';
  const failed = Object.entries(models?.errors || {});
  const row = (m) => html`
    <row title=${m.name} titleLines="2" subtitle=${m.target || nothing} subtitleLines="1" ?selected=${!!pick && m.id === cur}
         chips=${!pick && m.uses.length ? m.uses.map((text) => ({ text, tone: 'accent' })) : nothing}
         @tap=${pick ? () => { prefer(pick, m.id); popTo(stack.length - 1); } : () => push('model', m.id)}>
      ${pick ? nothing : html`<actions edge="leading" full menu="press"><button icon="copy" tone="accent" copy=${m.id}>Copy name</button></actions>
        ${o?.mayChange ? html`<actions menu="press">
          ${m.target ? html`<button icon="trash" role="destructive" @tap=${() => dropAlias(m.id)}>Remove alias</button>` : html`<button icon="tag" @tap=${() => { aliasing = { target: m.id, name: '' }; paint(); }}>Alias</button>`}
          <button place="menu" icon="star" @tap=${() => useFor(m)}>Use for…</button></actions>` : nothing}`}
    </row>`;
  return html`
    <screen title=${pick ? M.use(pick) : 'Models'} style="list" search=${query} searchPlaceholder="Search models" @search=${(e) => { query = e.value; paint(); }}>
      ${!models ? html`<section>${[1, 2, 3, 4, 5, 6, 7].map(() => html`<skeleton kind="row"/>`)}</section>`
        : !groups.length ? html`<empty icon=${query ? 'search' : 'cpu'} title=${query ? 'Nothing found' : 'No models'}/>` : html`
      <list style="plain" density="compact">
        ${failed.map(([b, e]) => html`<notice key=${b} tone="danger" title=${b} text=${M.why(e)}/>`)}
        ${pick && cur ? html`<row icon="minus" title="None" @tap=${() => { prefer(pick, ''); popTo(stack.length - 1); }}/>` : nothing}
        ${repeat(groups, (g) => g.id, (g) => html`<section title=${g.title} badge=${String(g.rows.length)}>${repeat(g.rows, (m) => m.id, row)}</section>`)}
      </list>`}
    </screen>`;
}
function modelScreen(id) {
  const m = (models?.data || []).find((x) => x.id === id), g = M.models(models?.data, cfg).flatMap((x) => x.rows).find((x) => x.id === id);
  if (!m || !g) return html`<screen title=${M.shortModel(id)}><empty icon="cpu" title="No longer there"/></screen>`;
  const price = cfg?.pricing?.[String(g.target || id).split('/').slice(m.backend && String(id).startsWith(`${m.backend}/`) ? 1 : 0).join('/')];
  const ctx = m.context_window || m.context_length || m.max_model_len;
  return html`
    <screen title=${M.shortModel(id)} style="form">
      <section><code text=${id} wrap copy/></section>
      <section><kv rows=${[
        g.target ? { label: 'Stands for', value: g.target, mono: true, action: { copy: g.target } } : { label: 'Provider', value: m.backend || o?.backends[0]?.name || '' },
        m.owned_by && !g.target && { label: 'Made by', value: String(m.owned_by) },
        ctx && { label: 'Context', value: `${M.count(ctx)} tokens` },
        price && { label: 'Price for a million', value: `${M.money(price.in)} in, ${M.money(price.out)} out` },
      ].filter(Boolean)}/></section>
      ${o?.mayChange && cfg ? html`<section title="Used for">${cfg.useTypes.map((u) => html`<toggle key=${u} label=${M.use(u)} value=${cfg.preferred[u] === id} @change=${(e) => prefer(u, e.value ? id : '')}/>`)}</section>
      <section>${g.target ? html`<button role="destructive" icon="trash" @tap=${() => { dropAlias(id); popTo(stack.length - 1); }}>Remove alias</button>`
        : html`<button icon="tag" @tap=${() => { aliasing = { target: id, name: '' }; paint(); }}>Give it an alias</button>`}</section>` : nothing}
    </screen>`;
}

// ── a provider ──────────────────────────────────────────────────────────────
function backendScreen(name) {
  const b = o?.backends.find((x) => x.name === name);
  if (!b) return html`<screen title=${name}>${o ? html`<empty icon="server" title="Removed"/>` : html`<skeleton lines="6"/>`}</screen>`;
  const s = M.state(b, models && (models.errors || {})), may = o.mayChange, e = edit?.name === name ? edit : { baseURL: b.baseURL, was: b.baseURL, token: '' };
  const bad = M.backendProblem({ baseURL: e.baseURL }), dirty = e.token.trim() || e.baseURL.trim() !== e.was, mine = o.problems.filter((p) => p.backend === name);
  const set = (k) => (ev) => { if (!edit) at(); edit[k] = ev.value; paint(); };
  return html`
    <screen title=${name} style="form">
      ${may ? html`<toolbar><button role="primary" ?busy=${e.busy} ?disabled=${!dirty || !!bad.baseURL || !e.baseURL.trim()} @tap=${saveBackend}>Save</button></toolbar>` : nothing}
      <section>
        <row icon=${s.icon} tone=${s.tone} title=${s.word || 'Not asked yet'} subtitle=${b.active ? `${b.active} running` : nothing} detailAt=${b.last.ok || nothing}/>
        <grid columns="3" gap="m"><stat label="Requests" value=${M.count(b.reqs)}/><stat label="Tokens" value=${M.count(b.tokIn + b.tokOut)}/><stat label="Cost" value=${b.cost ? M.money(b.cost) : '$0'}/></grid>
      </section>
      ${mine.length ? html`<section title="Failed calls">${mine.slice(0, 5).map(problemRow)}</section>` : nothing}
      ${may ? html`<section title="Connection">
        <field label="Address" kind="url" value=${e.baseURL} error=${bad.baseURL || nothing} capitalize="none" correct=${false} @input=${set('baseURL')}/>
        <field label="Key" kind="secure" value=${e.token} placeholder=${b.hasToken ? 'Set' : 'None'} autofill="none" @input=${set('token')}/>
      </section>
      ${o.backends.length > 1 ? html`<section><button role="destructive" icon="trash" confirm=${{ title: `Remove ${name}?`, message: 'Its key is deleted too. Tiles that use its models stop working.', label: 'Remove', destructive: true }}
        @tap=${() => removeBackend(name)}>Remove provider</button></section>` : nothing}` : nothing}
    </screen>`;
}

const TPL = {
  models: () => modelsScreen(''), pick: (s) => modelsScreen(s.id), model: (s) => modelScreen(s.id), backend: (s) => backendScreen(s.id),
  problems: () => html`<screen title="Failed calls" style="list"><list style="plain">${(o?.problems || []).map(problemRow)}</list></screen>`,
  callers: () => html`<screen title="Used by" style="list"><list style="plain">${repeat(M.callers(stats), (r) => r.id, callerRow)}</list></screen>`,
};

// ── sheets ──────────────────────────────────────────────────────────────────
function addSheet() {
  const a = adding;
  if (!a) return html`<sheet open=${false} title="New provider"/>`;
  const bad = M.backendProblem(a, (o?.backends || []).map((b) => b.name)), set = (k) => (e) => { a[k] = e.value; paint(); };
  const ready = a.name.trim() && a.baseURL.trim() && !bad.name && !bad.baseURL;
  return html`
    <sheet open title="New provider" detents="fit" ?hold=${!!(a.name || a.token)} @dismiss=${() => { adding = null; paint(); }}
        @attempt=${async () => { if (await native.choose({ title: 'Discard this provider?', options: [{ id: 'yes', label: 'Discard', role: 'destructive' }] }) === 'yes') { adding = null; paint(); } }}>
      <toolbar><button role="primary" ?busy=${a.busy} ?disabled=${!ready} @tap=${add}>Add</button></toolbar>
      <section>
        <field label="Name" value=${a.name} placeholder="openai" focus="add" capitalize="none" correct=${false} submit="next" error=${bad.name || nothing} @input=${set('name')}/>
        <field label="Address" kind="url" value=${a.baseURL} placeholder="https://api.openai.com/v1" capitalize="none" correct=${false} error=${bad.baseURL || nothing} @input=${set('baseURL')}/>
        <field label="Key" kind="secure" value=${a.token} autofill="none" @input=${set('token')}/>
      </section>
    </sheet>`;
}
function aliasSheet() {
  const a = aliasing;
  if (!a) return html`<sheet open=${false} title="Alias"/>`;
  const name = a.name.trim(), taken = !!cfg?.aliases?.[name];
  return html`
    <sheet open title="Alias" detents="fit" @dismiss=${() => { aliasing = null; paint(); }}>
      <toolbar><button role="primary" ?disabled=${!name || taken} @tap=${addAlias}>Add</button></toolbar>
      <section>
        <field label="Name" value=${a.name} placeholder="best-model" focus="alias" capitalize="none" correct=${false} submit="done" error=${taken ? 'There is one with this name' : nothing}
          @input=${(e) => { a.name = e.value; paint(); }} @submit=${() => { if (name && !taken) addAlias(); }}/>
        <row title="Stands for" subtitle=${a.target} mono="subtitle"/>
      </section>
    </sheet>`;
}

function paint() {
  render(html`
    <nav @pop=${(e) => popTo(Math.max(0, (Number(e.depth) || 1) - 1))}>
      ${home()}
      ${repeat(stack, (s, i) => `${i}:${s.kind}:${s.id}`, (s) => TPL[s.kind]?.(s) ?? nothing)}
    </nav>
    ${addSheet()}
    ${aliasSheet()}`);
}

const was = native.state;
if (was) { stack = Array.isArray(was.stack) ? was.stack.filter((s) => TPL[s.kind]) : []; figure = was.figure || ''; }
if (!linked()) at();
window.addEventListener('hashchange', linked);
native.on('changed', () => load(false));
peekCached('/overview').then((k) => { if (k && !o) { o = k.data; paint(); } });
peekCached('/config').then((k) => { if (k && !cfg) { cfg = k.data; at(); } });
peekCached('/v1/models').then((k) => { if (k && !models) { models = k.data; paint(); } });
(async () => {                 // calls in flight begin without a word from the backend: read them while someone looks
  await load();
  setInterval(() => { if (document.visibilityState === 'visible') load(false); }, 5000);
})();
