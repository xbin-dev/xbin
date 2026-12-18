/**
 * trace/app-head.js — the frame's parts of `<bx-trace>` as lit templates
 * of the app: the top bar (what the trajectory is, its totals, the truth
 * chip, search), the run and session tree with the turns, the status line,
 * the loading and error layouts, the keys, the context menu.
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { tok, usd, dur, pct, truthOf, stepWords, refParts, CACHE_WORDS, kindWords } from './words.js';
import { ledgerOf } from './model/cache.js';

const fact = (k, v, small, title, cls = '') => html`<div class="fact ${cls}" title=${title || nothing}><span class="k">${k}</span><span class="v">${v}${small ? html`<small>${small}</small>` : nothing}</span></div>`;

const STATUS_WORDS = { running: 'running', idle: 'idle', done: 'done', error: 'ended in an error', stopped: 'stopped' };
const KIND_WORDS = { run: 'run', session: 'live session', history: 'ended session' };
const SOURCE_WORDS = { engine: 'our engine, captured', connector: 'through the LLM connector', acp: 'event log only' };

export function topBar(app) {
  const d = app.dbg, h = d.head;
  const t = h.totals;
  // the event log alone (the source's word, or the host's: DbgCtx.truth): what xbind saw over ACP
  const tr = truthOf(h.truth === 'unknown' && (h.source === 'acp' || app.host?.truth === 'acp') ? 'acp' : h.truth, h.notes);
  const cachedShare = t.cached !== null && t.in > 0 ? t.cached / t.in : -1;
  // the prompt cache over the trajectory (model/cache.js): new input exact, missed and sent again after a break estimated
  const fresh = t.cached !== null ? Math.max(0, t.in - t.cached) : null;
  const ct = d.calls.count && t.cached !== null ? ledgerOf(d)?.totals() : null;
  // the part that broke the cache most often, named when it did so more than once (a coordination section rewritten on every call)
  const worst = ct ? Object.entries(ct.breaksBy || {}).sort((a, b) => b[1].lost - a[1].lost)[0] : null;
  const by = worst && worst[1].count > 1 ? ` (${kindWords(worst[0])} ×${worst[1].count})` : '';
  const lost = ct ? [ct.misses ? `${tok(ct.missed)} missed` : '', ct.breaks ? `${tok(ct.lost)} after ${ct.breaks === 1 ? 'a break' : `${ct.breaks} breaks`}${by}` : ''].filter(Boolean).join(', ') || (ct.unread ? 'reading the drops' : 'no miss') : '';
  const wall = (h.t1 ?? (h.t0 + (d.calls.count ? d.calls.num('at', d.calls.count) + d.calls.num('ms', d.calls.count) : 0))) - h.t0;
  let timer = 0;
  const onInput = (e) => { clearTimeout(timer); const v = e.target.value; timer = setTimeout(() => d.find(v), 300); };
  const s = d.search;
  return html`<header class="top">
    <div class="ttl">
      <b title=${h.title || h.id}>${h.title || h.id}</b>
      <span class="who"><span>${h.agent?.name || h.agent?.provider || 'agent'}</span><span>${h.models?.join(', ') || h.agent?.model || ''}</span>
        <span>${KIND_WORDS[h.kind] || h.kind}</span><span>${STATUS_WORDS[h.status] || h.status}</span></span>
    </div>
    <button class="chip ${tr.tone}" data-truth title=${tr.long} @click=${(e) => truthPop(app, e, tr, h)}>${tr.label}</button>
    <div class="facts">
      ${fact('Calls', t.calls.toLocaleString('en-US'), t.attempts > t.calls ? `${t.attempts - t.calls} resent` : '', 'model calls; resent: attempts beyond one a call')}
      ${fact('Tokens in', tok(t.in), cachedShare >= 0 ? `${pct(cachedShare)} cached` : 'cache not known', 'prompt tokens, the provider\'s count; cached: read from its cache')}
      ${fresh !== null ? html`<div class="fact" data-cache title=${`${CACHE_WORDS.fresh}. ${CACHE_WORDS.missed} (a miss: ${CACHE_WORDS.miss.replace(/^cache miss: /, '')}); after a break: sent again because the prompt changed at a part. Missed and after a break are estimated from the requests' parts.`}>
        <span class="k">New input</span><span class="v">${tok(fresh)}${lost ? html`<small class=${ct?.misses || ct?.breaks ? 'warn' : ''}>${lost}</small>` : nothing}</span></div>` : nothing}
      ${fact('Out', tok(t.out), t.reasoning ? `${tok(t.reasoning)} reasoning` : '', 'completion tokens, reasoning included')}
      ${fact('Cost', usd(t.cost), '', t.cost === null ? 'not known' : 'US dollars: the provider\'s word, else the workspace\'s price table')}
      ${fact('Wall time', dur(wall), '', 'from its start to its end (or the last call)', 'x')}
      ${fact('Model time', dur(t.ms), '', 'time spent in model calls', 'x')}
      ${fact('Tools', t.tools.toLocaleString('en-US'), '', 'tool calls', 'x')}
      ${fact('Compactions', String(t.compactions), '', 'compactions of the context', 'x')}
      ${h.window ? fact('Window', tok(h.window.tokens), h.window.from === 'listed' ? '' : h.window.from, 'the model\'s context window, and where that is from', 'x') : nothing}
      ${fact('Source', SOURCE_WORDS[h.source] || h.source, '', 'what serves this trajectory', 'x')}
    </div>
    <label class="find" title="Search the text of every part of every request (/)">
      <bx-icon name="search"></bx-icon>
      <input type="search" placeholder="Search the requests" aria-label="Search the requests" .value=${s.q}
        @input=${onInput} @keydown=${(e) => { if (e.key === 'Enter') { clearTimeout(timer); d.find(e.target.value); } if (e.key === 'Escape' && e.target.value) { e.target.value = ''; d.find(''); e.stopPropagation(); } }}>
      <span class="n ${s.busy ? 'bx-working' : ''}">${s.busy ? 'searching' : s.error ? 'refused' : s.q ? `${s.total}${s.cut ? '+' : ''} hits` : ''}</span>
    </label>
    <button class="ib" title="Runs and sessions" aria-label="Show or hide the runs and sessions" aria-pressed=${app._prefs.treeOff ? 'false' : 'true'} @click=${() => app.toggleTree()}><bx-icon name="list"></bx-icon></button>
    <button class="ib" title="Keys (?)" aria-label="Keys" @click=${() => { app._keys = !app._keys; app._tick++; }}><bx-icon name="question"></bx-icon></button>
    <button class="ib close" title="Close" aria-label="Close the debugger" @click=${() => app.host.close()}><bx-icon name="xmark"></bx-icon></button>
  </header>`;
}

function truthPop(app, e, tr, h) {
  const r = e.currentTarget.getBoundingClientRect();
  app.pop({ x: r.left, y: r.bottom + 4, body: html`<h4>${tr.label}</h4>
    <p>${tr.long}. Each request says its own truth in the Request view.</p>
    ${tr.notes.length ? html`<p>What this trajectory cannot show:</p><ul>${tr.notes.map((n) => html`<li><code>${n.code}</code> ${n.text}</li>`)}</ul>` : nothing}
    <p>Served by ${SOURCE_WORDS[h.source] || h.source}; protocol ${h.v}.</p>` });
}

export function treeView(app) {
  const d = app.dbg, h = d.head;
  const sel = d.sel || '';
  const runs = h.runs || [];
  const turns = d.calls.count ? d.steps.turns(d.calls, runs[0]?.id) : [];
  const users = turns.map((t) => t.user?.part).filter(Boolean);
  if (users.length) d.parts.ensure(users.slice(0, 400)).then(() => { if (!app._turnPaint) { app._turnPaint = true; requestAnimationFrame(() => { app._turnPaint = false; app._tick++; }); } });
  const curTurn = turns.findIndex((t) => t.from <= d.cur && d.cur <= t.to);
  return html`
    ${runs.length ? html`<h3>Runs</h3>${runs.map((r) => html`<button class="row ${sel === `run:${r.id}` ? 'on' : ''}" style="padding-left:${10 + r.depth * 14}px"
        title=${`${r.title}${r.outcome ? `: ${r.outcome}` : ''}`} @click=${() => d.select(`run:${r.id}`)} @contextmenu=${(e) => app.openMenu(`run:${r.id}`, e)}>
      <span class="dot ${r.status}"></span><span class="t">${r.title || r.id}<span class="sub">${r.class}${r.link ? ` ${r.link.label || r.link.mode}` : ''}${r.outcome ? `: ${r.outcome}` : ''}</span></span>
      <span class="m">${r.calls}</span></button>`)}` : nothing}
    ${h.sessions?.length ? html`<h3>Sessions</h3>${h.sessions.map((s) => html`<button class="row ${sel === `session:${s.id}` ? 'on' : ''}" title=${s.title}
        @click=${() => d.select(`session:${s.id}`)} @dblclick=${() => app.host.openInHost?.(`session:${s.id}`)} @contextmenu=${(e) => app.openMenu(`session:${s.id}`, e)}>
      <span class="dot ${s.status}"></span><span class="t">${s.title || s.id}<span class="sub">${s.provider}${s.llm === 'own' ? ', its own sign-in' : s.llm === 'connector' ? ', through the connector' : ''}</span></span></button>`)}` : nothing}
    ${turns.length ? html`<h3>Turns <span class="m">${turns.length}</span></h3>
      ${turns.map((t, i) => {
        const text = t.user?.part ? d.parts.text(t.user.part).split('\n')[0].slice(0, 120) : '';
        return html`<button class="row ${i === curTurn ? 'on' : ''}" data-turn=${i + 1} title=${text || `calls ${t.from}–${t.to}`} @click=${() => d.select(`call:${t.from}`)}>
          <span class="t">${text || html`<span class="m">turn ${i + 1}</span>`}<span class="sub">turn ${i + 1}, calls ${t.from}–${t.to}${t.end ? `, ${t.end.stopReason}` : ''}</span></span></button>`;
      })}` : nothing}
    ${!runs.length && !h.sessions?.length && !turns.length ? html`<h3>Timeline</h3><div class="row"><span class="m">${d.steps.list.length} steps</span></div>` : nothing}`;
}

export function statusLine(app) {
  const d = app.dbg;
  const sel = d.sel;
  let what = '';
  if (sel) {
    const [k, id] = refParts(sel);
    if (k === 'call') {
      const n = Number(id), c = d.calls;
      what = `Call ${n}: ${c.str('purpose', n)} on ${c.str('model', n)}, ${tok(c.num('in', n))} in, ${tok(c.num('out', n))} out, ${dur(c.num('ms', n))}`;
    } else if (k === 'step') what = stepWords(d.steps.bySeq.get(Number(id)));
    else if (k === 'tool') what = `Tool call ${id}: ${stepWords(d.steps.tools.get(id))}`;
    else if (k === 'cmp') what = stepWords(d.steps.compactions.find((c) => c.id === id));
    else if (k === 'finding') what = d.findings.find((f) => f.id === id)?.title || sel;
    else what = sel;
  }
  const more = d.note || (d.steps.total > d.steps.list.length ? `reading the timeline: ${d.steps.list.length} of ${d.steps.total} steps` : '');
  return html`<footer class="status" role="status" aria-live="polite">
    <span class="sel">${what}</span><span class="sp"></span>
    ${more ? html`<span class="bx-working">${more}</span>` : nothing}
    ${d.stepsError ? html`<span>The timeline stopped: ${d.stepsError}</span>` : nothing}
    <span><kbd>←</kbd> <kbd>→</kbd> calls</span><span><kbd>[</kbd> <kbd>]</kbd> compactions</span><span><kbd>n</kbd> findings</span><span><kbd>?</kbd> keys</span>
  </footer>`;
}

const ERRORS = {
  old: ['This agent predates the debugger', 'Its backend has no trace routes. Update its template (the template update brings them), then open Diagnose context again.'],
  not_found: ['This trajectory is not there', 'It may have been deleted, or the link is for another workspace.'],
  forbidden: ['You may not read this trajectory', 'Who may read a trajectory is decided by its conversation\'s own rules: ask its owner to share it with you.'],
  gone: ['This trajectory was deleted', 'Its requests are no longer kept.'],
  unsupported: ['This trajectory cannot be read here', 'Its source does not serve this read.'],
  unreachable: ['The trajectory could not be reached', 'Check the connection, then try again.'],
  too_large: ['The answer was too large', 'The source refused to send it in one answer.'],
  bad_request: ['The source refused the request', 'This kit and the source disagree on the protocol: update xbind or the agent\'s template.'],
  unavailable: ['The workspace\'s vault is sealed', 'This trajectory\'s requests are kept sealed in the vault: ask again once the vault is unsealed.'],
};

export function errorView(app, err) {
  const [title, todo] = ERRORS[err?.code] || ['The debugger could not read this trajectory', ''];
  return html`<div class="err" role="alert"><div class="box">
    <h2>${title}</h2>
    ${todo ? html`<p>${todo}</p>` : nothing}
    <p><code>${err?.what || 'read'}</code> answered${err?.status ? ` ${err.status}` : ''}: ${err?.text}</p>
    <div style="display:flex;gap:8px"><button class="btn primary" @click=${() => app.retry()}>Try again</button><button class="btn" @click=${() => app.host.close()}>Close</button></div>
  </div></div>`;
}

export function loadingView(note, top) {
  const bar = (w, h = 12) => html`<i style="width:${w};height:${h}px"></i>`;
  return html`<div class="app skel" aria-busy="true">
    ${top || html`<header class="top">${bar('220px', 16)}${bar('90px')}${bar('90px')}${bar('140px')}</header>`}
    <div class="tabs" style="align-items:center;gap:12px">${bar('60px')}${bar('70px')}${bar('60px')}${bar('64px')}</div>
    <div class="body">
      <div style="flex:1;display:flex;flex-direction:column;gap:10px;padding:12px">${bar('100%', 220)}${bar('100%', 48)}${bar('100%', 48)}</div>
      <div class="pane side" style="width:38%">${Array.from({ length: 9 }, (_, i) => html`<div style="display:flex;padding:6px 12px">${bar(`${18 + ((i * 37) % 50)}%`)}</div>`)}</div>
    </div>
    <footer class="status" role="status" aria-live="polite"><span class="bx-working">${note || 'Reading the trajectory…'}</span></footer>
  </div>`;
}

const KEYS = [
  ['← →', 'previous or next call of the same run (Alt: of any run)'], ['Shift+← →', 'previous or next turn'], ['PageUp PageDown', 'previous or next turn'],
  ['[ ]', 'previous or next compaction'], ['n N', 'next or previous finding'], ['Home End', 'first or last call'], ['Enter', 'inspect the call\'s request'],
  ['g', 'graph'], ['p', 'prompts'], ['i', 'request'], ['f', 'findings'], ['a', 'analyses'], ['/', 'search the requests'],
  ['+ − 0', 'graph: zoom in, out, fit both ways'], ['Shift+↑ Shift+↓', 'graph: taller, shorter (Shift+wheel too)'], ['h', 'graph: fit the height'], ['t', 'graph: calls or time on the axis'], ['↑ ↓', 'request: previous or next part; Enter opens it'],
  ['Escape', 'close a menu or this list'], ['?', 'this list'],
];
export function keysView(app) {
  return html`<div class="keys" role="dialog" aria-label="Keys"><h4>Keys</h4><dl>${KEYS.map(([k, v]) => html`<dt>${k.split(' ').map((x) => html`<kbd>${x}</kbd> `)}</dt><dd>${v}</dd>`)}</dl>
    <p style="margin:10px 0 0;color:var(--bx-muted)">Right-click a call, a part, a step or a finding for what can be done with it.</p></div>`;
}

export function menuView(app, m) {
  const w = 280, hgt = 32 + m.items.length * 28;
  const x = Math.max(4, Math.min(m.x, (globalThis.innerWidth || 1600) - w - 4));
  const y = Math.max(4, Math.min(m.y, (globalThis.innerHeight || 900) - hgt - 4));
  const key = (e) => {
    const items = [...e.currentTarget.querySelectorAll('.mi')];
    const i = items.indexOf(e.composedPath().find((n) => n.classList?.contains('mi')));
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { items[(i + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length]?.focus(); e.preventDefault(); e.stopPropagation(); }
    if (e.key === 'Tab') app.closeMenu();
  };
  return html`<div style="position:fixed;inset:0;z-index:29" @pointerdown=${() => app.closeMenu()} @contextmenu=${(e) => { e.preventDefault(); app.closeMenu(); }}></div>
    <div class="menu" role="menu" aria-label=${m.title} style="left:${x}px;top:${y}px" @keydown=${key}>
      <div class="hd">${m.title}</div>
      ${m.items.map((it) => (it.sep ? html`<div class="sep"></div>` : html`<button class="mi" role="menuitem" @click=${() => { app.closeMenu(); it.run(); }}>${it.label}${it.hint ? html`<span class="h">${it.hint}</span>` : nothing}</button>`))}
    </div>`;
}

export function popView(app, p) {
  const x = Math.max(4, Math.min(p.x, (globalThis.innerWidth || 1600) - 490));
  return html`<div style="position:fixed;inset:0;z-index:29" @pointerdown=${() => app.pop(null)}></div>
    <div class="pop" role="dialog" style="left:${x}px;top:${p.y}px">${p.body}</div>`;
}
