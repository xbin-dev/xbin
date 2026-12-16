// hack/card-grid.test.mjs — the grid of the xbin app's mobile screens
// (web/xb/card-grid.js, D348), run by `make js-test`: the column counts of a
// phone and an iPad, a card's box, the flow (in order, holes kept), the
// snapping of a resize, the preview host's &card= parameter.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { GRID, colsFor, colWidth, spanWidth, rowsHeight, rowsFor, autoRows, parseCard, cardParam, widgetSizeOf, cardBox, flow, cellBox, screenHeight, snapSpan, snapRows, validRows, validSpan } from '../web/xb/card-grid.js';

test('the metrics are the study\'s (findings §2.2) and the manifest\'s bounds', () => {
  assert.deepEqual({ col: GRID.col, row: GRID.row, gap: GRID.gap, margin: GRID.margin, title: GRID.title, inset: GRID.inset, radius: GRID.radius },
    { col: 96, row: 44, gap: 8, margin: 8, title: 28, inset: 8, radius: 2 });
  assert.equal(GRID.maxSpan, 12, 'registry CardSpanMax');
  assert.equal(GRID.maxRows, 8, 'registry CardRowsMax');
  assert.equal(GRID.phone, 390);
  assert.equal(GRID.ipad, 820);
});

test('columns: 4 on a phone, 8 on an iPad in portrait, even, 4–12', () => {
  assert.equal(colsFor(390), 4, 'an iPhone');
  assert.equal(colsFor(375), 4, 'a small iPhone');
  assert.equal(colsFor(320), 4, 'never fewer than 4');
  assert.equal(colsFor(0), 4);
  assert.equal(colsFor(820), 8, 'an iPad Air in portrait');
  assert.equal(colsFor(744), 6, 'an iPad mini in portrait: 7 rounds down to even');
  assert.equal(colsFor(1180), 12, 'an iPad in landscape');
  assert.equal(colsFor(1366), 12, 'never more than 12');
  for (let w = 300; w < 2000; w += 7) assert.equal(colsFor(w) % 2, 0, `even at ${w}`);
});

test('a column\'s width fills the screen between the margins', () => {
  assert.equal(colWidth(390), 87.5);
  assert.equal(colWidth(820), 93.5);
  for (const w of [390, 820, 1180]) {
    const c = colsFor(w);
    assert.equal(2 * GRID.margin + c * colWidth(w) + (c - 1) * GRID.gap, w, `the grid fills ${w}`);
  }
  assert.equal(spanWidth(4, 390), 374, 'a full-width phone card');
  assert.equal(spanWidth(2, 390), 183);
  assert.equal(spanWidth(9, 390), 374, 'a span wider than the screen takes its width');
});

test('rows: 44 pt each, 8 pt between; at least 1, at most 8', () => {
  assert.equal(rowsHeight(1), 44);
  assert.equal(rowsHeight(2), 96, 'the default card: the title bar and one line');
  assert.equal(rowsHeight(3), 148);
  assert.equal(rowsHeight(8), 408);
  assert.equal(rowsHeight(12), 408);
  assert.equal(rowsFor(44), 1);
  assert.equal(rowsFor(45), 2);
  assert.equal(rowsFor(148), 3);
  assert.equal(rowsFor(5000), 8);
  assert.equal(autoRows(0), 1, 'an empty auto card: its title bar and inset fill one row (28 + 16 = 44)');
  assert.equal(autoRows(60), 3, '28 + 16 + 60 = 104 → 3 rows (148)');
});

test('a card\'s box: its title bar, its body, the body\'s inset content', () => {
  assert.deepEqual(cardBox({ span: 2, rows: 3 }, 390), { span: 2, rows: 3, w: 183, h: 148, bodyW: 183, bodyH: 120, innerW: 167, innerH: 104 });
  assert.deepEqual(cardBox({ span: 4, rows: 2 }, 390), { span: 4, rows: 2, w: 374, h: 96, bodyW: 374, bodyH: 68, innerW: 358, innerH: 52 });
  assert.equal(cardBox({ span: 6, rows: 1 }, 390).span, 4, 'clamped to the phone\'s columns');
  assert.equal(cardBox({ span: 6, rows: 1 }, 820).span, 6, 'an iPad has room');
  const auto = cardBox({ span: 2, rows: 'auto' }, 390);
  assert.equal(auto.span, 4, 'an auto card is full width');
  assert.equal(auto.rows, 3, 'and 3 rows until its content is known');
  assert.equal(cardBox({ span: 2, rows: 'auto' }, 390, 200).rows, 5, 'then what its content needs (28 + 16 + 200 = 244 → 5)');
});

test('flow: in order, each card at the first free place at or after the one before — holes stay', () => {
  const at = (cards, cols) => flow(cards, cols).map(({ col, row }) => [col, row]);
  // two small cards side by side, a wide one below
  assert.deepEqual(at([{ span: 2, rows: 3 }, { span: 2, rows: 3 }, { span: 4, rows: 2 }], 4), [[0, 0], [2, 0], [0, 3]]);
  // a tall card beside two short ones: they stack in the column beside it
  assert.deepEqual(at([{ span: 2, rows: 4 }, { span: 2, rows: 2 }, { span: 2, rows: 2 }], 4), [[0, 0], [2, 0], [2, 2]]);
  // never backwards: a small card after a wide one leaves the hole beside the first
  assert.deepEqual(at([{ span: 1, rows: 1 }, { span: 4, rows: 1 }, { span: 1, rows: 1 }], 4), [[0, 0], [0, 1], [0, 2]]);
  // a card that doesn't fit the row's rest goes to the next row (a hole at the end)
  assert.deepEqual(at([{ span: 3, rows: 1 }, { span: 2, rows: 1 }], 4), [[0, 0], [0, 1]]);
  // the next card starts after the one before even when an earlier gap would take it
  assert.deepEqual(at([{ span: 2, rows: 1 }, { span: 2, rows: 3 }, { span: 2, rows: 1 }, { span: 2, rows: 1 }], 4), [[0, 0], [2, 0], [0, 1], [0, 2]]);
  // a span wider than the screen is the screen's width
  const f = flow([{ span: 8, rows: 2 }, { span: 2, rows: 1 }], 4);
  assert.deepEqual(f.map(({ col, row, span }) => [col, row, span]), [[0, 0, 4], [0, 2, 2]]);
  assert.equal(f.height, 3, 'the rows the screen uses');
  assert.equal(flow([], 4).height, 0);
  // the same cards fill more per row on an iPad
  const cards = Array.from({ length: 8 }, () => ({ span: 2, rows: 3 }));
  assert.equal(flow(cards, 4).height, 12, 'eight small cards: 4 rows of 2 on a phone');
  assert.equal(flow(cards, 8).height, 6, '2 rows of 4 on an iPad');
});

test('cellBox and screenHeight place cards in points from the screen\'s top left', () => {
  assert.deepEqual(cellBox({ col: 0, row: 0, span: 2, rows: 3 }, 390), { x: 8, y: 8, w: 183, h: 148 });
  assert.deepEqual(cellBox({ col: 2, row: 3, span: 2, rows: 2 }, 390), { x: 199, y: 164, w: 183, h: 96 });
  assert.equal(screenHeight(0), 16);
  assert.equal(screenHeight(3), 16 + 148);
});

test('snapping a resize: to the nearest column and row, within the screen', () => {
  assert.equal(snapSpan(183, 390), 2);
  assert.equal(snapSpan(230, 390), 2, 'under half a column more stays');
  assert.equal(snapSpan(250, 390), 3, 'over half a column more snaps up');
  assert.equal(snapSpan(10, 390), 1);
  assert.equal(snapSpan(900, 390), 4, 'never wider than the phone');
  assert.equal(snapSpan(900, 820), 8);
  assert.equal(snapRows(148), 3);
  assert.equal(snapRows(170), 3);
  assert.equal(snapRows(180), 4);
  assert.equal(snapRows(0), 1);
  assert.equal(snapRows(2000), 8);
});

test('&card=: span x rows, rows a number or auto; widget size classes', () => {
  assert.deepEqual(parseCard('2x3'), { span: 2, rows: 3 });
  assert.deepEqual(parseCard('4xauto'), { span: 4, rows: 'auto' });
  assert.deepEqual(parseCard('12x8'), { span: 12, rows: 8 });
  for (const bad of ['', '2', 'x3', '0x3', '13x2', '2x9', '2x0', '2x3x', ' 2x3', '2X3', null, undefined, '2xAuto']) assert.equal(parseCard(bad), null, String(bad));
  assert.equal(cardParam({ span: 2, rows: 'auto' }), '2xauto');
  assert.deepEqual(parseCard(cardParam({ span: 3, rows: 5 })), { span: 3, rows: 5 });
  assert.equal(widgetSizeOf(1), 'small');
  assert.equal(widgetSizeOf(2), 'small');
  assert.equal(widgetSizeOf(3), 'wide');
  assert.equal(validRows('auto'), 'auto');
  assert.equal(validRows(0), null);
  assert.equal(validSpan(12), 12);
  assert.equal(validSpan(1.5), null);
});
