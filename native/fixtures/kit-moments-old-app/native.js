// kit-moments-old-app — a tile written for the kit's second round, in an app
// released before it (D350): its soft props are left out of that app's tree
// — the line limits and the value's tone simply don't show — and a moment
// the app can't format arrives as words the runtime wrote: the row's
// trailing time, the title's and the label's {time}. Nothing is
// `unsupported`: that app draws the card it always drew. The clocks are
// explicit (hour12), so the words don't depend on the machine's ICU.
import { html, render, widget } from '/vendor/xb-native.js';

const MIN = 60e3;
const now = Date.now();
const view = () => html`<stack gap="s">
  <stat label="Needs you" value="3" valueTone="warn"/>
  <row title="Release notes for v2.14" subtitle="Which branch should I tag: main or release/2.14?" titleLines=${1} subtitleLines=${1}
    detailAt=${now - 10 * MIN} icon="question"/>
  <row title=${'Standup at {time}'} titleAt=${now + 47 * MIN} titleFormat="time" hour12=${false}/>
  <time at=${now - 10 * MIN} format="time" hour12=${false}/>
  <button style="filled" size="s" icon="clock" labelAt=${now + 17 * MIN} hour12=${true}>${'Hold {time}'}</button>
</stack>`;
render(html`<screen title="Old app" style="scroll">${view()}</screen>`);
widget(view());
