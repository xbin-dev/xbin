import XCTest

// Bringing a row of a lazy List into reach, wherever the List is: on an
// iPad a sheet is a card in the middle of the window, whose edges clip a row
// the window still calls hittable, and whose short list scrolls a row out of
// the tree (a List keeps only the rows near what it shows) — so a row is
// judged by the list it sits in, never by the window, and looked for both
// ways: a row above where the list was scrolled to is never met by swiping
// on downward (XbinTileAgentProgrammeTests test02 on an iPad, 2026-12-17).

@MainActor
extension E2E {
    /// Scrolls until `element` is wholly inside the scrolling list that
    /// holds it, and hittable. `below`: where it probably is (further down
    /// the list); after seven swipes that way without it, the other way.
    /// Whether it is in reach.
    @discardableResult
    func revealInList(_ element: XCUIElement, below: Bool = true) -> Bool {
        var dir = below, tries = 0, flipped = false
        while !element.exists, tries < 21 {
            if tries == 7, !flipped { dir.toggle(); flipped = true }
            if dir { app.swipeUp(velocity: .slow) } else { app.swipeDown(velocity: .slow) }
            tries += 1
        }
        guard element.exists else { return false }
        var nudges = 0
        while nudges < 6 {
            guard element.exists else { return false }
            let f = element.frame, band = listBand(of: element)
            let top = band.minY + 60, bottom = band.maxY - 30
            if f.minY >= top, f.maxY <= bottom { break }
            // drag inside the list, never on the window behind a card
            let down = f.minY < top, x = band.midX
            let origin = app.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0))
            let near = band.minY + band.height * 0.3, far = band.minY + band.height * 0.65
            origin.withOffset(CGVector(dx: x, dy: down ? near : far))
                .press(forDuration: 0.05, thenDragTo: origin.withOffset(CGVector(dx: x, dy: down ? far : near)))
            settled(element)
            nudges += 1
        }
        guard element.exists else { return false }
        let f = element.frame, band = listBand(of: element)
        return f.minY >= band.minY && f.maxY <= band.maxY && element.isHittable
    }

    /// The frame of the scrolling list that holds `element` — found by its
    /// identifier; without one, the smallest holding its middle — within the
    /// window (the window where none does, or it is gone). By what it holds,
    /// not where it is: on an iPad a row scrolled past the sheet card's edge
    /// lies over the window's own list behind the card, which would call it
    /// in reach (Diagnose test03's workspace switch, programme test02's
    /// segment: the tap landed outside the card, 2026-12-17).
    func listBand(of element: XCUIElement) -> CGRect {
        let window = app.windows.firstMatch.frame
        guard element.exists else { return window }
        let f = element.frame, mid = CGPoint(x: f.midX, y: f.midY)
        let all = app.collectionViews.allElementsBoundByIndex.filter(\.exists)
        let id = element.identifier
        let holding = id.isEmpty ? [] : all.filter { $0.descendants(matching: .any).matching(identifier: id).firstMatch.exists }
        let lists = holding.isEmpty ? all.filter { $0.frame.contains(mid) } : holding
        guard let list = lists.min(by: { $0.frame.height < $1.frame.height }) else { return window }
        return list.frame.intersection(window)
    }
}
