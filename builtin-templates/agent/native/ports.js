// native/ports.js — what listens in a conversation's sandbox (D135): the
// pages its agent showed live, each asked now as the person who bound the
// sandbox reaches it, and any port to ask. Never the page itself: a page of
// the sandbox's runs scripts nobody vouches for, and the app's one web view
// carries the tile's own bridge and token, so it opens on the web alone, in a
// sandboxed frame (live.js). The words for an answer: model/live.js.
//
//   openLive(run, det, live)   the screen of one (a live step's; live: it follows the newest)
//   portScreens                {live, ports}, for native/tools.js's stack
import { html, repeat, nothing } from '/vendor/xb-native.js';
import * as actions from '../model/actions.js';
import { probeWords } from '../model/live.js';
import { ctx, push } from './ui.js';
import { again, can, failed, load, waiting } from './screen-kit.js';
import { abovePlace } from './nav.js';

export function openLive(run, det, live) {
  const cur = abovePlace().find((x) => x.kind === 'live' || x.kind === 'render');
  const s = { kind: 'live', run, det, live: !!live, loaded: false };
  if (cur) { const id = cur.id; for (const k of Object.keys(cur)) delete cur[k]; Object.assign(cur, s, { id }); } else push(s);
  ctx.paint();
}

const address = (d) => `${d.name || d.sandbox}:${d.port}${d.path && d.path !== '/' ? d.path : ''}`;
const upper = (t) => (t ? t[0].toUpperCase() + t.slice(1) : t);
// an answer as a row: does it listen, what it said, and what to do when it doesn't
function answerTpl(p) {
  const w = probeWords(p), ok = w.tone === 'ok';
  return html`<row title=${ok ? 'Listening' : 'Not reached'} icon=${ok ? 'check-circle' : 'error'} tone=${ok ? 'ok' : 'danger'} subtitle=${[w.text, upper(w.hint)].filter(Boolean).join('\n')}/>`;
}

function liveTpl(s) {
  const d = s.det || {};
  const check = async () => {
    s.busy = true; ctx.paint();
    try { s.probe = await actions.probePort(s.run, d.sandbox, d.port, d.path || '/'); } catch (e) { s.probe = { ok: false, error: e.message }; }
    s.busy = false; ctx.paint();
  };
  load(s, check);
  const facts = [{ label: 'Sandbox', value: String(d.name || d.sandbox) }, { label: 'Port', value: String(d.port), mono: true }, { label: 'Page', value: d.path || '/', mono: true }];
  return html`<screen title=${address(d)} subtitle="Live page" style="form" refreshable @refresh=${() => { check(); }}>
    <toolbar><button icon="refresh" ?busy=${!!s.busy} @tap=${check}>Check</button></toolbar>
    <section>${s.probe ? answerTpl(s.probe) : waiting(1)}</section>
    <section>
      ${can('kv') ? html`<kv rows=${facts}/>` : facts.map((f) => html`<row title=${f.label} detail=${f.value}/>`)}
      <row title="Opens on the web alone" icon="globe" subtitle="It runs scripts of its own"/>
    </section>
  </screen>`;
}

const sbxId = (ref) => String(ref || '').slice(String(ref || '').lastIndexOf('|') + 1);
function portsTpl(s) {
  load(s, async () => { s.list = await actions.ports(s.run); });
  const ask = async () => {
    const port = Number(s.port);
    if (!(port >= 1 && port <= 65535)) { s.bad = '1 to 65535'; ctx.paint(); return; }
    s.bad = ''; s.busy = true; ctx.paint();
    const sbx = sbxId(s.ref);
    try { s.probe = await actions.probePort(s.run, sbx, port, s.path || '/'); } catch (e) { s.probe = { ok: false, error: e.message }; }
    s.probe.target = { sandbox: sbx, name: s.name, port, path: s.probe.path || s.path || '/' };
    s.busy = false; ctx.paint();
  };
  const inline = can('field', 2);
  return html`<screen title="Ports" subtitle=${s.name || nothing} style="form" refreshable @refresh=${again(s)}>
    ${failed(s, again(s))}
    <section title="Live pages">
      ${!s.list ? (s.err ? nothing : waiting(2)) : !s.list.length ? html`<empty icon="globe" title="No page shown live yet"/>`
        : repeat(s.list, (p) => `${p.sandbox}:${p.port}${p.path}`, (p) => {
          const w = probeWords(p), ok = w.tone === 'ok';
          return html`<row title=${address(p)} mono="title" icon="globe" tone=${ok ? 'ok' : 'danger'} subtitle=${ok ? `Listening, ${w.text}` : upper(w.hint || w.text)} nav @tap=${() => openLive(s.run, p, false)}/>`;
        })}
    </section>
    <section title="Another port">
      <field label="Port" kind="number" ?inline=${inline} placeholder="8080" value=${s.port || ''} error=${s.bad || nothing} @input=${(e) => { s.port = String(e.value || '').trim(); }}/>
      <field label="Page" ?inline=${inline} placeholder="/" capitalize="none" correct=${false} value=${s.path || '/'} submit="go" @input=${(e) => { s.path = e.value; }} @submit=${ask}/>
      <button ?busy=${!!s.busy} @tap=${ask}>Check it</button>
      ${s.probe && !s.busy ? answerTpl(s.probe) : nothing}
      ${s.probe && !s.busy && s.probe.ok ? html`<row title="Open" icon="globe" nav @tap=${() => openLive(s.run, s.probe.target, false)}/>` : nothing}
    </section>
  </screen>`;
}

export const portScreens = { live: liveTpl, ports: portsTpl };
