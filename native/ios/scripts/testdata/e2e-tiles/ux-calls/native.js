// What the app does when a tile's code asks (D420–D422), for the UI tests
// (XbinUxCallsTests): a button asks for each thing, the row "Heard" says what
// came back, "Undone" counts what an undo ran. Three tabs, so a toast is seen
// over a tab bar, a composer and a bottom bar. Static data.
import { html, render, native } from '/vendor/xb-native.js';

let tab = 'calls', heard = 'nothing yet', undone = 0, note = '', draft = '', sheet = false, loops = 0, find = '';
const paint = () => render(view());
const say = (what, v) => { heard = `${what}: ${typeof v === 'string' ? v : JSON.stringify(v)}`; paint(); };
const ask = (what, p) => p.then((v) => say(what, v), (e) => say(what, e.message));
const back = (what) => () => { undone++; heard = `undid ${what}`; paint(); };

const archive = () => ask('toast', native.toast({ text: 'Archived', icon: 'archive', undo: back('Archive') }));
const plain = (text, o = {}) => ask('toast', native.toast({ text, ...o }));
const offer = (label) => { native.undo(label, back(label)); say('offered', label); };
const OPTIONS = [{ id: 'evening', label: 'This evening' }, { id: 'never', label: 'Never', disabled: true }, { id: 'delete', label: 'Delete', role: 'destructive' }];
const choose = () => native.choose({ title: 'Snooze until', message: 'It comes back then.', options: OPTIONS });
const twice = () => { choose().then((v) => { const first = v; second.then((w) => say('two', [first, w])); }); const second = choose(); };
async function loop() {
  loops = 0;
  try { for (;;) { await choose(); loops++; } } catch (e) { say('loop', `${loops} then ${e.message}`); }
}
const later = (what, f) => () => { say(what, 'waiting'); setTimeout(f, 12000); }; // (time to leave the tile on a slow machine)
const event = () => native.addEvent({ title: 'Design review', start: '2027-03-05T10:00:00Z', location: 'Room 4', notes: 'From the tile.', url: 'https://example.com/r' });

const button = (label, f) => html`<button @tap=${f}>${label}</button>`;
const calls = () => html`<screen title="Calls" style="form">
  <section>
    <row title="Heard" subtitle=${heard}/>
    <row title="Undone" detail=${undone}/>
    <field label="Note" value=${note} @input=${(e) => { note = e.value; }}/>
  </section>
  <section>
    ${button('Archive', archive)}
    ${button('Long toast', () => plain('Three letters were moved to a folder with quite a long name', { action: 'View', tone: 'ok', seconds: 30 }))}
    ${button('Offer two', () => { native.undo('Move', back('Move')); offer('Label'); })}
    ${button('Choose', () => ask('choose', choose()))}
    ${button('Choose twice', twice)}
    ${button('Choose forever', loop)}
    ${button('Sheet', () => { sheet = true; paint(); })}
  </section>
  <section>
    ${button('Scan', () => ask('scan', native.scan()))}
    ${button('Add event', () => ask('event', event()))}
    ${button('Open Messages', () => ask('open', native.open('sms:+15550100?body=On%20my%20way')))}
    ${button('Open script', () => ask('open', native.open('javascript:alert(1)')))}
    ${button('Buzz', () => { for (let i = 0; i < 40; i++) native.haptic('light'); say('haptic', 'asked'); })}
    <button action=${{ link: 'tel:+15550100' }}>Call</button>
  </section>
  <section>
    ${button('Choose later', later('later', () => ask('later', choose())))}
    ${button('Toast later', later('later', () => plain('Too late')))}
  </section>
  <sheet open=${sheet} title="Letter" @dismiss=${() => { sheet = false; paint(); }}>
    <row title="Heard here" subtitle=${heard}/>
    ${button('Toast here', () => plain('Draft saved', { icon: 'check', seconds: 30 }))}
    ${button('Choose here', () => ask('choose', choose()))}
    ${button('Close and tell', () => { sheet = false; paint(); archive(); })}
  </sheet>
</screen>`;

const view = () => html`<tabs style="bar" selected=${tab} @change=${(e) => { tab = e.key; paint(); }}>
  <tab key="calls" title="Calls" icon="bell">${calls()}</tab>
  <tab key="chat" title="Chat" icon="chat"><screen title="Chat">
    <toolbar><button icon="archive" @tap=${() => plain('Moved', { seconds: 30 })}>Move</button></toolbar>
    <transcript><message role="user" text="Hello"/><message role="assistant" text=${heard}/></transcript>
    <composer value=${draft} placeholder="Message" @input=${(e) => { draft = e.value; }} @send=${() => { draft = ''; paint(); }}/>
  </screen></tab>
  <tab key="bar" title="Bar" icon="inbox"><screen title="Bar" style="list" search=${find} @search=${(e) => { find = e.value; say('search', find); }}>
    <toolbar place="bottom"><button icon="archive" @tap=${() => plain('Filed', { seconds: 30 })}>File</button></toolbar>
    <section><row title="Heard" subtitle=${heard}/></section>
  </screen></tab>
</tabs>`;
paint();
