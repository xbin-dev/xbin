// hack/ui-harness/audit.js — the layout audit (HARNESS_LAYOUT_AUDIT=1): at
// every screenshot a pass takes, look at the page it is about to shoot and
// write down the text that doesn't fit its box, so a change to the type or
// to the density can be compared with the tree before it (audit-diff.js)
// instead of looking through every PNG:
//
//   cut-x     a box whose content is wider than it and hidden, no ellipsis
//   ellipsis  the same with text-overflow: ellipsis (a label that fit before
//             and is truncated now is a finding; one that always was isn't)
//   spill-x   text wider than its box where the overflow shows: it runs
//             over what stands beside it
//   cut-y     text taller than its box and hidden
//   lines     a short label (48 characters or fewer) set on more than one line
//
// One JSON record a line in <the screenshot's directory>/layout-audit.jsonl
// (all.js keeps it as <run>/logs/<pass>@<mode>.layout-audit.jsonl):
// {shot, frame, sig, text, kind, by}; a `seen` record for every screenshot
// looked at, findings or none. `sig` names the element by up to six
// ancestors, through shadow roots; `by` is the overflow in px (the number
// of lines for `lines`). It reads the page only, and without the variable
// set nothing here runs.
const fs = require('fs');
const path = require('path');

// In the page: every frame's document and the shadow roots under it.
const LOOK = () => {
  const out = [];
  const sigOf = (el) => {
    const parts = [];
    for (let n = el, i = 0; n && n.localName && i < 6; i++) {
      let s = n.localName;
      if (n.id) s += `#${n.id}`;
      const cls = typeof n.className === 'string' ? n.className.trim().split(/\s+/).filter(Boolean).slice(0, 3).join('.') : '';
      if (cls) s += `.${cls}`;
      parts.unshift(s);
      const root = n.getRootNode();
      n = n.parentElement || (root instanceof ShadowRoot ? root.host : null);
    }
    return parts.join(' > ');
  };
  const own = (el) => { let t = ''; for (const c of el.childNodes) if (c.nodeType === 3) t += c.nodeValue; return t.replace(/\s+/g, ' ').trim(); };
  const range = document.createRange();
  const linesOf = (el) => {
    let lines = 0, top = null;
    for (const c of el.childNodes) {
      if (c.nodeType !== 3 || !c.nodeValue.trim()) continue;
      range.selectNodeContents(c);
      for (const q of range.getClientRects()) if (q.width > 0 && (top === null || Math.abs(q.top - top) > 2)) { lines++; top = q.top; }
    }
    return lines;
  };
  const walk = (root) => {
    for (const el of root.querySelectorAll('*')) {
      if (el.shadowRoot) walk(el.shadowRoot);
      const tag = el.localName;
      if (tag === 'script' || tag === 'style' || tag === 'option' || el.namespaceURI !== 'http://www.w3.org/1999/xhtml') continue;
      if (el.closest('.xterm, .cm-content')) continue; // a terminal's and an editor's own layout
      const cs = getComputedStyle(el);
      if (cs.display === 'none' || cs.visibility === 'hidden' || cs.display === 'contents' || !el.getClientRects().length) continue;
      const text = own(el);
      const rec = (kind, by) => out.push({ sig: sigOf(el), text: (text || el.textContent.replace(/\s+/g, ' ').trim()).slice(0, 60), kind, by: Math.round(by) });
      const sw = el.scrollWidth, cw = el.clientWidth, sh = el.scrollHeight, ch = el.clientHeight;
      const ox = cs.overflowX, oy = cs.overflowY;
      if (cw > 0 && sw > cw + 1 && (text || el.children.length)) {
        if (ox === 'hidden' || ox === 'clip') rec(cs.textOverflow === 'ellipsis' ? 'ellipsis' : 'cut-x', sw - cw);
        else if (ox === 'visible' && text && cs.display !== 'inline') rec('spill-x', sw - cw);
      }
      if (text && ch > 0 && sh > ch + 1 && (oy === 'hidden' || oy === 'clip')) rec('cut-y', sh - ch);
      if (text && text.length <= 48) { const n = linesOf(el); if (n > 1) rec('lines', n); }
    }
  };
  walk(document);
  return out;
};

// A frame gets 5 s to answer (one still loading, or gone, never would), and
// what it couldn't be asked is said in the log: a frame skipped in silence
// reads as a page where everything fits.
async function audit(page, file, log = () => {}) {
  const shot = path.basename(file).replace(/\.png$/, '');
  const recs = [];
  const skipped = [];
  for (const f of page.frames()) {
    let frame = '';
    if (f !== page.mainFrame()) { try { frame = new URL(f.url()).pathname; } catch { frame = '?'; } }
    let found;
    try {
      found = await Promise.race([f.evaluate(LOOK), new Promise((_, no) => setTimeout(() => no(new Error('no answer in 5 s')), 5000))]);
    } catch (e) {
      skipped.push(`${frame || '(page)'}: ${String(e.message).split('\n')[0].slice(0, 120)}`);
      continue;
    }
    for (const r of found) recs.push({ shot, frame, ...r });
  }
  // a line for every shot, findings or none: audit-diff.js reads "looked at" from it
  fs.appendFileSync(path.join(path.dirname(file), 'layout-audit.jsonl'), [{ shot, frame: '', sig: '', text: '', kind: 'seen', by: recs.length }, ...recs].map((r) => JSON.stringify(r)).join('\n') + '\n');
  if (skipped.length) log('layout audit:', shot, 'skipped', skipped.join(' | '));
}

// watch(browser, log): every page of this browser audits itself before a
// screenshot written to a file (a page's own, and an element's).
function watch(browser, log) {
  let patched = false;
  const patch = (page) => {
    if (patched) return;
    patched = true;
    const pageProto = Object.getPrototypeOf(page);
    const locProto = Object.getPrototypeOf(page.locator('html'));
    const wrap = (proto, pageOf) => {
      const orig = proto.screenshot;
      proto.screenshot = async function screenshot(opts = {}) {
        if (opts.path) await audit(pageOf(this), opts.path, log).catch((e) => log('layout audit:', e.message));
        return orig.call(this, opts);
      };
    };
    wrap(pageProto, (p) => p);
    wrap(locProto, (l) => l.page());
  };
  const ctxOf = (ctx) => {
    ctx.on('page', patch);
    return ctx;
  };
  const newContext = browser.newContext.bind(browser);
  browser.newContext = async (opts) => ctxOf(await newContext(opts));
  const newPage = browser.newPage.bind(browser);
  browser.newPage = async (opts) => { const p = await newPage(opts); patch(p); return p; };
  return browser;
}

module.exports = { watch, audit, LOOK };
