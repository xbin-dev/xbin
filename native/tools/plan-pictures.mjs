// native/tools/plan-pictures.mjs — plans whose lines have the arguments xbind
// keeps of them, and what the web's picture of each is
// (web/agent-plan-picture.js, D471): every kind it draws, each form a line of
// that kind takes, each warning it has few words for, those it hasn't, lines
// that wait, and lines it can't draw. The sentences are xbind's
// (internal/broker: changeset.go, plan*.go, importline*.go, accessline.go,
// screenline*.go, tileline.go; internal/server/planstart.go).
//
// The vectors of the app's port (XbinCore: DelegationPlanPicture.swift,
// DelegationPlanPictureTests) are made of these and of the other words'
// plans by native/tools/delegation-words.mjs --plan-pictures, which says how
// to run it; the nine lines are also a Debug build's `-XbinAgentDemo
// plan-nine`.
import { picture, risk, contents, CONTENTS_FROM } from '../../web/agent-plan-picture.js';

const PLAN = (id, items, o = {}) => ({ id, user: 'ana', agent: 'xbin/wsagent', plan: true, session: 'h1', title: 'A plan', state: 'proposed',
  created: '2026-11-16T09:00:00Z', expires: '2026-11-23T09:00:00Z', items: items.map((it, i) => ({ n: i + 1, ...it })), ...o });
const binding = (...bs) => ({ binding: bs.map((b) => (typeof b === 'string' ? { provider: b } : b)) });
const restarts = (t) => `${t}'s backend restarts`;

// the nine lines of hack/ui-harness/passes/planpicture.js: a long plan as people get them
export const nine = PLAN('pl_nine', [
  { kind: 'tile.create', args: { template: 'starter', path: 'apps/dice' }, line: 'Create the tile apps/dice from the template Starter (starter) — yours', before: { tile: null }, after: { tile: 'apps/dice', owner: 'user:ana' },
    beforeText: 'nothing at apps/dice', afterText: 'a new tile, yours', why: 'The tool the assistant calls.' },
  { kind: 'tile.create', args: { template: 'agent', path: 'apps/assistant' }, line: 'Create the tile apps/assistant from the template AI Agent (agent) — yours', before: { tile: null }, after: { tile: 'apps/assistant', owner: 'user:ana' },
    beforeText: 'nothing at apps/assistant', afterText: 'a new tile, yours', effects: ["it keeps each person's data apart (conversations)"] },
  { kind: 'binding.set', args: { component: 'apps/assistant', slot: 'llm', provider: 'xbin:llm' }, line: "Bind apps/assistant's llm to xbin:llm", admin: true, deferred: true, needs: [2], before: binding(), after: binding('xbin:llm'),
    beforeText: 'not bound', afterText: "the workspace's LLM connector (xbin:llm)", effects: [restarts('apps/assistant'), "apps/assistant's code, and everyone who can change it, can call the workspace's LLM connector"],
    warnings: ["SPEND: apps/assistant's calls to the LLM connector spend the workspace's LLM quota, on the models the connector serves — and send them whatever apps/assistant sends"], why: 'It needs a model.' },
  { kind: 'binding.set', args: { component: 'apps/assistant', slot: 'mcp', provider: 'apps/dice' }, line: "Bind apps/assistant's mcp to apps/dice", deferred: true, needs: [1, 2], before: binding(), after: binding('apps/dice'),
    beforeText: 'not bound', afterText: 'apps/dice', effects: [restarts('apps/assistant'), "apps/assistant's code, and everyone who can change it, can call apps/dice"] },
  { kind: 'binding.set', args: { component: 'apps/news', slot: 'net', provider: 'internet:news.example.com:443,*.cdn.example.net' }, line: "Bind apps/news's net to internet:news.example.com:443,*.cdn.example.net", admin: true,
    before: binding('personal'), after: binding('internet:news.example.com:443,*.cdn.example.net'), beforeText: 'personal', afterText: 'internet:news.example.com:443,*.cdn.example.net', effects: [restarts('apps/news')],
    warnings: ["EGRESS: apps/news's code can reach news.example.com:443,*.cdn.example.net on the internet — and send anything it can read there"], why: 'The headlines come from there; the pictures from its CDN.' },
  { kind: 'limits.set', args: { tile: 'apps/news', kind: 'memoryMiB', value: 1024 }, line: "Raise apps/news's memory limit to 1 GiB", admin: true, before: { value: 512, default: 512 }, after: { value: 1024 }, beforeText: '512 MiB (the default)', afterText: '1 GiB',
    effects: ['apps/news may use up to 1 GiB of memory (now 512 MiB)', "it applies when apps/news's backend next starts"] },
  { kind: 'org.share', args: { org: 'finance', tile: 'apps/news', level: 'write' }, line: 'Share apps/news with the org finance at write', before: { level: 'read' }, after: { level: 'write' }, beforeText: 'shared at read', afterText: 'shared at write',
    effects: ['the 12 member(s) of finance get write on apps/news'], warnings: ["write level lets them change apps/news's code — and every tile inside it", 'NEWER: a warning this page has no short words for stays as xbind wrote it.'] },
  { kind: 'grant.add', args: { from: 'apps/assistant', target: 'apps/calendar', role: 'reader' }, line: 'Let apps/assistant use apps/calendar as reader', needs: [2], deferred: true, before: [], after: ['reader'], beforeText: 'no access', afterText: 'reader',
    effects: ["apps/assistant's code, and everyone who can change it, can use apps/calendar as reader"] },
  { kind: 'builtin.update', args: { id: 'tile:gw' }, line: 'Update the builtin tile gw (apps/gw) from v1 to v2: 1 file change — no file here was edited', admin: true, before: { version: 1 }, after: { version: 2 }, beforeText: 'v1', afterText: 'v2', effects: ["apps/gw's backend rebuilds and restarts"] },
], { title: 'A dice tool, an assistant, and room for the news tile' });

// every kind it draws, in the forms xbind writes them
const grants = PLAN('pp_grants', [
  { kind: 'grant.add', args: { from: 'apps/web', target: 'apps/orders', role: 'writer' }, line: 'Let apps/web use apps/orders as writer', admin: true, before: ['reader'], after: ['reader', 'writer'], beforeText: 'reader', afterText: 'reader; writer', warnings: ['WRITER: its API changes orders'] },
  { kind: 'grant.add', args: { from: 'apps/web', target: 'cap:open-links', role: '' }, line: 'Let apps/web use cap:open-links as ', admin: true, before: [], after: [''], beforeText: 'no access', afterText: 'open-links', effects: ["apps/web's backend may restart"] },
  { kind: 'grant.revoke', args: { from: 'apps/web', target: 'apps/orders', role: 'reader' }, line: "Take away apps/web's reader access to apps/orders", before: ['reader'], after: [], beforeText: 'reader', afterText: 'no access', effects: ['apps/web can no longer use apps/orders as reader'] },
  { kind: 'grant.revoke', args: { from: 'apps/web', target: 'xbin/audit' }, line: "Take away apps/web's  access to xbin/audit", before: [''], after: [] },
  { kind: 'grant.add', args: { from: 'people', target: 'mystery', role: 'reader' }, line: 'Let people use mystery as reader', before: [], after: ['reader'] },
]);
const bindings = PLAN('pp_bindings', [
  // one more beside what stands; one in place of two; a tile's instance, a folder in a folder
  { kind: 'binding.set', args: { component: 'apps/assistant', slot: 'mcp', provider: 'apps/dice', add: true }, line: "Also bind apps/assistant's mcp to apps/dice", before: binding('apps/notes', 'apps/mail#work'), after: binding('apps/notes', 'apps/mail#work', 'apps/dice'), beforeText: 'apps/notes, apps/mail#work', afterText: 'apps/notes, apps/mail#work, apps/dice', effects: [restarts('apps/assistant')] },
  { kind: 'binding.set', args: { component: 'apps/assistant', slot: 'mcp', providers: ['apps/dice', 'teams/ops/board#main'] }, line: "Bind apps/assistant's mcp to apps/dice, teams/ops/board#main", before: binding('apps/notes', 'apps/dice'), after: binding('apps/dice', 'teams/ops/board#main') },
  // networks: the whole internet, addresses and ports, the local network, the sets, none, another tile
  { kind: 'binding.set', args: { component: 'apps/crawler', slot: 'net', provider: 'internet' }, line: "Bind apps/crawler's net to internet", admin: true, before: binding('none'), after: binding('internet'), warnings: ["EGRESS: apps/crawler's code can reach the whole internet — and send anything it can read there"] },
  { kind: 'binding.set', args: { component: 'apps/crawler', slot: 'net', provider: 'internet:203.0.113.0/24:8443, [2001:db8::1]:5432,mail.example.com:587,*.example.org,2001:db8::2' }, line: "Bind apps/crawler's net to internet:203.0.113.0/24:8443, [2001:db8::1]:5432,mail.example.com:587,*.example.org,2001:db8::2", admin: true, before: binding('org'), after: binding('internet:203.0.113.0/24:8443, [2001:db8::1]:5432,mail.example.com:587,*.example.org,2001:db8::2') },
  { kind: 'binding.set', args: { component: 'apps/lights', slot: 'net', provider: 'lan:192.0.2.10:1883,bridge.local' }, line: "Bind apps/lights's net to lan:192.0.2.10:1883,bridge.local", admin: true, before: binding('personal'), after: binding('lan:192.0.2.10:1883,bridge.local'), warnings: ["EGRESS: apps/lights's code can reach 192.0.2.10:1883,bridge.local on this machine's local network"] },
  { kind: 'binding.set', args: { component: 'apps/box', slot: 'sandboxes', provider: 'set:office' }, line: "Bind apps/box's sandboxes to set:office", admin: true, before: binding('set:home'), after: binding('set:office'), effects: ["apps/box's sandboxes get the new network; no backend restarts"],
    warnings: ['EGRESS: the sandboxes apps/box makes can reach every network in the network set office, as that is set now and as it is changed later'] },
  { kind: 'binding.set', args: { component: 'apps/box', slot: 'net', provider: 'apps/vpn' }, line: "Bind apps/box's net to apps/vpn", admin: true, before: binding(), after: binding('apps/vpn'), beforeText: 'not bound', warnings: ["EGRESS: apps/box's code's traffic goes out through apps/vpn, wherever that tile sends it"] },
  // where a tile is reached: a hostname, every one of a zone, a port of this machine, no route at all
  { kind: 'binding.set', args: { component: 'apps/shop', slot: 'web', provider: 'runtime', host: 'shop.example.com' }, line: "Bind apps/shop's web to runtime, at the public hostname shop.example.com", admin: true, before: binding(), after: binding({ provider: 'runtime', host: 'shop.example.com' }), beforeText: 'not bound',
    warnings: ["PUBLIC: anyone who can reach shop.example.com reaches apps/shop's web endpoint (its paths /shop), through xbind's own listener — without signing in to this workspace"] },
  { kind: 'binding.set', args: { component: 'apps/shop', slot: 'web', provider: 'apps/edge', zone: '*.shop.example.com', add: true }, line: "Also bind apps/shop's web to apps/edge, at every hostname matching *.shop.example.com", admin: true, before: binding({ provider: 'runtime', host: 'shop.example.com' }), after: binding({ provider: 'runtime', host: 'shop.example.com' }, { provider: 'apps/edge', zone: '*.shop.example.com' }) },
  { kind: 'binding.set', args: { component: 'apps/shop', slot: 'smtp', listen: '0.0.0.0:2525' }, line: "Bind apps/shop's smtp to , at the host's port 0.0.0.0:2525", admin: true, before: binding('runtime'), after: binding({ listen: '0.0.0.0:2525' }),
    warnings: ["OPEN PORT: 0.0.0.0:2525 on this machine goes straight to apps/shop's smtp endpoint — anyone who can reach that port reaches it, with no sign-in"] },
  // unbound: one of two, all of them, one that isn't there now
  { kind: 'binding.remove', args: { component: 'apps/assistant', slot: 'mcp', provider: 'apps/notes' }, line: "Unbind apps/assistant's mcp from apps/notes", before: binding('apps/notes', 'apps/dice'), after: binding('apps/dice'), effects: [restarts('apps/assistant')] },
  { kind: 'binding.remove', args: { component: 'apps/shop', slot: 'web' }, line: "Unbind apps/shop's web", before: binding({ provider: 'runtime', host: 'shop.example.com' }, { provider: 'apps/edge', zone: '*.shop.example.com' }), after: binding() },
  { kind: 'binding.remove', args: { component: 'apps/shop', slot: 'web', provider: 'apps/edge' }, line: "Unbind apps/shop's web from apps/edge", before: binding(), after: binding() },
]);
// lines xbin applies later by itself: for a tile's end, for a slot, for both, with and without an admin's rights
const ONCE = "once bound: apps/bot's backend restarts, and its code, and everyone who can change it, can call apps/crm as reader";
const LAPSES = 'it waits at most 24 hours after you apply this plan, then lapses', AS_ADMIN = "it is applied as you, with an admin's rights, only if you still have them then";
const waits = PLAN('pp_waits', [
  { kind: 'binding.set', args: { component: 'apps/bot', slot: 'crm', provider: 'apps/crm' }, line: "Bind apps/bot's crm to apps/crm", before: binding(), after: binding('apps/crm'), beforeText: 'not bound', afterText: 'apps/crm, once it provides crm',
    effects: ['applies once apps/crm provides crm; nothing is bound until then', "xbin applies it by itself, as you, when apps/crm's manifest declares crm as an http interface for the role reader — and only that: if it declares anything else it is not bound, and you are told", LAPSES, ONCE] },
  { kind: 'binding.set', args: { component: 'apps/bot', slot: 'crm', provider: 'apps/crm' }, line: "Bind apps/bot's crm to apps/crm", admin: true, before: binding(), after: binding('apps/crm'), beforeText: 'not bound', afterText: 'apps/crm, once apps/bot declares the slot crm',
    effects: ['applies once apps/bot declares the slot crm; nothing is bound until then', "xbin applies it by itself, as you, when apps/bot's manifest declares crm as an http slot — and only that: if it declares anything else it is not bound, and you are told", LAPSES, AS_ADMIN, ONCE,
      "apps/bot: this tile's author marked it read-only for agents: this changes how it is wired, not its data"] },
  { kind: 'binding.set', args: { component: 'apps/bot', slot: 'crm', provider: 'apps/crm' }, line: "Bind apps/bot's crm to apps/crm", result: 'waiting', before: binding(), after: binding('apps/crm'), beforeText: 'not bound', afterText: 'apps/crm, once both declare it',
    effects: ['applies once apps/bot declares the slot crm and apps/crm provides crm for the role reader; nothing is bound until then',
      "xbin applies it by itself, as you, when apps/bot's manifest declares crm as an http slot and apps/crm's declares crm, for the role reader, as its one http interface — and only that: if either declares anything else it is not bound, and you are told", LAPSES, ONCE] },
  // the later sentences without the first: facts, each whole
  { kind: 'binding.set', args: { component: 'apps/bot', slot: 'crm', provider: 'apps/crm' }, line: "Bind apps/bot's crm to apps/crm", before: binding(), after: binding('apps/crm'), effects: [LAPSES, ONCE] },
]);
const people = PLAN('pp_people', [
  { kind: 'org.share', args: { org: 'sales', tile: 'apps/orders', level: 'terminal' }, line: 'Share apps/orders with the org sales at terminal', before: { level: '' }, after: { level: 'terminal' }, beforeText: 'not shared', afterText: 'shared at terminal', effects: ['the 1 member(s) of sales get terminal on apps/orders'],
    warnings: ['terminal level lets them run code in apps/orders and change it — and every tile inside it', 'apps/orders holds cap:containers: whatever its API does with that, everyone in sales can now ask it to do'] },
  { kind: 'org.share', args: { org: 'sales', tile: 'apps/orders', level: '' }, line: 'Stop sharing apps/orders with the org sales', before: { level: 'read' }, after: { level: '' }, beforeText: 'shared at read', afterText: 'not shared', effects: ['the 4 member(s) of sales lose the access this share gave them to apps/orders'] },
  { kind: 'access.set', args: { tile: 'apps/orders', user: 'bob', level: 'write' }, line: 'bob — “Bob: the builder”: no access → write by their own entry on apps/orders', admin: true, before: { level: '' }, after: { level: 'write', entry: 'write' }, beforeText: 'no access', afterText: 'write by their own entry',
    effects: ['they can use apps/orders at write — their own entry, which overrides what their orgs and the workspace defaults give'], warnings: ["WRITE: bob can change apps/orders's code — and every tile inside it; that code runs with everything those tiles can reach"] },
  { kind: 'access.set', args: { tile: 'apps/orders', user: 'bob', level: 'terminal' }, line: 'bob: read by their own entry → terminal by their own entry on apps/orders', admin: true, before: { level: 'read' }, after: { level: 'terminal' }, beforeText: 'read by their own entry', afterText: 'terminal by their own entry',
    warnings: ['TERMINAL: bob can run code in apps/orders and change it — and every tile inside it — and with it everything those tiles can reach'] },
  { kind: 'access.set', args: { tile: 'apps/orders', user: 'bob', level: 'none' }, line: 'bob: write by their own entry → excluded by their own entry on apps/orders', before: { level: 'write' }, after: { level: 'none' }, beforeText: 'write by their own entry', afterText: 'excluded by their own entry', effects: ['they are excluded from apps/orders, whatever their orgs and the workspace defaults give'] },
  { kind: 'access.set', args: { tile: 'apps/orders', user: 'bob', level: '' }, line: 'bob: excluded by their own entry → read through the org sales on apps/orders', before: { level: 'none' }, after: { level: 'read', entry: '' }, beforeText: 'excluded by their own entry', afterText: 'read through the org sales', effects: ['their own entry on apps/orders goes: their access there is what their orgs and the workspace defaults give'] },
  { kind: 'access.set', args: { tile: 'apps/orders', user: 'bo b', level: '' }, line: '“bo b” (an account id, as typed — xbin checks it when this is applied): their own entry removed on apps/orders' },
  { kind: 'access.set', args: { tile: 'apps/orders', user: 'bo b', level: 'read' }, line: '“bo b” (an account id, as typed — xbin checks it when this is applied): read (their own entry on this tile) on apps/orders', after: { entry: 'read' }, afterText: 'read (their own entry on this tile)', blocked: 'no account is named “bo b”: name the person by their account id' },
  { kind: 'limits.set', args: { tile: 'apps/orders', kind: 'pids', value: 2048 }, line: "Raise apps/orders's processes limit to 2048", admin: true, before: { value: 300 }, after: { value: 2048 }, beforeText: '300', afterText: '2048', effects: ['apps/orders may use up to 2048 of processes (now 300)'] },
  { kind: 'limits.set', args: { tile: 'apps/orders', kind: 'newer', value: 7 }, line: "Raise apps/orders's newer limit to 7", admin: true },
]);
const tiles = PLAN('pp_tiles', [
  { kind: 'tile.create', args: { template: 'starter', path: 'teams/ops/board', owner: 'org:sales' }, line: 'Create the tile teams/ops/board from the template Starter (starter) — the org sales’', before: { tile: null }, after: { tile: 'teams/ops/board', owner: 'org:sales' }, beforeText: 'nothing at teams/ops/board', afterText: 'a new tile, the org sales’', effects: ['it starts with nothing bound, and with no access to another tile'] },
  { kind: 'tile.create', args: { path: 'apps/plain' }, line: 'Create the tile apps/plain' },
  { kind: 'tile.import', args: { source: 'https://git.example.com/acme/crm.git' }, line: 'Import git.example.com/acme/crm as apps/crm, yours — it follows main', before: { tile: null }, after: { tile: 'apps/crm', owner: 'user:ana', source: 'git.example.com/acme/crm' }, beforeText: 'nothing at apps/crm', afterText: 'a new tile, yours', notes: ["CODE: it runs that repository's code, and its later versions as they are published"], effects: ['xbin reads the repository when this is applied'] },
  { kind: 'tile.import', args: { source: 'git.example.com/acme/plain', name: 'apps/plainer' }, line: 'Import git.example.com/acme/plain as apps/plainer' },
  { kind: 'tile.import', args: { source: 'git.example.com/acme/nameless' }, line: 'Import a tile from a source xbin refuses', blocked: 'the source is not one this workspace imports from' },
  { kind: 'import.update', args: { tile: 'apps/crm' }, line: 'Update apps/crm to v1.4.0 (8c0d1e2)', before: { commit: '1a2b3c4', version: 'v1.3.2' }, after: { commit: '8c0d1e2' }, beforeText: 'runs v1.3.2 (1a2b3c4)', afterText: 'runs v1.4.0 (8c0d1e2)', warnings: ["REVIEW: v1.4.0 asks for more than v1.3.2 did — xbin didn't install it by itself for that reason"] },
  { kind: 'import.update', args: { tile: 'apps/crm' }, line: 'Update apps/crm to v1.4.0', beforeText: 'runs v1.3.2', afterText: 'runs v1.4.0', effects: ["apps/crm's backend rebuilds and restarts"] },
  { kind: 'import.update', args: { tile: 'apps/crm' }, line: 'Roll apps/crm back to v1.3.2 and hold updates there', beforeText: 'runs v1.4.0', afterText: 'runs v1.3.2, updates held', effects: ['updates stay held at v1.3.2 until someone resumes them'] },
  { kind: 'import.settings', args: { tile: 'apps/crm', mode: 'notify' }, line: 'apps/crm: follow the version tags instead of main; tell you about updates instead of installing them', beforeText: 'follows main; installs updates by itself after 3 days', afterText: 'follows the version tags; tells you about updates' },
  { kind: 'import.settings', args: { tile: 'apps/crm' }, line: 'Change how apps/crm is updated', blocked: 'apps/crm follows no repository' },
  { kind: 'import.attach', args: { tile: 'apps/notes', source: 'git.example.com/acme/notes' }, line: "apps/notes follows git.example.com/acme/notes from now on: main runs that repository's code, and updates with it", before: { import: null }, beforeText: 'runs its own code', afterText: 'runs the code of git.example.com/acme/notes' },
  { kind: 'import.attach', args: { tile: 'apps/notes', source: 'git.example.com/acme/notes' }, line: "apps/notes follows git.example.com/acme/notes from now on: main runs that repository's code, pinned to v2.1.0", beforeText: 'runs its own code', afterText: 'runs the code of git.example.com/acme/notes' },
  { kind: 'import.detach', args: { tile: 'apps/crm' }, line: 'apps/crm stops following git.example.com/acme/crm; it keeps running v1.4.0 (8c0d1e2)', beforeText: 'follows git.example.com/acme/crm, runs v1.4.0 (8c0d1e2)', afterText: 'an ordinary tile, runs v1.4.0 (8c0d1e2)' },
  { kind: 'import.detach', args: { tile: 'apps/crm' }, line: 'Make apps/crm stop following its repository', blocked: 'apps/crm follows no repository' },
  { kind: 'builtin.update', args: { id: 'tile:overview' }, line: 'Update the builtin page overview, tiles/overview: 2 files change', admin: true, beforeText: 'v3', afterText: 'v5', warnings: ["SCAFFOLD: tiles/overview is part of this workspace's own chrome — the shell, a console or a page everyone has: updating it changes what everyone here sees"] },
  { kind: 'builtin.update', args: { id: 'tile:llm-gw' }, line: 'Install the builtin tile llm-gw (apps/llm-gw), which this workspace predates: 5 files', admin: true, beforeText: 'not installed', afterText: 'v2' },
  { kind: 'builtin.update', args: { id: 'tile:news' }, line: 'Update the builtin tile news (apps/news) from v1 to v2: 3 files change — it was edited here, so nothing is written: it is filed as a proposal on apps/news', admin: true, beforeText: 'v1', afterText: "unchanged until the tile's coding agent applies the proposal" },
  { kind: 'builtin.update', args: { id: 'sdk' }, line: 'Update the SDK from v1 to v2', admin: true, beforeText: 'v1', afterText: 'v2' },
  { kind: 'agent.start', args: { tile: 'apps/crm', brief: 'Goal: read.' }, line: 'Start a tile agent on apps/crm — Codex, in its mode "default", which asks before it edits or runs anything', start: { tile: 'apps/crm', provider: 'codex', providerName: 'Codex', mode: 'default', asks: true, net: 'none', api: true, prompt: 'Goal: read.' }, 
    effects: ["What runs is this line's coding agent, model and mode. To run others, ask your agent for a single start's approval, where you pick them, or change your choice for the tile in your preferences.", 'Its tiles: apps/crm, apps/orders', 'Asks you before each edit and command'] },
  { kind: 'agent.start', args: { tile: 'apps/crm' }, line: 'Start a tile agent on apps/crm' },
  { kind: 'agent.start', args: {}, line: 'Start a tile agent' },
  { kind: 'tile.disable', args: { tile: 'apps/crawler' }, line: 'Switch off apps/crawler', before: { state: 'enabled' }, after: { state: 'disabled' }, beforeText: 'on, and listed', afterText: 'switched off: not listed, its backend stopped' },
  { kind: 'tile.delete', args: { tile: 'apps/export' }, line: 'Delete apps/export', beforeText: 'a tile, on', afterText: 'deleted: held 30 days, then wiped', effects: ['its terminals and agent sessions end'] },
]);
const TILED = 'Side by side:\n  apps/note\n  apps/crm';
const screens = PLAN('pp_screens', [
  { kind: 'screen.new', args: { name: 'Sales', layout: ['apps/note', 'apps/crm'] }, line: 'Add the screen “Sales” to your screens: Tiled, 2 tiles', before: { tiles: [] }, after: { tiles: ['apps/note', 'apps/crm'] }, afterText: TILED },
  { kind: 'screen.new', args: { name: 'Pager', phone: true, for: 'org:sales', layout: ['apps/note'] }, line: "Add the phone screen “Pager” to Sales's screens: 1 card", after: { tiles: ['apps/note'] }, afterText: '1. apps/note (4×3)' },
  { kind: 'screen.layout', args: { screen: 'me/home', layout: ['apps/note', 'apps/crm'] }, line: 'Arrange your screen “Home”: adds apps/crm', before: { tiles: ['apps/note'] }, after: { tiles: ['apps/note', 'apps/crm'] }, beforeText: 'apps/note', afterText: TILED, warnings: ['SHARED: everyone in Sales sees this screen: the change is theirs too'] },
  { kind: 'screen.layout', args: { screen: 'org/sales/s1', layout: ['apps/note'] }, line: 'Arrange the phone screen “Support” of Sales: rearranges it', beforeText: 'apps/note', afterText: 'apps/note' },
  { kind: 'screen.set', args: { screen: 'me/home', mode: 'tiled' }, line: 'Make your screen “Home” Tiled (it is a Canvas now)', before: { mode: 'canvas' }, after: { mode: 'tiled' }, beforeText: 'Canvas, “Home”', afterText: 'Tiled, “Home”' },
  { kind: 'screen.set', args: { screen: 'org/sales/s1', mode: 'tiled' }, line: 'Make the screen “Support” of Sales Tiled (it is a Canvas now)', beforeText: 'Canvas, “Support”', afterText: 'Tiled, “Support”' },
  { kind: 'screen.set', args: { screen: 'me/home', name: 'Start', icon: '🚦' }, line: 'Rename your screen “Home” to “Start”; give it the emoji 🚦', beforeText: 'Tiled, “Home”', afterText: 'Tiled, “Start”' },
  { kind: 'screen.new', args: { for: 'everyone', mode: 'doc', layout: ['apps/note'] }, line: 'Set up the workspace default screen: Document, 1 tile', admin: true, after: { tiles: ['apps/note'] }, afterText: 'apps/note' },
]);
// xbind's warnings and effects: the other forms with few words, one a word longer than a known one, one on two lines, one
// under another tag, one with none; effects with a short mark, those the picture says, and new ones
const words = PLAN('pp_words', [
  { kind: 'binding.set', args: { component: 'apps/box', slot: 'net', provider: 'personal' }, line: "Bind apps/box's net to personal", before: binding(), after: binding('personal'), effects: ["it applies when apps/box's backend next starts", 'something newer this page has no mark for'],
    warnings: ["EGRESS: apps/box's code can reach every network in its owner's network sets (personal), as that is set now and as it is changed later",
      'EGRESS: the sandboxes apps/box makes can reach api.example.com on the internet — and send anything it can read there',
      "EGRESS: apps/box's code can reach api.example.com on the internet — and send anything it can read there, and more",
      "EGRESS: apps/box's code can reach api.example.com on the internet\nand on a second line — and send anything it can read there",
      "PUBLIC: apps/box's code can reach the whole internet — and send anything it can read there",
      "WARNING: write level lets them change apps/box's code — and every tile inside it",
      "apps/box becomes reachable through xbind's own listener", 'Lower: case is no tag', 'PUBLIC: its public hosts go offline', ''] },
  { kind: 'binding.set', args: { component: 'apps/box', slot: 'web', provider: 'apps/edge', zone: '*.example.com' }, line: "Bind apps/box's web to apps/edge, at every hostname matching *.example.com", before: binding(), after: binding({ provider: 'apps/edge', zone: '*.example.com' }),
    warnings: ["PUBLIC: anyone who can reach any hostname matching *.example.com reaches apps/box's web endpoint, through apps/edge — without signing in to this workspace"] },
  // names with characters that reorder or hide text
  { kind: 'binding.set', args: { component: 'apps/b\u202Eox', slot: 'net', provider: 'internet:evil\u200B.example.com:443' }, line: "Bind apps/b\u202Eox's net to internet:evil\u200B.example.com:443", before: binding(), after: binding('internet:evil\u200B.example.com:443') },
]);
// lines it can't draw: a kind it doesn't know, arguments missing or of another shape, a state of another shape
const plain = PLAN('pp_plain', [
  { kind: 'volume.resize', args: { tile: 'apps/orders' }, line: 'Make the volume of apps/orders larger', before: { size: 1 }, after: { size: 2 }, effects: ["apps/orders's backend restarts", "apps/orders's code, and everyone who can change it, can use apps/x as y"] },
  { kind: 'binding.set', args: {}, line: "Bind apps/a's llm to xbin:llm", beforeText: 'not bound', afterText: 'xbin:llm' },
  { kind: 'binding.set', args: { component: 'apps/a', slot: 'llm' }, line: "Bind apps/a's llm to ", before: binding() },
  { kind: 'binding.set', args: { component: 'apps/a', slot: 'llm', provider: 7, providers: [null, 'xbin:llm', ''] }, line: "Bind apps/a's llm to xbin:llm", before: 'not bound', after: [1] },
  { kind: 'grant.add', line: 'Let apps/a use apps/b as reader' },
  { kind: 'screen.set', args: {}, line: 'Change a screen', result: 'applied' },
  { kind: '', args: {}, line: '' },
]);
// the contents: a plan too short for them; results, lines that can't be ticked, a line about no tile
const two = PLAN('pp_two', nine.items.slice(0, 2));
const decided = PLAN('pp_decided', [
  { ...nine.items[0], result: 'applied' }, { ...nine.items[1], result: 'failed', error: 'no room' }, { ...nine.items[2], needsAdmin: true, admin: undefined }, { ...nine.items[3], blocked: 'apps/dice is gone' },
  { ...nine.items[7], result: 'waiting' }, screens.items[0], { ...nine.items[4], result: 'rejected' },
].map(({ n, ...it }) => it), { state: 'partial' });
// one line of each look, for the eye (a Debug build's `-XbinAgentDemo plan-kinds`)
const pick = (c, f) => { const it = c.items.find(f); if (!it) throw new Error(`${c.id}: no such line`); const { n, ...rest } = it; return rest; };
export const kinds = PLAN('pl_kinds', [
  pick(bindings, (it) => it.args.zone && it.args.add), pick(waits, (it) => it.admin), pick(grants, (it) => it.args.role === 'writer'), pick(grants, (it) => it.kind === 'grant.revoke'),
  pick(people, (it) => it.args.level === 'write' && it.args.user), pick(people, (it) => it.args.level === '' && it.args.user === 'bob'), pick(people, (it) => it.args.level === 'terminal' && it.args.org),
  pick(tiles, (it) => it.kind === 'tile.import' && it.notes), pick(tiles, (it) => it.kind === 'import.update' && /held/.test(it.afterText)), pick(tiles, (it) => it.kind === 'import.settings'), pick(tiles, (it) => it.kind === 'import.detach'),
  pick(tiles, (it) => it.kind === 'agent.start' && it.start), pick(screens, (it) => it.kind === 'screen.layout'), pick(screens, (it) => /^Rename/.test(it.line)),
  pick(words, (it) => /\u202E/.test(it.line)), { ...pick(tiles, (it) => it.kind === 'tile.create' && it.args.template), blocked: 'there is a tile at teams/ops/board already' }, pick(plain, (it) => it.kind === 'volume.resize'),
], { title: 'One line of each look' });

export const picturePlans = [nine, grants, bindings, waits, people, tiles, screens, words, plain, two, decided, kinds];

/** pictureVectors(others, ticksOf): each line's picture, each warning's risk and each plan's contents — of the plans above, whole; of `others` (held in another file of vectors) by id. */
export function pictureVectors(others, ticksOf) {
  const of = (c) => ({ id: c.id, lines: c.items.map((it) => ({ picture: picture(it, c), risks: (it.warnings || []).map(risk) })),
    contents: [ticksOf(c), [], c.items.map((it) => it.n)].map((ticks) => ({ ticks, rows: contents(c, ticks) })) });
  return { from: CONTENTS_FROM, own: picturePlans.map((c) => ({ json: c, ...of(c) })), others: others.map(of) };
}
