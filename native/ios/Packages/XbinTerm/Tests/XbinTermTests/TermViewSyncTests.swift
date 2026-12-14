// TermViewSyncTests.swift — the terminal view behind its buffer after an
// erase of the scrollback (D331), on a model of SwiftTerm's buffer and of
// what its iOS view learns. native/tools/app-check runs the same rule on
// the real emulator (ClearTests).

import Foundation
import Testing
@testable import XbinTerm

@Suite("terminal view sync")
struct TermViewSyncTests {
    /// SwiftTerm's buffer as far as the view's size goes: its lines (the
    /// screen's rows and the scrollback above them) and how many were
    /// trimmed off the top; and the view, which hears of a scroll, a resize
    /// or a buffer switch, never of an erase of the scrollback.
    struct Model {
        let rows: Int
        let capacity: Int
        var lines: Int
        var trimmed = 0
        /// The view's content height, in rows: what it last heard.
        var viewRows: Int

        init(rows: Int, capacity: Int = 1000) {
            self.rows = rows
            self.capacity = capacity
            lines = rows
            viewRows = rows
        }

        func exists(_ row: Int) -> Bool { row >= trimmed && row < trimmed + lines }

        /// Output past the bottom: a line into the scrollback (the oldest
        /// trimmed at capacity), and the view is told.
        mutating func scroll() {
            if lines == rows + capacity { trimmed += 1 } else { lines += 1 }
            viewRows = lines
        }

        /// ED 3: the scrollback goes, the trimmed count is reset, the view
        /// is not told.
        mutating func eraseScrollback() {
            lines = rows
            trimmed = 0
        }

        var behind: Bool { TermViewSync.behind(viewRows: viewRows, first: trimmed, exists: exists) }
    }

    @Test("a view that heard of every scroll fits its buffer")
    func inStep() {
        var m = Model(rows: 21)
        #expect(!m.behind)
        for _ in 0..<40 { m.scroll() }
        #expect(m.lines == 61 && !m.behind)
    }

    @Test("clear after scrollback leaves the view behind; told, it fits again")
    func clearAfterScrollback() {
        var m = Model(rows: 21)
        for _ in 0..<11 { m.scroll() }
        m.eraseScrollback()
        #expect(m.behind, "32 rows in the view, 21 in the buffer")
        m.viewRows = m.lines // what the app's sync does: the view sized as a scroll would
        #expect(!m.behind)
        for _ in 0..<5 { m.scroll() }
        #expect(!m.behind)
    }

    @Test("clear with nothing above the screen changes nothing")
    func clearWithoutScrollback() {
        var m = Model(rows: 21)
        m.eraseScrollback()
        #expect(!m.behind)
    }

    @Test("a full scrollback trims from the top: still in step; erased, behind")
    func trimmed() {
        var m = Model(rows: 5, capacity: 10)
        for _ in 0..<40 { m.scroll() }
        #expect(m.trimmed == 30 && m.lines == 15 && !m.behind, "the rows run from the trimmed count")
        m.eraseScrollback()
        #expect(m.behind)
    }

    @Test("a view that never sized itself is behind a buffer with rows")
    func unsized() {
        #expect(TermViewSync.behind(viewRows: 0, first: 0) { $0 >= 0 && $0 < 24 })
        #expect(!TermViewSync.behind(viewRows: 0, first: 0) { _ in false })
    }

    @Test("rows from the content height: rounded, nil until there is a cell")
    func rowsFromHeight() {
        let cell = 17.15625 // a fractional cell height, as the faces give
        #expect(TermViewSync.rows(contentHeight: 10_021 * cell, cellHeight: cell) == 10_021)
        #expect(TermViewSync.rows(contentHeight: 21 * cell + 1e-9, cellHeight: cell) == 21)
        #expect(TermViewSync.rows(contentHeight: 0, cellHeight: cell) == 0)
        #expect(TermViewSync.rows(contentHeight: 100, cellHeight: 0) == nil)
        #expect(TermViewSync.rows(contentHeight: .nan, cellHeight: cell) == nil)
    }
}
