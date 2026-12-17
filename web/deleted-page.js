/**
 * deleted-page.js — /xbin/deleted (web/deleted.html; nx-fix-b B2,
 * docs/protocol/tiles.md §Deleting a tile): the deleted tiles the signed-in
 * person may see, as a page of xbind's own — every one for a workspace
 * admin, the tiles they managed and the ones holding their partition data
 * for anyone else (GET /tiles/deleted scopes them) — with the acts xbind
 * allows them: Restore (a workspace admin or a recorded manager; the
 * bindings and grants they may re-apply ticked, the rest listed for an
 * admin), Download my data (their own partition data), and for a workspace
 * admin Download…, Postpone… and Wipe now…. It is where xbind's notices and
 * words send a manager who is no admin — the admin console's Deleted tiles
 * isn't theirs to open — and it needs nothing of the workspace's shell, so
 * a scaffold from before it gets it too. #deleted=<id> (or #<id>) opens
 * that record, as the console's tab does.
 *
 * <bx-deleted-page>: a header (the title, the way back to the workspace), a
 * line saying what this viewer sees, and <bx-tiles-deleted> with the
 * page's own session, following the person's events (a delete, restore or
 * wipe: `deleted-tiles` for an admin, a tile's `reload` for anyone).
 */
import { LitElement, html, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tiles-deleted.js';
import { onEvent } from '/vendor/events-socket.js';
import { tdBaseCssText, tdPageCssText } from '/vendor/tile-delete-css.js';

/** recordOfHash(hash) → the record id a fragment names ("#deleted=<id>", encoded or not, or "#<id>"; '' for none). */
export function recordOfHash(hash) {
  let h = String(hash ?? '').replace(/^#/, '');
  try { h = decodeURIComponent(h); } catch { /* as it came */ }
  h = h.replace(/^deleted=/, '');
  return /^[A-Za-z0-9_-]{1,128}$/.test(h) ? h : '';
}

class BxDeletedPage extends LitElement {
  static properties = { _me: { state: true }, _sub: { state: true } };
  static styles = [unsafeCSS(tdBaseCssText), unsafeCSS(tdPageCssText)];

  constructor() {
    super();
    this._me = null; // GET /whoami, once read ({} when it can't be)
    this._sub = recordOfHash(location.hash);
    this._onHash = () => { this._sub = recordOfHash(location.hash); };
    this._events = (cb) => onEvent(cb);
  }

  connectedCallback() {
    super.connectedCallback();
    addEventListener('hashchange', this._onHash);
    fetch('/api/xbin/whoami', { credentials: 'same-origin' })
      .then((r) => (r.ok ? r.json() : {})).catch(() => ({}))
      .then((me) => { this._me = me && typeof me === 'object' ? me : {}; });
  }
  disconnectedCallback() { super.disconnectedCallback(); removeEventListener('hashchange', this._onHash); }

  render() {
    const me = this._me, admin = !!me?.admin;
    const head = html`<header><h1><bx-icon name="trash"></bx-icon><span>Deleted tiles</span></h1><span class="grow"></span>
      <a href="/"><bx-icon name="arrow-left"></bx-icon><span>workspace</span></a></header>`;
    if (!me) return html`${head}<div class="skel" aria-busy="true"><i></i><i></i><i></i></div>`;
    return html`${head}
      <p class="lead" data-lead=${admin ? 'admin' : 'person'}>${admin
        ? 'Every deleted tile xbin holds until its wipe: the same list as the admin console’s Deleted tiles.'
        : 'The deleted tiles you managed, and the ones with your data in them, until their wipe. Restore puts a tile back where it was, with what you may re-apply of its bindings and grants; downloading a whole tile’s archive, or wiping it sooner or later, is a workspace admin’s.'}</p>
      <bx-tiles-deleted .admin=${admin} .sub=${this._sub} .events=${this._events}></bx-tiles-deleted>`;
  }

  testApi() {
    const el = this;
    return {
      get admin() { return !!el._me?.admin; },
      get sub() { return el._sub; },
      list: () => el.renderRoot.querySelector('bx-tiles-deleted')?.testApi() ?? null,
    };
  }
}

customElements.define('bx-deleted-page', BxDeletedPage);
