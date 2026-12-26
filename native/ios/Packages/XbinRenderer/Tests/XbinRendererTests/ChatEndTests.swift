// A tile's room pushed onto the stack with its messages there already opens at
// its end (D419): it stood 150 points short of it, for some rooms, when the
// bars' insets came after the bottom anchor had placed it.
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
@Suite struct ChatEndTests {
    /// Messages of one to eleven words' lines, as people write; `people`: with a sender and reactions.
    static func room(_ n: Int, people: Bool) -> String {
        let rows = (0..<n).map { i -> String in
            let mine = i % 4 == 2
            let words = String(repeating: "Line \(i) and on ", count: 1 + (i * 7) % 11)
            let extra = people && !mine ? #","avatar":{"name":"Ben"},"reactions":[{"emoji":"🌱","count":3}]"# : ""
            return #"{"k":"m\#(i)","t":"message","p":{"role":"\#(mine ? "user" : "assistant")","text":"\#(words)"\#(extra)}}"#
        }
        return #"{"k":"room","t":"screen","p":{"title":"Room","style":"scroll"},"c":[{"k":"tr","t":"transcript","p":{"follow":true},"c":["#
            + rows.joined(separator: ",") + #"]},{"k":"co","t":"composer","p":{"placeholder":"Message","hint":"to everyone"}}]}"#
    }

    /// The transcript's scroll view: the one with the tallest content.
    static func transcript(_ v: UIView) -> UIScrollView? {
        func all(_ v: UIView) -> [UIScrollView] { ((v as? UIScrollView).map { [$0] } ?? []) + v.subviews.flatMap(all) }
        return all(v).filter { !($0 is UITextView) && !($0 is UICollectionView) }.max { $0.contentSize.height < $1.contentSize.height }
    }

    /// A room opened at a message (a search's hit) has it under the bar's edge, also where the bar's inset comes after
    /// the row was placed. (SwiftUI's scroll position holds it: placing it again as the inset came put one of these
    /// three somewhere else, 2026-12-26.) And where the screen comes with an animation: the row is where it would
    /// be without. (The app's own push, which took the jump into its animation, isn't had here: this passes without
    /// that fix. XbinAgentTurnTests/test04OpenedWhereItWasFound holds it.)
    @Test(arguments: [6, 17, 33], [false, true])
    func aRoomOpenedAtAMessageKeepsItClearOfTheBar(_ at: Int, _ animated: Bool) async throws {
        // (a window of a scene has bars that inset: the app that hosts these has one, the package's own run doesn't)
        guard UIApplication.shared.connectedScenes.contains(where: { $0 is UIWindowScene }) else { return }
        let plain = animated ? try await Self.opened(at, animated: false) : nil
        let edge = try await Self.opened(at, animated: animated)
        if let plain { #expect(abs(edge - plain) <= 1, "opened in an animation \(edge) stands under the bar's edge, without one \(plain)") }
    }

    /// Opens it, lets the bar grow by 60 and tells what of the content stands under the bar's edge.
    static func opened(_ at: Int, animated: Bool) async throws -> CGFloat {
        let store = TreeStore()
        let room = Self.room(40, people: false).replacingOccurrences(of: #""follow":true"#, with: #""follow":true,"anchor":"m\#(at)""#)
        store.apply(.mount(version: 1, root: try Node(parsing: #"""
        {"k":"r","t":"nav","c":[{"k":"rooms","t":"screen","p":{"title":"Rooms","style":"list"},"c":[{"k":"row","t":"row","p":{"title":"A room"}}]}]}
        """#), n: 1))
        let view = NavigationStack { XbinTreeView(store: store, send: { _ in }, options: XbinRenderOptions(hostNavigation: true)) }
        let scene = try #require(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let w = UIWindow(windowScene: scene)
        w.frame = CGRect(x: 0, y: 0, width: 402, height: 874)
        w.rootViewController = UIHostingController(rootView: view)
        w.isHidden = false
        defer {
            w.isHidden = true
            w.rootViewController = nil
        }
        w.layoutIfNeeded()
        try? await Task.sleep(for: .milliseconds(300))
        let push = BridgeMessage.patch([.insert(parent: "r", index: 1, node: try Node(parsing: room))], n: 2)
        if animated { withAnimation(.snappy(duration: 0.5)) { _ = store.apply(push) } } else { store.apply(push) }
        /// What of the content stands right under the bar, once it has for half a second.
        func edge() async -> CGFloat? {
            var last = CGFloat.nan, still = 0
            for _ in 0..<160 {
                try? await Task.sleep(for: .milliseconds(50))
                guard let s = Self.transcript(w), s.contentSize.height > 1000 else { continue }
                let y = s.contentOffset.y + s.adjustedContentInset.top
                still = abs(y - last) <= 1 ? still + 1 : 0
                last = y
                if still >= 10 { return y }
            }
            return nil
        }
        let before = try #require(await edge(), "it comes to rest")
        #expect(before > 100, "at the message, not at the top")
        let s = try #require(Self.transcript(w))
        var r: UIResponder? = s
        while let now = r, !(now is UIViewController) { r = now.next }
        let screen = try #require(r as? UIViewController)
        screen.additionalSafeAreaInsets.top += 60
        let after = try #require(await edge(), "it comes to rest again")
        #expect(abs(after - before) <= 1, "the bar grew by 60: \(before) stood under its edge, now \(after)")
        return after
    }

    @Test(arguments: [(14, false), (31, false), (5, true), (12, true), (30, true)])
    func aPushedRoomOpensAtItsEnd(_ n: Int, _ people: Bool) async throws {
        let store = TreeStore()
        store.apply(.mount(version: 1, root: try Node(parsing: #"""
        {"k":"r","t":"nav","c":[{"k":"rooms","t":"screen","p":{"title":"Rooms","style":"list"},"c":[{"k":"row","t":"row","p":{"title":"A room"}}]}]}
        """#), n: 1))
        let view = NavigationStack { XbinTreeView(store: store, send: { _ in }, options: XbinRenderOptions(hostNavigation: true)) }
        let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        let w = scene.map(UIWindow.init(windowScene:)) ?? UIWindow(frame: .zero)
        w.frame = CGRect(x: 0, y: 0, width: 402, height: 874)
        w.rootViewController = UIHostingController(rootView: view)
        w.isHidden = false
        w.layoutIfNeeded()
        try? await Task.sleep(for: .milliseconds(300))
        store.apply(.patch([.insert(parent: "r", index: 1, node: try Node(parsing: Self.room(n, people: people)))], n: 2))
        // there, and staying there: half a second in a row, within ten
        var still = 0, short = CGFloat.infinity
        for _ in 0..<200 where still < 10 {
            try? await Task.sleep(for: .milliseconds(50))
            guard let s = Self.transcript(w), s.contentSize.height > 100 else { still = 0; continue }
            let inset = s.adjustedContentInset
            short = max(-inset.top, s.contentSize.height + inset.bottom - s.bounds.height) - s.contentOffset.y
            still = abs(short) <= 1 ? still + 1 : 0
        }
        #expect(still >= 10, "\(n) messages: \(short) points short of the end")
        w.isHidden = true
        w.rootViewController = nil
    }
}
#endif
