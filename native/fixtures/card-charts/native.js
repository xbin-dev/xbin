// card-charts — a cloud bill's card on a mobile screen (D350): this month's
// spend as a stat, where it goes as a donut (chart.donut) and the last
// weeks stacked by service (chart.stackedBar) — both behind their feature
// flags: an app without them gets the bars and the line it knows.
import { html, render, widget, native } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let b = null;
async function load() { b = await selfApi('/bill'); paint(); native.ready(); }
function paint() {
  render(html`<screen title="Cloud bill"><section><row title="This month" detail=${b?.total ?? '…'}/></section></screen>`);
  if (!b) { widget(html`<skeleton kind="chart"/>`); return; }
  const donut = native.supports('chart.donut') ? 'donut' : 'bar';
  const stacked = native.supports('chart.stackedBar') ? 'stackedBar' : 'line';
  widget(html`<stack gap="s">
    <stack axis="h" gap="m" align="center">
      <stat label="This month" value=${b.total} delta=${b.delta} trend="up" deltaTone="warn"/>
      <chart kind=${donut} x="category" y="number" height="s" series=${[{ name: 'by service', points: b.byService }]}/>
    </stack>
    <chart kind=${stacked} x="category" y="number" height="s" series=${b.weeks}/>
    <button style="tinted" size="s" icon="share" action=${{ share: { file: b.export, text: `Cloud bill, ${b.month}` } }}>Export</button>
  </stack>`);
}
native.on('refresh', load);
paint();
load();
