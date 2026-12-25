// sound-film-map — a walking tour's stop: its spoken guide and a short film in
// its own box, a still map of the walk with a marker per stop in its tone,
// and one that can be moved, whose markers are the tile's to answer.
import { html, render, nothing } from '/vendor/xb-native.js';

let tour = null;
let heard = false;
let at = '';

async function load() {
  tour = await (await xbin.fetch(`/api/${xbin.self}/tours/3`)).json();
  paint();
}

const paint = () => render(!tour ? nothing : html`
  <screen title=${tour.title} style="scroll">
    <stack gap="m">
      <player src=${tour.guide.src} title=${tour.guide.title} duration=${tour.guide.seconds} @ended=${() => { heard = true; paint(); }}/>
      ${heard ? html`<text style="footnote" tone="ok">Heard</text>` : nothing}
      <player src=${tour.voice.src} kind="audio"/>
      <player kind="video" src=${tour.film.src} title=${tour.film.title} poster=${tour.film.poster} w=${tour.film.w} h=${tour.film.h} duration=${tour.film.seconds}/>
      <map markers=${tour.stops}/>
      <map markers=${tour.stops} height="l" interactive @tap=${(e) => { at = e.id; paint(); }}/>
      ${at ? html`<text style="footnote" tone="muted">${tour.stops.find((s) => s.id === at).title}</text>` : nothing}
    </stack>
  </screen>`);

load();
