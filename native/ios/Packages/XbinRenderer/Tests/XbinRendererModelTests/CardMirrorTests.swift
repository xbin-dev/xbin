import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// A mobile screen's card (D350, XbinCardMirror): its kept copy first, then
// its runtime's tree adopted by key — the unchanged controls keep their node
// objects (so their views: no flash), a tile that says ready() keeps its
// kept copy until then, and the person's acts go to the runtime as the
// widget's events while live.

@MainActor
@Suite struct CardMirrorTests {
    static let kept = Node(key: "w", type: "stack", children: [
        Node(key: "w.0", type: "stat", props: ["label": "Count", "value": "41"]),
        Node(key: "w.1", type: "button", props: ["label": "+1", "action": ["call": ["path": "/count"]]], events: ["tap"]),
        Node(key: "w.2", type: "toggle", props: ["label": "Live", "value": false], events: ["change"]),
    ])

    /// A runtime's stores with its widget mounted as tree message `n`.
    private func runtime(_ root: Node, n: Int = 3) -> TreeStore {
        let main = TreeStore()
        main.apply(.widget(.mount(version: 1, root: root, n: n)))
        return main
    }

    @Test func aKeptCardAdoptsTheLiveTreeByKey() throws {
        let m = XbinCardMirror()
        let at = Date(timeIntervalSince1970: 1_800_000_000)
        m.showKept(Self.kept, version: 1, at: at)
        #expect(m.hasTree && !m.live && m.keptAt == at && m.mounts == 1)
        let stat = try #require(m.model.node("w.0"))
        let button = try #require(m.model.node("w.1"))
        let toggle = try #require(m.model.node("w.2"))

        var next = Self.kept
        next.children[0].props["value"] = "42"
        let rt = runtime(next)
        m.follow(widget: rt.widget, main: rt, holdsForReady: false) { _ in }
        #expect(m.live && m.keptAt == nil)
        #expect(m.mounts == 1, "adopted by key, not mounted again")
        #expect(m.model.node("w.0") === stat && stat.props.string("value") == "42", "the changed stat is the same node, updated")
        #expect(m.model.node("w.1") === button && m.model.node("w.2") === toggle, "the unchanged controls keep their nodes (their views)")

        // the runtime's next render: only where it differs
        rt.apply(.widget(.patch([.set(key: "w.0", props: ["value": "43"])], n: 4)))
        #expect(m.model.node("w.0") === stat && stat.props.string("value") == "43" && m.model.node("w.1") === button)
        // an unchanged kept copy shown again changes nothing while live
        m.showKept(Self.kept, version: 1, at: at)
        #expect(stat.props.string("value") == "43" && m.live)
    }

    @Test func aTileThatSaysReadyKeepsItsKeptCopyUntilThen() throws {
        let m = XbinCardMirror()
        m.showKept(Self.kept, version: 1, at: Date())
        var skeleton = Self.kept
        skeleton.children[0] = Node(key: "w.0", type: "skeleton", props: ["kind": "stat"])
        let rt = runtime(skeleton)
        m.follow(widget: rt.widget, main: rt, holdsForReady: true) { _ in }
        #expect(!m.live && m.model.node("w.0")?.type == "stat", "the runtime's first renders stay off screen")
        var real = Self.kept
        real.children[0].props["value"] = "50"
        rt.apply(.widget(.mount(version: 1, root: real, n: 4)))
        #expect(!m.live && m.model.node("w.0")?.props.string("value") == "41")
        rt.apply(.ready)
        #expect(m.live && m.model.node("w.0")?.props.string("value") == "50" && m.mounts == 1)
    }

    /// A tile that said ready() before but doesn't now: once the app stops
    /// waiting, its drawn card is adopted all the same (by key).
    @Test func waitingForReadyEnds() throws {
        let m = XbinCardMirror()
        m.showKept(Self.kept, version: 1, at: Date())
        #expect(!m.holding, "nothing drawn by a runtime yet")
        var next = Self.kept
        next.children[0].props["value"] = "60"
        let rt = runtime(next)
        m.follow(widget: rt.widget, main: rt, holdsForReady: true) { _ in }
        #expect(m.holding && !m.live)
        m.stopHolding()
        #expect(m.live && !m.holding && m.model.node("w.0")?.props.string("value") == "60" && m.mounts == 1)
    }

    @Test func actsGoToTheRuntimeAsTheWidgetsEventsWhileLive() throws {
        let m = XbinCardMirror()
        var sent: [RuntimeCall] = []
        // nothing live: an act is the node's action (the app's), nothing reaches a runtime
        m.showKept(Self.kept, version: 1, at: Date())
        #expect(m.model.emit("w.1", "tap"))
        #expect(sent.isEmpty)

        let rt = runtime(Self.kept, n: 9)
        m.follow(widget: rt.widget, main: rt, holdsForReady: false) { sent.append($0) }
        #expect(m.model.emit("w.2", "change", ["value": true]))
        guard case .event(let key, let type, let payload, let n, let target)? = sent.last else { Issue.record("no event"); return }
        #expect(key == "w.2" && type == "change" && payload["value"] == .bool(true))
        #expect(n == 9 && target == .widget, "the runtime's own sequence, the widget's target")
        #expect(rt.widget?.tree["w.2"]?.props["value"] == .bool(true), "the runtime's store has the value the person set")
        // the runtime's next tree (the value it took) adopts without putting the old one back
        rt.apply(.widget(.patch([.set(key: "w.0", props: ["value": "41"])], n: 10)))
        #expect(m.model.node("w.2")?.props["value"] == .bool(true))
    }

    @Test func noRuntimeAnyMoreLeavesTheTreeShownAsAKeptCopy() throws {
        let m = XbinCardMirror()
        let rt = runtime(Self.kept)
        m.follow(widget: rt.widget, main: rt, holdsForReady: false) { _ in }
        #expect(m.live && m.mounts == 1)
        let stat = try #require(m.model.node("w.0"))
        m.follow(widget: nil, main: nil, holdsForReady: false)
        #expect(!m.live && m.model.node("w.0") === stat)
        let at = Date(timeIntervalSince1970: 1_800_000_500)
        m.showKept(Self.kept, version: 1, at: at)
        #expect(m.keptAt == at && m.model.node("w.0") === stat && m.mounts == 1)
        // a reset runtime: what is shown stays, not live, until its next tree
        let rt2 = runtime(Self.kept)
        m.follow(widget: rt2.widget, main: rt2, holdsForReady: false) { _ in }
        #expect(m.live)
        rt2.reset()
        #expect(!m.live && m.model.node("w.0") === stat)
        rt2.apply(.widget(.mount(version: 1, root: Self.kept, n: 1)))
        #expect(m.live && m.mounts == 1)
    }
}

/// The app's grid (XbinCore's MobileGrid) and the box a card is told
/// (XbinCardGrid) grow a card by the same whole rows at every text size.
@Suite struct CardGridAgreementTests {
    @Test func grownRowsAgree() {
        for scale in stride(from: 0.8, through: 3.2, by: 0.05) {
            for rows in 1...8 {
                #expect(MobileGrid.grownRows(rows, textScale: scale) == XbinCardGrid.grownRows(rows, textScale: scale),
                        "\(rows) rows at \(scale)")
            }
        }
        let large = XbinCardGrid.largeTextScale
        let box = XbinCardGrid.box(span: 4, rows: .auto, screenWidth: 390, textScale: large)
        #expect(box.grownRows == MobileGrid.autoBound(textScale: large))
        // the person's box stays what they chose; the grown one is the room at this text size
        let small = XbinCardGrid.box(span: 2, rows: .count(3), screenWidth: 390, textScale: large)
        #expect(small.height == 104 && small.grownRows == 5 && small.grownHeight == 5 * 44 + 4 * 8 - 28 - 16)
    }
}
