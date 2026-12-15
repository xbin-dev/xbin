/**
 * <bx-admin-harnesses> — the admin console's workspace → coding agents tab
 * (D339, D340; /docs/harnesses.md): the coding agents' versions —
 * auto-update, Check now, Update, Use built-in, Use previous — and which
 * ones people are offered. A thin host of <bx-harness-admin> from
 * /vendor/harness-admin.js, the settings window's Workspace → Coding agents,
 * read and written through xbin.fetch (the console's identity: an admin
 * driving it). The `harnesses` event doesn't reach a tile's socket, so it
 * reads the view again every 2 s while an install or a check runs, and
 * never while nothing does.
 *
 * The module is imported when the tab is first shown: an xbind from before
 * it has no such module, and the tab says so in one line.
 */
import { LitElement, html } from 'lit';
import { base } from '../admin-css.js';

const xfetch = (u, o) => window.xbin.fetch(u, o);
const events = (cb) => window.xbin?.events?.on(cb) ?? (() => {});

export class BxAdminHarnesses extends LitElement {
  static properties = { _ok: { state: true } };
  static styles = [base];

  connectedCallback() {
    super.connectedCallback();
    if (this._ok === undefined) import('/vendor/harness-admin.js').then(() => { this._ok = true; }, () => { this._ok = false; });
  }

  render() {
    if (this._ok === false) return html`<p class="muted hint" data-no-harnesses>This xbind is older than the coding agents' versions: update xbind to manage them here.</p>`;
    if (!this._ok) return html`<p class="muted hint">Loading…</p>`;
    return html`<p class="muted hint">The coding agents terminals and agent sessions run: the version each runs, its updates, and which ones people in this workspace are offered.
      The same section is in the settings window (Workspace, Coding agents); <code>bx harness</code> does the same from a shell (<a class="link" href="/docs/harnesses.md" target="_blank" rel="noopener">how it works</a>).</p>
      <bx-harness-admin .fetcher=${xfetch} .events=${events} poll="2000"></bx-harness-admin>`;
  }
}
customElements.define('bx-admin-harnesses', BxAdminHarnesses);
