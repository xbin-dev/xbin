// A card's height is the same in both renderers (D350's second round): each
// card fixture (data.json `card`) laid out by XbinTreeView at its box's
// width on a 390-point phone at the default text size, its content's height
// (the tree inside the 8-point inset) held to native/spec/card-heights.json
// — what the reference renderer measures (hack/xb-card-heights.test.mjs) —
// within the file's tolerance, and fitting its box (or not) as the
// reference's does: a card that fits in one renderer fits in the other.
// The heights measured here are printed, and written to SNAPSHOT_DIR as
// card-heights-ios.json when one is set.
//
// UIKit only (the Apple CI runs this on a simulator); elsewhere the file is
// empty.
#if canImport(UIKit)
import Foundation
import SwiftUI
import Testing
import UIKit
import XbinCore
import XbinRenderer
import XbinRendererModel

@MainActor
@Suite struct CardHeightTests {
    @Test func theReferencesCardHeights() throws {
        UserDefaults.standard.set(true, forKey: "XbinUITesting")
        let set = try #require(XbinFixtures.locate(from: #filePath), "native/fixtures not found")
        let file = set.root.deletingLastPathComponent().appendingPathComponent("spec/card-heights.json")
        let spec = try JSONValue(parsing: Data(contentsOf: file))
        let tol = try #require(spec["tolerance"])
        let pt = tol["pt"]?.doubleValue ?? 10, share = tol["share"]?.doubleValue ?? 0.08, edge = tol["edge"]?.doubleValue ?? 4
        let cards = try #require(spec["cards"]?.objectValue)
        setenv("TZ", "UTC", 1)
        tzset()
        NSTimeZone.resetSystemTimeZone()
        NSTimeZone.default = TimeZone(identifier: "UTC") ?? .gmt
        SnapshotTests.registerFaces(set)
        var measured: [String: JSONValue] = [:]
        var lines: [String] = []
        for name in try set.names() {
            guard let box = try XbinFixtures.cardBox(name, in: set) else { continue }
            let want = try #require(cards[name], "\(name): not in card-heights.json (UPDATE_CARD_HEIGHTS=1 node --test hack/xb-card-heights.test.mjs)")
            // a fixture at a text size (its textScale): drawn at xxxLarge, in the box the card grows to
            let large = want["textScale"] != nil
            let content = Self.contentHeight(try XbinFixtures.store(name, in: set), box: box, now: try XbinFixtures.now(name, in: set),
                                             type: large ? .xxxLarge : .large)
            let h = content.rounded()
            let limit = large ? (want["box"]?.doubleValue ?? 0) : (box.height ?? 0)
            let fits = h <= limit
            measured[name] = ["content": .double(h), "box": .double(limit), "fits": .bool(fits)]
            let w = want["content"]?.doubleValue ?? 0
            lines.append("\(name): iOS \(Int(h)) pt, reference \(Int(w)) pt, box \(Int(limit))")
            #expect(abs(h - w) <= max(pt, share * w), "\(name): \(Int(h)) pt on iOS, \(Int(w)) in the reference")
            // within a few points of its box in either renderer: fits or clips alike
            if fits != (want["fits"]?.boolValue ?? true) && abs(h - limit) > edge && abs(w - limit) > edge {
                Issue.record("\(name): \(fits ? "fits" : "clips") its \(Int(limit)) pt box on iOS; the reference's \(fits ? "clips" : "fits")")
            }
        }
        print("card heights:\n" + lines.joined(separator: "\n"))
        if let out = SnapshotTests.outputDirectory {
            try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
            try Data(JSONValue.object(measured).jsonString.utf8).write(to: out.appendingPathComponent("card-heights-ios.json"))
        }
    }

    /// The tree's height laid out at the card's content width, unclipped
    /// (its ideal height), at the default text size.
    static func contentHeight(_ store: TreeStore, box: NativeCardBox, now: Date, type: DynamicTypeSize = .large) -> Double {
        let view = XbinTreeView(store: store, send: { _ in }, options: XbinRenderOptions(card: box, now: now))
            .frame(width: CGFloat(box.width ?? 0))
            .fixedSize(horizontal: false, vertical: true)
            .environment(\.locale, Locale(identifier: "en_US"))
            .environment(\.dynamicTypeSize, type)
        let controller = UIHostingController(rootView: view)
        controller.safeAreaRegions = []
        controller.traitOverrides.preferredContentSizeCategory = UIContentSizeCategory(type)
        let size = controller.sizeThatFits(in: CGSize(width: CGFloat(box.width ?? 0), height: .greatestFiniteMagnitude))
        return Double(size.height)
    }
}
#endif
