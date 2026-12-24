/**
 * docs-link.js — a page of the docs, opened for a tile (/vendor/docs-link.js,
 * D414). A tile's frame opens no tabs (its sandbox has no allow-popups), so
 * its page asks: xbin.openDocs('/docs/<page>.md#<anchor>') posts
 * xbin:open-docs {href}, and the page that holds the frame — <bx-frame>, the
 * workspace agent's dock — opens it in a tab of its own.
 *
 * The message is a tile's: read strictly (docsLink), and answered only for
 * the person's own act in that frame. It opens xbin's own documentation and
 * can't name anything else, so it needs no grant.
 */
import { deepActive } from '/vendor/bx-kit.js';

const PAGE = /^\/docs\/(?:[A-Za-z0-9][A-Za-z0-9_-]*\/)*[A-Za-z0-9][A-Za-z0-9_-]*\.md(?:#[A-Za-z0-9_-]{1,160})?$/;

/** docsLink(v): v when it is a page of the docs — /docs/, folders, a .md file, an anchor or none — else ''. No scheme, host, query or dot segment is one. */
export const docsLink = (v) => (typeof v === 'string' && v.length <= 320 && PAGE.test(v) ? v : '');

/**
 * frameDocs(host, iframe, data): answers an xbin:open-docs message of
 * iframe's page for host (the element that holds it): a page of the docs,
 * while a click or key of the person's in that frame is still active and the
 * frame has the focus, at most once a second — so no page opens tabs by
 * itself. → whether it was opened.
 */
export function frameDocs(host, iframe, data) {
  const href = docsLink(data && data.href), now = Date.now();
  if (!href || !iframe || !navigator.userActivation?.isActive || deepActive() !== iframe || now - (host._docsAt || 0) < 1000) return false;
  host._docsAt = now;
  if (window.xbin?.openDocs) window.xbin.openDocs(href); // (this document may be a tile's too: it asks on)
  else window.open(href, '_blank', 'noopener');
  return true;
}
