import SwiftTerm
import UIKit
import XbinTerm

extension TerminalView {
    /// After a feed: when the buffer's length changed without SwiftTerm
    /// telling its view — an erase of the scrollback (ED 3, which `clear`
    /// sends) — the view's content size and offset go back onto the buffer
    /// as a scroll would have put them (TermViewSync, D331). Unsynced, the
    /// view stayed scrolled below the new screen: after `clear` the prompt
    /// and what followed it were out of view until output scrolled. True
    /// when it was behind. The shell's terminal and a tile's call it.
    @discardableResult
    func syncToBuffer() -> Bool {
        let t = getTerminal()
        guard t.rows > 0,
              let rows = TermViewSync.rows(contentHeight: Double(contentSize.height),
                                           cellHeight: Double(getOptimalFrameSize().height) / Double(t.rows)),
              t.buffer(differsFromView: rows)
        else { return false }
        // The row the buffer shows now (the erase moved it): scrolled to,
        // SwiftTerm sizes the content and sets the offset (updateScroller).
        scrollTo(row: t.buffer.yDisp)
        return true
    }
}
