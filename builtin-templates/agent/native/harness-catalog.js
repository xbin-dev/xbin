// native/harness-catalog.js — Settings → Coding agents in the native view
// (D147 §4.3.10), for the tile's managers: each coding agent GET
// /harnesses lists — whether it could be started and why not, the sandbox
// managers and images that have it, the sandboxes it was found or signed in
// on, the classes that allow it, its modes and sign-in command — and
// checking a running sandbox now (?probe=). A page of the settings' sheet
// ({kind: 'harnesses'}, native/settings.js pushes it) drawn through the
// `screen` seam. What it says is model/harness-manage.js; the web's
// harness-catalog.js draws the same page. It leads to your own saved
// sign-ins (native/harness-signins.js).
import { html, repeat, nothing } from '/vendor/xb-native.js';
import { ext } from './ext.js';
import { ctx, guard } from './ui.js';
import { docOf } from '../model/settings.js';
import { catalogRows, probeTargets, modesWords } from '../model/harness-manage.js';
import { openSignins } from './harness-signins.js';

function catalogScreen(s) {
  const app = ctx.app;
  if (!s.loaded) {
    s.loaded = true;
    Promise.all([app.harness.load(), app.sbx.load(true)]).finally(() => ctx.paint());
  }
  const rows = catalogRows(app.harness.catalog, app.sbx.list, app.classes);
  const targets = probeTargets(app.sbx.list);
  const check = (t) => guard(async () => {
    s.busy = t.ref; s.msg = '';
    ctx.paint();
    try { await app.harness.load(t.ref); } finally { s.busy = ''; }
    s.msg = app.harness.error ? '' : `checked ${t.name}`;
  });
  const fact = (title, words) => html`<row title=${title} subtitle=${words}/>`;
  return html`<screen title="Coding agents" style="list" refreshable @refresh=${guard(() => Promise.all([app.harness.load(), app.sbx.load(true)]))}>
    ${app.harness.error ? html`<section><notice tone="danger" text=${app.harness.error}/></section>` : nothing}
    <section><row title="Coding-agent sign-ins" icon="key" nav @tap=${openSignins}/></section>
    <section title="Available" tip=${{ text: 'One can be started when a sandbox manager’s image has it and a class with the Coding agents tool lets a sandbox reach a network.', doc: docOf('harnesses') }}>
      ${rows.length ? repeat(rows, (r) => r.id, (r) => html`<disclosure title=${r.name}>
          ${fact('Images', r.images.length ? r.images.map((i) => i.label).join(', ') : 'none has it')}
          ${fact('Sandboxes', r.sandboxes.length ? r.sandboxes.map((x) => `${x.name}: ${x.label}`).join(', ') : 'not looked for')}
          ${fact('Classes', r.classes.length ? r.classes.join(', ') : 'none')}
          ${fact('Modes', modesWords(r).join(', '))}
          ${r.login ? html`<row title="Sign-in" subtitle=${r.login} mono="subtitle"/>` : nothing}
          ${r.options.length ? fact('Options', r.options.join(', ')) : nothing}
        </disclosure>
        <row title=${r.available ? 'available' : r.why || 'not available'} icon=${r.available ? 'check' : 'warning'} tone=${r.available ? 'ok' : 'warn'}/>`) : html`<progress label="Loading…"/>`}
    </section>
    ${targets.length ? html`<section title="Check a running sandbox" badge=${s.msg || nothing}>
      ${repeat(targets, (t) => t.ref, (t) => html`<button icon="search" ?busy=${s.busy === t.ref} @tap=${check(t)}>${t.name}</button>`)}
    </section>` : nothing}
  </screen>`;
}

ext.register({ screen: (s) => (s.kind === 'harnesses' ? catalogScreen(s) : null) });
