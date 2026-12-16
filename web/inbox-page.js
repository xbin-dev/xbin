/**
 * inbox-page.js — /xbin/inbox (web/inbox.html, D347): the person's
 * notification inbox as a page of its own, for a shell without the top
 * bar's chip (a scaffold from before it) and for a direct link. A row opens
 * its place as a link: the workspace at the tile, the session, the
 * workspace agent's page — in this tab, or another with the browser's own
 * keys. The title carries the unread count: "(3) Notifications — xbin".
 * Opening it ends the alert that points an older shell here. Under 600 px
 * the panel takes the phone's layout (`full`: Read all and Dismiss all
 * beside the filters, the header's buttons as icons), as the shell's does.
 */
import '/vendor/bx-inbox.js';
import { inboxStore } from '/vendor/inbox-client.js';

const store = inboxStore();
store.subscribe(() => {
  const n = store.inbox.counts.unread;
  document.title = `${n ? `(${n}) ` : ''}Notifications — xbin`;
});
// The person found this page: the alert that names it to a shell without the chip (kind inbox-page) is not raised
// for them again — the alert's own Dismiss route (docs/protocol/notifications.md §A shell without the chip). An
// older xbind has no such route (404): nothing to end.
fetch('/api/xbin/notifications/page/dismiss', { method: 'POST', credentials: 'same-origin' }).catch(() => {});

// a phone: the panel's phone layout, nothing wider than the window
const narrow = matchMedia('(max-width: 600px)');
const fit = () => document.querySelector('bx-inbox[page]')?.toggleAttribute('full', narrow.matches);
narrow.addEventListener('change', fit);
fit();
