// kit-gallery — the control kit on a full screen (D350), every value of
// every prop once: grid gaps, group and stat and kv and meter and avatar
// and time tones, a time in each type role and format, avatars at each
// size, meters as bars and rings, skeleton kinds, buttons in each style and
// size, disabled controls — a reference sheet more than a tile, as `text`
// and `icons` are for theirs.
import { html, render, repeat } from '/vendor/xb-native.js';

const TONES = ['muted', 'accent', 'ok', 'warn', 'danger'];
const TYPES = ['largeTitle', 'title', 'title2', 'title3', 'headline', 'body', 'callout', 'subheadline', 'footnote', 'caption', 'caption2', 'mono'];
const GAPS = ['none', 'xs', 's', 'm', 'l', 'xl', 'xxl'];
const now = Date.now();
const MIN = 60e3;

let replicas = 2, volume = 0.4, picked = '';
const paint = () => render(html`<screen title="Kit" style="scroll">
  <group title="Stats">
    <grid columns="3">
      ${repeat(['up', 'down', 'flat'], (t) => t, (t, i) => html`<stat label=${`Trend ${t}`} value=${[128, 64, 92][i]} unit="ms" trend=${t} delta=${['+12', '−8', '±0'][i]} deltaTone=${TONES[i + 1]}/>`)}
      ${repeat(TONES.filter((t) => t !== 'accent' && t !== 'ok' && t !== 'warn'), (t) => t, (t) => html`<stat label=${t} value="3" delta="+1" deltaTone=${t} spark=${[3, 5, 4, 6, 5, 8]}/>`)}
    </grid>
  </group>
  ${repeat(GAPS, (g) => g, (g) => html`<grid columns=${g === 'none' ? 1 : g === 'xxl' ? 6 : 4} gap=${g}>${repeat([1, 2, 3, 4], (n) => n, (n) => html`<skeleton kind="text" lines=${1}/>`)}</grid>`)}
  ${repeat(TONES, (t) => t, (t) => html`<group title=${`Group ${t}`} tone=${t}>
    <kv rows=${[{ label: 'Tone', value: t, tone: t }, { label: 'Mono', value: picked || 'a1b2c3', mono: true }]} @tap=${(e) => { picked = `row ${e.index}`; paint(); }}/>
    <meter label=${t} value=${0.2 * (TONES.indexOf(t) + 1)} tone=${t} kind=${TONES.indexOf(t) % 2 ? 'ring' : 'bar'}/>
    <stack axis="h" gap="s" align="center">
      ${repeat(['s', 'm', 'l'], (z) => z, (z) => html`<avatar name=${`Ada ${t}`} size=${z} tone=${t}/>`)}
      <time at=${now - (TONES.indexOf(t) + 1) * 7 * MIN} tone=${t} style="footnote"/>
    </stack>
  </group>`)}
  <group title="Times">
    ${repeat(TYPES, (s) => s, (s, i) => html`<time at=${now - i * 41 * MIN} style=${s} format=${['relative', 'time', 'date', 'datetime'][i % 4]}/>`)}
  </group>
  <group title="Loading">
    ${repeat(['text', 'row', 'stat', 'chart'], (k) => k, (k) => html`<skeleton kind=${k} lines=${2}/>`)}
  </group>
  <group title="Buttons">
    ${repeat(['filled', 'tinted', 'bordered', 'plain'], (st) => st, (st) => html`<stack axis="h" gap="s">
      <button style=${st} size="s" icon="plus">Small</button><button style=${st} size="m">Medium</button><button style=${st} role="destructive" size="s">Delete</button>
    </stack>`)}
  </group>
  <group title="Controls">
    <stepper label="Replicas" value=${replicas} min=${1} max=${3} @change=${(e) => { replicas = e.value; paint(); }}/>
    <slider label="Volume" value=${volume} step=${0.1} @change=${(e) => { volume = e.value; paint(); }}/>
    <stepper label="Locked" value=${3} min=${1} max=${3} disabled/>
    <slider label="Locked" value=${0.4} disabled/>
  </group>
</screen>`);
paint();
