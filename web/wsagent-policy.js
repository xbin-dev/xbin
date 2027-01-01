/**
 * <bx-wsagent-policy> — what people's workspace agents may reach of the web
 * and of MCP servers, as a workspace admin sets it (D239;
 * /docs/protocol/delegation.md §Web and MCP): the workspace agent's card
 * on /xbin/system shows it. Read with GET /api/xbin/delegate/workspace and
 * written with PUT (`web: {mode, allow, deny}`, `mcp: {mode}`), with the
 * admin's own session. What the host's file holds (the workspaceAgent key
 * of XBIN_LLM_CONFIG: its web and mcp) is shown as "Set by your host": a
 * mode there is a ceiling — narrowed here, never widened — and its lists
 * hold beside these; unlike the switch and who gets an agent, which the
 * same key locks outright. Each person still turns each one on for their
 * own agent, in their agent's Preferences. With MCP at "listed" the card
 * holds the outside servers' list (<bx-wsagent-mcp-servers>, D240): Save
 * sends it whole, its secrets only where one was typed. The card also
 * holds the agent's context budget (D246: contextBudget; budgetWords) — how
 * much of a conversation an agent sends its model again with each call,
 * never a spend limit — and whether admin changes an agent proposed ask for
 * the password before they are applied (D470: planPassword, off by itself).
 */
import { LitElement, html, css, nothing } from '/vendor/lit-all.min.js';
import '/vendor/wsagent-mcp-servers.js';

const req = async (path, init = {}) => {
  const r = await fetch(`/api/xbin${path}`, { ...init, headers: { Accept: 'application/json', ...(init.body ? { 'Content-Type': 'application/json' } : {}) } });
  return { status: r.status, ok: r.ok, body: (await r.json().catch(() => ({}))) ?? {} };
};

const RANK = { off: 0, read: 1, full: 2, tiles: 1, listed: 2 };
const outside = (list) => { const n = Array.isArray(list) ? list.length : 0; return n === 1 ? 'the one outside server listed' : `the ${n} outside servers listed`; };
const lines = (s) => [...new Set(String(s || '').split(/[\s,]+/).map((x) => x.trim()).filter(Boolean))];

/** policyWords(view): what the card says of the policy in force — pure, for the harness and the node test. */
export function policyWords(v) {
  const pol = (v && v.policy) || {}, locks = (v && v.locks) || {}, host = (v && v.host) || {};
  const web = pol.web || {}, mcp = pol.mcp || {};
  const ceiling = (k) => (locks[k] && locks[k].ceiling != null ? String(locks[k].ceiling) : '');
  const LABEL = { off: 'Off', read: 'Read web pages', tiles: 'The MCP tiles of this workspace', listed: 'The MCP tiles, and the servers listed here' };
  const capped = (k) => (ceiling(k) ? `Set by your host: at most “${LABEL[ceiling(k)] || ceiling(k)}”. You can narrow it here, not widen it.` : '');
  return {
    web: web.mode === 'read' ? 'People’s agents may read web pages (each person turns it on for their own).' : 'People’s agents can’t read the web.',
    mcp: mcp.mode === 'listed' ? `People’s agents may use the MCP tiles of this workspace they can reach and ${outside(mcp.servers)} (each person turns it on).`
      : mcp.mode === 'tiles' ? 'People’s agents may use the MCP tiles of this workspace they can reach (each person turns it on).' : 'People’s agents can’t use MCP tools.',
    serversByHost: !!mcp.serversByHost,
    webCeiling: ceiling('web.mode'), mcpCeiling: ceiling('mcp.mode'), webCapped: capped('web.mode'), mcpCapped: capped('mcp.mode'),
    hostSets: !!(host.web || host.mcp),
    hostAllow: web.hostAllow || [], hostDeny: web.hostDeny || [],
    byHost: { web: !!web.byHost, mcp: !!mcp.byHost },
  };
}

/** budgetWords(view): the context budget as the card says it (D246) — pure, for the harness and the node test. */
export function budgetWords(v) {
  const b = (v && v.budget) || {}, n = (x) => Number(x || 0).toLocaleString('en-US');
  const k = (x) => (x >= 1000 ? `${Math.round(x / 1024)}k` : String(x));
  const model = b.model ? `${b.model}: ${b.window ? `${k(b.window)} window` : 'its window isn’t known'} → keeps up to ${n(b.keeps)} tokens` : '';
  return {
    setting: b.setting || 0, def: b.default || 1000000, min: b.min || 32000, max: b.max || 10000000,
    model, host: b.byHost ? 'Set by your host: this is the most it allows — you can set less.' : '',
    note: `How much of a conversation an agent sends its model again with each call. Each model keeps at most what its window allows, ${n(b.margin || 64000)} tokens below it; past that, the oldest parts are folded away. It is not a spend limit: each person’s usage and quotas are, on the LLM connector.`,
  };
}

export class BxWsagentPolicy extends LitElement {
  static properties = { _v: { state: true }, _draft: { state: true }, _busy: { state: true }, _err: { state: true }, _saved: { state: true } };
  static styles = css`
    :host { display: block; }
    h3 { font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); color: var(--bx-muted, #A3A6B6);
      text-transform: uppercase; letter-spacing: 0.04em; margin: 16px 0 4px; }
    .small { font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .muted { color: var(--bx-muted, #A3A6B6); }
    .mono { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
    fieldset { border: 0; margin: 0 0 8px; padding: 0; display: flex; flex-direction: column; gap: 4px; min-width: 0; }
    legend { padding: 0; margin-bottom: 4px; font-weight: 600; }
    label { display: flex; gap: 8px; align-items: flex-start; }
    label input { margin-top: 3px; }
    label.off { opacity: .55; }
    textarea { box-sizing: border-box; width: 100%; min-height: 56px; font: inherit; font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em);
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); padding: 4px 8px; }
    input[data-field=budget] { box-sizing: border-box; max-width: 16em; min-height: var(--bx-control-h, 28px); font: inherit; font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em);
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); padding: 0 8px; }
    .tag { display: inline-block; padding: 0 6px; margin-left: 6px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); color: var(--bx-muted, #A3A6B6); }
    .row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-top: 8px; }
    button { box-sizing: border-box; min-height: var(--bx-control-h, 28px); font: inherit; letter-spacing: inherit; padding: 0 12px; font-weight: 600; cursor: pointer;
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); }
    button:hover { background: var(--bx-hover, #2A2B34); }
    .banner { border: 1px solid var(--bx-danger, #FF7A7A); border-radius: var(--bx-radius, 2px); padding: 8px 12px; margin: 8px 0; background: var(--bx-danger-bg, #3A2B32); overflow-wrap: anywhere; }
    .ok { color: var(--bx-ok, #A3CF5E); }
    :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); }
  `;

  constructor() { super(); this._v = null; this._draft = null; this._busy = false; this._err = ''; this._saved = false; }
  connectedCallback() { super.connectedCallback(); this._load(); }

  /** The test surface (hack/ui-harness): what the card shows and sets. */
  testApi() {
    return { view: () => this._v, draft: () => this._draft, set: (d) => { this._draft = { ...this._draft, ...d }; }, save: () => this._save(), reload: () => this._load() };
  }

  async _load() {
    const r = await req('/delegate/workspace');
    if (!r.ok) { this._err = r.body.error || `error ${r.status}`; return; }
    this._v = r.body;
    const w = r.body.web || {}, m = r.body.mcp || {};
    this._draft = { web: w.mode || 'off', allow: (w.allow || []).join('\n'), deny: (w.deny || []).join('\n'), mcp: m.mode || 'off',
      budget: r.body.contextBudget ? String(r.body.contextBudget) : '', password: !!r.body.planPassword };
    this._was = { ...this._draft };
  }

  /** _body(): only what the admin changed — a setting the host holds and they left alone is never sent (409). */
  _body() {
    const d = this._draft, was = this._was || {}, web = {}, body = {};
    if (d.web !== was.web) web.mode = d.web;
    if (lines(d.allow).join() !== lines(was.allow).join()) web.allow = lines(d.allow);
    if (lines(d.deny).join() !== lines(was.deny).join()) web.deny = lines(d.deny);
    if (Object.keys(web).length) body.web = web;
    if (d.mcp !== was.mcp) body.mcp = { mode: d.mcp };
    const servers = this.renderRoot && this.renderRoot.querySelector('bx-wsagent-mcp-servers');
    const list = servers && servers.changes(); // the outside servers (D240): the whole list, when it changed
    if (list) body.mcp = { ...(body.mcp || {}), servers: list };
    if (String(d.budget || '').trim() !== String(was.budget || '').trim()) { // the context budget (D246): empty is the default again
      const t = String(d.budget || '').replace(/[\s,_]/g, '');
      body.contextBudget = t ? Number(t) : null;
    }
    if (d.password !== was.password) body.planPassword = d.password; // admin changes ask for the password (D470)
    return body;
  }

  async _save() {
    if (this._busy || !this._draft) return;
    this._busy = true; this._err = ''; this._saved = false;
    const body = this._body();
    if (!Object.keys(body).length) { this._busy = false; this._saved = true; return; }
    const r = await req('/delegate/workspace', { method: 'PUT', body: JSON.stringify(body) });
    this._busy = false;
    if (!r.ok) { this._err = r.body.error || `error ${r.status}`; return; }
    this._saved = true;
    await this._load();
    await this.updateComplete;
    this.renderRoot.querySelector('bx-wsagent-mcp-servers')?.saved();
  }

  /** the outside servers the card shows: the host's when its file names them, else the admin's own */
  _servers() {
    const v = this._v || {};
    return (v.policy && v.policy.mcp && v.policy.mcp.serversByHost ? v.policy.mcp.servers : v.mcp && v.mcp.servers) || [];
  }

  _budget() {
    const b = budgetWords(this._v);
    return html`<h3>Context budget ${this._v.locks && this._v.locks.contextBudget ? html`<span class="tag" data-host="contextBudget">Set by your host</span>` : nothing}</h3>
      <div class="small muted">${b.note}</div>
      <label class="small" style="flex-direction:column;gap:2px;margin-top:6px">Tokens a conversation keeps <span class="muted">(${b.min.toLocaleString('en-US')} to ${b.max.toLocaleString('en-US')}; empty: the default, ${b.def.toLocaleString('en-US')})</span>
        <input data-field="budget" inputmode="numeric" .value=${this._draft.budget} placeholder=${String(b.setting || b.def)}
          @input=${(e) => { this._draft = { ...this._draft, budget: e.target.value }; this._saved = false; }}></label>
      ${b.host ? html`<div class="small muted" data-capped="budget">${b.host}</div>` : nothing}
      ${b.model ? html`<div class="small" data-budget-model>This model — ${b.model}.</div>` : nothing}`;
  }

  _mode(name, value, label, note, { ceiling = '', notYet = false, locked = false } = {}) {
    const past = ceiling && RANK[value] > RANK[ceiling];
    const off = notYet || locked || past;
    return html`<label class=${off ? 'off' : ''}><input type="radio" name=${name} .value=${value} .checked=${this._draft[name] === value} ?disabled=${off}
        @change=${() => { this._draft = { ...this._draft, [name]: value }; }}>
      <span>${label}${notYet ? html`<span class="tag">not available yet</span>` : past ? html`<span class="tag">past what your host allows</span>` : nothing}
        ${note ? html`<div class="small muted">${note}</div>` : nothing}</span></label>`;
  }

  render() {
    if (!this._v || !this._draft) return this._err ? html`<div class="banner" role="alert">${this._err}</div>` : html`<div class="small muted">Reading…</div>`;
    const w = policyWords(this._v);
    const locked = false; // (nothing here is locked outright: a mode the host sets is a ceiling)
    // a setting the host's file holds (locks: a mode's ceiling); its lists hold beside the admin's
    const hostMark = (k) => ((this._v.locks && this._v.locks[k]) || (k === 'web.allow' && w.hostAllow.length) || (k === 'web.deny' && w.hostDeny.length)
      ? html`<span class="tag" data-host=${k}>Set by your host</span>` : nothing);
    return html`
      <h3>The web and MCP tools</h3>
      <div class="small muted">Off until you turn them on here, and then each person turns them on for their own agent in its Preferences. An organisation can keep its data off the web, or from MCP servers outside it, in its agent rules.</div>
      ${w.hostSets ? html`<div class="small" data-host-note>Your host’s file sets some of these. A mode it sets is the most you can choose — you can always narrow it — unlike workspace agents on or off and who gets one, which it locks outright when it sets them.</div>` : nothing}
      <fieldset role="radiogroup" data-field="web"><legend>Reading the web ${hostMark('web.mode')}</legend>
        ${this._mode('web', 'off', 'Off', '', { locked })}
        ${this._mode('web', 'read', 'Read web pages', 'A GET of an address, through xbin: nothing sent but the address, no sign-in, public addresses only. A conversation that holds an organisation’s data asks its person for each page.', { ceiling: w.webCeiling, locked })}
        ${this._mode('web', 'full', 'Send to the web', 'Forms, sign-ins and requests with a body.', { notYet: true })}
        ${w.webCapped ? html`<div class="small muted" data-capped="web">${w.webCapped}</div>` : nothing}
      </fieldset>
      <label class="small" style="flex-direction:column;gap:2px">Only these sites <span class="muted">(one per line — example.com is it and the names under it; empty: any public site)</span> ${hostMark('web.allow')}
        <textarea data-field="allow" ?disabled=${locked} .value=${this._draft.allow} @input=${(e) => { this._draft = { ...this._draft, allow: e.target.value }; }}></textarea></label>
      ${w.hostAllow.length ? html`<div class="small muted">Your host allows only: <span class="mono">${w.hostAllow.join(', ')}</span></div>` : nothing}
      <label class="small" style="flex-direction:column;gap:2px;margin-top:6px">Never these sites ${hostMark('web.deny')}
        <textarea data-field="deny" ?disabled=${locked} .value=${this._draft.deny} @input=${(e) => { this._draft = { ...this._draft, deny: e.target.value }; }}></textarea></label>
      ${w.hostDeny.length ? html`<div class="small muted">Your host never allows: <span class="mono">${w.hostDeny.join(', ')}</span></div>` : nothing}
      <fieldset role="radiogroup" data-field="mcp" style="margin-top:10px"><legend>MCP tools ${hostMark('mcp.mode')}</legend>
        ${this._mode('mcp', 'off', 'Off', '', { locked })}
        ${this._mode('mcp', 'tiles', 'The MCP tiles of this workspace', 'Tiles that serve MCP, as each person, on the tiles they can reach. Each tool asks its person the first time.', { ceiling: w.mcpCeiling, locked })}
        ${this._mode('mcp', 'listed', 'The MCP tiles, and servers listed here', 'Servers outside the workspace, by address: xbin signs in to each with the secret you set and makes every call itself. Each tool asks its person the first time.', { ceiling: w.mcpCeiling, locked })}
        ${w.mcpCapped ? html`<div class="small muted" data-capped="mcp">${w.mcpCapped}</div>` : nothing}
        ${this._draft.mcp === 'listed' || this._servers().length ? html`<bx-wsagent-mcp-servers .servers=${this._servers()} ?locked=${w.serversByHost}
          @change=${() => { this._saved = false; }}></bx-wsagent-mcp-servers>` : nothing}
      </fieldset>
      <div class="small muted" data-in-force>${w.web} ${w.mcp}</div>
      ${this._budget()}
      <h3>Admin changes an agent proposes</h3>
      <label><input type="checkbox" data-field="password" .checked=${this._draft.password}
        @change=${(e) => { this._draft = { ...this._draft, password: e.target.checked }; this._saved = false; }}><span>Ask for the password before they are applied</span></label>
      ${this._err ? html`<div class="banner" role="alert">${this._err}</div>` : nothing}
      <div class="row"><button data-save ?disabled=${locked || this._busy} @click=${() => this._save()}>Save</button>${this._saved ? html`<span class="small ok" role="status">Saved</span>` : nothing}</div>`;
  }
}
if (!customElements.get('bx-wsagent-policy')) customElements.define('bx-wsagent-policy', BxWsagentPolicy);
