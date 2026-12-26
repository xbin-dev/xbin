// native/main.js — the Prometheus viewer in the app. First the graphs a
// person keeps, side by side; then what doesn't answer; then every metric as
// a line with its figure at this moment: a counter's rate, a histogram's
// average. One opens as a large graph, by range, each of its series under
// it. It scrapes as the page does (../prom.js); the words are ../model.js's.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { asEndpoints, epLabel, POLL_MS, scrape } from '../prom.js';
import * as M from '../model.js';
import * as K from '../store.js';

const eps = asEndpoints(xbin.iface('sources')), names = eps.map(epLabel);
const hist = new Map();               // histKey → [{t, v}]
let sources = eps.map(() => null);    // null: not scraped yet
let all = [], kept = null;            // every metric of the last good scrapes; the ids kept (null: not read yet)
let query = '', from = '', open = '', front = '', range = 300, total = false, page = '', busy = false;

async function poll() {
  if (busy) return;
  busy = true;
  const now = await scrape(eps, hist, undefined, M.KEEP);
  busy = false;
  all = now.flatMap((s, i) => (s.metrics ? M.catalogue(s.metrics, i, names[i]) : all.filter((m) => m.src === i)));   // one that stopped answering keeps what it said last
  sources = now;
  paint(); native.ready();
}

const save = () => { try { native.saveState({ open, range, from }); } catch { /* no app */ } };
const go = (id) => { open = id; total = false; save(); paint(); };
function keep(m) {
  const on = !kept.includes(m.id), was = kept;
  kept = on ? [...kept, m.id] : kept.filter((x) => x !== m.id);
  K.writeKept(kept); native.haptic('light');
  if (native.supports('toast')) native.toast({ text: on ? `${m.title} is kept on top` : `${m.title} is no longer kept`, icon: on ? 'star-fill' : 'star', undo: () => { kept = was; K.writeKept(kept); paint(); } });
  paint();
}
function linked() {
  const id = new URLSearchParams(location.hash.slice(1)).get('m');
  if (id) go(id);
  return !!id;
}

const chart = (m, height) => {
  const g = M.graph(m, hist, { since: Date.now() - range * 1000, total });
  return g ? html`<chart kind=${g.series.length === 1 ? 'area' : 'line'} x="time" y=${g.y} height=${height} series=${g.series}/>` : html`<skeleton kind="chart"/>`;
};
const ranges = () => {
  const r = M.rangesFor(hist, Date.now());
  return r.length > 1 ? html`<picker style="segmented" value=${range} options=${r} @change=${(e) => { range = e.value; save(); paint(); }}/>` : nothing;
};
const metricRow = (m) => {
  const r = M.row(m, hist), on = kept?.includes(m.id);
  return html`
    <row title=${m.title} titleLines="1" subtitle=${r.who || nothing} subtitleLines="1" detail=${r.at ? nothing : r.text} detailAt=${r.at || nothing} ?selected=${front === m.id}
         marks=${on ? [{ icon: 'star-fill', tone: 'warn', label: 'kept' }] : nothing} @tap=${() => go(m.id)}>
      <actions edge="leading" full menu="press"><button icon=${on ? 'star' : 'star-fill'} tone="warn" @tap=${() => keep(m)}>${on ? 'Don\'t keep' : 'Keep on top'}</button></actions>
      <actions menu="press"><button icon="copy" copy=${m.name}>Copy name</button></actions>
    </row>`;
};

function list() {
  if (!eps.length) {
    return html`<screen title="Metrics" style="list" large><empty icon="chart" title="Nothing to read yet">
      <button icon="copy" copy=${`bx bind ${xbin.self} sources=<tile>`}>Copy command</button></empty></screen>`;
  }
  if (sources.every((s) => !s)) {
    return html`<screen title="Metrics" style="scroll" large><stack gap="l"><skeleton kind="chart"/>${Array.from({ length: 8 }, () => html`<skeleton kind="row"/>`)}</stack></screen>`;
  }
  const down = sources.map((s, i) => ({ s, i })).filter((x) => x.s?.error), up = eps.length - down.length;
  const mine = query ? [] : (kept || []).map((id) => all.find((m) => m.id === id)).filter(Boolean);
  const shown = all.filter((m) => (query || !from || names[m.src] === from) && M.matches(m, query));
  const groups = names.map((n, i) => ({ n, i, ms: shown.filter((m) => m.src === i) })).filter((g) => g.ms.length);
  return html`
    <screen title="Metrics" style="list" large refreshable @refresh=${poll} search=${query} searchPlaceholder="Search metrics" suggestions=${M.suggest(all, query)}
        @search=${(e) => { query = e.value; paint(); }}>
      ${eps.length > 1 && !query ? html`<picker style="chips" value=${from} @change=${(e) => { from = e.value; save(); paint(); }}
        options=${[{ value: '', label: 'All' }, ...names.map((n, i) => ({ value: n, label: M.short(n), tone: sources[i]?.error ? 'danger' : undefined }))]}/>` : nothing}
      ${query && !shown.length ? html`<empty icon="search" title="Nothing found"/>` : html`
      <list style="plain">
        ${down.length && !query ? html`<section title="Down" badge=${`${down.length} of ${eps.length}`}>${down.map(({ s, i }) => html`
          <row key=${names[i]} icon="error" tone="danger" title=${names[i]} subtitle=${M.why(s.error)}/>`)}</section>` : nothing}
        ${mine.length ? html`<section title="Kept">
          <pager style="cards" selected=${page || mine[0].id} @change=${(e) => { page = e.key; paint(); }}>
            ${repeat(mine, (m) => m.id, (m) => { const r = M.row(m, hist); return html`<stack gap="s">
              <stat label=${eps.length > 1 ? `${m.title}, ${M.short(names[m.src])}` : m.title} value=${r.text} delta=${r.who || nothing} deltaTone="muted" @tap=${() => go(m.id)}/>
              ${chart(m, 'm')}</stack>`; })}
          </pager>${ranges()}</section>` : nothing}
        ${repeat(groups, (g) => g.n, (g) => html`<section title=${up > 1 || down.length ? g.n : 'All'} badge=${String(g.ms.length)}>${repeat(g.ms, (m) => m.id, metricRow)}</section>`)}
      </list>`}
    </screen>`;
}

function screenOf(id) {
  const m = all.find((x) => x.id === id);
  if (!m) return html`<screen title=${id.split('|')[1] || 'Metric'}>${sources.every((s) => !s) ? html`<skeleton kind="chart"/>` : html`<empty icon="chart" title="No longer exported"/>`}</screen>`;
  const r = M.row(m, hist), on = kept?.includes(m.id), rows = m.series.map((s) => ({ s, n: M.nowOf(m, s, hist) })).sort((a, b) => (b.n.v || 0) - (a.n.v || 0));
  return html`
    <screen title=${m.title} style="form">
      <toolbar><button icon=${on ? 'star-fill' : 'star'} @tap=${() => keep(m)}>${on ? 'Don\'t keep' : 'Keep on top'}</button></toolbar>
      <section footer=${m.help || nothing}>
        <stat label=${M.short(names[m.src])} value=${r.at ? new Date(r.at).toLocaleString() : r.text} delta=${r.who || nothing} deltaTone="muted"/>
        ${m.unit === 'moment' ? nothing : html`
        ${ranges()}
        ${m.how === 'rate' ? html`<picker style="segmented" value=${total ? 'total' : 'rate'} @change=${(e) => { total = e.value === 'total'; paint(); }}
          options=${[{ value: 'rate', label: r.per ? `Per ${{ s: 'second', min: 'minute', h: 'hour' }[r.per.word]}` : 'Rate' }, { value: 'total', label: 'Total' }]}/>` : nothing}
        ${chart(m, 'l')}`}
      </section>
      ${rows.length > 1 || m.how !== 'value' ? html`<section title=${rows.length > 1 ? 'Series' : nothing} badge=${rows.length > 1 ? String(rows.length) : nothing}>${rows.slice(0, 60).map(({ s, n }) => html`
        <row key=${s.key} title=${s.label || 'Now'} titleLines="2" detail=${n.at ? nothing : n.text} detailAt=${n.at || nothing}
             subtitle=${n.rate ? M.inAll(s.value, m.unit) : nothing}/>`)}</section>` : nothing}
      <section><kv rows=${[{ label: 'Name', value: m.name, mono: true, action: { copy: m.name } }, { label: 'Kind', value: m.type }, { label: 'From', value: names[m.src], mono: true }]}/></section>
    </screen>`;
}

function paint() {
  const wide = native.width === 'regular', shown = open || (wide && ((kept || []).find((id) => all.some((m) => m.id === id)) || all[0]?.id)) || '';
  front = wide ? shown : '';
  render(html`
    <split detail=${!!open} @close=${() => go('')}>
      ${list()}
      ${shown ? screenOf(shown) : html`<screen title=""><empty icon="chart" title="Nothing open"/></screen>`}
    </split>`);
  const down = sources.filter((s) => s?.error).length;
  native.meta({ badge: down ? String(down) : null });
}

const was = native.state;
if (was) { open = was.open || ''; range = was.range || 300; from = names.includes(was.from) ? was.from : ''; }
if (!linked()) paint();
window.addEventListener('hashchange', linked);
native.on('width', paint);
const keepSamples = () => { if (kept?.length) K.writeSamples(hist, names, all.filter((m) => kept.includes(m.id))); };
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') keepSamples(); });
K.readKept().then(async (ids) => { kept = ids; await K.readSamples(hist, names); paint(); });
if (eps.length) {
  let n = 0;
  (function loop() { poll().finally(() => { if (++n % 20 === 0) keepSamples(); setTimeout(loop, document.visibilityState === 'visible' ? POLL_MS : POLL_MS * 10); }); })();
}
