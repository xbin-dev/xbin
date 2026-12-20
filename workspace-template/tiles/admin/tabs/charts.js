// tabs/charts.js — the console's charts are <bx-chart> (/vendor/bx-chart.js,
// D389) where the xbind serves it: one cursor a tab (GROUPS), each chart
// saying its value at the time under it. An xbind from before it answers
// the import with a 404, and the tabs draw their charts as they did before
// (each view keeps that drawing, marked FALLBACK). `hasChart` is null until
// the import settles; WithChart draws an element again when it does.

export const GROUPS = { resources: 'admin-resources', sandboxes: 'admin-sandboxes' };

export let hasChart = null;
let mod = null;
export const chartReady = import('/vendor/bx-chart.js')
  .then((m) => { mod = m; hasChart = true; return true; })
  .catch(() => { hasChart = false; return false; });

// chartTime(ms, stepSec, withDay): a time on the charts' clock (the module's
// formatTime: the one of their axis and tooltip), for words beside a chart;
// null where the module isn't there — the caller keeps its own clock
export const chartTime = (ms, stepSec, withDay) => (mod?.formatTime ? mod.formatTime(ms / 1000, stepSec, withDay) : null);

export const WithChart = (Base) => class extends Base {
  connectedCallback() {
    super.connectedCallback();
    if (hasChart === null) chartReady.then(() => this.requestUpdate());
  }
};
