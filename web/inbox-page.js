/**
 * inbox-page.js — /xbin/inbox (web/inbox.html, D347): the person's
 * notification inbox as a page of its own, for a shell without the top
 * bar's chip (a scaffold from before it) and for a direct link. A row opens
 * its place as a link: the workspace at the tile, the session, the
 * workspace agent's page — in this tab, or another with the browser's own
 * keys. The title carries the unread count: "(3) Notifications — xbin".
 */
import '/vendor/bx-inbox.js';
import { inboxStore } from '/vendor/inbox-client.js';

const store = inboxStore();
store.subscribe(() => {
  const n = store.inbox.counts.unread;
  document.title = `${n ? `(${n}) ` : ''}Notifications — xbin`;
});
