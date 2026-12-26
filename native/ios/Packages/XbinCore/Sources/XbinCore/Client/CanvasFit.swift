import Foundation

// A `canvas` as tall as its page (`fit`, rev 3, D419): an original letter
// among native rows. The page's own scripts stay off (`html`) or know nothing
// of it (`src`): the app measures from a content world of its own.
//
// What decides is one function, web/xb/fit-page.js, which the reference
// renderer runs in its frame too: how tall the page is without regard to the
// island's own height (100vh, `height:100%`), how much a page wider than the
// island is scaled down, and when a height that keeps changing is left alone.
// Its words here are that file's (native/tools/canvas-parity.test.mjs), and
// hack/xb-canvas-letter.test.mjs plays it letters.
public enum CanvasFit {
    /// The tallest island, in points; a longer page scrolls in it.
    public static let tallest = 20_000.0
    /// The WKContentWorld the script runs in.
    public static let contentWorld = "xbin-fit"
    /// The message handler it reports to, in that world only.
    public static let handlerName = "xbinFit"

    /// What a page needs.
    public struct Size: Sendable, Equatable {
        /// The island's height, at most ``tallest``.
        public let height: Double
        /// Some of the page is outside of it: it scrolls.
        public let scrolls: Bool

        public init(height: Double, scrolls: Bool) {
            self.height = height
            self.scrolls = scrolls
        }

        /// From the script's report `{height, width, scroll}`; nil for
        /// anything else (a page of the tile's can't write to that world,
        /// but its document is what is measured: no height is taken on
        /// trust). `island`: the island's width, for a page that is laid out
        /// at a width of its own and shown fitted to it.
        public init?(height: Double?, width: Double? = nil, scroll: Bool, island: Double? = nil) {
            guard var height, height.isFinite, height >= 1 else { return nil }
            if let width, let island, width.isFinite, width > 1, island > 1 { height = (height * island / width).rounded(.up) }
            self.init(height: min(CanvasFit.tallest, max(1, height)), scrolls: scroll || height > CanvasFit.tallest)
        }
    }

    /// The user script of a page (at document end, main frame, in
    /// ``contentWorld``): the measuring, with 100vh standing for `unit`
    /// points (the canvas's `height`).
    ///
    /// `html`: the document is the app's own; what a letter says of the
    /// viewport goes, and no pinch zooms an island that is as tall as its
    /// page. A page of the tile's (`src`) keeps its viewport, and gets the
    /// device's width where it has none.
    public static func script(unit: Double, html: Bool) -> String {
        """
        (() => {
          const d = document, found = [...d.querySelectorAll('meta[name]')].filter((m) => m.name.toLowerCase() === 'viewport');
          \(html ? htmlViewport : pageViewport)
          window.xbinFit = (\(source))(window, \(CanvasDocument.cssNumber(unit)), (m) => webkit.messageHandlers.\(handlerName).postMessage(m));
        })();
        """
    }

    private static let htmlViewport = """
    found.slice(1).forEach((m) => m.remove());
      if (found[0]) found[0].content = 'width=device-width,initial-scale=1,minimum-scale=1,maximum-scale=1,user-scalable=no,shrink-to-fit=no';
    """
    private static let pageViewport = """
    if (!found.length) { const m = d.createElement('meta'); m.name = 'viewport'; m.content = 'width=device-width,initial-scale=1'; (d.head || d.documentElement).appendChild(m); }
    """

    /// Measures again, whatever the page noticed itself (evaluated in ``contentWorld``).
    public static let again = "window.xbinFit && window.xbinFit.measure()"

    /// web/xb/fit-page.js `fitPage`, word for word.
    public static let source = #"""
    function fitPage(win, unit, report) {
      const d = win.document, root = d.documentElement;
      const VH = /(-?\d*\.?\d+)[sld]?v(h|b|min|max)\b/gi, SKIP = /url\([^)]*\)|"[^"]*"|'[^']*'/gi;
      let shown = 0, scale = 1, scrolls = false, w0 = 0, h0 = 0, was = '', cause = true, echoes = 0, tired = 0, shrinks = 0, held = false, due = 0, wait = 0, waited = 0, zoom = 0;
      const size = (all, n, u) => {
        const w = win.innerWidth, of = { h: unit, b: unit, min: Math.min(w, unit), max: Math.max(w, unit) }[u.toLowerCase()];
        return Math.round(n * of) / 100 + 'px';
      };
      const pinned = (css) => {
        const kept = [];
        return css.replace(SKIP, (s) => '\u0001' + (kept.push(s) - 1) + '\u0002').replace(VH, size)
          .replace(/\u0001(\d+)\u0002/g, (s, i) => kept[i]);
      };
      const pinStyle = (style) => {
        if (style.minHeight.search(VH) >= 0) style.setProperty('min-height', '0', style.getPropertyPriority('min-height'));
        const css = style.cssText, to = css.search(VH) < 0 ? css : pinned(css);
        if (to !== css) style.cssText = to;
      };
      const pinRules = (rules) => {
        for (const r of rules) {
          if (r.style) pinStyle(r.style);
          if (r.cssRules) pinRules(r.cssRules);
        }
      };
      const pin = () => {
        for (const s of d.styleSheets) { try { pinRules(s.cssRules); } catch (e) { /* another origin's */ } }
        for (const e of d.querySelectorAll('[style*="v"]')) pinStyle(e.style);
        for (const e of [root, d.body]) {
          if (!e) continue;
          e.style.setProperty('height', 'auto', 'important');
          e.style.setProperty('min-height', '0', 'important');
          e.style.setProperty('max-height', 'none', 'important');
        }
      };
      const scaled = (z) => {
        if (z >= 1) return;
        root.style.setProperty('transform-origin', win.getComputedStyle(d.body).direction === 'rtl' ? '100% 0' : '0 0', 'important');
        root.style.setProperty('transform', 'scale(' + z + ')', 'important');
      };
      // As the island takes another size (a phone is turned) an engine says the window's numbers of one moment and the page's of
      // another. Such a reading is of no page there ever was and is not taken. Another width is a reason to look again (`cause`),
      // another height alone is not. Where they never agree (a scroll bar that takes room) they are taken after half a second.
      const mixed = (w, h, across) => {
        const cw = root.clientWidth || w, z = w / cw, wide = Math.min(Math.abs(across - w), Math.abs(across - cw)) > z + 1;
        if (d.compatMode === 'BackCompat' || (!wide && Math.abs(root.clientHeight * z - h) <= z + 1)) { waited = 0; zoom = z; return false; }
        if (waited > 30) return false;
        if (wide || Math.abs(cw * zoom - w) > zoom + 1) cause = true;
        if (!wait) wait = setTimeout(() => { wait = 0; waited++; measure(); }, 16);
        return true;
      };
      const measure = () => {
        due = 0;
        const body = d.body, w = win.innerWidth, h = win.innerHeight;
        if (!body || w < 1) return;
        if (w !== w0) { cause = true; tired = 0; waited = 0; w0 = w; }
        root.style.removeProperty('transform');
        // (a zoom on the page: some engines give its boxes in the page's units, some in the island's)
        const probe = d.createElement('div');
        probe.setAttribute('style', 'all:initial;position:fixed;left:0;right:0;top:0;height:0;visibility:hidden');
        root.appendChild(probe);
        const across = probe.getBoundingClientRect().width || w, k = w / across;
        probe.remove();
        if (mixed(w, h, across)) { scaled(scale); return; }
        const need = Math.max(root.scrollWidth / (root.clientWidth || w), 1) * w;
        const z = need > w + 1 ? Math.max(1 / 3, w / need) : 1;
        const own = (root.getBoundingClientRect().bottom + win.scrollY) * k;
        const over = root.scrollHeight > root.clientHeight + 1 ? root.scrollHeight / (root.clientHeight || 1) * h : 0;
        scaled(z);
        const natural = Math.ceil(Math.max(own, over) - 0.05), now = natural + ' ' + Math.round(need) + ' ' + w;
        // (nothing new; but what was held back may stand once something came: a picture is laid out before it says so.
        // A page held back three times waits for the last of it, the window's own load.)
        if (cause) { shrinks = 0; if (tired < 3) echoes = 0; }
        if (now === was && !(cause && held && tired < 3)) { cause = false; return; }
        // The page is of another height at another height of the island, and nothing came: the island's own doing. The
        // island's height is noted with the page's, not whenever it is looked at: an engine lays out for the new one later.
        const echo = !cause && h !== h0;
        h0 = h;
        was = now;
        let tall = Math.max(1, Math.ceil(natural * z - 0.05)), cut = false;
        held = false;
        if (echo && tall !== shown) {
          cut = tall > shown && ++echoes > 3;
          if (cut) tired++;
          if (cut || tall < shown) { tall = shown; held = true; }
        } else if (!cause && tall < shown && ++shrinks > 6) { tall = shown; held = true; }
        cause = false;
        const scroll = cut || (scrolls && echo) || need * z > w + 1;
        if (tall === shown && z === scale && scroll === scrolls) return;
        shown = tall; scale = z; scrolls = scroll;
        report({ height: tall, width: w, scale: z, scroll });
      };
      const soon = () => { if (!due) due = setTimeout(measure, 0); };
      const changed = () => { cause = true; soon(); };
      pin();
      measure();
      const ro = new ResizeObserver(measure);
      ro.observe(root);
      if (d.body) {
        ro.observe(d.body);
        // a page's own scripts at work (the probe above is outside of the body)
        new MutationObserver(changed).observe(d.body, { childList: true, subtree: true, characterData: true, attributes: true });
      }
      win.addEventListener('resize', soon);
      // (a style sheet of the page says it loaded, at any moment, and brings nothing: it was there as the page was read)
      const came = (e) => { if (e?.target?.nodeName !== 'STYLE') changed(); };
      for (const t of ['load', 'error', 'click', 'toggle']) d.addEventListener(t, came, true);
      win.addEventListener('load', () => { pin(); tired = 0; changed(); });
      return { measure, stop: () => ro.disconnect() };
    }
    """#
}
