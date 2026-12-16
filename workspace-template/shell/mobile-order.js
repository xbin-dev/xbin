// shell/mobile-order.js — a web screen's tiles in reading order, as its mode
// draws them (D348): what the Layout menu's "Mobile copy" gives the new
// mobile screen's cards, first to last. Pure, so hack/mobile-order.test.mjs
// runs it under node (`make js-test`).
//
//   Canvas       top to bottom, then left to right (the canvas place); the
//                floating windows after the grid
//   Fixed width  the same over each tile's place in the 48 columns
//   Document     its rows, each left to right
//   Tiled        the split tree's order: the first tile, then what split
//                off it, as the screen reads (a before b)
// A path once; headings and text (blocks) are not tiles and stay behind.
import { screenMode, arrangeOf } from './modes.js';
import { fixedRects } from './fixed-layout.js';
import { docRows } from './doc-layout.js';
import { leaves } from './tiling.js';

const byPlace = (place) => (a, b) => (place(a).y ?? 0) - (place(b).y ?? 0) || (place(a).x ?? 0) - (place(b).x ?? 0);

/** readingOrder(screen) → its tiles' paths in the order the screen reads. */
export function readingOrder(sc) {
  const tiles = (Array.isArray(sc?.tiles) ? sc.tiles : []).filter((t) => typeof t?.path === 'string' && t.path);
  const grid = tiles.filter((t) => !t.float), floats = tiles.filter((t) => t.float);
  let order;
  switch (screenMode(sc)) {
    case 'doc':
      order = docRows(grid).flatMap((r) => r.tiles.map((t) => t.path));
      break;
    case 'tiled': {
      const inTree = leaves(arrangeOf(sc).tiling).filter((p) => grid.some((t) => t.path === p));
      order = [...inTree, ...grid.filter((t) => !inTree.includes(t.path)).sort(byPlace((t) => t)).map((t) => t.path)];
      break;
    }
    case 'fixed': {
      const at = fixedRects(grid);
      order = [...grid].sort(byPlace((t) => at.get(t.path) ?? t)).map((t) => t.path);
      break;
    }
    default:
      order = [...grid].sort(byPlace((t) => t)).map((t) => t.path);
  }
  const seen = new Set();
  return [...order, ...floats.map((t) => t.path)].filter((p) => !seen.has(p) && seen.add(p));
}
