import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

/// `xbin.native.toast` (D421): a small bar above what the screen keeps at its
/// foot — a tab bar, a bottom bar, a composer, the keyboard. One at a time: a
/// new one takes its place. It goes by itself (``NativeToast/stays(voiceOver:)``:
/// longer with VoiceOver, never while VoiceOver or a finger is on it), at a
/// swipe, and at once when the tile isn't what the person looks at any more:
/// it lies under every sheet of the app's, never over one.
@MainActor
final class TileToast {
    static let shared = TileToast()

    private struct Shown {
        let toast: NativeToast
        weak var owner: TileCalls?
        let rt: () -> NativeTileRuntime?
        let bar: Bar
        let done: (String) -> Void
        var left: Double
    }

    private var shown: Shown?
    private var clock: Task<Void, Never>?
    private static let step = 0.2

    func show(_ t: NativeToast, of owner: TileCalls, over top: UIViewController, done: @escaping (String) -> Void, press: @escaping () -> Void) {
        end("replaced")
        let bar = Bar(TileToastBar(toast: t, press: press, dismiss: { [weak self] in self?.end("gone") }))
        bar.swiped = { [weak self] in self?.end("gone") }
        shown = Shown(toast: t, owner: owner, rt: { [weak owner] in owner?.runtime }, bar: bar, done: done,
                      left: t.stays(voiceOver: UIAccessibility.isVoiceOverRunning))
        place(over: top, arriving: true)
        AccessibilityNotification.Announcement(t.announcement).post()
        clock = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(Self.step))
                guard !Task.isCancelled else { return }
                self?.tick()
            }
        }
    }

    /// Takes the toast down — `owner`'s alone when one is named, and only the
    /// one whose undo is `undo` when that is.
    func end(_ how: String, of owner: TileCalls? = nil, undo: String? = nil) {
        guard let s = shown, owner == nil || s.owner === owner, undo == nil || s.toast.undo == undo else { return }
        shown = nil
        clock?.cancel()
        clock = nil
        UIView.animate(withDuration: how == "replaced" ? 0.1 : 0.2) { s.bar.alpha = 0 } completion: { _ in s.bar.removeFromSuperview() }
        s.done(how)
    }

    private func tick() {
        guard let s = shown else { return }
        guard let rt = s.rt(), TileFront.isOpen(rt) else { end("gone"); return }
        if case .ready(let top) = TileFront.top(rt) { place(over: top, arriving: false) }
        if s.bar.held || s.bar.isRead { return }
        shown?.left -= Self.step
        if (shown?.left ?? 1) <= 0 { end("gone") }
    }

    /// The bar beside `top`'s view, just over it: a sheet that comes later covers it.
    private func place(over top: UIViewController, arriving: Bool) {
        guard let bar = shown?.bar, let view = top.view, let host = view.superview ?? view.window else { return }
        if bar.superview !== host { host.insertSubview(bar, aboveSubview: view) }
        bar.overrideUserInterfaceStyle = top.traitCollection.userInterfaceStyle
        var area = view.convert(view.bounds, to: nil)
        // (a tile's sheet has the screen to itself; its own screen may share it with the agent's column)
        if top.presentingViewController == nil, let pane = shown?.owner?.pane, pane.width > 200 {
            area = CGRect(x: max(area.minX, pane.minX), y: area.minY, width: min(area.width, pane.width), height: area.height)
        }
        let box = host.convert(area, from: nil)
        let width = min(480, box.width - 24)
        let size = bar.size(width: width)
        let foot = TileFoot.height(of: view, in: area, but: bar)
        let to = CGRect(x: box.midX - width / 2, y: box.maxY - foot - 8 - size.height, width: width, height: size.height)
        if arriving {
            bar.frame = to
            bar.alpha = 0
            if !UIAccessibility.isReduceMotionEnabled { bar.transform = CGAffineTransform(translationX: 0, y: 24) }
            UIView.animate(withDuration: 0.25, delay: 0, options: [.curveEaseOut, .allowUserInteraction]) {
                bar.alpha = 1
                bar.transform = .identity
            }
        } else if !bar.held, bar.transform.isIdentity, abs(bar.frame.minY - to.minY) > 0.5 || abs(bar.frame.width - to.width) > 0.5 || abs(bar.frame.height - to.height) > 0.5 {
            UIView.animate(withDuration: 0.2, delay: 0, options: [.beginFromCurrentState, .allowUserInteraction]) { bar.frame = to }
        }
    }

    /// The bar's own view: sized by its words, dragged away.
    final class Bar: UIView {
        private let content: UIView
        var swiped: (() -> Void)?
        /// A finger holds it.
        private(set) var held = false

        init(_ bar: TileToastBar) {
            content = UIHostingConfiguration { bar }.margins(.all, 0).makeContentView()
            super.init(frame: .zero)
            content.backgroundColor = .clear
            addSubview(content)
            addGestureRecognizer(UIPanGestureRecognizer(target: self, action: #selector(dragged(_:))))
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

        override func layoutSubviews() {
            super.layoutSubviews()
            content.frame = bounds
        }

        func size(width: CGFloat) -> CGSize {
            content.systemLayoutSizeFitting(CGSize(width: width, height: 0), withHorizontalFittingPriority: .required, verticalFittingPriority: .fittingSizeLevel)
        }

        /// VoiceOver is on it.
        var isRead: Bool {
            guard UIAccessibility.isVoiceOverRunning, let e = UIAccessibility.focusedElement(using: .notificationVoiceOver) as? NSObject else { return false }
            return UIAccessibility.convertToScreenCoordinates(bounds, in: self).insetBy(dx: -4, dy: -4).contains(e.accessibilityFrame)
        }

        /// Down or to a side: away. Up: it only gives a little.
        @objc private func dragged(_ g: UIPanGestureRecognizer) {
            let t = g.translation(in: self), v = g.velocity(in: self)
            switch g.state {
            case .began, .changed:
                held = true
                transform = CGAffineTransform(translationX: t.x, y: t.y > 0 ? t.y : t.y / 6)
            default:
                held = false
                let away = abs(t.x) > 80 || t.y > 28 || abs(v.x) > 600 || v.y > 500
                if away, g.state == .ended {
                    UIView.animate(withDuration: 0.15) { self.transform = CGAffineTransform(translationX: t.x * 3, y: max(0, t.y * 3)) }
                    swiped?()
                } else {
                    UIView.animate(withDuration: 0.2) { self.transform = .identity }
                }
            }
        }
    }
}

/// How much of a screen's foot is taken (`box`: its part of the window): by a tab bar, a bottom bar, what is
/// docked there (its scroll view's own inset says), the keyboard, the edge.
@MainActor
enum TileFoot {
    static func height(of root: UIView, in box: CGRect, but bar: UIView) -> CGFloat {
        var foot = root.safeAreaInsets.bottom
        if let k = TileAnchor.of(root.window)?.keyboard, let window = root.window {
            let f = window.windowScene.map { window.convert(k, from: $0.screen.coordinateSpace) } ?? k
            if f.minY < box.maxY, f.width > box.width / 2 { foot = max(foot, box.maxY - f.minY) }
        }
        func visit(_ v: UIView) {
            guard !v.isHidden, v.alpha > 0.01, v !== bar else { return }
            let f = v.convert(v.bounds, to: nil)
            guard f.height > 0, f.intersects(box) else { return }
            if v is UITabBar || v is UIToolbar {
                if f.minY > box.midY { foot = max(foot, box.maxY - f.minY) }
                return
            }
            if let s = v as? UIScrollView, !(s is UITextView), f.maxY >= box.maxY - 1, f.width > box.width * 0.3, f.height > box.height * 0.3 {
                foot = max(foot, min(s.adjustedContentInset.bottom, box.height * 0.6))
                return
            }
            v.subviews.forEach(visit)
        }
        visit(root)
        return foot
    }
}

/// The bar: its icon, its words as the tile wrote them, its button.
struct TileToastBar: View {
    let toast: NativeToast
    let press: () -> Void
    let dismiss: () -> Void
    @Environment(\.dynamicTypeSize) private var type

    var body: some View {
        // (at the accessibility sizes the button goes under the words: beside them it left them a letter a line)
        let layout = type.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4)) : AnyLayout(HStackLayout(alignment: .center, spacing: 10))
        layout {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                if let symbol = XbinIcons.symbol(toast.glyph) {
                    Image(systemName: symbol).foregroundStyle(tone).accessibilityHidden(true)
                }
                Text(verbatim: toast.text).foregroundStyle(XbinColor.text).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("tile-toast")
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let action = toast.action {
                Button(action: press) {
                    Text(verbatim: action).fontWeight(.semibold).foregroundStyle(XbinColor.accentText)
                        .padding(.horizontal, 10).frame(minHeight: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("tile-toast-action")
            }
        }
        .font(.subheadline)
        .padding(.leading, 12).padding(.trailing, toast.action == nil ? 12 : 4)
        .padding(.vertical, toast.action == nil ? 10 : 2)
        .frame(minHeight: 44)
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
        .shadow(color: .black.opacity(0.18), radius: 12, y: 6)
        .accessibilityElement(children: .contain)
        .accessibilityAction(.escape) { dismiss() }
        .accessibilityAction(named: Text("Dismiss")) { dismiss() }
    }

    private var tone: Color {
        toast.tone.flatMap(XbinTone.init(rawValue:)).map(XbinColor.tone) ?? XbinColor.muted
    }
}
