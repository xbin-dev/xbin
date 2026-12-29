/**
 * frame-place.js (/vendor/frame-place.js) — where in its page a tile's frame
 * is: the page's fragment (#7), and the ?query of a link that names one
 * (a notification's, docs/sdk.md). The fragment is the page's own to change;
 * a query loads the page anew at it, as following such a link does, and stays
 * with the frame: a reload is one of that page.
 */

/** cleanHash(h): a page's fragment as the frame keeps it: no '#', no control characters, 2 KiB at most. */
export const cleanHash = (h) => String(h ?? '').replace(/^#/, '').replace(/[\u0000-\u001f\u007f]/g, '').slice(0, 2048); // eslint-disable-line no-control-regex

/** placed(spec): xbin.window's place (spec.hash, D355): carried to the shell in the path it frames ("debug#trace=12"), taken off the src by the window's frame (_takePlace). */
export const placed = (sp) => (sp && typeof sp.hash === 'string' && sp.hash && !/#/.test(sp.src || sp.path || '') ? { ...sp, [sp.src ? 'src' : 'path']: `${sp.src || sp.path || ''}#${cleanHash(sp.hash)}` } : sp || {});

// the names xbind reads in a tile page's query itself: never a link's to give
const own = (k) => { let n = k; try { n = decodeURIComponent(k.replace(/\+/g, ' ')); } catch { /* as it is */ } return n === 'frame' || /^xbin[_-]/.test(n); };

/** cleanQuery(q): what follows the '?' of a link to a tile's page: no '?', no fragment, no control characters, none of xbind's own names, 2 KiB at most ('' none). */
export const cleanQuery = (q) => String(q ?? '').replace(/^\?/, '').replace(/#.*$/s, '').replace(/[\u0000-\u001f\u007f]/g, '').slice(0, 2048).split('&').filter((kv) => kv && !own(kv.split('=')[0])).join('&'); // eslint-disable-line no-control-regex

/** withQuery(url, q): url with the link's query beside what it has. */
export const withQuery = (url, q) => (q ? `${url}${url.includes('?') ? '&' : '?'}${q}` : url);

/** visit(f, query, hash): the frame's page as a link with this query and fragment opens it. */
export function visit(f, query, hash) {
  f._query = cleanQuery(query);
  f._loc = cleanHash(hash);
  f._navWant = null;
  if (f._frame) f._renavigate(); // (before the frame exists its first load goes there)
}
