// TermViewSync.swift — whether the terminal view's scroll geometry still
// fits its emulator's buffer (D331).
//
// SwiftTerm's iOS view is a scroll view: it sizes its content by the
// buffer's lines and draws the rows its offset points at. It learns of a
// new length only from a scroll, a resize or a buffer switch. An erase of
// the scrollback (ED 3, `CSI 3 J` — what `clear` sends after its `CSI H
// CSI 2 J`) drops the lines above the screen and moves the buffer's top
// with none of those (SwiftTerm 1.20, and its main as of 2026-12): the view
// kept the old content size and offset, below the new screen, so the prompt
// and what followed it were out of view — a blank terminal, or the last
// lines at its top — until output filled the screen and scrolled. The app
// asks this after each feed and, when the view is behind, puts it back on
// the buffer as a scroll would have.

import Foundation

public enum TermViewSync {
    /// The rows a view's content height holds at `cellHeight` — rounded:
    /// the height is rows × the cell's height, give or take floating point.
    /// Nil when either is not a measure yet.
    public static func rows(contentHeight: Double, cellHeight: Double) -> Int? {
        guard cellHeight > 0, cellHeight.isFinite, contentHeight >= 0, contentHeight.isFinite else { return nil }
        return Int((contentHeight / cellHeight).rounded())
    }

    /// Whether a buffer whose rows start at `first` (`exists` says whether a
    /// row is in it) holds other than `viewRows` rows — the view sized its
    /// content for a buffer that is no longer there. Two lookups: the
    /// buffer's length isn't public, its rows are (SwiftTerm's
    /// scroll-invariant rows; `first` is how many were trimmed off the top).
    public static func behind(viewRows: Int, first: Int, exists: (Int) -> Bool) -> Bool {
        guard viewRows > 0 else { return exists(first) }
        return !exists(first + viewRows - 1) || exists(first + viewRows)
    }
}
