import SwiftUI
import UIKit
import UIKit.UIGestureRecognizerSubclass
import XbinCore

/// A tile's undos (D421) with the system's undo manager of its window: a
/// shake, three fingers to the left and ⌘Z offer "Undo <label>", the newest
/// first. A field being edited keeps its own undo first (it has a manager of
/// its own). At most twenty; they go with the tile's screen.
@MainActor
final class TileUndos {
    /// One undo: a target of its own, so it alone can be taken back.
    private final class Entry: NSObject {
        let id: String
        let run: @MainActor () -> Void

        init(_ id: String, _ run: @escaping @MainActor () -> Void) {
            self.id = id
            self.run = run
        }
    }

    private var entries: [Entry] = []
    private weak var manager: UndoManager?
    private weak var window: UIWindow?

    func keep(_ id: String, _ label: String, in window: UIWindow, run: @escaping @MainActor () -> Void) {
        drop(id)
        guard let manager = window.undoManager else { return }
        if self.manager !== manager { dropAll() }
        self.manager = manager
        self.window = window
        while entries.count >= NativeTileCall.undoMax, let oldest = entries.first { drop(oldest.id) }
        let e = Entry(id, run)
        entries.append(e)
        // a group of its own, not the run loop's: two offered in one moment are two undos
        let byEvent = manager.groupsByEvent
        manager.groupsByEvent = false
        manager.beginUndoGrouping()
        manager.registerUndo(withTarget: e) { $0.run() }
        manager.setActionName(label)
        manager.endUndoGrouping()
        manager.groupsByEvent = byEvent
        TileAnchor.of(window)?.offers(self, true)
    }

    /// Takes one back; whether it was there.
    @discardableResult
    func drop(_ id: String) -> Bool {
        guard let i = entries.firstIndex(where: { $0.id == id }) else { return false }
        manager?.removeAllActions(withTarget: entries.remove(at: i))
        if entries.isEmpty { TileAnchor.of(window)?.offers(self, false) }
        return true
    }

    func dropAll() {
        for e in entries { manager?.removeAllActions(withTarget: e) }
        entries = []
        TileAnchor.of(window)?.offers(self, false)
    }

    // (the manager holds its targets unretained: none may outlive this)
    isolated deinit { dropAll() }
}

/// What a window knows for its tiles' calls (one, in RootView): where the
/// last touch was — a choice's popover points there —, where the keyboard
/// ends, and somebody to answer a shake: the system asks the first responder
/// for the undo, and with no field in focus there is none.
struct TileAnchor: UIViewRepresentable {
    func makeUIView(context: Context) -> Anchor { Anchor() }
    func updateUIView(_ uiView: Anchor, context: Context) {}

    private static let all = NSHashTable<Anchor>.weakObjects()

    static func of(_ window: UIWindow?) -> Anchor? {
        guard let window else { return nil }
        return all.allObjects.first { $0.window === window }
    }

    final class Anchor: UIView {
        private var touch: (at: CGPoint, when: Date)?
        private let watcher = TouchWatcher(target: nil, action: nil)
        /// The keyboard's frame on the screen; nil: none.
        private(set) var keyboard: CGRect?

        /// The tiles with an undo to offer in this window.
        private var offering: Set<ObjectIdentifier> = []

        func offers(_ undos: TileUndos, _ on: Bool) {
            if on { offering.insert(ObjectIdentifier(undos)) } else { offering.remove(ObjectIdentifier(undos)) }
            if !offering.isEmpty { answer() } else if isFirstResponder { resignFirstResponder() }
        }

        init() {
            super.init(frame: .zero)
            isUserInteractionEnabled = false
            isAccessibilityElement = false
            accessibilityElementsHidden = true
            watcher.cancelsTouchesInView = false
            watcher.delaysTouchesBegan = false
            watcher.delaysTouchesEnded = false
            watcher.touched = { [weak self] p in self?.touch = (p, Date()) }
            TileAnchor.all.add(self)
            let center = NotificationCenter.default
            center.addObserver(self, selector: #selector(keyboardMoved(_:)), name: UIResponder.keyboardWillChangeFrameNotification, object: nil)
            for n in [UIResponder.keyboardDidHideNotification, UITextField.textDidEndEditingNotification, UITextView.textDidEndEditingNotification] {
                center.addObserver(self, selector: #selector(editingEnded(_:)), name: n, object: nil)
            }
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            watcher.view?.removeGestureRecognizer(watcher)
            window?.addGestureRecognizer(watcher)
        }

        /// The last touch in `view`, when it is what brought this about.
        func lastTouch(in view: UIView) -> CGPoint? {
            guard let touch, Date().timeIntervalSince(touch.when) < 10 else { return nil }
            let p = view.convert(touch.at, from: nil)
            return view.bounds.contains(p) ? p : nil
        }

        @objc private func keyboardMoved(_ note: Notification) {
            let f = (note.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? NSValue)?.cgRectValue
            let screen = (note.object as? UIScreen ?? window?.windowScene?.screen)?.bounds
            keyboard = f.flatMap { $0.height > 0 && $0.minY < (screen?.maxY ?? .infinity) ? $0 : nil }
        }

        // MARK: Answering a shake

        override var canBecomeFirstResponder: Bool { !offering.isEmpty }

        /// It writes nothing: without a keyboard of its own — an empty one — an iPad brought up the system's as soon as a
        /// menu opened (⋯ after a save that offers Undo, 2026-12-26).
        override var inputView: UIView? { noKeys }
        private let noKeys = UIView()

        @objc private func editingEnded(_ note: Notification) {
            // (after whoever takes the focus next has it)
            DispatchQueue.main.async { [weak self] in self?.answer() }
        }

        /// A shake offers the newest undo, as the system does — whose own alert,
        /// once up, looks for the first responder again to undo with, and finds
        /// none where no field was being edited: its Undo did nothing.
        override func motionEnded(_ motion: UIEvent.EventSubtype, with event: UIEvent?) {
            guard motion == .motionShake, UIAccessibility.isShakeToUndoEnabled, !offering.isEmpty,
                  let manager = window?.undoManager, manager.canUndo, var top = window?.rootViewController else {
                super.motionEnded(motion, with: event)
                return
            }
            while let next = top.presentedViewController {
                if next is UIAlertController { return }
                top = next
            }
            let ask = UIAlertController(title: manager.undoMenuItemTitle, message: nil, preferredStyle: .alert)
            ask.addAction(UIAlertAction(title: "Cancel", style: .cancel))
            ask.addAction(UIAlertAction(title: "Undo", style: .default) { [weak self] _ in
                manager.undo()
                self?.answer()
            })
            top.present(ask, animated: true)
        }

        /// The first responder, where nobody is.
        private func answer() {
            guard !offering.isEmpty, window != nil, !isFirstResponder else { return }
            let first = UIResponder.xbinFirst()
            if first == nil || first is UIWindow || first is UIApplication || first is UIScene { becomeFirstResponder() }
        }
    }

    /// Notes where a touch begins and stays out of its way.
    final class TouchWatcher: UIGestureRecognizer {
        var touched: ((CGPoint) -> Void)?

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
            if let t = touches.first { touched?(t.location(in: nil)) }
            state = .failed
        }
    }
}

extension UIResponder {
    private static weak var found: UIResponder?

    /// Who has the focus now.
    static func xbinFirst() -> UIResponder? {
        found = nil
        UIApplication.shared.sendAction(#selector(UIResponder.xbinNoteFirst), to: nil, from: nil, for: nil)
        return found
    }

    @objc private func xbinNoteFirst() { UIResponder.found = self }
}
