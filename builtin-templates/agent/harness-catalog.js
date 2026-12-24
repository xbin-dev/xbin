// harness-catalog.js — Settings → Coding agents on the web (D147 §4.3.10),
// for the tile's managers: each coding agent GET /harnesses lists — whether
// it could be started and why not, the sandbox managers and images that have
// it, the sandboxes it was found or signed in on, the classes that allow it
// (Settings → Classes changes which), its modes and sign-in command — and
// checking a running sandbox now (?probe=). What it says is model/
// harness-manage.js; the app draws the same from native/harness-catalog.js.
//
// Above it, Coding-agent sign-ins (D179): your own saved sign-ins (GET
// /prefs/harness-signins — a person's own partition only; elsewhere it says
// why there are none), a line each: whose, what it is, its state, the
// default; Make default, Rename, Forget, and one form that takes a key or
// token (the field emptied as it is sent; the backend keeps it, nothing
// draws it). What it says is model/harness-signins.js.
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { catalogRows, probeTargets, modesWords } from './model/harness-manage.js';
import { signinGroups, keyFor } from './model/harness-signins.js';
import { docOf } from './model/settings.js';
import { facts } from './facts.js';
import { pageTpl, groupTpl } from './settings-ui.js';

const newSt = () => ({ ref: '', busy: false, msg: '', sbusy: '', serr: '', smsg: '', add: '', env: '' });

/** pageHarnesses draws the page: the catalog, the sandboxes and the sign-ins read afresh. */
export async function pageHarnesses(box, { app, onPaint }) {
  const st = newSt();
  await Promise.all([app.harness.load(), app.sbx.load(true), app.harness.loadSignins()]);
  const draw = () => { if (box.isConnected) render(pageTpl('harnesses', html`${signinsTpl(st, app, draw)}${catalogTpl(st, app, draw)}`, {
    tip: 'Claude Code, Codex, Gemini CLI and opencode answer a conversation from a coding sandbox, in place of this agent’s own model.' }), box); };
  onPaint(box, draw);
  draw();
}

function catalogTpl(st, app, draw) {
  const rows = catalogRows(app.harness.catalog, app.sbx.list, app.classes);
  const targets = probeTargets(app.sbx.list);
  if (!targets.some((t) => t.ref === st.ref)) st.ref = targets.length ? targets[0].ref : '';
  const check = async () => {
    st.busy = true; st.msg = ''; draw();
    await app.harness.load(st.ref);
    st.busy = false;
    st.msg = app.harness.error ? '' : `checked ${targets.find((t) => t.ref === st.ref)?.name || st.ref}`;
    draw();
  };
  const fact = (label, v) => (v ? html`<div class="hfact"><span class="muted">${label}</span><span>${v}</span></div>` : nothing);
  const look = targets.length ? html`<span class="sp"></span><span class="muted" id="hc-msg" role="status">${st.msg}</span>
    <select id="hc-ref" aria-label="Running sandbox" @change=${(e) => { st.ref = e.target.value; }}>${targets.map((t) => html`<option value=${t.ref} .selected=${t.ref === st.ref}>${t.name}</option>`)}</select>
    <button class="btn ghost btnsm" id="hc-check" ?disabled=${st.busy} data-tip="Look for each of them in this sandbox now." @click=${check}>${st.busy ? 'Checking…' : 'Check'}</button>` : nothing;
  return groupTpl('Available', html`${app.harness.error ? html`<div class="err" role="alert">${app.harness.error}</div>` : nothing}
    ${rows.map((r) => html`<div class="hrow" data-harness=${r.id}>
      <div class="hhd"><span class="kind">${r.mono}</span><b>${r.name}</b>
        <span class="sst ${r.available ? 'ok' : 'warn'}"><bx-icon name=${r.available ? 'ok' : 'warning'}></bx-icon> ${r.available ? 'available' : r.why || 'not available'}</span></div>
      <div class="hfacts">${fact('Images', r.images.length ? facts(r.images.map((i) => i.label)) : 'none has it')}
        ${fact('Sandboxes', r.sandboxes.length ? facts(r.sandboxes.map((s) => html`<span class="sst ${s.tone}" data-ref=${s.ref}>${s.name}: ${s.label}</span>`)) : 'not looked for')}
        ${fact('Classes', r.classes.length ? r.classes.join(', ') : 'none')}
        ${fact('Modes', facts(modesWords(r)))}
        ${fact('Sign-in', r.login ? html`<span class="mono">${r.login}</span>` : '')}
        ${fact('Options', r.options.join(', '))}</div></div>`)}`, { note: look, id: 'hcat', doc: 'harnesses',
    tip: 'One can be started when a sandbox manager’s image has it and a class with the Coding agents tool lets a sandbox reach a network.' });
}

// --- Coding-agent sign-ins (D179) -----------------------------------------------------

/** openSignins shows Coding-agent sign-ins in a dialog of its own — for
 * everyone (the settings' page is the managers'): #hctl's Account section and the
 * sign-in card open it. */
export async function openSignins(app) {
  let dlg = document.getElementById('hsdlg');
  if (!dlg) {
    dlg = Object.assign(document.createElement('dialog'), { id: 'hsdlg', className: 'dlg hsdlg' });
    document.body.append(dlg);
  }
  const st = newSt();
  const draw = () => render(html`<div class="dlg-bd">${signinsTpl(st, app, draw)}</div>
    <div class="dlg-ft"><button class="btn" id="hsdlg-close" @click=${() => dlg.close()}>Close</button></div>`, dlg);
  draw();
  if (!dlg.open) dlg.showModal();
  await app.harness.loadSignins();
  draw();
}

function signinsTpl(st, app, draw) {
  const s = app.harness.signins;
  const act = async (what, fn) => {
    st.sbusy = what; st.serr = ''; st.smsg = '';
    draw();
    try { st.smsg = (await fn()) || ''; } catch (e) { st.serr = e.message; }
    st.sbusy = '';
    draw();
  };
  const group = (body) => groupTpl('Coding-agent sign-ins', body, { id: 'hsignins', doc: 'harnesses',
    tip: 'Kept in your vault, never copied into a sandbox. They are handed to a coding agent only in your own conversations, in a sandbox no one else uses.' });
  if (!s.loaded) return group(html`<div class="sgrey" role="status" aria-label="Loading"><i style="width:60%"></i><i style="width:44%"></i></div>`);
  if (!s.available) return group(html`<div class="snone" id="hs-none">No saved sign-ins here: ${s.why || 'they live only in your own space'}.</div>`);
  const groups = signinGroups(s);
  const rename = (g, r) => act(`rename:${r.id}`, async () => {
    const name = prompt(`Rename ${r.name} (${g.name})`, r.name);
    if (name == null || !name.trim() || name.trim() === r.name) return '';
    await app.harness.updateSignin(r.id, { name: name.trim() });
    return `Renamed to ${name.trim()}.`;
  });
  const forget = (g, r) => act(`forget:${r.id}`, async () => {
    if (!confirm(`Forget ${r.name} (${g.name})? It is deleted from your vault, and the coding agents using it stop now; the next message starts them without it.`)) return '';
    const n = ((await app.harness.forgetSignin(r.id)) || {}).stopped;
    return `Forgot ${r.name}.${n ? ` ${n} coding agent${n === 1 ? '' : 's'} stopped.` : ''}`;
  });
  const row = (g, r) => html`<div class="srow hsrow" data-id=${r.id} data-harness=${g.harness}>
    <span class="hsof">${g.name}</span><span class="nm">${r.name}</span>${r.isDefault ? html`<span class="badge">default</span>` : nothing}
    <span class="grow what">${r.what}</span><span class="st ${r.status.tone}">${r.status.text}</span>
    ${r.isDefault ? nothing : html`<button class="btn btnsm ghost" data-act="default" ?disabled=${!!st.sbusy} data-tip="New conversations use it."
      @click=${() => act(`default:${r.id}`, async () => { await app.harness.updateSignin(r.id, { default: true }); return ''; })}>Make default</button>`}
    <button class="btn btnsm ghost" data-act="rename" ?disabled=${!!st.sbusy} @click=${() => rename(g, r)}>Rename</button>
    <button class="btn btnsm ghost dng" data-act="forget" ?disabled=${!!st.sbusy} @click=${() => forget(g, r)}>Forget</button></div>`;
  // one form for them all. The secret is read from its field as it is sent and the field emptied at once
  const g = groups.find((x) => x.harness === st.add) || groups[0];
  const add = (e) => {
    e.preventDefault();
    const f = e.target, field = f.querySelector('input[type=password]'), secret = field.value;
    field.value = '';
    const name = f.querySelector('input[name=name]').value.trim();
    if (!secret) return;
    if (!st.env && !keyFor(s, g.harness, secret)) { st.serr = 'Its prefix is no known key’s: pick which key it is.'; draw(); return; }
    act('add', async () => {
      const r = await app.harness.saveSignin({ harness: g.harness, name, secret, env: st.env });
      f.querySelector('input[name=name]').value = '';
      return `Saved ${r.signin.name} for ${g.name}.`;
    });
  };
  return group(html`${groups.flatMap((x) => x.rows.map((r) => row(x, r)))}
    ${groups.some((x) => x.rows.length) ? nothing : html`<div class="snone">None saved.</div>`}
    ${g ? html`<form class="hsadd" @submit=${add}>
      <select name="harness" aria-label="Coding agent" @change=${(e) => { st.add = e.target.value; st.env = ''; draw(); }}>${groups.map((x) => html`<option value=${x.harness} .selected=${x === g}>${x.name}</option>`)}</select>
      <input name="name" maxlength="40" placeholder="name, e.g. Work" aria-label="Its name">
      <input type="password" autocomplete="off" spellcheck="false" placeholder="key or token" aria-label=${`A key or token for ${g.name}`} data-tip=${`${g.keys.map((k) => k.label).join(' or ')}.`}>
      ${g.keys.length > 1 ? html`<select name="env" aria-label="Which key" @change=${(e) => { st.env = e.target.value; }}>
        <option value="">by its prefix</option>${g.keys.map((k) => html`<option value=${k.env} .selected=${st.env === k.env}>${k.label}</option>`)}</select>` : nothing}
      <button class="btn ghost btnsm" ?disabled=${!!st.sbusy}>${st.sbusy === 'add' ? 'Saving…' : 'Save sign-in'}</button></form>` : nothing}
    ${st.serr ? html`<div class="err" id="hs-err" role="alert">${st.serr}</div>` : nothing}
    ${st.smsg ? html`<div class="muted" id="hs-msg" role="status">${st.smsg}</div>` : nothing}`);
}

const CSS = `
  .hrow { padding: 6px 0; border-bottom: 1px solid var(--bx-border); }
  .hrow .hhd { display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: center; min-height: 24px; }
  .hrow .sst { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
  .hrow .hfacts { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(360px, 100%), 1fr)); gap: 2px 24px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
  .hrow .hfact { display: grid; grid-template-columns: 76px minmax(0, 1fr); gap: 8px; overflow-wrap: anywhere; }
  .bx #hc-ref { max-width: 200px; min-height: 24px; padding: 0 4px; text-transform: none; }
  #hcat > h3 .muted, #hcat > h3 select, #hcat > h3 .btn { text-transform: none; letter-spacing: var(--bx-tracking-ui); font: var(--bx-font); }
  .hsdlg .dlg-bd { min-width: min(560px, 88vw); }
  .hsdlg { width: min(860px, 94vw); }
  .hsrow .hsof { flex: none; width: 104px; color: var(--bx-muted); }
  .hsadd { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin: 8px 0 4px; }
  .bx .hsadd input[name=name] { width: 9em; }
  .bx .hsadd input[type=password] { flex: 1 1 12em; min-width: 0; }
  .bx .hsadd select[name=env] { width: 9em; }
`;
if (!document.getElementById('harness-catalog-css')) {
  document.head.append(Object.assign(document.createElement('style'), { id: 'harness-catalog-css', textContent: CSS }));
}
