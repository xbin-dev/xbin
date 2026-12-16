// card-loading — a card whose backend hasn't answered yet (D350): the house
// grey loading look (skeleton: stat, chart, row and text shapes — never a
// spinner), and cardState('loading') for the app's own look over it.
import { html, render, widget, native } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let d = null;
function paint() {
  render(html`<screen title="Usage"><section><row title="Today" detail=${d?.today ?? '…'}/></section></screen>`);
  if (!d) {
    widget(html`<stack gap="s">
      <grid columns="3"><skeleton kind="stat"/><skeleton kind="stat"/><skeleton kind="stat"/></grid>
      <skeleton kind="chart"/><skeleton kind="row"/><skeleton lines=${2}/>
    </stack>`);
    native.cardState({ state: 'loading' });
    return;
  }
  native.cardState(null);
  widget(html`<stat label="Today" value=${d.today}/>`);
}
paint();
selfApi('/usage').then((x) => { d = x; paint(); native.ready(); });
