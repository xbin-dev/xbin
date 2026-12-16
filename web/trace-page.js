/**
 * trace-page.js — /xbin/trace (web/trace.html, D355): the context debugger
 * as a page of xbind's own, for a deep link and a new tab — a tile agent
 * session's trajectory, live (#s=<session>) or ended (#h=<history id>),
 * with what to show first (&call=<n>, &part=<hash>, &range=a-b,
 * &view=<id>). The same debugger the overlay opens (/vendor/trace/open.js),
 * filling the page; a changed fragment opens what it names.
 */
import '/vendor/bx-icons.js';
import { openTraceOn, parseLink, WORDS } from '/vendor/trace/open.js';

function show() {
  const st = parseLink(location.hash);
  if (!st) {
    document.title = `${WORDS.item} — xbin`;
    const p = document.createElement('p');
    p.className = 'bx-trace-none';
    p.dataset.none = '';
    p.style.cssText = 'margin: 48px auto; max-width: 640px; padding: 0 16px; color: var(--bx-muted)';
    p.textContent = 'This link names no session. Open Diagnose context from an agent: the menu of an Agent tab in a tile\'s window, or the workspace agent\'s.';
    document.body.replaceChildren(p);
    return;
  }
  document.title = `${WORDS.item} — xbin`;
  document.body.querySelector('.bx-trace-none')?.remove();
  openTraceOn(st, { page: true });
}

addEventListener('hashchange', show);
show();
