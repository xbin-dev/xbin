// settings-config.js — the settings panel's Config tab (the model tiers, the
// base system prompt, the limits, the behaviour) and its Features tab, moved
// out of agent.js. settings.js opens them.
import { esc } from '/vendor/bx-kit.js';
import * as actions from './model/actions.js';
import { LADDER as EFFORT_LADDER, word as effortWord, configOptions as effortOptions } from './model/effort.js'; // the default effort
import { prettyOf } from './pretty-open.js'; // Show Pretty (D364)

const $ = (id) => document.getElementById(id);
const num = (v) => Number(v) || 0;
let models = [];     // model references from GET /models ({data:[{ref, id, provider}]})
let cfgCache = null; // last GET /config

async function ensureModels(app, force) {
  if (models.length && !force) return;
  await app.loadModels();
  models = ((app.catalog && app.catalog.data) || []).map((x) => x.ref || x.id).filter(Boolean);
}

// Config tab: model tiers + system prompt + limits + behavior. Saves the FULL
// merged config (preserving features/mcp/legacy model) via PUT /config.
export async function tabConfig(bd, app) {
  const c = await actions.getConfig();
  cfgCache = c;
  await ensureModels(app, true);
  const m = c.models || {};
  const opt = (v) => `<option value="">— the provider's default —</option>` +
    models.map((id) => `<option ${id === v ? 'selected' : ''}>${esc(id)}</option>`).join('');
  const provs = ((app.catalog && app.catalog.providers) || []).map((p) => // each provider its own element (index.html's .fact)
    `<span class="fact"><span class="mono">${esc(p.path)}</span> ${p.ok ? '<span class="okmark"><bx-icon name="ok" label="reachable"></bx-icon></span>'
      : `<span class="err"><bx-icon name="error"></bx-icon> ${esc(p.error || 'unreachable')}</span>`}${p.legacy ? ' (by name — bind the llm interface)' : ''}</span>`).join('<span class="fsep"> </span>');
  bd.innerHTML = `
    <div class="sec"><h4>Model tiers</h4>
      <div class="grid4">
        <div class="field"><label>General</label><select id="cf-general">${opt(m.general)}</select></div>
        <div class="field"><label>Code</label><select id="cf-code">${opt(m.code)}</select></div>
        <div class="field"><label>Memory</label><select id="cf-memory">${opt(m.memory)}</select></div>
        <div class="field"><label>Vision (VLM)</label><select id="cf-vlm">${opt(m.vlm)}</select></div>
      </div>
      <div class="hint">Empty tier = the provider's preferred model for that job (llm-gw's per-use default).${models.length ? '' : ' (no models listed — bind the agent\'s llm interface to a provider that has a backend)'}</div>
      <div class="grid4"><div class="field"><label for="cf-effort" title="what a new conversation asks of a model that reasons; a conversation's own pick (the composer's chip) and a class's come first">Reasoning effort</label>
        <select id="cf-effort">${effortOptions(c.reasoningEffort).map((w) => `<option value="${esc(w)}" ${w === (c.reasoningEffort || '') ? 'selected' : ''}>${!w ? 'the model\'s own default' : EFFORT_LADDER.includes(w) ? esc(effortWord(w)) : `Custom (${esc(w)})`}</option>`).join('')}</select></div></div>
      <div class="hint">Sent only to a model that reasons, mapped onto its own levels by the LLM connector; new conversations start with it, and each can change it from the composer.</div>
      ${provs ? `<div class="hint">Models from: <span class="facts">${provs}</span></div>` : ''}
    </div>
    <div class="sec"><h4>Base system prompt ${prettyOf('cf-system', 'Base system prompt')}</h4><textarea id="cf-system" rows="5">${esc(c.system || '')}</textarea></div>
    <div class="sec"><h4>Limits</h4><div class="grid4">
      <div class="field"><label title="the prompt size that starts compaction; 0 (or the old default 12000) = 60% of the model's context window, at least 32000">Token budget (0 = from the model)</label><input id="cf-budget" type="number" value="${num(c.tokenBudget)}"></div>
      <div class="field"><label>Max iters / drive</label><input id="cf-iters" type="number" value="${num(c.maxIters)}"></div>
      <div class="field"><label>Tool timeout (s)</label><input id="cf-timeout" type="number" value="${num(c.toolTimeout)}"></div>
      <div class="field"><label for="cf-idle" title="A conversation that has rested this long has its older turns folded into a summary the agent works from, so its next answer doesn't send them all again. It happens when the conversation is next opened or messaged. 1h, 6h, 1d, 7d or another duration such as 90m; empty or off: never">Summarise after it has rested</label><input id="cf-idle" type="text" placeholder="never" value="${esc(c.idleCompactAfter || '')}"></div>
    </div></div>
    <div class="sec"><h4>Subagents, workflows &amp; fairness</h4><div class="grid4">
      ${actions.WF_LIMITS.map(([k, label, def, tip]) => `<div class="field"><label title="${esc(tip)}">${esc(label)}</label>
        <input id="cf-${k}" type="number" min="0" placeholder="${def}" value="${num(c[k]) || ''}"></div>`).join('')}
    </div><div class="hint">Empty = the default shown. The model-call limits apply to the whole tile at once; a subagent's call never takes the last free slot, so a new chat waits for at most one call. In a partitioned agent each person's calls are capped at the per-person limit.</div></div>
    <div class="sec"><h4>Behavior</h4>
      <label class="chk"><input type="checkbox" id="cf-sub" ${c.subagents ? 'checked' : ''}> Subagents (expose <span class="mono">subagent_spawn</span>; forks and workflows need them)</label>
      <label class="chk"><input type="checkbox" id="cf-appr" ${c.approve ? 'checked' : ''}> Require approval before side-effecting tools</label>
    </div>
    <div><button class="btn" id="cf-save">Save config</button> <span class="muted" id="cf-msg"></span></div>`;
  $('cf-save').onclick = async () => {
    const next = {
      ...cfgCache,
      models: { general: $('cf-general').value, code: $('cf-code').value, memory: $('cf-memory').value, vlm: $('cf-vlm').value },
      system: $('cf-system').value,
      tokenBudget: num($('cf-budget').value), maxIters: num($('cf-iters').value), toolTimeout: num($('cf-timeout').value),
      idleCompactAfter: $('cf-idle').value.trim(),
      subagents: $('cf-sub').checked, approve: $('cf-appr').checked, reasoningEffort: $('cf-effort').value,
      ...Object.fromEntries(actions.WF_LIMITS.map(([k]) => [k, num($('cf-' + k).value)])),
    };
    try {
      await actions.saveConfig(next); cfgCache = next;
      $('cf-msg').textContent = 'saved';
      setTimeout(() => { const e = $('cf-msg'); if (e) e.textContent = ''; }, 1500);
    } catch (e) { $('cf-msg').textContent = e.message; }
  };
}

// Features tab: a checkbox per capability. Toggling fetches the current config,
// merges {features:{...}}, and PUTs it back.
export async function tabFeatures(bd) {
  const f = await actions.features();
  const keys = f.keys || [];
  const st = f.features || {};
  bd.innerHTML = `<div class="sec"><h4>Features</h4>
    ${keys.map((k) => `<label class="chk"><input type="checkbox" data-f="${esc(k)}" ${st[k] ? 'checked' : ''}>
      <b title="${esc(k)}">${esc((actions.FEATURES[k] || [k])[0])}</b> <span class="muted" style="font-weight:400">${esc((actions.FEATURES[k] || [])[1] || '')}</span></label>`).join('')}
    <div class="hint">Each toggle merges into the agent's default config.</div></div>`;
  bd.querySelectorAll('[data-f]').forEach((b) => b.onchange = async () => {
    try { cfgCache = await actions.setFeature(b.dataset.f, b.checked); } catch (e) { alert(e.message); }
    tabFeatures(bd);
  });
}
