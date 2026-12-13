/**
 * chat/commands.js — xbin's own slash commands (/vendor/chat/commands.js,
 * kit revision 6, D316): one table of names, words and arguments, and the
 * pure rules every surface runs them by — the kit's composer (the Agent tab,
 * the workspace agent's page), the agent template's page and its native
 * view. Each command is a shortcut to an action the surface already has (its
 * Stop, its new conversation, its model picker…); the surface runs it, and
 * nothing of it is sent to a model.
 *
 * A surface offers the commands it has — [{name, disabled}], `disabled` the
 * reason it can't run one now ('' it can) — and the rules here say:
 *
 *   - what the menu lists (commandMenu): xbin's commands in the table's
 *     order, then the coding agent's advertised ones in its order. For what
 *     is done to the agent's own context the agent's command of the same
 *     name wins — its /compact is the real compaction, its /clear clears
 *     its own context — and takes xbin's place in the list; xbin's is the
 *     fallback while it advertises none. A control of the surface itself
 *     stays xbin's whatever the agent advertises (`over`): /stop must stop
 *     the turn now — an agent's own would wait in the queue behind the
 *     turn it was meant to stop — and /help lists every command here, the
 *     agent's among them ('always'); /model, /mode and /effort are the
 *     surface's pickers while it has them, and the agent's own only where
 *     it has none ('able');
 *   - what sending a draft does (commandOf): only an exact command is one —
 *     "/" and a name (or an alias) offered here at the very start, one line,
 *     and what follows fits the command (`none`: nothing; `name`: one word,
 *     a model or a mode to pick). Anything else is a message, sent as
 *     today: "/etc/hosts is broken", "/compactly", a second line. A leading
 *     space or "//" sends the line as a message too;
 *   - which choice a name picks (pickName), and what /help lists (helpOf).
 *
 * Pure (no imports, no DOM): node-tested in hack/chat-commands.test.mjs.
 * Exports only grow (/vendor/chat/rev.js).
 */

/**
 * The commands. args: 'none' (nothing may follow) | 'name' (nothing, or one
 * word naming a choice: the picker opens without one). `{thing}` in a
 * description is what the surface calls a conversation (commandMenu o.thing).
 * aliases: other names it answers to (never a menu row of their own).
 * over: xbin's runs although the agent advertises the name — 'always', or
 * 'able' (while the surface can run it: not disabled).
 */
export const COMMANDS = Object.freeze([
  { name: 'compact', args: 'none', description: 'Summarise earlier turns now and keep working in this {thing}' },
  { name: 'clear', aliases: ['new'], args: 'none', description: 'Start over in a new {thing} with the same settings; this one is kept' },
  { name: 'stop', args: 'none', over: 'always', description: 'Stop the running turn' },
  { name: 'model', args: 'name', hint: 'model', over: 'able', description: 'Open the model picker, or switch to the model you name' },
  { name: 'mode', args: 'name', hint: 'mode', over: 'able', description: 'Open the mode picker, or switch to the mode you name' },
  { name: 'effort', args: 'name', hint: 'level', over: 'able', description: 'Open the reasoning effort picker, or pick the level you name' },
  { name: 'retry', aliases: ['resume'], args: 'none', description: 'Drive this {thing} again after it stopped or failed' },
  { name: 'learn', args: 'none', description: 'Distil this {thing} into a reusable skill' },
  { name: 'help', args: 'none', over: 'always', description: 'List the commands you can use here' },
].map((c) => Object.freeze({ hint: '', over: '', ...c, aliases: Object.freeze([...(c.aliases || [])]) })));

// xbin's command c, offered as x, runs although the agent advertises the name
const xbinOver = (c, x) => !!x && (c.over === 'always' || (c.over === 'able' && !x.disabled));

/** The words the surfaces say when they run a command, the same everywhere. */
export const SAY = Object.freeze({
  compacting: 'Compacting earlier turns…',
  compactQueued: 'Earlier turns are summarised when the running turn ends.',
  stopping: 'Stopping the running turn…',
  nothingRuns: 'nothing is running',
  files: 'A command takes no files: send the files as a message, or remove them first.',
  noCompact: (name) => `${name || 'the coding agent'} has no /compact`,
  pickerOpen: (what) => `The ${what} picker is open.`,
  noSuch: (what, name) => `No ${what} is called ‘${name}’: pick one in the ${what} picker.`,
  several: (what, name, list) => `‘${name}’ could be ${list.slice(0, 4).join(', ')}${list.length > 4 ? ' and more' : ''}: pick one in the ${what} picker.`,
  picked: (what, name) => `${String(what).charAt(0).toUpperCase()}${String(what).slice(1)} set to ${name}.`,
  offline: 'No connection: the command did not run.',
  escape: 'A message that starts with // or a space is sent as it is.',
  title: 'Commands here',
});

const clean = (n) => String(n ?? '').replace(/^\//, '');

/** spec(name): the command a name or an alias names (case aside), or null. */
export function spec(name) {
  const n = clean(name).toLowerCase();
  return COMMANDS.find((c) => c.name === n || c.aliases.includes(n)) || null;
}

// offer: what a surface offers, as name → {disabled, description?, hint?}
function offerMap(offer) {
  const m = new Map();
  for (const o of Array.isArray(offer) ? offer : []) {
    const x = typeof o === 'string' ? { name: o } : o;
    const c = x && spec(x.name);
    if (c && !m.has(c.name)) m.set(c.name, { disabled: String(x.disabled || ''), description: x.description || '', hint: x.hint || '' });
  }
  return m;
}

// the agent's advertised names, as typed ("/" dropped), lower-cased for the clash rule
const agentNames = (agent) => new Set((Array.isArray(agent) ? agent : []).filter((c) => c && c.name).map((c) => clean(c.name).toLowerCase()));

/**
 * runner(name, offer, agent): who runs a command name here — 'agent' (its
 * own: sent to it as text, as before), 'xbin' (the surface runs it — also
 * where the agent advertises the name and the command is the surface's own
 * control, `over`), or '' (neither: it is no command here).
 */
export function runner(name, offer, agent) {
  const n = clean(name).toLowerCase();
  if (!n) return '';
  const c = spec(n);
  const x = c ? offerMap(offer).get(c.name) : null;
  // (an alias the agent advertises is always its own: `over` is about a command's own name)
  if (agentNames(agent).has(n)) return c && n === c.name && xbinOver(c, x) ? 'xbin' : 'agent';
  return x ? 'xbin' : '';
}

/**
 * commandMenu(offer, agent, o): the slash menu's commands, one row per name —
 * [{name, description, hint, xbin, disabled, aliases}]. xbin's offered ones
 * in the table's order, each replaced by the agent's own row where it
 * advertises that name — unless the command is the surface's own control
 * (`over`: /stop and /help always, a picker while the surface has it) —;
 * then the agent's others, in its order. An alias the agent advertises is
 * its row (xbin's command keeps its name).
 *   offer   [{name, disabled?, description?, hint?} | name]
 *   agent   the agent's advertised commands [{name, description, hint}]
 *   o.thing what the surface calls a conversation ('conversation')
 */
export function commandMenu(offer, agent, o = {}) {
  const thing = o.thing || 'conversation';
  const offered = offerMap(offer);
  const ag = (Array.isArray(agent) ? agent : []).filter((c) => c && c.name)
    .map((c) => ({ name: clean(c.name), description: c.description || '', hint: c.hint || (c.input && c.input.hint) || '', xbin: false, disabled: '', aliases: [] }));
  const own = new Map(ag.map((c) => [c.name.toLowerCase(), c]));
  const out = [], used = new Set();
  for (const c of COMMANDS) {
    const x = offered.get(c.name);
    if (!x) continue;
    const mine = own.get(c.name);
    if (mine && !xbinOver(c, x)) { out.push(mine); used.add(mine); continue; }
    if (mine) used.add(mine); // the surface's own control takes the name (`over`): the agent's row is not listed twice
    out.push({ name: c.name, description: (x.description || c.description).replace(/\{thing\}/g, thing), hint: x.hint || c.hint,
      xbin: true, disabled: x.disabled, aliases: c.aliases.filter((a) => !own.has(a)) });
  }
  for (const c of ag) if (!used.has(c)) out.push(c);
  return out;
}

/**
 * commandOf(draft, offer, agent): what sending the draft does —
 *   null   a message: send it as typed (as ever)
 *   {by: 'agent', name, args}  the coding agent's own command: sent to it as
 *          text, as before
 *   {by: 'xbin', name, alias, args, disabled}  xbin's: the surface runs it
 *          (`disabled`: says why instead) and sends nothing
 * Only an exact command is one: the draft starts with "/" and a name — no
 * space before it, not "//" — trailing blanks aside it is one line, and
 * what follows the name fits the command.
 */
export function commandOf(draft, offer, agent) {
  const raw = String(draft ?? '');
  if (raw[0] !== '/' || raw[1] === '/') return null;
  const line = raw.replace(/\s+$/, '');
  if (/[\r\n]/.test(line)) return null;
  const m = /^\/([\w:.-]+)(?:[ \t]+(.*))?$/.exec(line);
  if (!m) return null;
  const name = m[1], args = (m[2] || '').trim();
  const who = runner(name, offer, agent);
  if (who === 'agent') return { by: 'agent', name, args };
  if (who !== 'xbin') return null;
  const c = spec(name);
  if (c.args === 'none' && args) return null;
  if (c.args === 'name' && args && !/^\S{1,80}$/.test(args)) return null;
  const x = offerMap(offer).get(c.name);
  return { by: 'xbin', name: c.name, alias: name.toLowerCase() === c.name ? '' : name.toLowerCase(), args, disabled: x.disabled };
}

/**
 * typedCommand(menu, draft): the xbin row a draft names in full while it is
 * being typed ("/clear", "/model ", "/model gpt"), for the line under the
 * menu that says what Enter will do — null otherwise.
 */
export function typedCommand(menu, draft) {
  const m = /^\/([\w:.-]+)(?:[ \t]+(\S*))?[ \t]*$/.exec(String(draft ?? ''));
  if (!m) return null;
  const c = spec(m[1]);
  const row = c && (Array.isArray(menu) ? menu : []).find((r) => r && r.xbin && r.name === c.name);
  if (!row || (c.args === 'none' && m[2])) return null;
  return row;
}

// a name as it is compared: case, blanks, "-" and "_" aside
const norm = (s) => String(s ?? '').toLowerCase().replace(/[\s_-]+/g, '');

/**
 * pickName(choices, name): the choice a typed name picks — {pick} when it
 * names exactly one (its value or its name, case, blanks, "-" and "_"
 * aside; else the one whose value or name contains it), {many: [choice…]}
 * when it could be several, {none: true} when none.
 *   choices [{value, name}]
 */
export function pickName(choices, name) {
  const list = (Array.isArray(choices) ? choices : []).filter((c) => c && c.value != null);
  const n = norm(name);
  if (!n) return { none: true };
  const uniq = (xs) => [...new Map(xs.map((c) => [String(c.value), c])).values()];
  const exact = uniq(list.filter((c) => norm(c.value) === n || norm(c.name) === n));
  if (exact.length === 1) return { pick: exact[0] };
  if (exact.length > 1) return { many: exact };
  const part = uniq(list.filter((c) => norm(c.value).includes(n) || norm(c.name).includes(n)));
  return part.length === 1 ? { pick: part[0] } : part.length ? { many: part } : { none: true };
}

/**
 * helpOf(menu, o): what /help lists, drawn locally —
 * {title, rows: [{name, also, text, by, disabled}], others, escape}: one
 * row per command (xbin's say they are xbin's — by 'xbin' — the agent's are
 * its own, by o.agentName), a disabled one with why it can't run now;
 * `others` says where the agent's go ('' when it advertises none).
 */
export function helpOf(menu, o = {}) {
  const who = o.agentName || 'the agent';
  const rows = (Array.isArray(menu) ? menu : []).filter((r) => r && r.name).map((r) => ({
    name: r.name, also: (r.aliases || []).slice(), by: r.xbin ? 'xbin' : who,
    text: r.description || '', disabled: r.disabled || '',
  }));
  const others = rows.some((r) => r.by !== 'xbin') ? `The commands without the xbin chip are ${who}’s own: they go to it as a message.` : '';
  return { title: SAY.title, rows, others, escape: SAY.escape };
}

/** helpText(help): /help as plain lines (a native hint, a log). */
export function helpText(h) {
  return [h.title, ...h.rows.map((r) => `/${r.name}${r.also.length ? ` (or /${r.also.join(', /')})` : ''}: ${r.text}${r.disabled ? ` (not now: ${r.disabled})` : ''}${r.by === 'xbin' ? '' : ` (${r.by})`}`),
    h.escape].join('\n');
}
