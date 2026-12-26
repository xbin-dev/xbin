// rows-live — an agent's conversations: which one works, which waits, which
// is new, with the last thing said or what it is at now.
import { html, render, repeat, nothing } from '/vendor/xb-native.js';

let chats = [];
async function load() {
  chats = await (await xbin.fetch(`/api/${xbin.self}/chats`)).json();
  paint();
}

const STATE = { work: 'Working: ', agent: 'Working: ', needs: 'Needs your approval' };
const paint = () => render(html`
  <screen title="Chats" style="list">
    <list style="plain">
      ${repeat(chats, (c) => c.id, (c) => html`
        <row title=${c.title} subtitle=${c.live ? `${STATE[c.live]}${c.now ?? ''}` : c.last} text=${c.live ? c.last : nothing} detailAt=${c.at} detailPlace="title"
          live=${c.live ?? nothing} unread=${c.unread ?? nothing} avatar=${c.who ? { name: c.who } : nothing} icon=${c.icon ?? nothing} @tap=${() => {}}>
          <actions menu="press"><button label="Archive" icon="archive" @tap=${() => {}}/></actions>
        </row>`)}
    </list>
  </screen>`);

load();
