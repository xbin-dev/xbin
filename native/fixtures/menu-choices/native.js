// menu-choices — a letter being written (D419): Send stands out in the bar,
// and held it offers when to send; a view menu holds choices with ticks (a
// picker, one of several, toggles, one behind a submenu); menus in every
// look and one that is off; a code that runs out in 4:59.
import { html, render } from '/vendor/xb-native.js';

let sort = 'date';
let shown = ['from'];
let size = 'm';
let threads = true;
let sent = '';
const later = () => html`
    <button icon="clock" @tap=${() => { sent = 'tonight'; paint(); }}>Tonight, 21:00</button>
    <button icon="sun" @tap=${() => { sent = 'tomorrow'; paint(); }}>Tomorrow, 8:00</button>
    <divider/>
    <button icon="calendar" @tap=${() => {}}>Pick a time</button>`;
const paint = () => render(html`
  <screen title="New message">
    <toolbar>
      <menu icon="sliders" label="View">
        <picker label="Sort by" value=${sort} .options=${[{ value: 'date', label: 'Date', icon: 'calendar' }, { value: 'from', label: 'Sender', icon: 'person' }, { value: 'size', label: 'Size', section: 'More' }]} @change=${(e) => { sort = e.value; paint(); }}/>
        <divider/>
        <picker label="Columns" multiple .values=${shown} .options=${[{ value: 'from', label: 'From' }, { value: 'files', label: 'Files' }]} @select=${(e) => { shown = e.values; paint(); }}/>
        <picker label="Text size" style="menu" value=${size} .options=${[{ value: 's', label: 'Small' }, { value: 'm', label: 'Regular' }]} @change=${(e) => { size = e.value; paint(); }}/>
        <toggle label="Threads" value=${threads} @change=${(e) => { threads = e.value; paint(); }}/>
      </menu>
      <menu label="Send" icon="arrow-up" style="filled" role="primary" @tap=${() => { sent = 'now'; paint(); }}>${later()}</menu>
    </toolbar>
    <section title="Sent">
      <row title=${sent || 'Not yet'}/>
      <row title="Sorted by" detail=${sort}/>
      <row title="Threads" detail=${threads ? 'On' : 'Off'}/>
    </section>
    <stack axis="h" gap="s" wrap>
      <menu label="Tinted" style="tinted" role="secondary">${later()}</menu>
      <menu label="Bordered" style="bordered">${later()}</menu>
      <menu label="Plain" style="plain">${later()}</menu>
      <menu label="Off" style="tinted" disabled>${later()}</menu>
    </stack>
    <stack axis="h"><text>Your code works for</text><time at="2026-09-21T14:18:19Z" format="timer" style="headline" tone="warn"/></stack>
    <button role="primary" shortcut="cmd+return" @tap=${() => { sent = 'now'; paint(); }}>Send</button>
  </screen>`);
paint();
