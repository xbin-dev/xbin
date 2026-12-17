// native.js — the messaging bridge in the xbin app: what its page says
// (index.html) as a native screen, read from the same GET /status — whether
// it is connected and to what, what its wiring still needs, its accounts and
// their channels on the agent, the recent messages either way — with
// Reconnect. Credentials, the platform, linking your chat account and the
// console stay on the web page (the app's ⋯ opens it): typing secrets and
// playing a chat platform are a desk's work.
//
// Its card on the app's mobile screens is card.js (xbin.json "mobile"),
// imported here so a runtime the app opened for the whole tile draws it too.
import { html, render, native, nothing, repeat } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';
import { phaseOf } from './card.js';

let st = null, err = '', busy = false;

async function load() {
  try { st = await selfApi('/status'); err = ''; } catch (e) { err = String(e.message ?? e); }
  paint();
}
async function reconnect() {
  busy = true; paint();
  try { await selfApi('/reconnect', { method: 'POST' }); } catch (e) { err = String(e.message ?? e); }
  busy = false;
  await load();
}
const when = (s) => new Date(s * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
const CLAIM = { active: ['claimed on the agent', 'ok'], disabled: ['switched off on the agent', 'muted'] };

function paint() {
  if (!st) {
    render(html`<screen title="Messaging bridge" style="list"><section>
      ${err ? html`<notice tone="danger" text=${err}/>` : html`<progress label="loading…"/>`}</section></screen>`);
    return;
  }
  const s = st.state || {};
  const ph = phaseOf(s.phase, s.detail);
  const info = st.info || {};
  const secrets = info.secrets || [];
  const accts = s.accounts || [];
  const events = (st.events || []).filter((e) => e.kind !== 'note').slice(-12).reverse();
  render(html`<screen title=${info.title || s.platform || 'Messaging bridge'} style="list" refreshable @refresh=${load}>
    ${err ? html`<section><notice tone="danger" text=${err}/></section>` : nothing}
    <section title="Connection" footer="Credentials, the platform, linking your chat account and the console are on the web page.">
      <row title=${ph.word} subtitle=${ph.detail} icon=${ph.icon} tone=${ph.tone}
        detail=${s.phase === 'connected' && s.since ? `since ${when(s.since)}` : undefined}/>
      <button icon="refresh" ?busy=${busy} @tap=${reconnect}>Reconnect</button>
    </section>
    <section title="Wiring">
      <row title="Bound to an agent" icon=${st.agent ? 'check' : 'warning'} tone=${st.agent ? 'ok' : 'warn'}
        subtitle=${st.agent ? undefined : `bx bind ${xbin.self} agent=apps/agent`} mono="subtitle"/>
      ${secrets.length ? html`<row title="Credentials" icon=${secrets.every((f) => st.secretsSet?.[f.name]) ? 'check' : 'warning'}
        tone=${secrets.every((f) => st.secretsSet?.[f.name]) ? 'ok' : 'warn'} subtitle=${secrets.map((f) => f.label).join(', ')}/>` : nothing}
    </section>
    <section title="Accounts">
      ${accts.length ? repeat(accts, (a) => a.id, (a) => {
        const [word, tone] = CLAIM[a.claimed] || ['claim it on the agent\'s Automations page: until then every message is ignored', 'warn'];
        return html`<row title=${a.name || a.id} subtitle=${word} tone=${tone} icon="chat"/>`;
      }) : html`<empty icon="chat" title="No account yet" text="One connects once the platform runs."/>`}
    </section>
    <section title="Recent messages">
      ${events.length ? repeat(events, (e, i) => `${e.at}:${i}`, (e) => html`<row icon=${e.kind === 'in' ? 'download' : e.kind === 'out' ? 'upload' : 'error'}
          tone=${e.kind === 'error' ? 'danger' : undefined} title=${e.kind === 'in' ? `${e.who || 'someone'} to the agent` : e.kind === 'out' ? 'the agent replied' : 'error'}
          subtitle=${[e.where, e.text].filter(Boolean).join(': ')} detail=${when(e.at)}/>`)
        : html`<empty icon="clock" title="Nothing yet" text="Kept since this bridge last started."/>`}
    </section>
  </screen>`);
}

native.on('changed', load);
paint();
load();
