// rows-layout — every part of a row beside every other: tones of the avatar,
// the badge, the marks and the labels, a detail in the middle or on the
// title's line, one to four lines of text, line breaks kept in a subtitle and
// a text; the days and words of a separator in a list; buttons in a colour.
import { html, render, repeat } from '/vendor/xb-native.js';

const TONES = ['muted', 'accent', 'ok', 'warn', 'danger'];
const DAY = 86400000;
const now = Date.now();
render(html`
  <screen title="Rows" style="scroll">
    <list>
      <separator at=${now}/>
      ${repeat(TONES, (t) => t, (t, i) => html`<row title=${`Tone ${t}`} avatar=${{ name: `${t} person`, tone: t }} badge=${String(i + 1)} badgeTone=${t} tone="accent"
        marks=${[{ icon: 'flag-fill', tone: t, label: `flag ${t}` }]} chips=${TONES.slice(0, i + 1).map((c) => ({ text: c, tone: c }))} ?unread=${i % 2 === 0}/>`)}
      <separator at=${now - DAY} tone="muted"/>
      <row title="A name that is far too long for the line it stands on, with a time" titleLines=${1} detail="14:05" detailPlace="title" subtitle="The time stays whole" text="One line of text, however long it goes on after that" textLines=${1}
           marks=${[{ icon: 'paperclip', label: 'has a file' }, { icon: 'star-fill', tone: 'warn', label: 'starred' }, { icon: 'bell-off', label: 'muted' }, { icon: 'lock' }]} nav/>
      <row title="Detail in the middle" icon="inbox" unread detail="42" detailPlace="center" text=${'Kept\nas\nwritten\nand cut\nafter four'} textLines=${4}/>
      <separator at=${now - 3 * DAY} tone="ok"/>
      <row title="No picture, unread" unread subtitle=${'Line one\nLine two\nLine three'} detail="9:41" detailPlace="title" badge="3" badgeTone="accent"/>
      <row title="A subtitle of two lines at most" subtitle=${'First\nSecond\nThird'} subtitleLines=${2}/>
      <separator text="New" tone="accent"/>
      <separator at="2026-08-02" tone="warn"/>
      <separator at="2025-12-25" tone="danger"/>
      <row title="Plain, as ever" subtitle="With a subtitle" detail="detail" icon="doc" badge="new" tone="ok">
        <actions menu="button"><button place="both" tone="muted">Both</button><button place="menu">In the menu</button></actions>
      </row>
    </list>
    <stack axis="h" wrap>${TONES.map((t) => html`<button tone=${t}>${t}</button>`)}</stack>
    <stack axis="h" wrap>${TONES.map((t) => html`<button tone=${t} style="filled" size="s">${t}</button>`)}</stack>
    <stack axis="h" wrap>${TONES.map((t) => html`<button tone=${t} style="tinted" size="s">${t}</button>`)}</stack>
    <stack axis="h" wrap>${TONES.map((t) => html`<button tone=${t} style="bordered" size="s">${t}</button>`)}</stack>
    <stack axis="h" wrap>${TONES.map((t) => html`<button tone=${t} role="plain">${t}</button>`)}</stack>
  </screen>`);
