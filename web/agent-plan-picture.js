/**
 * agent-plan-picture.js — a line of a plan as a picture
 * (/vendor/agent-plan-picture.js, D471; docs/workspace-agent.md §The review):
 * who or what it is about, what it joins that to, and what comes with it —
 * elements, each fact once. The review (bx-agent-changes.js) draws it
 * through agent-plan-draw.js; the app's port (DelegationPlanPicture.swift)
 * is held to it by the vectors native/tools/delegation-words.mjs makes.
 *
 * It is drawn from the line's own arguments and states, which are what xbind
 * applies. xbind's whole sentences (line, warnings, effects) stay one hover
 * away, and nothing of them is dropped for want of a shorter form: a warning
 * or an effect this page doesn't recognise is shown whole, and a line whose
 * arguments it can't read is shown as xbind's sentence.
 *
 *   picture(item, cs)    {verb, icon, tile, from, slot, was, to, through, role, plain, facts, risks, marks, more, states, label, said}
 *   contents(cs, ticks)  the plan by tile: [{tile, name, steps: [{n, icon, label, verb, said, state, risks, admin}]}]
 */
import { kindTag, warning, stateText } from './agent-chrome-words.js';
import { lineState } from './agent-plan-words.js';

const str = (v) => (typeof v === 'string' ? v : '');
const obj = (v) => (v && typeof v === 'object' && !Array.isArray(v) ? v : {});
const list = (v) => (Array.isArray(v) ? v : []);
const items = (cs) => (cs && cs.items) || [];
const nums = (ns) => (ns.length < 2 ? ns.join('') : `${ns.slice(0, -1).join(', ')} and ${ns[ns.length - 1]}`);

// ---- elements: {t, name, dir?, sub?, icon, tip: {title, text}} ----

/** tileEl(path, cs, n): a tile, its folder apart from its name; its tip says which other lines are about it. */
export function tileEl(ref, cs, n = 0) {
  const [path, instance] = String(ref).split('#');
  const cut = path.lastIndexOf('/') + 1;
  const made = items(cs).find((it) => ['tile.create', 'tile.import'].includes(it.kind) && made1(it) === path);
  const also = items(cs).filter((it) => it.n !== n && it !== made && tilesOf(it).includes(path)).map((it) => it.n);
  const text = [made && made.n !== n ? `New: line ${made.n} makes it.` : '', also.length ? `Also in line ${nums(also)}.` : ''].filter(Boolean).join(' ');
  return { t: 'tile', tile: path, dir: path.slice(0, cut), name: path.slice(cut), ...(instance ? { sub: `#${instance}` } : {}), icon: 'window', tip: { title: path, text } };
}
const made1 = (it) => str(obj(it.after).tile) || str(obj(it.args)[it.kind === 'tile.create' ? 'path' : 'name']);
const isTile = (ref) => /^[^:\s]+\/[^:\s]+$/.test(ref);

const PORTS = { 22: 'SSH', 25: 'mail', 53: 'DNS', 80: 'HTTP', 443: 'HTTPS', 465: 'mail', 587: 'mail', 993: 'mail', 3306: 'MySQL', 5432: 'PostgreSQL', 6379: 'Redis' };
// one rule of internet:… or lan:…: a host, a glob, an address or a range, and its port
function hostEl(rule, lan) {
  const m = /^(\[[^\]]+\]|[^:]+)(?::(\d+))?$/.exec(rule);
  const name = m ? m[1] : rule, port = m && m[2] ? m[2] : '';
  const what = name.startsWith('*.') ? `Every name under ${name.slice(2)}` : name.includes('/') ? 'A range of addresses' : lan ? 'On this server’s local network' : 'On the internet';
  return { t: 'net', icon: lan ? 'network' : 'globe', name, ...(port ? { sub: `:${port}` } : {}),
    tip: { title: name, text: `${what}, ${port ? `port ${port}${PORTS[port] ? ` (${PORTS[port]})` : ''} only` : 'any port'}.` } };
}

// tips: one()
const SET_TIP = 'The networks in this set, as it is set now and later.', POWER_TIP = 'A right over the workspace or the server, beyond a tile’s own sandbox.';
/** refEls(ref, cs, n): what a binding or a grant names — one element, or one for each host of a network rule. */
export function refEls(ref, cs, n = 0) {
  const one = (t, icon, name, title, text) => [{ t, icon, name, tip: { title, text } }];
  if (ref === 'internet') return one('net', 'globe', 'the whole internet', 'The whole internet', 'Any host, any port.');
  if (ref.startsWith('internet:')) return ref.slice(9).split(',').filter(Boolean).map((r) => hostEl(r.trim(), false));
  if (ref.startsWith('lan:')) return ref.slice(4).split(',').filter(Boolean).map((r) => hostEl(r.trim(), true));
  if (ref === 'none') return one('net', 'lock', 'no network', 'No network', 'It reaches nothing outside its own sandbox.');
  if (ref === 'org') return one('net', 'org', 'its org’s networks', 'Its org’s networks', 'The network sets of the org that owns the tile, as they are set now and later.');
  if (ref === 'personal') return one('net', 'person', 'its owner’s networks', 'Its owner’s networks', 'The personal network sets of the tile’s owner, as they are set now and later.');
  if (ref.startsWith('set:')) return one('net', 'network', ref.slice(4), `Network set ${ref.slice(4)}`, SET_TIP);
  if (ref === 'xbin:llm') return one('model', 'bolt', 'LLM connector', 'The workspace’s LLM connector', 'The models this workspace offers its tiles, on the workspace’s own keys and quota.');
  if (ref === 'runtime') return one('net', 'server', 'xbin’s own address', 'xbin’s own address', 'Served by xbin itself, where people open this workspace.');
  if (ref.startsWith('cap:')) return one('power', 'shield', ref.slice(4), `The power ${ref.slice(4)}`, POWER_TIP);
  if (isTile(ref)) return [tileEl(ref, cs, n)];
  return one('ref', 'link', ref, ref, '');
}

const value = (name, icon = '') => { const m = / \((the default)\)$/.exec(name); return { t: 'value', name: m ? name.slice(0, m.index) : name, ...(m ? { sub: ', the default' } : {}), icon }; };
const orgEl = (id) => ({ t: 'org', icon: 'org', name: id, tip: { title: `The org ${id}`, text: '' } });
const LEVEL_TIPS = { read: 'Open and use it.', write: 'Use it and change its code.', terminal: 'Use it, change its code and run commands in it.', none: 'Kept out, whatever their orgs give.' };
const levelEl = (level) => ({ t: 'role', name: level === 'none' ? 'excluded' : level, icon: '', tip: { title: level === 'none' ? 'Excluded' : `Level ${level}`, text: LEVEL_TIPS[level] || '' } });
const ROLE_TIP = 'What the tile lets a caller of this role do is its own to say.';
const COPY_TIP = 'The new tile starts as a copy of it.';
const roleEl = (role) => ({ t: 'role', name: role, icon: '', tip: { title: `The role ${role}`, text: ROLE_TIP } });

// what stood there before, where something did
const NOTHING = /^(no access|not bound|not shared|nothing at |not installed|runs its own code)/;
const wasText = (it) => { const t = stateText(it, 'before'); return t && !NOTHING.test(t) ? t : ''; };
const after1 = (s, sep) => { const i = s.indexOf(sep); return i < 0 ? '' : s.slice(i + sep.length); };
const between = (s, a, b) => { const t = after1(s, a), i = t.lastIndexOf(b); return i < 0 ? '' : t.slice(0, i); };

const key = (b) => JSON.stringify([str(b.provider), str(b.host), str(b.zone), str(b.listen)]);
// a binding's entry: where it is reached, and through what — or what it is bound to
function entry(b, cs, n) {
  const prov = refEls(str(b.provider), cs, n);
  const at = b.host ? { icon: 'globe', name: b.host, title: b.host, text: 'A public address of this workspace.' }
    : b.zone ? { icon: 'globe', name: b.zone, title: `Every name matching ${b.zone}`, text: 'Public addresses of this workspace.' }
      : b.listen ? { icon: 'plug', name: b.listen, title: `Port ${b.listen}`, text: 'Opened on this server itself.' } : null;
  return at ? { to: [{ t: 'net', icon: at.icon, name: at.name, tip: { title: at.title, text: at.text } }], through: str(b.provider) ? prov : [] } : { to: prov, through: [] };
}
const entries = (bs, cs, n) => bs.map((b) => entry(b, cs, n)).reduce((o, e) => ({ to: [...o.to, ...e.to], through: [...o.through, ...e.through] }), { to: [], through: [] });

function bind(a, it, cs, remove) {
  const tile = str(a.component), slot = str(a.slot);
  if (!tile || !slot) return null;
  const refs = [...list(a.providers), a.provider].filter((r) => r && typeof r === 'string');
  const route = { host: str(a.host), zone: str(a.zone), listen: str(a.listen) };
  const asked = refs.length ? refs.map((provider) => ({ provider, ...route })) : route.host || route.zone || route.listen ? [route] : [];
  const was = list(obj(it.before).binding), will = list(obj(it.after).binding), stays = new Set(will.map(key));
  const gone = was.filter((b) => !stays.has(key(b))), kept = was.filter((b) => stays.has(key(b)));
  const base = { tile, from: tileEl(tile, cs, it.n), slot, label: slot };
  if (remove) return { ...base, verb: 'Unbind', icon: 'link', was: entries(gone.length ? gone : asked, cs, it.n).to, to: [] };
  if (!asked.length) return null;
  const marks = kept.length && a.add ? [{ id: 'beside', icon: 'plus', text: `beside ${kept.length} more`, full: `It stays bound to ${entries(kept, cs, it.n).to.map((e) => `${e.dir || ''}${e.name}${e.sub || ''}`).join(', ')}` }] : [];
  return { ...base, verb: a.add ? 'Also bind' : 'Bind', icon: 'link', was: entries(gone, cs, it.n).to, ...entries(asked, cs, it.n), marks };
}

// a screen's line: its name, whose it is, what changes on it — a line that names more than one (a rename) is xbind's sentence
const screen = (verb, newer) => (a, it) => {
  const m = /^([^“”]*)“([^“”]*)”([^“”]*?)(?:: ([^“”]*))?$/s.exec(str(it.line));
  if (!m) return null;
  // "Make your screen “Home” Tiled (it is a Canvas now)": what follows the name is the change; of an org's, its sentence
  const mode = /^Make /.test(m[1]) ? m[3].trim() : '';
  if (mode && !/\byour\b/.test(m[1])) return null;
  const whose = mode ? 'yours' : m[3].trim() || (/\byour\b/.test(m[1]) ? 'yours' : ''), phone = /\bphone\b/.test(m[1]);
  return { verb: `${verb}${phone ? ' phone' : ''}${verb === 'Arrange' ? '' : ' screen'}`.replace('Arrange phone', 'Arrange'), icon: 'grid', label: newer ? 'new screen' : 'screen',
    from: { t: 'screen', icon: 'grid', name: m[2], ...(whose ? { sub: ` ${whose}` } : {}), tip: { title: `The ${phone ? 'phone screen' : 'screen'} ${m[2]}`, text: '' } }, facts: [mode, m[4]].filter(Boolean), states: !mode };
};

const DRAW = {
  'grant.add': (a, it, cs) => (a.from && a.target ? { verb: 'Allow', icon: 'key', tile: a.from, from: refEls(a.from, cs, it.n)[0], to: refEls(a.target, cs, it.n), role: a.role ? roleEl(a.role) : null,
    roleWas: wasText(it), label: tail(a.target) } : null),
  'grant.revoke': (a, it, cs) => (a.from && a.target ? { verb: 'Take away', icon: 'key', tile: a.from, from: refEls(a.from, cs, it.n)[0], was: refEls(a.target, cs, it.n), to: [], role: a.role ? roleEl(a.role) : null, label: tail(a.target) } : null),
  'binding.set': (a, it, cs) => bind(a, it, cs, false),
  'binding.remove': (a, it, cs) => bind(a, it, cs, true),
  'org.share': (a, it, cs) => (a.org && a.tile ? { verb: a.level ? 'Share' : 'Stop sharing', icon: 'org', tile: a.tile, from: tileEl(a.tile, cs, it.n), ...(a.level ? { to: [orgEl(a.org)], role: levelEl(a.level) } : { was: [orgEl(a.org)], to: [] }),
    roleWas: a.level ? wasText(it).replace(/^shared at /, '') : '', label: a.org } : null),
  'access.set': (a, it, cs) => {
    if (!a.tile || !a.user) return null;
    // (who it is: xbind's account id, and the name that account gave itself beside it)
    const m = /^(\S+) — “(.*?)”: /.exec(str(it.line)) || /^(\S+): /.exec(str(it.line));
    const own = (m && m[2]) || '', who = m ? { name: m[1], ...(own ? { sub: ` ${own}` } : {}) } : { name: a.user };
    return { verb: 'Access', icon: 'person', tile: a.tile, from: { t: 'person', icon: 'person', ...who, tip: { title: own ? `${own} (${who.name})` : who.name, text: 'The account this is about.' } }, to: [tileEl(a.tile, cs, it.n)],
      role: a.level ? levelEl(a.level) : value(stateText(it, 'after') || 'own entry removed'), roleWas: wasText(it).replace(/ by their own entry$/, ''), label: 'access' };
  },
  'limits.set': (a, it, cs) => {
    if (!a.tile || !a.kind) return null;
    const what = between(str(it.line), `${a.tile}'s `, ' limit to ') || a.kind, now = Number(obj(it.before).value), next = Number(obj(it.after).value ?? a.value);
    return { verb: 'Raise limit', icon: 'gauge', tile: a.tile, from: tileEl(a.tile, cs, it.n), slot: what, was: wasText(it) ? [value(wasText(it))] : [], to: [value(stateText(it, 'after') || after1(str(it.line), ' limit to ') || String(a.value))],
      ...(now > 0 && next > now ? { ratio: Math.round((now / next) * 1000) / 1000 } : {}), label: what };
  },
  'tile.create': (a, it, cs) => {
    if (!a.path) return null;
    const whose = str(it.afterText).replace(/^a new tile, /, '');
    return { verb: 'Create', icon: 'plus', tile: a.path, from: tileEl(a.path, cs, it.n), source: a.template ? { t: 'template', icon: 'copy', name: between(str(it.line), 'from the template ', ' (') || a.template, tip: { title: `The template ${a.template}`, text: COPY_TIP } } : null,
      marks: whose ? [{ id: 'owner', icon: /^yours/.test(whose) ? 'person' : 'org', text: whose, full: 'Who the new tile belongs to' }] : [], label: 'new' };
  },
  'tile.import': (a, it, cs) => {
    const tile = made1(it);
    if (!a.source) return null;
    return { verb: 'Import', icon: 'download', ...(tile ? { tile, from: tileEl(tile, cs, it.n) } : {}), source: repoEl(str(obj(it.after).source) || a.source), facts: [after1(str(it.line), ' — it ')].filter(Boolean), label: 'import' };
  },
  'import.update': (a, it, cs) => (a.tile ? { verb: 'Update', icon: 'refresh', tile: a.tile, from: tileEl(a.tile, cs, it.n), ...versions(it), label: 'update' } : null),
  'import.settings': (a, it, cs) => {
    const what = a.tile ? after1(str(it.line), `${a.tile}: `) : '';
    return what ? { verb: 'Updates', icon: 'settings', tile: a.tile, from: tileEl(a.tile, cs, it.n), facts: [what], label: 'updates' } : null;
  },
  'import.attach': (a, it, cs) => (a.tile && a.source ? { verb: 'Follow', icon: 'branch', tile: a.tile, from: tileEl(a.tile, cs, it.n), to: [repoEl(a.source)], facts: [after1(str(it.line), ', pinned to ')].filter(Boolean).map((v) => `pinned to ${v}`), label: 'follow' } : null),
  'import.detach': (a, it, cs) => (a.tile ? { verb: 'Stop following', icon: 'branch', tile: a.tile, from: tileEl(a.tile, cs, it.n), was: [value(between(str(it.line), ' stops following ', '; ') || 'its repository', 'branch')], to: [], facts: [after1(str(it.line), '; ')].filter(Boolean), label: 'stop following' } : null),
  'builtin.update': (a, it, cs) => {
    const path = (/\(([^()\s]+\/[^()\s]+)\)/.exec(str(it.line)) || /\b(tiles\/[^\s:]+)/.exec(str(it.line)) || [])[1];
    if (!path) return null;
    return { verb: /^Install /.test(it.line) ? 'Install' : 'Update', icon: 'refresh', tile: path, from: tileEl(path, cs, it.n), ...versions(it, true), facts: [after1(str(it.line), ': ')].filter(Boolean), label: 'update' };
  },
  'agent.start': (a, it, cs) => {
    const s = obj(it.start), tile = str(s.tile) || str(a.tile);
    return tile ? { verb: 'Start agent', icon: 'agent', tile, from: tileEl(tile, cs, it.n), label: 'agent' } : null;
  },
  'tile.disable': (a, it, cs) => (a.tile ? { verb: 'Switch off', icon: 'power', tile: a.tile, from: tileEl(a.tile, cs, it.n), label: 'switch off' } : null),
  'tile.delete': (a, it, cs) => (a.tile ? { verb: 'Delete', icon: 'trash', tile: a.tile, from: tileEl(a.tile, cs, it.n), label: 'delete' } : null),
  'screen.new': screen('New', true),
  'screen.layout': screen('Arrange', false),
  'screen.set': screen('Change', false),
};
const tail = (ref) => { const s = String(ref); return isTile(s) ? s.slice(s.lastIndexOf('/') + 1) : s.replace(/^cap:/, ''); };
const repoEl = (source) => ({ t: 'repo', icon: 'branch', name: source, tip: { title: source, text: 'The git repository its code comes from.' } });
const short = (t) => t.replace(/^runs /, '');
const isVersion = (t) => /^\S{1,40}$/.test(t) && /\d/.test(t); // v1.3.0, a commit — what reads as one element
// from one version to another; states that are no versions are said as xbind says them, both sides (or, where its line says it all, behind it)
const versions = (it, told) => {
  const b = short(stateText(it, 'before') || ''), a = short(stateText(it, 'after') || '');
  if (!isVersion(a) || (b && !NOTHING.test(b) && !isVersion(b))) return told ? { more: [b, a].filter(Boolean) } : { states: true };
  return { was: isVersion(b) ? [value(b)] : [], to: [value(a)] };
};

// the tiles a line is about, by its own arguments (a tile's tip: "Also in line 4")
function tilesOf(it) {
  const a = obj(it.args);
  return [a.component, a.tile, a.path, a.from, a.target, a.provider, ...list(a.providers), obj(it.start).tile].map((r) => str(r).split('#')[0]).filter(isTile);
}

// ---- what comes with it ----

// xbind's warnings in few words, where the picture already says the rest: [its tag, its sentence, the words]
const RISKS = [
  ['EGRESS', /^(.*) can reach the whole internet — and send anything it can read there$/s, 'can send what it reads to any site'],
  ['EGRESS', /^(.*) can reach .+ on the internet — and send anything it can read there$/s, 'can send what it reads there'],
  ['EGRESS', /^(.*) can reach .+ on this machine's local network$/s, 'reaches into your local network'],
  ['EGRESS', /^(.*) can reach every network in .+, as that is set now and as it is changed later$/s, 'reaches whatever is added to it later'],
  ['EGRESS', /^(.*)'s traffic goes out through .+, wherever that tile sends it$/s, 'its traffic goes wherever that tile sends it'],
  ['PUBLIC', /^anyone who can reach .+ — without signing in to this workspace$/s, 'open to anyone, with no sign-in'],
  ['OPEN PORT', /^.+ anyone who can reach that port reaches it, with no sign-in$/s, 'open to anyone who reaches the port, with no sign-in'],
  ['SPEND', /^.+'s calls to the LLM connector spend the workspace's LLM quota, on the models the connector serves — and send them whatever .+ sends$/s, 'spends the workspace’s LLM quota'],
  ['TERMINAL', /^.+ can run code in .+ and change it — and every tile inside it — and with it everything those tiles can reach$/s, 'can run and change its code, and use all it reaches'],
  ['WRITE', /^.+ can change .+'s code — and every tile inside it; that code runs with everything those tiles can reach$/s, 'can change its code, and so use all it reaches'],
  ['SCAFFOLD', /^.+ is part of this workspace's own chrome — .+ updating it changes what everyone here sees$/s, 'changes what everyone here sees'],
  ['', /^terminal level lets them run code in .+ and change it — and every tile inside it$/s, 'they can run and change its code, and every tile inside it'],
  ['', /^write level lets them change .+'s code — and every tile inside it$/s, 'they can change its code, and every tile inside it'],
];
const HOLDS = /^.+? holds (.+): whatever its API does with that, .+ can now ask it to do$/s;

/** risk(w): a warning as {tag, icon, text, full, whole} — few words where they are known, else xbind's own, whole. */
export function risk(w) {
  const x = warning(w), tag = x.tag === 'WARNING' && !/^WARNING:/.test(String(w)) ? '' : x.tag;
  const known = RISKS.find(([t, re]) => t === tag && re.test(x.text));
  const holds = !tag && HOLDS.exec(x.text);
  const own = /^the sandboxes /.test(x.text) && tag === 'EGRESS' ? 'its sandboxes: ' : '';
  const text = known ? own + known[2] : holds ? `can ask it to use what it holds: ${holds[1]}` : x.text;
  return { tag: x.tag, icon: x.icon, text, full: x.text, whole: text === x.text };
}

// an effect as a mark of few words, or one the picture says already (kept for its tip), or a fact shown whole
const MARKS = [
  [/^.+'s backend restarts$/s, () => ({ id: 'restart', icon: 'refresh', text: 'restarts' })],
  [/^.+'s backend may restart$/s, () => ({ id: 'restart', icon: 'refresh', text: 'may restart' })],
  [/^.+'s backend rebuilds and restarts$/s, () => ({ id: 'restart', icon: 'refresh', text: 'rebuilds and restarts' })],
  [/^it applies when .+'s backend next starts$/s, () => ({ id: 'later', icon: 'clock', text: 'from its next start' })],
  [/^the (\d+) member\(s\) of .+ (?:get|lose) .+$/s, (m) => ({ id: 'people', icon: 'people', text: m[1] === '1' ? '1 person' : `${m[1]} people` })],
];
const SAID = [/^.+'s code, and everyone who can change it, can (?:use|call) .+$/s, /^.+ may use up to .+ of .+ \(now .+\)$/s, /^.+ can no longer use .+ as .+$/s, /^they can use .+ — their own entry, which overrides .+$/s, /^they are excluded from .+$/s,
  /^it starts with nothing bound, and with no access to another tile$/s, /^What runs is this line's coding agent, model and mode\. To run others, .+$/s, /^Its tiles: .+$/s]; // (a start on several: its rows name them)

// what xbind says of a line that waits for a tile to declare its end (D279, D336): the first sentence is the mark, the rest stands behind it
const WAIT = /^applies once (.+); nothing is bound until then$/s;
const WAITS = [WAIT, /^xbin applies it by itself, as you, when .+ — and only that: .+, and you are told$/s, /^it waits at most \d+ hours after you apply this plan, then lapses$/s,
  /^it is applied as you, with an admin's rights, only if you still have them then$/s, /^once bound: .+'s backend restarts, and its code, and everyone who can change it, can call .+ as .+$/s];
function waiting(effects) {
  const first = effects.map((e) => WAIT.exec(e)).find(Boolean);
  if (!first) return null;
  const all = effects.filter((e) => WAITS.some((re) => re.test(e)));
  return { all, mark: { id: 'wait', icon: 'clock', text: `waits until ${first[1]}`, full: `${all.map((e) => e[0].toUpperCase() + e.slice(1)).join('. ')}.` } };
}

/** picture(item, cs): the line as elements. Every field is there; plain is xbind's sentence where the line can't be drawn. */
export function picture(item, cs) {
  let p = null;
  try { p = DRAW[item.kind] ? DRAW[item.kind](obj(item.args), item, cs) : null; } catch { p = null; }
  const said = str(item.line) || str(item.kind);
  const out = { verb: '', icon: 'pencil', tile: '', from: null, slot: '', source: null, was: [], to: [], through: [], role: null, roleWas: '', ratio: 0, plain: '', label: kindTag(item.kind), facts: [], marks: [], more: [], states: false, said, ...(p || { verb: kindTag(item.kind), plain: said, states: true }) };
  const marks = [...out.marks], facts = [...out.facts], more = [...out.more];
  const wait = waiting(list(item.effects));
  if (wait) marks.push(wait.mark);
  for (const e of list(item.effects)) {
    if (wait && wait.all.includes(e)) continue;
    const known = MARKS.map(([re, f]) => { const m = re.exec(e); return m && f(m); }).find(Boolean);
    if (known) marks.push({ ...known, full: e });
    else if (p && SAID.some((re) => re.test(e))) more.push(e);
    else facts.push(e);
  }
  // (the two states side by side only where the picture doesn't say them)
  return { ...out, facts, marks, more, states: out.states && (stateText(item, 'before') != null || stateText(item, 'after') != null), risks: list(item.warnings).map(risk) };
}

/** CONTENTS_FROM: a plan of this many lines gets its contents listed at the top. */
export const CONTENTS_FROM = 3;

/** contents(cs, ticks): the plan by what it is about — a row for each tile, in the order the plan first names them, and one for what is about none. */
export function contents(cs, ticks = []) {
  const rows = new Map();
  for (const it of items(cs)) {
    const p = picture(it, cs), k = p.tile || '';
    if (!rows.has(k)) rows.set(k, { tile: k, name: k ? k.slice(k.lastIndexOf('/') + 1) : 'The workspace', dir: k ? k.slice(0, k.lastIndexOf('/') + 1) : '', steps: [] });
    rows.get(k).steps.push({ n: it.n, icon: p.icon, label: p.label, verb: p.verb, said: p.said, state: it.result || (lineState(it) !== 'ok' ? 'no' : ticks.includes(it.n) ? 'on' : 'off'), risks: p.risks.map((r) => r.text), admin: !!(it.admin || it.needsAdmin) });
  }
  return [...rows.values()];
}
