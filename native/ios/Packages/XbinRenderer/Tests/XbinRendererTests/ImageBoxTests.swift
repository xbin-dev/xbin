// A picture comes into the box that was there (D416): a tree of images and a
// message with files, laid out while every picture is on its way and again
// once each came in a shape of its own. Its ideal height doesn't change, and
// the small copy (`low`) is drawn until the picture is there.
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
@Suite struct ImageBoxTests {
    /// Pictures the test answers when it wants to.
    @MainActor final class Pictures {
        private var asked: [String: [CheckedContinuation<Data, any Error>]] = [:]
        private(set) var order: [String] = []

        func load(_ src: String) async throws -> Data {
            order.append(src)
            return try await withCheckedThrowingContinuation { asked[src, default: []].append($0) }
        }

        /// nil: it can't be had.
        func answer(_ src: String, _ d: Data?) async {
            for _ in 0..<200 where asked[src] == nil { try? await Task.sleep(for: .milliseconds(10)) }
            for c in asked.removeValue(forKey: src) ?? [] { if let d { c.resume(returning: d) } else { c.resume(throwing: URLError(.fileDoesNotExist)) } }
        }
    }

    static func picture(_ w: Int, _ h: Int, _ c: UIColor) -> Data {
        let f = UIGraphicsImageRendererFormat()
        f.scale = 1
        return UIGraphicsImageRenderer(size: CGSize(width: w, height: h), format: f).pngData { ctx in
            c.setFill()
            ctx.fill(CGRect(x: 0, y: 0, width: w, height: h))
        }
    }

    /// The tree in a window 390 points wide.
    struct Shown {
        let window: UIWindow
        let controller: UIViewController
        let height: () -> CGFloat

        /// The colour drawn at a point.
        @MainActor func colour(_ x: CGFloat, _ y: CGFloat) -> [Int] {
            let f = UIGraphicsImageRendererFormat()
            f.scale = 1
            f.opaque = true
            let i = UIGraphicsImageRenderer(size: CGSize(width: 1, height: 1), format: f).image { ctx in
                ctx.cgContext.translateBy(x: -x, y: -y)
                if !window.drawHierarchy(in: window.bounds, afterScreenUpdates: true) { window.layer.render(in: ctx.cgContext) }
            }
            var px = [UInt8](repeating: 0, count: 4)
            let c = CGContext(data: &px, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: CGColorSpace(name: CGColorSpace.sRGB)!,
                              bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
            c?.draw(i.cgImage!, in: CGRect(x: 0, y: 0, width: 1, height: 1))
            return px.prefix(3).map(Int.init)
        }
    }

    static func show(_ tree: String, _ p: Pictures) throws -> Shown {
        let store = TreeStore()
        store.apply(.mount(version: 1, root: try Node(parsing: tree), n: 1))
        let view = XbinTreeView(store: store, send: { _ in }, services: XbinServices(imageData: { try await p.load($0) }))
            .frame(width: 390).fixedSize(horizontal: false, vertical: true)
        let c = UIHostingController(rootView: view)
        c.safeAreaRegions = []
        let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        let w = scene.map(UIWindow.init(windowScene:)) ?? UIWindow(frame: .zero)
        w.frame = CGRect(x: 0, y: 0, width: 390, height: 844)
        w.rootViewController = c
        w.isHidden = false
        c.view.layoutIfNeeded()
        return Shown(window: w, controller: c) { c.sizeThatFits(in: CGSize(width: 390, height: CGFloat.greatestFiniteMagnitude)).height }
    }

    static func settle() async { for _ in 0..<10 { try? await Task.sleep(for: .milliseconds(20)) } }

    @Test func nothingMovesWhenAPictureComes() async throws {
        let p = Pictures()
        let s = try Self.show(#"""
        {"k": "r", "t": "stack", "c": [
          {"k": "a", "t": "image", "p": {"src": "sized", "w": 1600, "h": 900}},
          {"k": "b", "t": "image", "p": {"src": "small", "w": 64, "h": 40}},
          {"k": "c", "t": "image", "p": {"src": "untold"}},
          {"k": "d", "t": "image", "p": {"src": "tall", "height": "s", "w": 100, "h": 900}},
          {"k": "m", "t": "message", "p": {"role": "user", "text": "look", "files": [
            {"name": "a.png", "mime": "image/png", "src": "fa", "w": 900, "h": 1600}, {"name": "b.png", "mime": "image/png", "src": "fb"}]}}]}
        """#, p)
        await Self.settle()
        let before = s.height()
        #expect(before > 390 * 9 / 16 + 40 + 160 + 96, "\(before): the boxes are there")
        for (src, w, h) in [("sized", 1600, 900), ("small", 64, 40), ("untold", 300, 900), ("tall", 100, 900), ("fa", 900, 1600), ("fb", 1200, 300)] {
            await p.answer(src, Self.picture(w, h, .systemTeal))
            await Self.settle()
            #expect(s.height() == before, "\(src) came")
        }
        withExtendedLifetime(s) {}
    }

    @Test func theSmallCopyUntilThePictureIsThere() async throws {
        let p = Pictures()
        let s = try Self.show(#"""
        {"k": "r", "t": "stack", "c": [
          {"k": "a", "t": "image", "p": {"src": "big", "low": "low", "w": 1600, "h": 900}},
          {"k": "b", "t": "image", "p": {"src": "gone", "low": "low2", "w": 1600, "h": 900}}]}
        """#, p)
        await Self.settle()
        let before = s.height()
        #expect(!p.order.contains("big"), "the copy is asked for first: \(p.order)")
        await p.answer("low", Self.picture(160, 90, UIColor(red: 1, green: 0, blue: 0, alpha: 1)))
        await p.answer("low2", Self.picture(160, 90, UIColor(red: 1, green: 0, blue: 0, alpha: 1)))
        await Self.settle()
        let top = (844 - before) / 2 // (the window has the tree in its middle)
        let y = top + before / 4, red = s.colour(100, y)
        #expect(red[0] > 200 && red[2] < 60, "the copy, enlarged: \(red)")
        await p.answer("big", Self.picture(1600, 900, UIColor(red: 0, green: 0, blue: 1, alpha: 1)))
        await p.answer("gone", nil)
        await Self.settle()
        let blue = s.colour(100, y), stays = s.colour(100, top + before * 3 / 4)
        #expect(blue[2] > 200 && blue[0] < 60, "the picture in its place: \(blue)")
        #expect(stays[0] > 200 && stays[2] < 60, "the copy of one that can't be had stays: \(stays)")
        #expect(s.height() == before)
    }
}
#endif
