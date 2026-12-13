/**
 * <bx-admin-limits> — the admin console's runtime → limits tab (D203,
 * docs/isolation.md §Resource limits): every tile's resource limits — the
 * limit in force, the default, the decisions, a manifest's pending ask, a
 * cap met — with the filters (raised, pending, at its limit, org) and the
 * inline set…, revert and approve of /vendor/limits-table.js, read and
 * written through xbin.fetch (the console's identity: an admin driving it).
 * #limits/<tile> (the alert bar's "raise…" link) narrows it to that tile.
 * The per-org ceilings are on each organisation's page (tabs/orgs.js).
 * Above the tiles, the open sessions per person (/vendor/limits-sessions.js,
 * D320): the workspace's limits and every org's, with the people and their
 * counts now.
 */
import { LitElement, html } from 'lit';
import '/vendor/limits-table.js';

// (loaded, not imported: an older xbind serves no such module, and the tab still shows its tiles)
import('/vendor/limits-sessions.js').catch(() => {});
import { base } from '../admin-css.js';

const xfetch = (u, o) => window.xbin.fetch(u, o);

export class BxAdminLimits extends LitElement {
  static properties = { sub: { attribute: false } }; // the router's drill-in: a tile path, or ''
  static styles = [base];
  render() {
    return html`<p class="muted hint">Each person may have so many terminals and agent sessions open: the workspace’s limits, and
      each org’s on its tiles (an org’s admins set its own). A tile runs within the workspace’s defaults unless an approver raised them. Raises and a
      manifest’s approved ask apply live for memory and disk; a VM’s size at its next start. Org admins approve up to their
      org’s ceiling (user management → organisations → an org); <a class="link" href="/xbin/limits" target="_blank" rel="noopener">/xbin/limits</a>
      is the same list outside the console.</p>
      ${this.sub ? '' : html`<bx-session-limits .fetcher=${xfetch}></bx-session-limits><h3 class="tiles">Tiles</h3>`}
      <bx-limits-table .fetcher=${xfetch} .tile=${this.sub || ''}></bx-limits-table>`;
  }
}
customElements.define('bx-admin-limits', BxAdminLimits);
