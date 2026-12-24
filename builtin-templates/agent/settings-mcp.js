// settings-mcp.js — Settings → MCP: the servers bound to the agent's mcp
// slot, a partitioned instance's static ones (partition-ui.js), and the ones
// connected by URL (mcp-direct.js), which is what someone who isn't a manager
// has here: their own.
import { html, render, nothing } from '/vendor/lit-all.min.js';
import * as actions from './model/actions.js';
import { pageTpl, groupTpl } from './settings-ui.js';
import { mountStaticMcp } from './partition-ui.js';
import { mountDirectMcp } from './mcp-direct.js';

const TIP = 'Tools for the agent, from other tiles and from the web. The model sees them as mcp:<server>:<tool>.';

export async function pageMcp(box, { app }) {
  // xbin.iface('mcp') is null, or {multi, endpoints: [...]}: the multi:true http interface
  const eps = globalThis.xbin?.iface?.('mcp')?.endpoints || [];
  render(pageTpl('mcp', html`<div id="mcp-bound">${groupTpl('Bound tiles', eps.length ? eps.map((e) => html`<div class="srow"><span class="nm mono">${e.provider || e.instance || e.service || ''}</span>
      <span class="grow mono" data-tip=${e.url || nothing}>${e.url || ''}</span></div>`)
    : html`<div class="snone" id="mcp-none">None bound to <span class="mono">mcp</span>.</div>`, { doc: 'mcp', tip: 'MCP tiles of this workspace. Bind one to the mcp slot in this tile’s Interfaces.' })}</div>
    <div id="mcp-more"></div>`, { tip: TIP }), box);
  const more = box.querySelector('#mcp-more');
  if (app.me.manager) mountStaticMcp(more, actions.getConfig);
  await mountDirectMcp(more);
}
