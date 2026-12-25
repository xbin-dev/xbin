// Words a person selects (D419), as the app draws them: a document with
// `selectable` is as tall as the same without it at every text size (the two
// are drawn beside each other in words-*.png), a selection goes across
// paragraphs and offers the tile's items before Copy, a hundred paragraphs
// are laid out quickly, and `edits` says and does what a person decides.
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
@Suite struct WordsViewTests {
    static let sizes: [(DynamicTypeSize, String)] = [(.large, "default"), (.xxxLarge, "large"), (.accessibility2, "ax2")]

    /// A tree in a window 390 points wide, and what it sent.
    @MainActor
    final class Shown {
        let window: UIWindow
        let controller: UIHostingController<AnyView>
        private(set) var events: [(type: String, payload: JSONValue)] = []

        init(_ root: Node, size: DynamicTypeSize = .large, scheme: ColorScheme = .light, muted: Bool = false) {
            let store = TreeStore()
            controller = UIHostingController(rootView: AnyView(EmptyView()))
            let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
            window = scene.map(UIWindow.init(windowScene:)) ?? UIWindow(frame: .zero)
            store.apply(.mount(version: 1, root: root, n: 1))
            let tree = XbinTreeView(store: store, send: { [weak self] call in
                if case .event(_, let type, let payload, _, _) = call { self?.events.append((type, payload)) }
            })
            controller.rootView = AnyView(tree.frame(width: 390).fixedSize(horizontal: false, vertical: true)
                .environment(\.dynamicTypeSize, size).environment(\.colorScheme, scheme).environment(\.xbinMuted, muted))
            controller.safeAreaRegions = []
            window.overrideUserInterfaceStyle = scheme == .dark ? .dark : .light
            window.frame = CGRect(x: 0, y: 0, width: 390, height: 4000)
            window.rootViewController = controller
            window.isHidden = false
            controller.view.layoutIfNeeded()
        }

        var height: CGFloat { controller.sizeThatFits(in: CGSize(width: 390, height: CGFloat.greatestFiniteMagnitude)).height }

        func views<V: UIView>(_: V.Type) -> [V] {
            var out: [V] = []
            func walk(_ v: UIView) { if let t = v as? V { out.append(t) }; v.subviews.forEach(walk) }
            walk(controller.view)
            return out
        }

        func picture() -> UIImage {
            let h = height
            window.frame.size.height = h // (the tree stands in the middle of what is taller)
            controller.view.layoutIfNeeded()
            return UIGraphicsImageRenderer(size: CGSize(width: 390, height: h)).image { c in
                if window.windowScene == nil || !window.drawHierarchy(in: window.bounds, afterScreenUpdates: true) { window.layer.render(in: c.cgContext) }
            }
        }
    }

    static func markdown(_ tokens: JSONValue, selectable: Bool) -> Node {
        Node(key: "r", type: "stack", props: [:], events: [], children: [
            Node(key: "r.0", type: "markdown", props: ["tokens": tokens, "selectable": .bool(selectable),
                                                       "selectionMenu": selectable ? [["id": "quote", "label": "Quote", "icon": "quote"], ["id": "task", "label": "Make a task"]] : []],
                 events: ["selection", "link"], children: []),
        ])
    }

    static func tokens(_ fixture: String, _ key: String) throws -> JSONValue {
        let set = try #require(XbinFixtures.locate(from: #filePath), "native/fixtures not found")
        return try #require(set.expected(fixture).root.find(key)?.props["tokens"])
    }

    /// A text view shorter than its text leaves its last line out (seen on a simulator, 2026-12-25).
    static func lastLineIsDrawn(_ v: UITextView) -> Bool {
        guard let m = v.textLayoutManager, let c = m.textContentManager else { return false }
        var end = CGRect.zero
        m.enumerateTextLayoutFragments(from: c.documentRange.endLocation, options: [.reverse, .ensuresLayout]) { f in
            end = f.layoutFragmentFrame
            return end.height < 1
        }
        return end.height > 5 && end.maxY + v.textContainerInset.top <= v.bounds.height + 0.5
    }

    @Test func aSelectableDocumentLooksTheSame() throws {
        if let set = XbinFixtures.locate(from: #filePath) { SnapshotTests.registerFaces(set) }
        for (name, key) in [("markdown", "r.0"), ("words-selected", "r.1")] {
            let tokens = try Self.tokens(name, key)
            for (size, tag) in Self.sizes {
                for (scheme, dark) in [(ColorScheme.light, "light"), (.dark, "dark")] {
                    let plain = Shown(Self.markdown(tokens, selectable: false), size: size, scheme: scheme)
                    let words = Shown(Self.markdown(tokens, selectable: true), size: size, scheme: scheme)
                    let (a, b) = (plain.height, words.height)
                    print("words \(name) \(tag) \(dark): \(a) as SwiftUI's, \(b) selectable")
                    #expect(abs(a - b) <= a * 0.01,"\(name) \(tag): \(a) and \(b)")
                    #expect(words.views(UITextView.self).count >= 1 && plain.views(UITextView.self).isEmpty)
                    for v in words.views(UITextView.self) { #expect(Self.lastLineIsDrawn(v), "\(name) \(tag): \(v.text.suffix(40))") }
                    if words.window.windowScene != nil, let out = SnapshotTests.outputDirectory { // (offscreen both are blank)
                        try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
                        let (p, w) = (plain.picture(), words.picture())
                        let both = UIGraphicsImageRenderer(size: CGSize(width: 800, height: max(p.size.height, w.size.height))).image { _ in
                            p.draw(at: .zero)
                            w.draw(at: CGPoint(x: 410, y: 0))
                        }
                        try both.pngData()?.write(to: out.appendingPathComponent("words-\(name)-\(dark)-\(tag).png"))
                    }
                }
            }
        }
    }

    @Test func aSelectionGoesAcrossParagraphsAndOffersTheTilesItems() throws {
        let s = Shown(Self.markdown(try Self.tokens("words-selected", "r.1"), selectable: true))
        let view = try #require(s.views(UITextView.self).first)
        #expect(!view.isEditable && view.isSelectable && view.textLayoutManager != nil, "TextKit 2, never edited")
        let text = view.text as NSString
        let from = text.range(of: "read back"), to = text.range(of: "importer")
        #expect(from.location != NSNotFound && to.location != NSNotFound, "one text, from a paragraph into a list")
        let range = NSRange(location: from.location, length: NSMaxRange(to) - from.location)
        view.selectedRange = range
        let copy = UIAction(title: "Copy") { _ in }
        let menu = try #require(view.delegate?.textView?(view, editMenuForTextIn: range, suggestedActions: [copy]))
        #expect(menu.children.map(\.title) == ["Quote", "Make a task", "Copy"])
        (menu.children[0] as? UIAction)?.performWithSender(nil, target: nil)
        let got = try #require(s.events.last)
        #expect(got.type == "selection" && got.payload["id"] == "quote")
        #expect(got.payload["text"]?.stringValue == "read back.\n1. Stop the importer", "\(got.payload)")
        // VoiceOver: a paragraph at a time, the same items as actions
        let read = (view.accessibilityElements ?? []).compactMap { $0 as? UIAccessibilityElement }
        #expect(read.map(\.accessibilityLabel).contains("If a count is off, stop and call Ada."))
        #expect(read.first?.accessibilityTraits.contains(.header) == true)
        #expect(read.last?.accessibilityCustomActions?.map(\.name) == ["Quote", "Make a task", "Copy"])
        #expect(read.allSatisfy { $0.accessibilityFrame.height > 5 })
    }

    @Test func aHundredParagraphsAreQuick() throws {
        let words = "The archive goes to the new store on Friday, and nothing is deleted before the copy was read back by two people. "
        let tokens: JSONValue = .array((0..<100).map { i in
            ["t": "paragraph", "c": [["t": "text", "text": .string("\(i). " + String(repeating: words, count: 2))], ["t": "strong", "c": [["t": "text", "text": "Then "]]],
                                     ["t": "link", "href": "https://example.com", "c": [["t": "text", "text": "read on"]]]]]
        })
        var took: [Bool: Double] = [:]
        for selectable in [false, true, false, true] { // (the first round warms fonts up)
            let start = ContinuousClock.now
            let s = Shown(Self.markdown(tokens, selectable: selectable))
            let h = s.height, t = ContinuousClock.now - start
            took[selectable] = Double(t.components.attoseconds) / 1e15 + Double(t.components.seconds) * 1000
            #expect(h > 4000)
        }
        print("words: 100 paragraphs, SwiftUI \(took[false] ?? 0) ms, selectable \(took[true] ?? 0) ms")
        #expect((took[true] ?? .infinity) < 1000)
    }

    @Test func editsAreDecidedChangeByChange() throws {
        let set = try #require(XbinFixtures.locate(from: #filePath), "native/fixtures not found")
        let edits = try #require(set.expected("mail-edits").root.find("r.1.1"))
        let s = Shown(Node(key: "r", type: "stack", props: [:], events: [], children: [edits]))
        let view = try #require(s.views(UITextView.self).first)
        #expect(view.text.hasPrefix("Hi Marta,\n\nThank you for the photos, the flat looks great. We was hoping"))
        let read = (view.accessibilityElements ?? []).compactMap { $0 as? UIAccessibilityElement }
        #expect(Self.lastLineIsDrawn(view) && read.last?.accessibilityLabel?.hasSuffix("Jan") == true && (read.last?.accessibilityFrame.height ?? 0) > 5, "to its last line")
        let third = try #require(read.first { $0.accessibilityLabel == "replaces “have a look at” with “see”" })
        #expect(third.accessibilityTraits.contains(.selected), "the first that is open is in focus")
        #expect(read.contains { $0.accessibilityLabel == "replaces “thanks” with “Thank you”, accepted" })
        #expect(third.accessibilityCustomActions?.map(\.name) == ["Accept", "Reject"])
        #expect(third.accessibilityFrame.width > 20)
        let accept = try #require(third.accessibilityCustomActions?.first)
        _ = accept.actionHandler?(accept)
        let got = try #require(s.events.last)
        #expect(got.type == "decide" && got.payload["open"] == .int(6) && got.payload["decisions"]?[2] == "accept")
        #expect(got.payload["text"]?.stringValue?.contains("to come by next week to see it.") == true)
    }
}
#endif
