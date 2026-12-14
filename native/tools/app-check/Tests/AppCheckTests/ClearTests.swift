import Foundation
import Testing
import SwiftTerm
import XbinTerm

/// `clear` after scrollback on a real SwiftTerm buffer (D331), and the rule
/// the terminal view's sync asks after each feed (App/Terminal/
/// SwiftTermLines.swift's `buffer(differsFromView:)`, TermViewSync).
/// SwiftTerm's iOS view sizes its content by the buffer's rows when it is
/// told of a scroll, a resize or a buffer switch — never of an erase of the
/// scrollback (ED 3: Terminal.cmdEraseInDisplay trims the lines and moves
/// yDisp, and tells no delegate). `viewRows` here is what the view sized
/// itself for: the buffer's rows after the output that scrolled.
@Suite struct SwiftTermClearTests {
    func terminal(rows: Int, scrollback: Int) -> Terminal {
        Terminal(delegate: Headless(), options: TerminalOptions(cols: 20, rows: rows, scrollback: scrollback))
    }

    func rows(_ t: Terminal) -> Int { SwiftTermLines(terminal: t).rows.count }

    /// What `clear` prints where the terminal has E3 (xterm-256color, the
    /// sandbox's TERM): home, erase the screen, erase the scrollback.
    static let clear = "\u{1b}[H\u{1b}[2J\u{1b}[3J"

    @Test func clearAfterScrollback() {
        let t = terminal(rows: 5, scrollback: 100)
        for i in 0..<12 { t.feed(text: "line \(i)\r\n") }
        var viewRows = rows(t) // the view, told of each scroll
        #expect(viewRows == 13 && t.buffer.yDisp == 8, "8 lines above the screen")
        #expect(!t.buffer(differsFromView: viewRows))

        t.feed(text: Self.clear + "$ ")
        #expect(t.buffer.yDisp == 0 && rows(t) == 5, "the scrollback is gone: the screen is the buffer, shown from its top")
        #expect(t.buffer(differsFromView: viewRows), "a view sized for 13 rows (and scrolled 8 down, past the prompt) is behind")
        viewRows = rows(t) // the app's sync: the view sized as a scroll would size it
        #expect(viewRows == 5 && !t.buffer(differsFromView: viewRows))

        for i in 0..<7 { t.feed(text: "\r\nmore \(i)") } // output that scrolls again: the view is told
        viewRows = rows(t)
        #expect(viewRows == 8 && !t.buffer(differsFromView: viewRows), "3 lines above the screen")
    }

    @Test func clearWithoutScrollbackChangesNothing() {
        let t = terminal(rows: 5, scrollback: 100)
        t.feed(text: "a\r\nb\r\n" + Self.clear + "$ ")
        #expect(!t.buffer(differsFromView: 5))
    }

    @Test func aFullScrollbackIsCountedFromItsTrimmedTop() {
        let t = terminal(rows: 4, scrollback: 6)
        for i in 0..<40 { t.feed(text: "line \(i)\r\n") }
        let viewRows = rows(t)
        #expect(t.buffer.totalLinesTrimmed > 0 && viewRows == 10, "the oldest lines trimmed: 6 of scrollback + 4 on screen")
        #expect(!t.buffer(differsFromView: viewRows))
        #expect(t.buffer(differsFromView: 9) && t.buffer(differsFromView: 11))
        t.feed(text: Self.clear)
        #expect(t.buffer.totalLinesTrimmed == 0 && t.buffer(differsFromView: viewRows) && !t.buffer(differsFromView: 4))
    }
}
