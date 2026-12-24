// settings.js — the settings panel (index.html .settings) and its tabs, moved
// out of agent.js: Config and Features (settings-config.js), Classes
// (classes.js), Coding agents (harness-catalog.js), Skills
// (settings-skills.js), MCP (settings-mcp.js), and a conversation's Memory and
// Files, which agent.js hands in.
import { esc } from '/vendor/bx-kit.js';
import { tabConfig, tabFeatures } from './settings-config.js';
import { tabClasses } from './classes.js';
import { tabHarnesses } from './harness-catalog.js';
import { tabSkills } from './settings-skills.js';
import { tabMcp } from './settings-mcp.js';

const $ = (id) => document.getElementById(id);
const errBox = (e) => `<div class="err">${esc(e && e.message ? e.message : e)}</div>`;

/**
 * makeSettings(app, tabs): the panel. tabs: {name: (box) => …}, tabs drawn by
 * the page itself (a conversation's). Answers {open(tab?), close(), shown,
 * tab, redraw(), sync()}: sync shows the tabs the person may use (app.me).
 */
export function makeSettings(app, tabs) {
  let shown = false;
  let activeTab = 'config';
  const fns = { config: (b) => tabConfig(b, app), features: tabFeatures, classes: (b) => tabClasses(b, app), harnesses: (b) => tabHarnesses(b, app),
    skills: tabSkills, mcp: (b) => tabMcp(b, app), ...tabs };
  function syncTabs() {
    document.querySelectorAll('#tabs .tab[data-tab]').forEach((b) => b.classList.toggle('on', b.dataset.tab === activeTab));
  }
  // someone who isn't a manager has a conversation's Memory and Files (opened from it) and MCP: their own MCP servers (mcp-direct.js)
  const allowed = (tab) => app.me.manager || tab === 'mcp' || tab === 'memory' || tab === 'files';
  function sync() {
    document.querySelectorAll('#tabs .tab[data-tab]').forEach((b) => { b.hidden = !allowed(b.dataset.tab); });
    if (!allowed(activeTab)) activeTab = 'mcp';
    syncTabs();
  }
  function open(tab) {
    shown = true;
    if (tab) activeTab = tab;
    else if (!app.me.manager) activeTab = 'mcp'; // the gear: someone who isn't a manager opens their MCP servers
    if (!allowed(activeTab)) activeTab = 'mcp';
    $('settings').hidden = false;
    syncTabs();
    draw();
  }
  function close() { shown = false; $('settings').hidden = true; }
  async function draw() {
    const fn = fns[activeTab] || fns.config;
    // Each opening of a tab draws into a box of its own: a tab whose loads land after another was opened (Config
    // reads the models; a click on Coding agents meanwhile) writes into a box no longer in the page — it used to
    // draw over the tab opened after it.
    const box = document.createElement('div');
    box.className = 'tabbox';
    box.innerHTML = '<div class="empty">loading…</div>';
    $('sbd').replaceChildren(box);
    try { await fn(box); } catch (e) { if (box.isConnected) box.innerHTML = errBox(e); }
  }
  $('gear').onclick = () => (shown ? close() : open());
  $('settings-close').onclick = close;
  document.querySelectorAll('#tabs .tab[data-tab]').forEach((b) => b.onclick = () => { activeTab = b.dataset.tab; syncTabs(); draw(); });
  return { open, close, sync, redraw: draw, get shown() { return shown; }, get tab() { return activeTab; } };
}
