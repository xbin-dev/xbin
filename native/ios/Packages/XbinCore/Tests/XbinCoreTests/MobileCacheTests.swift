import Foundation
import Testing
@testable import XbinCore

// D348/D349's cache and refresh: a tile's kept screens (the tree cache
// beside its widgets), the `tile-changed` event, a card runtime's boot.

@Suite struct MobileCacheTests {
    static func tree(_ title: String) -> Node {
        Node(key: "r", type: "screen", props: ["title": .string(title)], children: [])
    }

    @Test func keptScreensPerRoute() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("xbin-widgets-\(UUID().uuidString).json")
        defer { try? FileManager.default.removeItem(at: dir) }
        let s = WidgetStore(file: dir)
        let t0 = Date(timeIntervalSince1970: 1000)
        #expect(s.recordScreen("apps/a", route: "", root: Self.tree("Home"), at: t0))
        #expect(!s.recordScreen("apps/a", route: "", root: Self.tree("Home"), at: t0.addingTimeInterval(1)), "unchanged: nothing written")
        #expect(s.recordScreen("apps/a", route: "orders", root: Self.tree("Orders"), at: t0.addingTimeInterval(2)))
        for i in 0..<5 { s.recordScreen("apps/a", route: "r\(i)", root: Self.tree("R\(i)"), at: t0.addingTimeInterval(Double(10 + i))) }
        #expect(s.records["apps/a"]?.screens.count == WidgetStore.maxScreensPerTile, "the least recently drawn routes go")
        #expect(s.screen("apps/a", route: "") == nil && s.screen("apps/a", route: "r4")?.root == Self.tree("R4"))
        // a widget and a screen of the same tile live side by side, and come back after a launch
        s.record("apps/a", root: Self.tree("Card"), size: .small, at: t0)
        try s.save()
        let back = WidgetStore(file: dir)
        #expect(back.screen("apps/a", route: "r4")?.root == Self.tree("R4"))
        #expect(back.snapshot("apps/a", size: .small)?.root == Self.tree("Card"))
        // too big to keep
        let big = Node(key: "r", type: "text", props: ["text": .string(String(repeating: "x", count: WidgetStore.maxScreenBytes))], children: [])
        #expect(!s.recordScreen("apps/b", route: "", root: big, at: t0))
        s.remove("apps/a")
        #expect(s.screen("apps/a", route: "r4") == nil)
    }

    @Test func tileChangedEvent() {
        #expect(AppEvent.parse(#"{"type":"tile-changed","component":"apps/shop","data":{"keys":["orders","order/42"]}}"#)
            == .tileChanged(component: "apps/shop", keys: ["orders", "order/42"], partition: nil, deployment: nil))
        #expect(AppEvent.parse(#"{"type":"tile-changed","component":"apps/shop","data":{"deployment":"dev"}}"#)
            == .tileChanged(component: "apps/shop", keys: [], partition: nil, deployment: "dev"))
        #expect(AppEvent.parse(#"{"type":"tile-changed","component":"apps/shop","partition":"ana","data":{}}"#)
            == .tileChanged(component: "apps/shop", keys: [], partition: "ana", deployment: nil))
        #expect(AppEvent.parse(#"{"type":"tile-changed","data":{}}"#) == .other(type: "tile-changed"))
    }

    @Test func cardSurfaceAndCalls() {
        let caps = NativeCaps(v: 1, renderer: "ios", app: "1.0", prims: ["screen": 1], features: [])
        let card = RuntimeScript.documentStart(caps: caps, state: nil, surface: .card)
        #expect(card.contains(#""surface":"card""#))
        #expect(!RuntimeScript.documentStart(caps: caps, state: nil).contains("surface"), "a whole tile's document is as before")
        #expect(RuntimeCall.open.javaScript == "xbn.open?.()")
        #expect(RuntimeCall.changed(keys: ["orders"]).javaScript == #"xbn.changed?.({"keys":["orders"]})"#)
    }
}
