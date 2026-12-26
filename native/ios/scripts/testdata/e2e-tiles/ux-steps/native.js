// ux-steps — an agent's app in small, for the UI tests (XbinUxStepsTests,
// D425): four tabs in a bar, each a stack of its own; a deep link picks its
// tab and pushes; a restart comes back to both. `#split` puts a list and its
// detail side by side in the first tab.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { conversation, openRoom } from './room.js';

const TABS = [['chats', 'Chats', 'chat'], ['projects', 'Projects', 'folder'], ['automations', 'Automations', 'clock'], ['agents', 'Agents', 'terminal']];
const kept = native.state ?? {};
let tab = kept.tab ?? 'chats';
let stacks = { chats: [], projects: [], automations: [], agents: [], ...(kept.stacks ?? {}) };
let split = false, waiting = 2, more = 0, query = '';

const save = () => native.saveState({ tab, stacks });
const go = (name, stack) => { tab = name; stacks = { ...stacks, [name]: stack }; if (name === 'chats' && stack[0]) openRoom(stack[0], paint); save(); paint(); };
const push = (id) => go(tab, [...stacks[tab], id]);

function follow() {
  const h = decodeURIComponent(location.hash.slice(1));
  split = /(^|&)split/.test(h);
  const t = /(?:^|&)t=([^&]+)/.exec(h);
  if (t) { const [name, ...stack] = t[1].split('/'); if (name in stacks) { go(name, stack); return; } }
  paint();
}
addEventListener('hashchange', follow);

const LIVE = { 2: 'work', 5: 'needs', 7: 'agent' };
const SAYS = { work: 'Working: reading 4 files', agent: 'Working: editing settings.js', needs: 'Needs your approval' };
const chatRow = (i) => html`
  <row title=${`Conversation ${i}`} subtitle=${LIVE[i % 9] ? SAYS[LIVE[i % 9]] : `The last thing said in ${i}`} detailAt=${Date.now() - i * 1000000} detailPlace="title"
    live=${LIVE[i % 9] ?? nothing} unread=${i % 4 === 1} @tap=${() => push(`c${i}`)}>
    <actions menu="press"><button label="Archive" icon="archive" @tap=${() => { waiting = 0; paint(); }}/></actions>
  </row>`;

const lists = {
  chats: () => html`
    <screen title="Chats" style="list" search=${query} searchPlaceholder="Search conversations" @search=${(e) => { query = e.value; paint(); }}>
      <toolbar>
        <menu label="More" icon="ellipsis"><button label="Settings" icon="gear" @tap=${() => push('settings')}/><button label="Three deep" @tap=${() => go('projects', ['p1', 'p1.t2', 'p1.t2.r3'])}/></menu>
        <button label="New chat" icon="compose" role="primary" @tap=${() => push('new')}/>
      </toolbar>
      <list style="plain">${repeat(Array.from({ length: 40 }, (_, i) => i + 1).filter((i) => `Conversation ${i}`.includes(query)), (i) => `c${i}`, chatRow)}</list>
    </screen>`,
  projects: () => html`
    <screen title="Projects" style="list"><list style="plain">
      ${repeat(Array.from({ length: 30 }, (_, i) => i + 1), (i) => `p${i}`, (i) => html`<row title=${`Project ${i}`} subtitle=${`${i} tasks`} nav @tap=${() => push(`p${i}`)}/>`)}
    </list></screen>`,
  automations: () => html`
    <screen title="Automations" style="list"><list style="plain">
      <row title="Every day at 03:00" subtitle="Nightly report" live="work" @tap=${() => push('a1')}/>
    </list></screen>`,
  agents: () => html`<screen title="Agents" style="list"><empty icon="terminal" title="No agent is running"/></screen>`,
};

const detail = (name, id, depth) => (name === 'chats' && /^c\d/.test(id) ? conversation(id, { onDeeper: () => push(`${id}.d`) }) : html`
  <screen key=${`${name}/${id}`} title=${`Screen ${id}`} style="list">
    <section title="Where">
      <row title="Depth" detail=${String(depth)}/>
      <row title="Deeper" nav @tap=${() => push(`${id}.${depth + 1}`)}/>
      <row title="Over to projects" @tap=${() => { tab = 'projects'; save(); paint(); }}/>
      <row title="Another tab at once" @tap=${() => go('projects', ['p1', 'p1.t2', 'p1.t2.r3'])}/>
    </section>
  </screen>`);

const stackOf = (name) => html`
  <nav @pop=${(e) => { stacks = { ...stacks, [name]: stacks[name].slice(0, Math.max(0, e.depth - 1)) }; save(); paint(); }}>
    ${lists[name]()}
    ${repeat(stacks[name], (id) => `${name}/${id}`, (id) => detail(name, id, stacks[name].indexOf(id) + 1))}
  </nav>`;

// a list and its detail in a tab
const sides = () => html`
  <split detail=${stacks.chats.length > 0} @close=${() => { stacks = { ...stacks, chats: [] }; save(); paint(); }}>
    ${lists.chats()}
    ${stacks.chats.length ? detail('chats', stacks.chats[stacks.chats.length - 1], 1) : html`<screen title="Nothing open"><empty icon="chat" title="Pick a conversation"/></screen>`}
  </split>`;

const badge = (name) => (name === 'chats' && waiting ? String(waiting) : name === 'automations' && more ? String(more) : nothing);
function paint() {
  render(html`
    <tabs style="bar" selected=${tab} @change=${(e) => { tab = e.key; more = tab === 'projects' ? 3 : more; save(); paint(); }}>
      ${TABS.map(([key, title, icon]) => html`<tab key=${key} title=${title} icon=${icon} badge=${badge(key)}>${split && key === 'chats' ? sides() : stackOf(key)}</tab>`)}
    </tabs>`);
}

if (stacks.chats[0]) openRoom(stacks.chats[0], paint);
follow();
