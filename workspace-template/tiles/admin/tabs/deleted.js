/**
 * <bx-admin-deleted> — the admin console's runtime → deleted tiles tab
 * (D351, D352; docs/protocol/tiles.md §Deleting a tile): every deleted
 * tile xbind holds until its wipe — restore it in place (the bindings and
 * grants it lost offered back, ticked), download its recovery archive,
 * postpone its wipe, or wipe it now. A thin host of <bx-tiles-deleted> from
 * /vendor/bx-tiles-deleted.js, read and written through xbin.fetch (the
 * console's frame stands in for the admin driving it) and following the
 * console's event stream (`deleted-tiles`). sub: the record a link names,
 * #deleted=<id> (xbind's inbox rows about a deleted tile land there).
 *
 * The module is imported when the tab is first shown: an xbind from before
 * deletes has no such module, and the tab says so in one line.
 */
import { LitElement, html } from 'lit';
import { base } from '../admin-css.js';

const xfetch = (u, o) => window.xbin.fetch(u, o);
const xurl = (u) => (/^https?:/.test(u) ? u : window.xbin?.url ? window.xbin.url(u) : u);
const events = (cb) => window.xbin?.events?.on(cb) ?? (() => {});

export class BxAdminDeleted extends LitElement {
  static properties = { sub: { type: String }, _ok: { state: true } };
  static styles = [base];

  connectedCallback() {
    super.connectedCallback();
    if (this._ok === undefined) import('/vendor/bx-tiles-deleted.js').then(() => { this._ok = true; }, () => { this._ok = false; });
  }

  render() {
    if (this._ok === false) return html`<p class="muted hint" data-no-deleted>This xbind is older than deleting tiles: update xbind to see and restore deleted tiles here.</p>`;
    if (!this._ok) return html`<p class="muted hint">Loading…</p>`;
    return html`<p class="muted hint">A deleted tile is held here, restorable in place, until its wipe: 7 days after the delete, unless an admin wipes it at once.
      Until then its recovery archive can be downloaded. People’s partition data is never in an admin’s archive: each person downloads their own
      from Your partitions. <code>bx tile deleted</code> lists the same (<a class="link" href="/docs/protocol/tiles.md#deleting-a-tile" target="_blank" rel="noopener">how it works</a>).</p>
      <bx-tiles-deleted .fetcher=${xfetch} .urlOf=${xurl} .events=${events} sub=${this.sub || ''}></bx-tiles-deleted>`;
  }

  testApi() { return this.renderRoot.querySelector('bx-tiles-deleted')?.testApi() ?? null; }
}
customElements.define('bx-admin-deleted', BxAdminDeleted);
