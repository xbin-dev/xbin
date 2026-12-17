// The card lab's card (see xbin.json): what the UI tests read off the app.
import { html, widget, native } from '/vendor/xb-native.js';

// how long ready() waits after the runtime starts: the app's kept copy stays meanwhile
const HOLD = 8000;
let runs = 0;
let ready = false;

function paint() {
  const b = native.card ?? {};
  const scale = Number(b.textScale ?? 1).toFixed(2);
  widget(html`<stack gap="s">
    <text style="footnote" tone="muted">box ${b.span ?? '-'}x${b.rows ?? '-'} scale ${scale} grown ${b.grownRows ?? '-'}</text>
    <text style="footnote">runs ${runs} ready ${ready ? 'yes' : 'no'}</text>
    <stack axis="h" gap="s">
      <button style="bordered" size="s" action=${{ link: 'https://example.com/cardlab' }}>Example</button>
      <button style="bordered" size="s" action=${{ open: 'second' }}>Second</button>
    </stack>
  </stack>`);
}

native.on('card', paint);
paint();
runs = ((await native.store.get('runs')) ?? 0) + 1;
await native.store.set('runs', runs);
paint();
setTimeout(() => { ready = true; paint(); native.ready(); }, HOLD);
