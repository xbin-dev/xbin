// card-ops — a service's health card on a mobile screen (D350), laid out
// for its box (xbin.native.card): full width with rows "auto" — stats in a
// grid (trends, deltas in their tones, an action each: an inner screen, the
// web page), meters (a bar, a ring), who is on call and since when (avatar,
// time), facts with actions (copy, share, a confirmed DELETE), and buttons
// in the kit's styles — a confirmed restart the app sends itself and then
// refreshes; full width and short: the stats and the buttons; one column:
// one stat and the CPU. Older apps fall back by the caps (old-app-kit).
import { html, render, widget, native, nothing } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let h = null;
async function load() {
  h = await selfApi('/health');
  paint();
  native.ready();
}
const pct = (x) => `${(x * 100).toFixed(1)}`;

function paint() {
  render(html`<screen title=${h?.service ?? 'Service'} style="list"><section>
    <row title="Requests" detail=${h ? `${h.requests}/min` : '…'}/>
  </section></screen>`);
  if (!h) { widget(html`<grid columns="3"><skeleton kind="stat"/><skeleton kind="stat"/><skeleton kind="stat"/></grid>`); return; }
  const box = native.card ?? (native.widgetSize === 'wide' ? { span: 4, rows: 3 } : { span: 2, rows: 3 });
  const requests = html`<stat label="Requests" value=${h.requests} unit="/min" delta=${h.reqDelta} trend=${h.reqTrend} deltaTone=${h.reqTone} action=${{ open: 'traffic' }}/>`;
  const p95 = html`<stat label="p95" value=${h.p95} unit="ms" delta=${h.p95Delta} trend=${h.p95Trend} deltaTone=${h.p95Tone} action=${{ web: 'latency.html' }}/>`;
  const errors = html`<stat label="Errors" value=${pct(h.errors)} unit="%" delta=${h.errDelta} trend="flat" deltaTone="muted"/>`;
  const cpu = html`<meter label="CPU" value=${h.cpu} tone="accent"/>`;
  const restart = html`<button style="bordered" size="s" role="destructive" icon="refresh"
    action=${{ call: { path: '/restart', confirm: { title: `Restart ${h.service}?`, message: 'Requests in flight are retried by the load balancer.', label: 'Restart', destructive: true }, then: 'refresh' } }}>Restart</button>`;
  const buttons = html`<stack axis="h" gap="s">
    ${restart}
    <button style="tinted" size="s" icon="share" action=${{ share: { text: `${h.service} status`, url: h.statusUrl } }}>Share</button>
    <button style="plain" size="s" icon="doc" action=${{ web: 'logs.html' }}>Logs</button>
  </stack>`;
  if (box.span < 4) { widget(html`<stack gap="s">${requests}${cpu}</stack>`); return; }
  if (box.rows !== 'auto' && box.rows < 5) { widget(html`<stack gap="s"><grid columns="3">${requests}${p95}${errors}</grid>${buttons}</stack>`); return; }
  widget(html`<stack gap="s">
    <grid columns="3">${requests}${p95}${errors}</grid>
    <grid columns="2" gap="m">${cpu}<meter label="Disk" kind="ring" value=${h.disk} max=${h.diskMax} detail=${`${h.disk} of ${h.diskMax} GB`} tone="warn"/></grid>
    <stack axis="h" gap="xs" align="center">
      <avatar name=${h.onCall} size="s" tone="ok"/><text style="footnote" lines="1">${`${h.onCall} on call`}</text><spacer/>
      <time at=${h.onCallSince} style="footnote" tone="muted"/>
    </stack>
    <kv rows=${[
      { label: 'Version', value: h.version, mono: true, action: { copy: h.version } },
      { label: 'Region', value: h.region },
      { label: 'Canary', value: h.canary ? 'on' : 'off', tone: h.canary ? 'accent' : 'muted', action: h.canary ? { call: { method: 'DELETE', path: '/canary', confirm: { title: 'Stop the canary?', label: 'Stop' }, then: 'refresh' } } : undefined },
    ]}/>
    ${buttons}
  </stack>`);
}
native.on('card', paint);
native.on('refresh', load);
paint();
load();
