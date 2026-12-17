// kit-moments — the kit's second round on a full screen (D350): moments the
// app formats in the reader's locale and keeps current, every format once —
// a row's trailing time (`detailAt`) and a time in its title (`titleAt`),
// on a 12-hour clock and a 24-hour one (`hour12`), its title and subtitle
// held to a few lines (`titleLines`, `subtitleLines`); a `time` on both
// clocks; buttons with a time in their label (`labelAt`); a stat's value in
// every tone (`valueTone`); and a schedule (`agenda`) whose lines the tile
// answers itself (@tap), in every tone.
import { html, render, repeat } from '/vendor/xb-native.js';

const TONES = ['muted', 'accent', 'ok', 'warn', 'danger'];
const FORMATS = ['relative', 'time', 'date', 'datetime'];
const now = Date.now();
const MIN = 60e3, H = 60 * MIN;
const BUILDS = ['nightly', 'release', 'docs', 'canary'];

let opened = '';
const paint = () => render(html`<screen title="Moments" style="scroll">
  <grid columns="5" gap="s">
    ${repeat(TONES, (t) => t, (t, i) => html`<stat label=${t} value=${String([3, 12, 41, 2, 1][i])} valueTone=${t}/>`)}
  </grid>
  <section title="Builds">
    ${repeat(FORMATS, (f) => f, (f, i) => html`<row title=${`${BUILDS[i]} starts at {time}`} titleAt=${now + (i + 1) * H} titleFormat=${f}
      hour12=${i % 2 === 0} subtitle="Runs the whole suite on every target, then publishes the images and the release notes for review"
      titleLines=${1} subtitleLines=${i + 1} detailAt=${now - (3 * i + 2) * MIN} detailFormat=${f}/>`)}
  </section>
  <stack axis="h" gap="m">
    <time at=${now + 45 * MIN} format="time" hour12=${true} style="headline"/>
    <time at=${now + 45 * MIN} format="time" hour12=${false} style="headline"/>
    <time at=${now + 26 * H} format="datetime" hour12=${false} style="footnote" tone="muted"/>
  </stack>
  <stack axis="h" gap="s" wrap>
    ${repeat(FORMATS, (f) => f, (f, i) => html`<button style="bordered" size="s" icon="clock" labelAt=${now + (i + 1) * 30 * MIN}
      labelFormat=${f} hour12=${i % 2 === 1}>${'Hold {time}'}</button>`)}
  </stack>
  <group title=${opened || 'Today'}>
    <agenda hour12=${false} @tap=${(e) => { opened = `Opened line ${e.index + 1}`; paint(); }} rows=${TONES.map((t, i) => ({
      at: i === 4 ? now + 20 * H : now + (i + 1) * 40 * MIN, format: i === 4 ? 'datetime' : undefined,
      title: ['Standup', 'Design review', 'Deploy window', 'Incident review', 'On-call handover'][i],
      detail: i % 2 ? 'Room 4' : undefined, tone: t }))}/>
  </group>
</screen>`);
paint();
