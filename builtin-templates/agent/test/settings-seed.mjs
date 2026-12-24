// settings-seed.mjs — a manager's agent for the settings dialog's script
// (settings-dialog.mjs): a conversation at work, a config PATCH /config
// merges into as _backend/config_patch.go does, models of two providers,
// skills, classes, coding agents. Each PATCH and GET /config can be held and
// let go in an order the test forces (window.__hold, __release).
import { readFileSync, existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { tileHtml } from './kit.mjs';
import { ORIGIN } from './backend.mjs';
import { harnessSeed } from './harness-fixtures.mjs';

const h = harnessSeed();
const text = (n) => Array.from({ length: n }, (_, i) => `Line ${i + 1}: the export for March is reconciled against the ledger.`).join('\n\n');
export const RUN = { id: 1, title: 'Reconcile the March export', status: 'running', parentId: 0, rootId: 1, activityMs: 1000 };

export const seed = () => ({
  runs: [{ ...RUN }, { id: 2, title: 'Weekly report', status: 'idle', parentId: 0, rootId: 2, activityMs: 900 }],
  views: { 1: { access: 'owner', run: { ...RUN }, messages: [{ id: 1, seq: 1, role: 'user', content: 'Reconcile the March export with the ledger.', created: 1 },
    { id: 2, seq: 2, role: 'assistant', content: text(40), created: 2 }], memory: {}, files: [] } },
  me: { kind: 'user', user: 'dana', level: 'terminal', manager: true, epochMs: 0 },
  models: { object: 'list', defaultModel: 'apps/llm-gw|house/deepseek/deepseek-v4.1-flash-1214',
    data: [['apps/llm-gw', 'house/deepseek/deepseek-v4.1-flash-1214'], ['apps/llm-gw', 'house/moonshot/kimi-k3-0902'], ['apps/llm-gw', 'house/qwen/qwen3.5-vl-32b'],
      ['apps/openrouter', 'openai/gpt-5.4-mini'], ['apps/openrouter', 'google/gemini-3-flash']].map(([provider, id]) => ({ id, provider, ref: `${provider}|${id}` })),
    providers: [{ path: 'apps/llm-gw', ok: true }, { path: 'apps/openrouter', ok: false, error: '401 from openrouter.ai: the key was refused' }] },
  harnesses: h.harnesses, sandboxes: h.sandboxes, sbxManagers: h.sbxManagers, classes: h.classes,
  signins: h.signins,
});

// installed in the page after STUB
export function SETTINGS() {
  const iface = window.xbin.iface;
  window.xbin.iface = (n) => (n === 'mcp' ? { multi: true, endpoints: [{ provider: 'apps/ledger-mcp', url: '/api/apps/ledger-mcp/mcp' }] } : iface ? iface(n) : null);
  const S = window.__settings = {
    config: { models: { general: '', code: 'apps/llm-gw|house/moonshot/kimi-k3-0902', memory: '', vlm: '' }, system: 'You are the finance team’s agent. Be brief, and say what you did.',
      tokenBudget: 0, maxIters: 12, toolTimeout: 120, subagents: true, approve: false, reasoningEffort: '', idleCompactAfter: '', features: { judge: false }, mcp: [{ name: 'x', url: 'https://x.test' }] },
    keys: ['recall', 'skills', 'streaming', 'vision', 'parallelTools', 'watcher', 'files', 'repl', 'workflow', 'titles', 'threads', 'judge', 'docs', 'forks', 'scripts'],
    skills: [{ name: 'weekly-report', description: 'Gathers the week’s numbers from the ledger and writes the report the finance team expects.', content: '# Weekly report\n\n1. Read the ledger.', updated: 1766000000 },
      { name: 'triage-invoices', description: 'Sorts new invoices by supplier and flags duplicates.', content: 'step 1', updated: 1765000000, owner: 'sam', lane: 'private' }],
  };
  const j = window.__json, copy = (v) => JSON.parse(JSON.stringify(v));
  const merge = (a, b) => { for (const [k, v] of Object.entries(b)) a[k] = v && typeof v === 'object' && !Array.isArray(v) ? merge({ ...(a[k] || {}) }, v) : v; return a; };
  // __hold = true: a config call waits; __release(n): the n-th waiting one goes
  const waiting = window.__waiting = [];
  const turn = (what) => (window.__hold ? new Promise((r) => { waiting.push({ what, go: r }); }) : Promise.resolve());
  window.__release = (n = 0) => waiting.splice(n, 1)[0].go();
  window.__route('GET', /\/config$/, async () => { await turn('GET'); return j(copy(S.config)); });
  window.__route('PATCH', /\/config$/, async (m, o) => {
    const b = JSON.parse(o.body);
    await turn('PATCH ' + o.body);
    if (b.idleCompactAfter === 'soon') return j({ error: 'idleCompactAfter: a duration from a minute to a year, like "6h", "90m" or "2d" — or "off"' }, 400);
    merge(S.config, b);
    return j(copy(S.config));
  });
  window.__route('GET', /\/features$/, () => j({ keys: S.keys, features: S.config.features }));
  window.__route('GET', /\/skills$/, () => j(copy(S.skills)));
  window.__route('PUT', /\/skills$/, (m, o) => { const b = JSON.parse(o.body); S.skills = [...S.skills.filter((s) => s.name !== b.name), { ...b, updated: 1766000000 }]; return j({ ok: 'true' }); });
  window.__route('DELETE', /\/skills\/(.*)$/, (m) => { S.skills = S.skills.filter((s) => s.name !== decodeURIComponent(m[1])); return j({ ok: 'true' }); });
  window.__route('GET', /\/mcp\/servers$/, () => j({ personal: true, canGlobal: true, servers: [
    { id: 'm1', name: 'linear', url: 'https://mcp.linear.app/mcp', scope: 'global', auth: 'oauth', state: 'ready', signedIn: true, canEdit: true, tools: ['search_issues', 'create_issue', 'comment'] },
    { id: 'm2', name: 'flights', url: 'https://api.flights.example/mcp', scope: 'personal', auth: 'oauth', state: 'signin', signedIn: false, canEdit: true, tools: [] }] }));
  window.__alerts = [];
  window.alert = (m) => { window.__alerts.push(m); };
  window.__confirms = [];
  window.confirm = (m) => { window.__confirms.push(m); return window.__confirmAnswer ?? true; };
}

// realTheme(ctx): xbind's own theme.css and fonts in place of the stub's few colours, to look at (SHOTS)
export async function realTheme(ctx) {
  const web = process.env.BX_WEB || fileURLToPath(new URL('../../../web/', import.meta.url));
  const tile = fileURLToPath(new URL('../index.html', import.meta.url));
  await ctx.route(`${ORIGIN}/`, (r) => r.fulfill({ contentType: 'text/html', body: tileHtml(readFileSync(tile, 'utf8')) }));
  await ctx.route('**/vendor/theme.css', (r) => r.fulfill({ contentType: 'text/css', body: readFileSync(web + 'theme.css') }));
  await ctx.route('**/vendor/fonts/**', (r) => {
    const f = web + 'vendor/fonts/' + new URL(r.request().url()).pathname.split('/').pop();
    return existsSync(f) ? r.fulfill({ contentType: 'font/woff2', body: readFileSync(f) }) : r.fulfill({ status: 404, body: '' });
  });
}
