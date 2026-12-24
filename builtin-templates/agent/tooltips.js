// tooltips.js — what a control or a mark is, on demand: any element with
// `data-tip` has one (`data-tip-title`, `data-tip-doc`). The drawing and the
// timing are xbind's (/vendor/chat/tip.js, chat kit revision 14; D414, from
// this file's D214); an instance may run on an older xbind, and then the
// same words are the browser's own tooltip.
//
// Imported once by agent.js (and by project-status.js, whose every cell has
// one); nothing to call but syncTips() after a paint: it hides the tip of an
// element that left the page.
let kit = null;

/** ready: xbind's tips once they are here; null on an older xbind. */
export const ready = import('/vendor/chat/tip.js').then((m) => {
  kit = m;
  // a tip's Learn more is a page of the workspace's docs: opened from here where this frame may open one (cap:open-links)
  const meta = (n) => document.querySelector(`meta[name="${n}"]`)?.content || '';
  if (/\ballow-popups\b/.test(meta('xbin-sandbox'))) m.tipDocs((href) => window.open(meta('xbin-workspace-origin') + href, '_blank', 'noopener'));
  return m;
}, () => {
  document.addEventListener('pointerover', (e) => {
    const el = e.target.closest?.('[data-tip]');
    if (el) el.title = [el.dataset.tipTitle, el.dataset.tip].filter(Boolean).join('\n');
  }, true);
  return null;
});

export const hideTip = () => { kit?.hideTip(); };
export const syncTips = () => { kit?.syncTips(); };
