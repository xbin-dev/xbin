// pager-cards — a trip in cards swiped sideways (D419): `pager style="cards"`
// with the next day at the edge and dots under it, pictures in a pager of a
// given height, a page as tall as what it holds, a pager without dots, and
// recent places in a row that scrolls sideways (`stack scroll`).
import { html, render, repeat } from '/vendor/xb-native.js';

// 96 × 60 px, a disc on a colour
const PICS = [
  'iVBORw0KGgoAAAANSUhEUgAAAGAAAAA8CAIAAAAWtijjAAAAqklEQVR42u3aURGAUAgEQJqYxLgGMKE2cN4PILozl2D/4C62/ZKHBAJAgAABAgQIECABNA/oOJfyR6BFmnamGEHTyBSzdOqNYhZNPVMM1Skzirk6NUaAuoFSdQqMYrpOthGgPqAynVQjQE1AxTp5RoAAAQIECBAgQIAAAQIE6DtArnlAPoqAtBp6McXhL4B089Yd9kEWZjaKVq520oAAAQIESAABAgToPbkBAShBYKQvSuIAAAAASUVORK5CYII=',
  'iVBORw0KGgoAAAANSUhEUgAAAGAAAAA8CAIAAAAWtijjAAAArklEQVR42u3aQRGAMAwEwAjAFXawhAosIAwHTD9NCN2ZU7C/5C72Y5OXBAJAgAABAgQIECAB1A/ous+RrAg0SFPOFC1oCpmil06+UfSiyWeKpjppRtFXJ8cIUDXQVJ0Eo+iuM9sIUB1Qms5UI0BFQMk684wAAQIECBAgQIAAAQIECNB/gFzzgHwUAWk19GKKwyWAdPPWHfZBFmY2ilaudtKAAAECBEgAAQIE6Dt5AKOv/qAslNsDAAAAAElFTkSuQmCC',
  'iVBORw0KGgoAAAANSUhEUgAAAGAAAAA8CAIAAAAWtijjAAAAq0lEQVR42u3aQQ3AMAwDwCAp+3IZlbEYg6mfJst6khHcL7HjGkNeEggAAQIECBAgQIAEUD+ge86VnAi0SFPOFC1oCpmil06+UfSiyWeKpjppRtFXJ8cIUDXQVp0Eo+ius9sIUB1Qms5WI0BFQMk6+4wAAQIECBAgQIAAAQIECNB/gFzzgHwUAWk19GKKwyOAdPPWHfZBFmY2ilaudtKAAAECBEgAAQIE6Dt5AFMYnTgNsOpDAAAAAElFTkSuQmCC',
];
const days = [
  { id: 'mon', title: 'Monday', plan: ['Train at 9:12, platform 4', 'Check in after 15:00'] },
  { id: 'tue', title: 'Tuesday', plan: ['Museum, tickets for 10:30', 'Lunch at the harbour', 'Boat back at 17:45'] },
  { id: 'wed', title: 'Wednesday', plan: ['Home at noon'] },
];
let day = 'mon';
let step = 0;
const paint = () => render(html`
  <screen title="Copenhagen">
    <pager style="cards" selected=${day} @change=${(e) => { day = e.key; paint(); }}>
      ${repeat(days, (d) => d.id, (d) => html`<group title=${d.title}><stack gap="xs">${d.plan.map((p) => html`<text style="subheadline">${p}</text>`)}</stack></group>`)}
    </pager>
    <text style="headline">Places</text>
    <stack axis="h" gap="s" scroll>
      ${['Nyhavn', 'Tivoli', 'The Round Tower', 'Louisiana'].map((p) => html`<group><text style="headline">${p}</text><text style="footnote" tone="muted">Saved in May</text></group>`)}
    </stack>
    <pager height="m" dots>
      ${PICS.map((c, i) => html`<image src=${`data:image/png;base64,${c}`} alt=${`Picture ${i + 1}`}/>`)}
    </pager>
    <pager style="page" .dots=${false} selected=${`s${step}`} @change=${(e) => { step = Number(e.key.slice(1)); paint(); }}>
      ${['Pack', 'Lock the door', 'Go'].map((s, i) => html`<text key=${`s${i}`}>${`${i + 1}. ${s}`}</text>`)}
    </pager>
  </screen>`);
paint();
