// settings-mcp.js — the settings panel's MCP tab: the bound providers, a
// partitioned instance's static servers (partition-ui.js), the servers
// connected by URL (mcp-direct.js); moved out of agent.js.
import { esc } from '/vendor/bx-kit.js';
import * as actions from './model/actions.js';
import { mountStaticMcp } from './partition-ui.js';
import { mountDirectMcp } from './mcp-direct.js'; // servers connected by URL

// MCP tab: read-only status of the bound MCP providers (the multi:true `mcp`
// http interface). xbin.iface('mcp') is null, or {multi, endpoints:[...]}.
export async function tabMcp(bd, app) {
  const mcp = (window.xbin && xbin.iface) ? xbin.iface('mcp') : null;
  const eps = (mcp && mcp.endpoints) || [];
  bd.innerHTML = `<div class="sec"><h4>MCP providers</h4>
    ${eps.length ? `<table class="tbl"><tr><th>provider</th><th>endpoint</th></tr>
      ${eps.map((e) => `<tr><td class="mono">${esc(e.provider || e.instance || e.service || '')}</td>
        <td class="mono muted">${esc(e.url || '')}</td></tr>`).join('')}</table>
      <div class="hint">Their tools are offered to the model as <span class="mono">mcp:&lt;server&gt;:&lt;tool&gt;</span>.</div>`
      : `<div class="hint">No MCP servers bound. Bind one or more MCP-providing components in this
         component's <b>Interfaces</b> tab (slot <span class="mono">mcp</span>); their tools then become
         available to the agent.</div>`}
  </div>`;
  if (app.me.manager) mountStaticMcp(bd, actions.getConfig); // a partitioned instance's static servers (partition-ui.js); nothing unpartitioned
  await mountDirectMcp(bd); // servers connected by URL: yours, and everyone's (mcp-direct.js)
}
