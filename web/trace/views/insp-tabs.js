/**
 * trace/views/insp-tabs.js — the request inspector's other tabs, as lit
 * templates of its state: Wire (the body as sent, a range at a time; both
 * wires side by side where the connector sent it on), Diff (against the
 * call before in its run, or any call: what entered, left, was masked,
 * summarised, replaced by a new version, with tokens), Tokens (where the
 * prompt's tokens went, and the cached prefix), Response (what came back),
 * Attempts (each sending of the body, the parameters, holds).
 */
import { html, nothing } from '/vendor/lit-all.min.js';
import { lineDiff } from '/vendor/chat/tools.js';
import { GROUP_TOKENS } from './css.js';
import { prettyBtn, diffSides } from './text.js';
import { groupOf } from '../model/index.js';
import { tok, bytes, dur, usd, pct, kindWords, GROUP_WORDS, short, clock, CACHE_WORDS, cacheCause } from '../words.js';
import { ledgerOf } from '../model/cache.js';

export const TABS_CSS = `
.wire { flex: 1; min-height: 0; display: flex; gap: 0; }
.wire > div { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.wire > div + div { border-left: 1px solid var(--bx-border); }
.wire .wh { flex: none; display: flex; gap: 8px; align-items: center; padding: 4px 10px; border-bottom: 1px solid var(--bx-border); flex-wrap: wrap; }
.wire pre { flex: 1; min-height: 0; overflow: auto; margin: 0; padding: 8px 10px; white-space: pre-wrap; word-break: break-all; font: var(--bx-font-code);
  letter-spacing: var(--bx-tracking-code); background: var(--bx-code-bg); }
.dsum { display: flex; flex-wrap: wrap; gap: 6px 16px; align-items: baseline; }
.dsum b { font: var(--bx-font-number); letter-spacing: var(--bx-tracking-ui); }
.dl { list-style: none; margin: 0; padding: 0; }
.dl li { display: flex; gap: 8px; align-items: center; min-height: 24px; padding: 0 2px; cursor: pointer; }
.dl li:hover { background: var(--bx-hover); }
.dl .d { width: 64px; flex: none; text-align: right; font-variant-numeric: tabular-nums; }
.dl .d.up { color: var(--bx-warn); } .dl .d.down { color: var(--bx-ok); }
.dl .t { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--bx-muted); }
.dd { margin: 2px 0 8px 70px; font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); white-space: pre-wrap; background: var(--bx-code-bg); border: 1px solid var(--bx-border); padding: 4px 8px; }
.dd .a { color: var(--bx-diff-add); background: var(--bx-diff-add-bg); display: block; }
.dd .d { color: var(--bx-diff-del); background: var(--bx-diff-del-bg); display: block; }
.dd .h { color: var(--bx-diff-hunk); display: block; }
.gb { display: grid; grid-template-columns: 14px minmax(120px, 1fr) 70px 54px 1.2fr; gap: 3px 8px; align-items: center; }
.gb .bar2 { height: 10px; }
.resp pre.txt { max-height: 340px; overflow: auto; }
.cbar { height: 14px; margin: 4px 0 8px; }
.cbar .cz { background: repeating-linear-gradient(135deg, var(--bx-bg) 0 1.5px, transparent 1.5px 4px), var(--bx-border-strong); }
.cbar .ms { background: repeating-linear-gradient(45deg, var(--bx-warn) 0 3px, var(--bx-bg) 3px 6px); }
.cbar .lo { background: repeating-linear-gradient(-45deg, var(--bx-danger) 0 3px, var(--bx-bg) 3px 6px); }
.cbar .nw { background: var(--bx-accent); }
.cverd { margin: 6px 0 0; padding: 4px 8px; border-left: 3px solid var(--bx-border-strong); }
.cverd.miss { border-left-color: var(--bx-warn); } .cverd.break { border-left-color: var(--bx-danger); }
`;

const row = (k, v) => html`<dt>${k}</dt><dd>${v}</dd>`;
const delta = (v) => html`<span class="d ${v > 0 ? 'up' : v < 0 ? 'down' : ''}">${v > 0 ? '+' : v < 0 ? '−' : ''}${tok(Math.abs(v))}</span>`;

/** Wire: the client's body, and the upstream one beside it when there is one. */
export function wireTab(I) {
  const call = I.call;
  if (!I.api.head?.caps?.body) return html`<div class="empty"><b>No request bodies here</b>This trajectory is known from its event log only: the bytes the agent sent were not seen.</div>`;
  const side = (w) => {
    const b = I.wire[w];
    if (!b) return nothing;
    const req = w === 'upstream' ? call.upstream : call.request;
    return html`<div>
      <div class="wh"><b>${w === 'upstream' ? 'As the connector sent it on' : 'As the agent sent it'}</b>
        <span class="chip ${req?.truth === 'exact' ? 'ok' : 'warn'}">${req?.truth || b.truth}</span>
        <span class="m">${bytes(b.total)}</span><span class="m mono" title=${b.sha || ''}>sha256 ${short(b.sha)}</span>
        ${b.text.length < b.total ? html`<span class="m">${bytes(b.end)} read</span>` : nothing}
        <span style="flex:1"></span>
        ${b.end >= b.total && b.total <= 4194304 ? html`<button class="ib" aria-pressed=${I.wire.pretty ? 'true' : 'false'} @click=${() => { I.wire.pretty = !I.wire.pretty; I.paint(); }}>${I.wire.pretty ? 'As sent' : 'Indented'}</button>` : nothing}
        <button class="ib" @click=${() => I.copyBody(w)}>Copy</button>
        ${prettyBtn(I.api, () => I.bodyText(w), w === 'upstream' ? 'The request as the connector sent it on' : 'The request as the agent sent it')}
      </div>
      ${b.err ? html`<div class="err">${b.err}</div>` : nothing}
      <pre tabindex="0" @scroll=${(e) => { const p = e.target; if (p.scrollTop + p.clientHeight > p.scrollHeight - 400) I.moreBody(w); }}>${I.wire.pretty && b.end >= b.total ? pretty(b.text) : b.text}${b.end < b.total ? html`<button class="lnk" @click=${() => I.moreBody(w)}>Read on (${bytes(b.total - b.end)} more)</button>` : nothing}</pre>
    </div>`;
  };
  return html`<div class="wire">${side('client')}${call.upstream ? side('upstream') : nothing}</div>`;
}
function pretty(t) { try { return JSON.stringify(JSON.parse(t), null, 2); } catch { return t; } }

/** Diff: what changed from call a to call b. */
export function diffTab(I) {
  const D = I.diff;
  const call = I.call;
  const prev = I.api.calls.before(call.n);
  const pick = html`<div class="bar">
    <span class="lbl">Against</span>
    <button class="ib" ?disabled=${!prev} aria-pressed=${D.vs === prev ? 'true' : 'false'} @click=${() => I.setDiff(prev)}>The ${I.api.calls.str('purpose', prev) || ''} call before (${prev || 'none'})</button>
    <label class="m">Call <input type="number" min="1" max=${I.api.calls.count} .value=${String(D.vs || '')} @change=${(e) => I.setDiff(Number(e.target.value))} style="width:84px"></label>
    ${D.ms ? html`<span class="m">${Math.round(D.ms)} ms</span>` : nothing}
  </div>`;
  if (!D.vs) return html`${pick}<div class="empty"><b>Nothing to compare with</b>This is its run's first call: pick any call above.</div>`;
  if (D.err) return html`${pick}<div class="err">${D.err}</div>`;
  const r = D.res;
  if (!r) return html`${pick}<span class="skel" style="width:60%"></span><span class="skel" style="width:40%"></span>`;
  const t = r.tokens;
  const item = (e, d, extra) => html`<li @click=${() => I.goPart(e.h, extra?.n)} title=${e.h}>${delta(d)}<i class="sw" style="background:var(${GROUP_TOKENS[groupOf(e.kind)]})"></i>
    <span>${kindWords(e.kind)}</span><span class="t">${I.label(e.h)}</span><span class="m">#${e.i}</span></li>`;
  const sec = (title, list, tmpl) => (list.length ? html`<div class="sec"><h4>${title} <span class="m">${list.length}</span></h4><ul class="dl">${list.slice(0, 400).map(tmpl)}</ul>${list.length > 400 ? html`<div class="m">and ${list.length - 400} more</div>` : nothing}</div>` : nothing);
  const groups = Object.entries(r.byGroup);
  return html`${pick}<div class="scroll">
    <div class="sec"><div class="dsum">
      <span>Call <b>${r.a}</b> ${tok(t.a)} → call <b>${r.b}</b> ${tok(t.b)}</span>${delta(t.b - t.a)}
      <span>kept <b>${r.kept.count}</b> parts, ${tok(r.kept.tokens)}</span>
      ${r.cmps.length ? html`<span class="chip warn">compacted between: ${r.cmps.join(', ')}</span>` : nothing}
      ${r.need.length ? html`<span class="m bx-working">reading ${r.need.length} parts' provenance</span>` : nothing}
    </div>
    ${groups.length ? html`<div class="gb" style="margin-top:8px">${groups.map(([g, v]) => html`<i class="sw" style="background:var(${GROUP_TOKENS[g]})"></i><span>${GROUP_WORDS[g]}</span>${delta(v.in)}${delta(-v.out)}<span></span>`)}</div>` : nothing}
    </div>
    ${sec('Entered', r.entered, (e) => item(e, e.tokens))}
    ${sec('Left', r.left, (e) => item(e, -e.tokens, { n: r.a }))}
    ${sec('Masked: a message replaced by its stub', r.masked, (m) => html`<li @click=${() => m.part && I.goPart(m.part.h, r.a)}>${delta((m.stub?.tokens || 0) - (m.part?.tokens || 0))}
      <span>message ${m.msg}</span><span class="t">${m.part ? I.label(m.part.h) : 'its part is not in the earlier request'}</span><span class="m">${m.cmp}</span></li>`)}
    ${sec('Summarised: messages folded into a summary', r.summarised, (s) => html`<li @click=${() => s.summary && I.goPart(s.summary.h)}>${delta((s.summary?.tokens || 0) - s.folded.reduce((x, e) => x + e.tokens, 0))}
      <span>${s.folded.length} parts folded</span><span class="t">${s.summary ? `into ${I.label(s.summary.h)}` : 'the summary is not in this request'}</span><span class="m">${s.cmp}</span></li>`)}
    ${sec('Changed: a new version of the same source', r.changed, (c) => html`<li @click=${() => I.toggleVersion(c)}>${delta(c.to.tokens - c.from.tokens)}<span>${kindWords(c.to.kind)}</span><span class="t">${I.label(c.to.h)}</span></li>
      ${I.diff.open.has(c.to.h) ? versionDiff(I, c) : nothing}`)}
    ${!r.entered.length && !r.left.length && !r.masked.length && !r.summarised.length && !r.changed.length ? html`<div class="empty"><b>The same parts</b>Both requests hold the same parts${t.lit ? `; the JSON around them differs by ${tok(Math.abs(t.lit))} tokens` : ''}.</div>` : nothing}
  </div>`;
}
function versionDiff(I, c) {
  const a = I.api.parts.text(c.from.h), b = I.api.parts.text(c.to.h);
  if (!I.api.parts.done(c.from.h) || !I.api.parts.done(c.to.h)) {
    Promise.all([I.api.parts.more(c.from.h), I.api.parts.more(c.to.h)]).then(() => I.paint());
    return html`<div class="dd m">reading both versions…</div>`;
  }
  const d = lineDiff('', a, b);
  return html`<div style="margin-left:70px">${diffSides(I.api, c.from.h, c.to.h)}</div><div class="dd">${d.lines.map((l) => html`<span class=${l.t === '+' ? 'a' : l.t === '-' ? 'd' : l.t === '@' ? 'h' : ''}>${l.t === '@' ? l.text : `${l.t}${l.text}`}</span>`)}${d.more ? html`<span class="h">… ${d.more} more lines</span>` : nothing}</div>`;
}

/** Tokens: by group, the largest parts, and the prompt cache (cached, new input, what could have been, a break or a miss). */
export function tokensTab(I) {
  const at = I.att;
  if (!at) return nothing;
  const total = Math.max(1, at.total);
  return html`<div class="scroll">
    <div class="sec"><h4>The prompt: ${tok(at.total)} tokens, the provider's count</h4>
      <div class="bar2" style="height:14px">${at.groups.map((g) => html`<i style="width:${(g.tokens / total) * 100}%;background:var(${GROUP_TOKENS[g.group]})" title=${`${GROUP_WORDS[g.group]} ${tok(g.tokens)}`}></i>`)}<i style="flex:1;background:var(--bx-border)" title="JSON around the parts"></i></div>
      <p class="m">Per part and per group: estimates scaled to the provider's total${at.scale !== 1 && Math.abs(at.scale - 1) > 0.01 ? ` (scaled by ${at.scale.toFixed(2)} here)` : ''}. The JSON around the parts: ${tok(at.lit)}.</p>
      <div class="gb">${at.groups.map((g) => html`<i class="sw" style="background:var(${GROUP_TOKENS[g.group]})"></i><span>${GROUP_WORDS[g.group]}</span><span class="num">${tok(g.tokens)}</span><span class="num m">${pct(g.share)}</span>
        <span class="bar2"><i style="width:${g.tokens > 0 ? (g.cached / g.tokens) * 100 : 0}%;background:var(--bx-muted)" title="cached"></i></span>`)}</div>
    </div>
    ${cacheSec(I, at, total)}
    <div class="sec"><h4>The largest parts</h4><ul class="dl">${I.attTop.map((p) => html`<li @click=${() => I.goPart(p.h)}><span class="d">${tok(p.tokens)}</span><i class="sw" style="background:var(${GROUP_TOKENS[p.group]})"></i>
      <span>${kindWords(p.kind)}</span><span class="t">${I.label(p.h)}</span><span class="m">${pct(p.share)}${p.cached ? ', cached' : ''}${p.count > 1 ? `, ${p.count} times` : ''}</span></li>`)}</ul></div>
  </div>`;
}

/** The other breaks at the same kind of part in this call's conversation: a pattern of how the prompt is built, said as one. */
function again(L, v, I) {
  if (!L || !v.partKind) return '';
  const run = I.api.calls.str('run', v.n);
  const same = L.notable().filter((x) => x.kind === 'break' && x.partKind === v.partKind && I.api.calls.str('run', x.n) === run);
  if (same.length < 2) return '';
  return ` The ${kindWords(v.partKind)} broke the cache on ${same.length} calls of this conversation (${same.slice(0, 8).map((x) => x.n).join(', ')}${same.length > 8 ? ', …' : ''}): ${tok(same.reduce((s, x) => s + x.lost, 0))} tokens sent again in all.`;
}

/** The prompt cache of the inspected call: the provider's counts, and the verdict against the call before in its conversation (read once, kept by the ledger). */
function cacheSec(I, at, total) {
  const n = I.call.n, r = I.call.request.recipe;
  if (at.cached === null) return html`<div class="sec" data-cache="unknown"><h4>The prompt cache</h4><p class="m">Not known: the provider did not say how much it read from its cache. Nothing here is drawn as zero.</p></div>`;
  const L = ledgerOf(I.api.dbg);
  const v = L?.verdicts.get(n) || null;
  if (!v && L?.readCall && I.cacheAsked !== n) { I.cacheAsked = n; L.read(n).then(() => { if (I.n === n) I.paint(); }); }
  const fresh = Math.max(0, at.total - at.cached);
  const missed = v?.kind === 'miss' ? v.missed : 0, lost = v?.kind === 'break' && v.cause !== 'model' ? Math.min(fresh, v.lost) : 0;
  const w = (t) => `${Math.max(0, (t / total) * 100)}%`;
  // the first part (not the JSON around it) the cache did not cover
  const breaker = at.cachedUpTo >= 0 && at.cachedUpTo < r.length ? r.slice(at.cachedUpTo).find((e) => e.h) || null : null;
  const part = v?.part ? html`<button class="lnk" @click=${() => I.goPart(v.part)}>${kindWords(v.partKind)}, ${I.label(v.part)}</button>` : null;
  const say = !v ? html`<span class="m bx-working">reading the call before to compare</span>`
    : v.kind === 'first' ? 'The first call of its conversation: nothing was sent before it.'
    : v.kind === 'other' ? `A call for something else (${I.call.purpose}): its cache is not judged against a conversation.`
    : v.kind === 'ok' && v.estimate === 'contradicted' ? `No break: the provider read ${tok(v.cached)} tokens of what call ${v.prev} sent, past where the kit's estimate put a change — the estimate (the parts' order or their tokens) is wrong for this call, the provider's count stands.`
    : v.kind === 'ok' ? `The provider read about all it could: call ${v.prev} sent the first ${tok(v.could)} tokens unchanged (estimated).`
    : v.kind === 'miss' ? html`<b>A cache miss.</b> Call ${v.prev} sent the first ${tok(v.could)} tokens unchanged (estimated), but the provider read ${tok(v.cached)}: ${tok(v.missed)} were sent and billed in full again; ${cacheCause(v)}.`
    : v.kind === 'break' && v.cause === 'model' ? html`<b>A cache break:</b> ${cacheCause(v)}; everything is new input.`
    : v.kind === 'break' ? html`<b>A cache break</b> at ${part || cacheCause(v)}${v.at >= 0 ? `, entry ${v.at}` : ''}${v.cause === 'compaction' ? ' (a compaction rewrote the prompt)' : ''}: everything after it is new input by necessity; ${tok(v.lost)} tokens call ${v.prev} sent after it were sent again in full.${again(L, v, I)}`
    : v.kind === 'unknown' ? CACHE_WORDS.unknown : '';
  return html`<div class="sec" data-cache=${v?.kind || 'reading'}><h4>The prompt cache</h4>
    <div class="bar2 cbar" role="img" aria-label=${`${tok(at.cached)} cached, ${tok(fresh)} new input`}>
      <i class="cz" style="width:${w(at.cached)}" title=${CACHE_WORDS.cached}></i>${missed ? html`<i class="ms" style="width:${w(missed)}" title=${CACHE_WORDS.missed}></i>` : nothing}${lost ? html`<i class="lo" style="width:${w(lost)}" title="sent again after the break"></i>` : nothing}<i class="nw" style="flex:1" title=${CACHE_WORDS.fresh}></i></div>
    <dl class="kv">
      <dt>Cached</dt><dd>${tok(at.cached)} of ${tok(at.total)} (${pct(at.cached / total)}), the provider's count: on the parts, ${at.cachedCount} entries, in the order the provider reads them (the system prompt, the tools, the conversation)</dd>
      <dt>New input</dt><dd>${tok(fresh)}: sent and billed in full</dd>
      ${v?.exact && v.prev && v.kind !== 'other' ? html`<dt>Could be cached</dt><dd>${tok(v.could)}: what call <button class="lnk" @click=${() => I.api.select(`call:${v.prev}`)}>${v.prev}</button> sent unchanged (estimated)</dd>` : nothing}
    </dl>
    <p class="cverd ${v?.kind || ''}">${say}</p>
    ${breaker && breaker.h && v?.kind !== 'break' && v?.kind !== 'miss' ? html`<p class="m">The first part the cache did not cover: <button class="lnk" @click=${() => I.goPart(breaker.h)}>${kindWords(breaker.kind)}, ${I.label(breaker.h)}</button>. A change there or before it makes the provider read everything after it again.</p>` : nothing}
    <p class="m">The counts are the provider's and exact; what could have been cached, and where on the parts the cache ends, are the kit's estimate from the parts' tokens.</p>
  </div>`;
}

/** Response: what came back. */
export function responseTab(I) {
  const c = I.call, r = c.response || {};
  const api = I.api;
  const text = r.part ? api.parts.text(r.part) : '', reas = r.reasoning ? api.parts.text(r.reasoning) : '';
  if (r.part && !api.parts.done(r.part) && !I.respAsked) { I.respAsked = true; Promise.all([api.parts.more(r.part, 64000), r.reasoning ? api.parts.more(r.reasoning, 64000) : null]).then(() => I.paint()); }
  const tools = (r.toolCalls || []).map((id) => api.steps.tools.get(id) || { id, name: id, status: '', argsPreview: '' });
  return html`<div class="scroll resp">
    <div class="sec"><dl class="kv">
      ${row('finish', r.finish || '–')}${row('usage', `${tok(c.usage.in)} in, ${tok(c.usage.out)} out${c.usage.cached !== null ? `, ${tok(c.usage.cached)} cached` : ''}${c.usage.reasoning ? `, ${tok(c.usage.reasoning)} reasoning` : ''}`)}
      ${r.msg ? row('message', r.msg) : nothing}${r.responseId ? row('response id', html`<span class="mono">${r.responseId}</span>`) : nothing}
    </dl></div>
    ${r.reasoning ? html`<div class="sec"><h4>Reasoning ${prettyBtn(api, () => api.parts.more(r.reasoning, Infinity), 'The reasoning', 'the reasoning')}</h4><pre class="txt">${reas || '…'}</pre></div>` : nothing}
    <div class="sec"><h4>Text ${r.part ? prettyBtn(api, () => api.parts.more(r.part, Infinity), 'The answer\'s text', 'the text') : nothing}</h4>${r.part ? html`<pre class="txt">${text || '…'}</pre>` : html`<p class="m">No text: the answer asked for tools.</p>`}</div>
    ${tools.length ? html`<div class="sec"><h4>Tool calls it asked for</h4><table class="t"><tr><th>Tool</th><th>Arguments</th><th>Status</th><th>Took</th><th></th></tr>
      ${tools.map((t) => html`<tr><td><button class="lnk" @click=${() => api.select(`tool:${t.id}`)}>${t.name}</button></td><td class="mono">${t.argsPreview}</td>
        <td>${t.status}${t.cut ? html` <span class="chip warn">cut</span>` : nothing}</td><td class="num">${dur(t.ms)}</td>
        <td>${t.result ? html`<button class="lnk" @click=${() => I.goPart(t.result, firstAfter(api, c.n, t.result))}>Result</button>` : nothing}</td></tr>`)}</table></div>` : nothing}
  </div>`;
}
/** The first call after n whose request holds part h (where a tool's result was read). */
function firstAfter(api, n, h) {
  const m = api.parts.meta(h);
  const s = m?.spans?.find(([a, b]) => b > n);
  return s ? Math.max(s[0], n + 1) : n + 1;
}

/** Attempts: each sending of the body, the parameters, the rest of the call's record. */
export function attemptsTab(I) {
  const c = I.call;
  const t0 = c.at;
  return html`<div class="scroll">
    <div class="sec"><dl class="kv">
      ${row('model', c.served ? `${c.model}, answered by ${c.served}` : c.model)}${row('via', c.via || '–')}${row('wire', c.wire)}${row('route', html`<span class="mono">${c.request.path}</span>`)}
      ${row('effort', c.effort || 'none')}${row('purpose', c.purpose)}${row('run', c.run)}${row('began', `${clock(c.at)} UTC`)}${row('took', `${dur(c.ms)}${c.ttftMs !== null ? `, first byte after ${dur(c.ttftMs)}` : ''}`)}
      ${row('cost', usd(c.cost))}${row('status', c.status)}${c.error ? row('error', html`<span style="color:var(--bx-danger)">${c.error}</span>`) : nothing}
      ${c.held ? row('held', `${dur(c.held)} by the connector`) : nothing}${c.retryOf ? row('sends again', html`<button class="lnk" @click=${() => I.api.select(`call:${c.retryOf}`)}>call ${c.retryOf}</button> with another body`) : nothing}
      ${c.step ? row('journal step', html`<span class="mono">${c.step}</span>`) : nothing}
      ${row('body', `${bytes(c.request.bodyLen)}, ${c.request.parts} parts, ${c.request.total} entries`)}
    </dl></div>
    <div class="sec"><h4>Attempts <span class="m">${c.attempts.length || 'not recorded'}</span></h4>
      ${c.attempts.length ? html`<table class="t"><tr><th>#</th><th>At</th><th>Status</th><th>Took</th><th>First byte</th><th>Held</th><th>Retry after</th></tr>
        ${c.attempts.map((a, i) => html`<tr><td>${i + 1}</td><td class="num">+${dur(a.at - t0)}</td><td><span class="chip ${a.status >= 200 && a.status < 300 ? 'ok' : a.status === 429 ? 'warn' : 'bad'}">${a.status || 'failed'}</span></td>
          <td class="num">${dur(a.ms)}</td><td class="num">${dur(a.ttftMs)}</td><td class="num">${a.heldMs ? dur(a.heldMs) : ''}</td><td class="num">${a.retryAfter ? dur(a.retryAfter) : ''}</td></tr>
          ${a.error ? html`<tr><td></td><td colspan="6" class="mono" style="color:var(--bx-danger)">${a.error.slice(0, 600)}</td></tr>` : nothing}`)}</table>`
        : html`<p class="m">This call's attempts were not recorded (a call from before capture).</p>`}
    </div>
    <div class="sec"><h4>Parameters ${prettyBtn(I.api, () => c.params, 'The call\'s parameters', 'the parameters')}</h4><pre class="txt">${JSON.stringify(c.params, null, 2)}</pre></div>
  </div>`;
}
