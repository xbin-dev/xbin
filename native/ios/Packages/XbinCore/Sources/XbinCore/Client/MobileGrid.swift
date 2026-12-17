import Foundation

/// A mobile screen's grid (D348; the study's §2.2, docs/native.md §Mobile
/// screens): columns about ``columnWidth`` wide — ``minColumns`` on a
/// phone, more on wider screens, an even count up to ``maxSpan`` — and
/// rows of ``rowHeight`` (scaled with Dynamic Type). A card is `span`
/// columns by `rows` rows; a full-width card may have `auto` rows (its
/// content's height, up to ``maxRows``). Cards are placed in order by CSS
/// Grid's own sparse auto-placement (`grid-auto-flow: row`): each at the
/// first place at or after the previous one's row where it overlaps
/// nothing — so a short card may sit beside a tall one, holes stay holes,
/// and nothing is reordered. The web's editor draws the same grid with
/// `grid-template-columns: repeat(cols, 1fr)` and `grid-auto-rows`, which
/// places cards exactly this way.
public enum MobileGrid {
    /// A column's nominal width: the column count is the screen's width
    /// over this, rounded down to an even count.
    public static let columnWidth: Double = 96
    public static let minColumns = 4
    /// The widest span a card may ask for (and the most columns).
    public static let maxSpan = 12
    /// The tallest card, in rows (an `auto` one too).
    public static let maxRows = 8
    /// A row's height at the default text size and below.
    public static let rowHeight: Double = 44
    /// The gap between cards, across and down.
    public static let gap: Double = 8
    /// The screen's side and top margin.
    public static let margin: Double = 8
    /// A card's body inset (around the tile's own tree).
    public static let inset: Double = 8
    /// The card's title bar (the app's, never the tile's).
    public static let titleBar: Double = 28
    /// An `auto` card's rows until it is measured: the most an `auto` card
    /// takes (8, the box XbinCardGrid tells its tile — content budgeted for
    /// it fits; D350).
    public static let autoRowsGuess = 8
    /// The default rows of a card when nothing says otherwise.
    public static let defaultRows = 3

    /// The columns of a grid `width` points wide.
    public static func columns(width: Double) -> Int {
        let n = Int((max(0, width) / columnWidth).rounded(.down))
        let even = n - n % 2
        return min(maxSpan, max(minColumns, even))
    }

    /// A row's height when body text is `scale` times its default size:
    /// 44 pt up to the default, then growing with the text (a card grows by
    /// its rows rather than clipping).
    public static func rowHeight(textScale scale: Double) -> Double {
        (rowHeight * max(1, scale)).rounded()
    }

    /// A card's size where it is drawn: its span within the grid's columns,
    /// `auto` only at full width (any other width takes the default rows).
    public static func fitted(_ s: CardSpan, columns: Int) -> CardSpan {
        let span = min(max(s.span, 1), columns)
        if s.isAuto { return span == columns ? CardSpan(span: span, rows: nil) : CardSpan(span: span, rows: defaultRows) }
        return CardSpan(span: span, rows: min(max(s.rows ?? defaultRows, 1), maxRows))
    }

    /// A card placed: its cell and size, in columns and rows.
    public struct Placed: Sendable, Equatable {
        public var index: Int
        public var column: Int
        public var row: Int
        public var span: Int
        public var rows: Int
    }

    /// The rows a card of `rows` takes when body text is `scale` times its
    /// default size (Dynamic Type): its height grown with the text, rounded
    /// UP to whole 44-point rows (a point's slack), never fewer — a card grows by rows
    /// instead of clipping (D350's second round; XbinCardGrid.grownRows and
    /// kit-format.js `grownRows` give the same). Past ``maxRows`` too.
    public static func grownRows(_ rows: Int, textScale scale: Double) -> Int {
        let r = max(1, rows)
        guard scale.isFinite, scale > 1 else { return r }
        let h = Double(r) * rowHeight + Double(r - 1) * gap
        return max(r, Int(((h * scale + gap - 1) / (rowHeight + gap)).rounded(.up)))
    }

    /// The most rows an `auto` card takes at a text scale: ``maxRows``
    /// grown with the text (the bound its tile is told as `grownRows`).
    public static func autoBound(textScale scale: Double) -> Int { grownRows(maxRows, textScale: scale) }

    /// The rows an `auto` card whose content (its tile's tree) is `content`
    /// points tall takes: that, its title bar and its inset, in whole rows
    /// of 44 points — at least one, at most ``autoBound(textScale:)``.
    public static func autoRows(content: Double, textScale scale: Double = 1) -> Int {
        guard content.isFinite, content > 0 else { return 1 }
        let h = content + titleBar + 2 * inset
        return min(max(Int(((h + gap) / (rowHeight + gap) - 1e-9).rounded(.up)), 1), autoBound(textScale: scale))
    }

    /// Places `cards` (their sizes, in order) on a grid of `columns` at a
    /// reader's text scale (D350's second round): CSS Grid's sparse
    /// auto-placement (above), every card at its rows grown with the text
    /// (``grownRows(_:textScale:)``: whole 44-point rows, past ``maxRows``
    /// when the text asks), an `auto` one at its measured rows (`autoRows`,
    /// index → rows) up to ``autoBound(textScale:)`` — that bound until it
    /// is measured. At a scale of 1 or less: ``place(_:columns:autoRows:)``.
    public static func place(_ cards: [CardSpan], columns: Int, autoRows: [Int: Int] = [:], textScale: Double) -> [Placed] {
        let bound = autoBound(textScale: textScale)
        let cols = max(1, columns)
        let grown = cards.map { raw -> CardSpan in
            let s = fitted(raw, columns: cols)
            return s.rows.map { CardSpan(span: s.span, rows: grownRows($0, textScale: textScale)) } ?? s
        }
        return place(grown, columns: cols, autoRows: autoRows, rowLimit: bound, autoGuess: bound)
    }

    /// Places `cards` (their sizes, in order) on a grid of `columns`:
    /// CSS Grid's sparse auto-placement (above). `autoRows` gives an `auto`
    /// card's measured rows (index → rows; ``autoRowsGuess`` until then).
    public static func place(_ cards: [CardSpan], columns: Int, autoRows: [Int: Int] = [:]) -> [Placed] {
        place(cards.map { fitted($0, columns: max(1, columns)) }, columns: max(1, columns), autoRows: autoRows,
              rowLimit: maxRows, autoGuess: autoRowsGuess)
    }

    /// The placement itself: `cards` already fitted to the columns, rows
    /// at most `rowLimit`, an unmeasured `auto` card `autoGuess` rows.
    private static func place(_ cards: [CardSpan], columns cols: Int, autoRows: [Int: Int], rowLimit: Int, autoGuess: Int) -> [Placed] {
        var occupied: [[Bool]] = []
        func free(_ r: Int, _ c: Int, _ w: Int, _ h: Int) -> Bool {
            for y in r..<(r + h) where y < occupied.count {
                for x in c..<(c + w) where occupied[y][x] { return false }
            }
            return true
        }
        func occupy(_ r: Int, _ c: Int, _ w: Int, _ h: Int) {
            while occupied.count < r + h { occupied.append(Array(repeating: false, count: cols)) }
            for y in r..<(r + h) { for x in c..<(c + w) { occupied[y][x] = true } }
        }
        var out: [Placed] = []
        var cursor = (row: 0, column: 0)
        for (i, s) in cards.enumerated() {
            let w = min(max(s.span, 1), cols)
            let h = min(max(s.rows ?? autoRows[i] ?? autoGuess, 1), rowLimit)
            while true {
                var c = cursor.column
                var found: Int?
                while c + w <= cols {
                    if free(cursor.row, c, w, h) { found = c; break }
                    c += 1
                }
                if let c = found {
                    occupy(cursor.row, c, w, h)
                    out.append(Placed(index: i, column: c, row: cursor.row, span: w, rows: h))
                    cursor.column = c + w
                    break
                }
                cursor = (cursor.row + 1, 0)
            }
        }
        return out
    }

    /// The rows the placed cards take.
    public static func rowCount(_ placed: [Placed]) -> Int { placed.map { $0.row + $0.rows }.max() ?? 0 }

    /// Where a placed card is drawn on a grid `width` points wide whose
    /// rows are `rowHeight` tall: `(x, y, width, height)` in points.
    public static func frame(_ p: Placed, columns: Int, width: Double, rowHeight: Double)
        -> (x: Double, y: Double, width: Double, height: Double) {
        let cw = columnWidth(columns: columns, width: width)
        return (margin + Double(p.column) * (cw + gap), margin + Double(p.row) * (rowHeight + gap),
                Double(p.span) * cw + Double(p.span - 1) * gap, Double(p.rows) * rowHeight + Double(p.rows - 1) * gap)
    }

    /// The grid's height: its rows, the gaps and both margins.
    public static func height(rows: Int, rowHeight: Double) -> Double {
        rows == 0 ? 2 * margin : 2 * margin + Double(rows) * rowHeight + Double(rows - 1) * gap
    }

    /// A column's drawn width on a grid `width` points wide.
    public static func columnWidth(columns: Int, width: Double) -> Double {
        let n = Double(max(1, columns))
        return max(0, (width - 2 * margin - (n - 1) * gap) / n)
    }

    /// The rows an `auto` card of content `height` points takes (its title
    /// bar and inset included), at most ``maxRows``.
    public static func rows(forHeight height: Double, rowHeight: Double) -> Int {
        let n = Int(((height + gap) / (rowHeight + gap)).rounded(.up))
        return min(max(n, 1), maxRows)
    }

    // MARK: Sizes

    /// The size a tile's card gets when nobody chose one: what the tile
    /// proposes (`mobile.card`), else 2 × 3 for a tile that draws its own
    /// card and 2 × 2 for the default card (its title bar and status line).
    public static func defaultSize(proposal: CardProposal?, drawsOwnCard: Bool) -> CardSpan {
        if let p = proposal { return clamp(p.size, to: p) }
        return CardSpan(span: 2, rows: drawsOwnCard ? 3 : 2)
    }

    /// `s` within the tile's range (`min`/`max` of its proposal; the
    /// grid's own limits always).
    public static func clamp(_ s: CardSpan, to p: CardProposal?) -> CardSpan {
        var span = min(max(s.span, 1), maxSpan)
        if let lo = p?.min?.span { span = max(span, lo) }
        if let hi = p?.max?.span { span = min(span, hi) }
        guard var rows = s.rows else {
            // `auto` only where the tile allows it (its max says auto), or the tile asked for it
            if p?.max?.isAuto == true || p?.size.isAuto == true || p == nil { return CardSpan(span: span, rows: nil) }
            return CardSpan(span: span, rows: p?.max?.rows ?? defaultRows)
        }
        rows = min(max(rows, 1), maxRows)
        if let lo = p?.min?.rows { rows = max(rows, lo) }
        if let hi = p?.max?.rows { rows = min(rows, hi) }
        return CardSpan(span: span, rows: rows)
    }

    /// The person's resize steps: one column wider or narrower, one row
    /// taller or shorter, within the tile's range and the grid's columns.
    public static func resized(_ s: CardSpan, dSpan: Int = 0, dRows: Int = 0, proposal p: CardProposal?, columns: Int) -> CardSpan {
        var next = s
        next.span = min(max(s.span + dSpan, 1), columns)
        if let r = s.rows { next.rows = r + dRows } else if dRows < 0 { next.rows = maxRows }
        let c = clamp(next, to: p)
        return CardSpan(span: min(c.span, columns), rows: c.rows)
    }
}
