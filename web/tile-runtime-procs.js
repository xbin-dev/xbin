// web/tile-runtime-procs.js — the Runtime tool's processes (D388): the
// tree of the tile's sandboxes and their processes as one table, and what
// an admin may do to them — End (TERM), then Kill (KILL), on a process;
// Restart and Stop on a backend — each asked in place, in a row under the
// one it is for (no modal), then posted. `el` is the <bx-tile-runtime>;
// this reads and sets its state: el._procs (the part), el._folded (the
// sandboxes folded, by id), el._ask (the open question: {key, act, sb, p},
// with `err` once the answer refused it — and `offer`, the stop a refusal
// offers in its place (a sandbox without a cgroup of its own, a VM), asked
// in the same row — `busy` while it goes) and
// el._sent (the processes that got a TERM from here, by key).
// Without `canKill` no action is drawn at all.
import { html, nothing } from '/vendor/lit-all.min.js';
import { tree, procKey, uptimeOf, memShare, killBody, backendBody, stopBody, canRestart, num } from './tile-runtime-model.js';
import {
  KIND, sandboxName, sandboxFacts, othersWords, OTHERS_TITLE, procName, STATE_WORDS, cores, bytes, span, dash,
  endAsk, killAsk, restartAsk, stopAsk, stopInsteadAsk, stopInsteadButton, ACT, FIRST_TITLE, SEVERAL_TITLE, actFail, EMPTY,
} from './tile-runtime-words.js';
import { isSeveral } from './several.js';

const COLS = 8; // name, pid, cores, memory, threads, fds, uptime, actions

const facts = (list) => (list.length ? html`<span class="bx-facts wrap meta">${list.map((f) => html`<span title=${f.title || nothing}>${f.text}</span>`)}</span>` : nothing);

// ask(el, key, act, sb, p, ev) — open the question for an act; End with
// Shift (or Alt) asks to Kill straight away
export function ask(el, key, act, sb, p, ev) {
  if (act === 'end' && (ev?.shiftKey || ev?.altKey)) act = 'kill';
  el._ask = { key, act, sb, p };
  el.requestUpdate();
  el.updateComplete.then(() => el.renderRoot.querySelector('tr.ask button.go')?.focus());
}

function cancel(el) {
  const k = el._ask?.key;
  el._ask = null;
  el.requestUpdate();
  // the keyboard goes back to the row's button
  el.updateComplete.then(() => el.renderRoot.querySelector(`[data-key="${CSS.escape(k || '')}"] .act`)?.focus());
}

// go(el) — the answer: post it; a refusal stays in the row with the
// server's words; anything else closes the question and reads the list again
async function go(el, instead = false) {
  const a = el._ask;
  if (!a || a.busy) return;
  const offer = instead ? a.offer : null;
  a.busy = true; a.err = ''; a.offer = null;
  el.requestUpdate();
  const tile = el.tile;
  const [path, body] = offer ? ['tiles/runtime/kill', stopBody(tile, offer)]
    : a.p ? ['tiles/runtime/kill', killBody(tile, a.sb, a.p, a.act === 'kill' ? 'KILL' : 'TERM')]
      : ['tiles/runtime/backend', backendBody(tile, a.sb, a.act)];
  const r = await el._post(path, body);
  if (el._ask !== a) return; // closed meanwhile
  a.busy = false;
  if (!r.ok) {
    a.err = actFail(r.err);
    a.offer = !offer && r.stop && r.stop.sandbox ? r.stop : null;
    el.requestUpdate();
    el.updateComplete.then(() => el.renderRoot.querySelector('tr.ask button.go, tr.ask button.close')?.focus());
    return;
  }
  // a signal sent marks the row; a stop (the sandbox's own) ends the sandbox
  if (a.p && !offer && r.data?.action !== 'stop') el._sent.set(a.key, a.act);
  el._ask = null;
  el.requestUpdate();
  el._load('procs');
}

function askRow(el, a) {
  const words = a.p ? (a.act === 'kill' ? killAsk(a.p) : endAsk(a.p)) : a.act === 'restart' ? restartAsk(a.sb) : stopAsk(a.sb);
  const label = ACT[a.act].button;
  const key = (e) => { if (e.key === 'Escape') { e.preventDefault(); cancel(el); } };
  return html`<tr class="ask bx-needs-you" data-ask=${a.key} @keydown=${key}><td colspan=${COLS}><div class="askw" role="group" aria-label=${words}>
    ${a.err && a.offer ? html`<span class="bad" role="alert"><bx-icon name="error"></bx-icon> ${a.err}</span>
        <span>${stopInsteadAsk(a.sb)}</span>
        <button class="go instead" ?disabled=${!!a.busy} @click=${() => go(el, true)}>${stopInsteadButton(a.sb)}</button>
        <button class="cancel" ?disabled=${!!a.busy} @click=${() => cancel(el)}>Cancel</button>`
      : a.err ? html`<span class="bad" role="alert"><bx-icon name="error"></bx-icon> ${a.err}</span>
        <button class="close" @click=${() => cancel(el)}>Close</button>`
      : html`<span>${words}</span>
        <button class="go" ?disabled=${!!a.busy} @click=${() => go(el)}>${label}</button>
        <button class="cancel" ?disabled=${!!a.busy} @click=${() => cancel(el)}>Cancel</button>`}
  </div></td></tr>`;
}

function memCell(v, share, title) {
  return html`<span class="mem" title=${title || nothing}><span>${bytes(v)}</span>${share === null ? nothing
    : html`<span class=${`mb${share >= 0.9 ? ' high' : ''}`} aria-hidden="true"><i style=${`width:${(share * 100).toFixed(1)}%`}></i></span>`}</span>`;
}

function sandboxRow(el, node, at, can) {
  const { sb, depth, rows } = node;
  const folded = el._folded.has(sb.id);
  const k = KIND[sb.kind] || { icon: 'box', word: sb.kind || 'sandbox' };
  const name = sandboxName(sb);
  const share = memShare(sb);
  const several = isSeveral(sb);
  const memTitle = several ? SEVERAL_TITLE : num(sb.limit?.mem) !== null ? `${bytes(sb.usage?.mem)} of its ${bytes(sb.limit.mem)} limit` : 'no memory limit';
  const key = `sb:${sb.id}`;
  // a narrow tab shows their glyphs alone (tile-runtime-css.js)
  const acts = can && sb.kind === 'backend' ? html`
      ${canRestart(sb) ? html`<button class="act" aria-label=${ACT.restart.button} title=${ACT.restart.title} @click=${(e) => ask(el, key, 'restart', sb, null, e)}><bx-icon name="refresh"></bx-icon><span class="al">${ACT.restart.button}</span></button>` : nothing}
      <button class="act danger" aria-label=${ACT.stop.button} title=${ACT.stop.title} @click=${(e) => ask(el, key, 'stop', sb, null, e)}><bx-icon name="live"></bx-icon><span class="al">${ACT.stop.button}</span></button>` : nothing;
  const head = html`${rows.length || sb.procsNote ? html`<button class="fold" aria-expanded=${folded ? 'false' : 'true'} aria-label=${`${folded ? 'show' : 'hide'} the processes of ${name}`}
          @click=${() => { if (folded) el._folded.delete(sb.id); else el._folded.add(sb.id); el.requestUpdate(); }}><bx-icon name=${folded ? 'caret-right' : 'caret-down'}></bx-icon></button>`
        : html`<span class="lead"></span>`}
      <bx-icon name=${k.icon} label=${k.word}></bx-icon><span class="nt">${name}</span>${facts(sandboxFacts(sb))}`;
  // a narrow tab gives the name its own line, the whole width (tr.sbh), and
  // the numbers and acts the line under it; a wide one has them on one line
  return html`<tr class="sbh" data-sb=${sb.id}><td class="l" colspan=${COLS} title=${`${k.word}: ${name}`}><div class="nmw" style=${`--d:${depth}`}>${head}</div></td></tr>
  <tr class="sb" data-sb=${sb.id} data-key=${key}>
    <td class="nm l" title=${`${k.word}: ${name}`}><div class="nmw" style=${`--d:${depth}`}>${head}</div></td>
    <td></td>
    <td title=${several ? SEVERAL_TITLE : 'CPU, in cores (1 is one core)'}>${cores(num(sb.usage?.cpu))}</td>
    <td>${memCell(num(sb.usage?.mem), share, memTitle)}</td>
    <td class="wide"></td><td></td>
    <td class="wide">${span(uptimeOf(sb, at) ?? NaN)}</td>
    ${can ? html`<td class="acts">${acts}</td>` : nothing}
  </tr>`;
}

function procRow(el, sb, { p, depth }, first, can) {
  const key = procKey(sb, p);
  const sent = el._sent.get(key);
  const isFirst = first === p.pid;
  const cmd = typeof p.cmd === 'string' && p.cmd ? p.cmd : '';
  let acts = nothing;
  if (can) {
    acts = isFirst ? html`<span class="meta" title=${FIRST_TITLE}>first</span>` : html`
      ${sent ? html`<span class="meta sent">${ACT[sent].sent}</span>` : nothing}
      ${sent ? nothing : html`<button class="act" title=${ACT.end.title} @click=${(e) => ask(el, key, 'end', sb, p, e)}>${ACT.end.button}</button>`}
      ${sent ? html`<button class="act danger" title=${ACT.kill.title} @click=${(e) => ask(el, key, 'kill', sb, p, e)}>${ACT.kill.button}</button>` : nothing}`;
  }
  const state = STATE_WORDS[p.state] || p.state || '';
  return html`<tr class="pr" data-pid=${p.pid} data-key=${key}>
    <td class="nm l"><div class="nmw in" style=${`--d:${depth}`}>
      ${cmd ? html`<span class="nt mono" title=${cmd}>${cmd}</span>` : html`<span class="nt" title=${`${procName(p)}: its command line is its owner's`}>${procName(p)}</span>`}
      ${state && p.state !== 'S' && p.state !== 'R' ? html`<span class="meta">${state}</span>` : nothing}
    </div></td>
    <td class="mono" title=${p.hostPid != null ? `pid ${p.pid} in its sandbox, ${p.hostPid} on the host` : nothing}>${dash(num(p.pid))}</td>
    <td title="CPU, in cores (1 is one core)">${cores(num(p.cpu))}</td>
    <td>${bytes(num(p.rss))}</td>
    <td class="wide">${dash(num(p.threads))}</td>
    <td title="open file descriptors">${dash(num(p.fds))}</td>
    <td class="wide">${span(num(p.uptime) ?? NaN)}</td>
    ${can ? html`<td class="acts">${acts}</td>` : nothing}
  </tr>`;
}

// the table's grey shape while the first answer comes
export const procsGhost = () => html`${[0, 1, 2, 3, 4].map(() => html`<div class="grow"><span class="ghost"></span></div>`)}`;

// procsBody(el) → the table (or the empty line), from el._procs.data
export function procsBody(el) {
  const d = el._procs.data;
  const can = d.canKill === true;
  const at = num(d.at);
  const nodes = tree(d);
  const others = num(d.others?.sandboxes) ?? 0;
  if (!nodes.length && !others) return html`<div class="empty" style="padding: 4px 12px 10px">${EMPTY.procs}</div>`;
  const a = el._ask;
  const out = [];
  for (const node of nodes) {
    const sbKey = `sb:${node.sb.id}`;
    out.push(sandboxRow(el, node, at, can));
    if (can && a?.key === sbKey) out.push(askRow(el, a));
    if (el._folded.has(node.sb.id)) continue;
    if (node.sb.procsNote) out.push(html`<tr class="note"><td colspan=${COLS}><div class="in" style=${`--d:${node.depth}`}>${node.sb.procsNote}</div></td></tr>`);
    for (const row of node.rows) {
      out.push(procRow(el, node.sb, row, node.first, can));
      if (can && a?.key === procKey(node.sb, row.p)) out.push(askRow(el, a));
    }
  }
  if (others > 0) out.push(html`<tr class="others" title=${OTHERS_TITLE}><td colspan=${COLS}>${othersWords(others)}</td></tr>`);
  return html`<div class="wrapx"><table class="procs" aria-label="this tile's sandboxes and their processes">
    <thead><tr><th class="l" scope="col">Name</th><th scope="col">PID</th><th scope="col" title="CPU, in cores (1 is one core)">Cores</th><th scope="col">Memory</th>
      <th class="wide" scope="col">Threads</th><th scope="col" title="open file descriptors">FDs</th><th class="wide" scope="col">Uptime</th>
      ${can ? html`<th scope="col"><span class="sr" style="position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)">Actions</span></th>` : nothing}</tr></thead>
    <tbody>${out}</tbody></table></div>`;
}
