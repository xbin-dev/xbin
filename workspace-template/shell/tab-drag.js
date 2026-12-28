/**
 * tab-drag.js — dragging in the strip (D434): a tab, a group, or a screen or
 * group from the sidebar. Over a tab's middle that tab lights up (they become a
 * group); beside it, or between two, the tabs move apart to the order the drop
 * makes, with what is dragged in its place. Where that is comes from the tabs
 * as they stand at rest (offsetLeft, which a moved tab keeps), so the preview
 * never changes what the pointer is on. It is drawn on the elements, without a
 * render of the shell: a drag costs the open tiles nothing.
 */
import { hit, preview } from './tab-groups.js';

const TAB = 'application/bx-screen', GROUP = 'application/bx-tabgroup';
const HELD = 120; // px held open for what isn't a tab yet (.tabghost)
const stripOf = (s) => s.renderRoot?.querySelector('.tabs');

/** startDrag(s, drag): {tab | group: id, from: its group, pin: pinned, name, side: from the sidebar}: what is dragged now, until the drag ends anywhere. */
export function startDrag(s, drag) {
  s._tabDrag = { ...drag, to: undefined };
  const end = () => { removeEventListener('dragend', end, true); if (s._tabDrag) stopDrag(s); };
  addEventListener('dragend', end, true);
}
export function stopDrag(s) { s._tabDrag = null; paint(stripOf(s), [], null, null); }
/** tabStart(s): the dragstart of a tab in the strip, as what the sidebar's folders take. */
export const tabStart = (s) => (e, { tab, group, kind, from = '', pin = false }) => {
  const t = e.dataTransfer;
  t.setData(group ? GROUP : TAB, group ?? tab);
  if (kind === 'org') t.setData('application/bx-orgscreen', tab);
  if (kind === 'mobile') t.setData('application/bx-mobile', tab);
  t.effectAllowed = 'move';
  startDrag(s, { tab, group, from, pin });
};

function boxesOf(strip) {
  return [...strip.querySelectorAll('.tab[data-tab], .tab[data-group]')].map((el) => ({ el, kind: el.dataset.group ? 'group' : 'tab', id: el.dataset.group ?? el.dataset.tab,
    in: el.dataset.in ?? '', open: el.classList.contains('open'), pin: el.classList.contains('pin'), l: el.offsetLeft, w: el.offsetWidth }));
}
const isMine = (b, d) => (d.group ? b.id === d.group || b.in === d.group : b.kind === 'tab' && b.id === d.tab);

// what the strip shows of the drag: its place in the new order, or the tab it would be grouped with
function paint(strip, boxes, drag, to) {
  if (!strip) return;
  strip.toggleAttribute('data-dragging', !!drag);
  if (!drag) boxes = boxesOf(strip);
  const { dx, ghost } = drag ? preview(boxes, drag, to, HELD) : { dx: [], ghost: null };
  boxes.forEach((b, i) => {
    const mine = !!drag && isMine(b, drag);
    b.el.style.translate = dx[i] ? `${dx[i]}px 0` : '';
    b.el.toggleAttribute('data-dragged', mine);
    b.el.toggleAttribute('data-onto', !!to?.on && b.kind === (to.on.group ? 'group' : 'tab') && b.id === (to.on.group ?? to.on.tab));
    // a tab dragged wears the line of the group it would be in, and none outside one
    if (mine && b.kind === 'tab' && !drag.group && to?.before !== undefined) b.el.dataset.into = to.group ? 'in' : 'out'; else delete b.el.dataset.into;
  });
  const add = strip.querySelector('.tab.add');
  if (add) add.style.translate = ghost == null ? '' : `${HELD}px 0`; // (it stays behind them all)
  let g = strip.querySelector('.tabghost');
  if (ghost == null) { g?.remove(); return; }
  if (!g) { g = document.createElement('div'); g.className = 'tabghost'; strip.append(g); }
  g.textContent = drag.name ?? '';
  g.style.left = `${ghost}px`;
  g.dataset.into = to.group ? 'in' : 'out';
}

const takes = (s, e) => !!s._tabDrag && (e.dataTransfer.types.includes(TAB) || e.dataTransfer.types.includes(GROUP));
/**
 * stripOver / stripLeave / stripDrop: the strip's own handlers; onDrop(drag, to) does it. stripOver takes
 * dragenter too: the preview brings another tab under the pointer, and a drop before that one's first
 * dragover would be refused.
 */
export function stripOver(s, e) {
  if (!takes(s, e)) return;
  e.preventDefault();
  e.dataTransfer.dropEffect = 'move';
  const strip = e.currentTarget, boxes = boxesOf(strip), d = s._tabDrag;
  d.to = hit(boxes, e.clientX - strip.getBoundingClientRect().left - strip.clientLeft + strip.scrollLeft, d);
  paint(strip, boxes, d, d.to);
}
export function stripLeave(s, e) {
  if (!s._tabDrag || e.currentTarget.contains(e.relatedTarget)) return;
  s._tabDrag.to = null;
  paint(e.currentTarget, [], null, null);
}
export function stripDrop(s, e, onDrop) {
  if (!takes(s, e)) return;
  stripOver(s, e); // (where it is let go, whatever the last move said)
  e.stopPropagation();
  const { to, ...drag } = s._tabDrag;
  stopDrag(s);
  if (to) onDrop(drag, to);
}
