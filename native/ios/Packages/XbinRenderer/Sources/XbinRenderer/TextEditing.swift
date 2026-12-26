#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinRendererModel

// What a UIKit text control does besides typing (D419): the caret taken when
// the tile asks (`focus`), a snippet put in at it, the markdown bar's edits,
// the limit, and the caret kept in sight above the keyboard. All of it keeps
// the two rules of TextInput.swift: a render never fights typing, and nothing
// touches a composition in progress.

/// A caret the tile asked for (`focus`), by whichever view of the node gets
/// it first.
@MainActor
struct CaretAsked {
    let still: () -> Bool
    let had: () -> Void
}

extension XbinNode {
    /// Puts the caret in `handle` where `value` is a new one (``FocusToken``).
    func asksCaret(_ value: String?, in handle: TextInputHandle, _ caret: TextCaret = .end) {
        guard memory.focus.asks(value) else { return memory.focus.had(value) }
        handle.takeFocus(caret, asked: CaretAsked(still: { [weak self] in self?.memory.focus.asks(value) == true },
                                                  had: { [weak self] in self?.memory.focus.had(value) }))
    }
}

/// Lets the SwiftUI side act on a text control: commit the composition in
/// progress (the composer does before sending, so the marked text isn't left
/// behind), take the caret, put text in. What is asked before the control
/// exists waits for it.
@MainActor
final class TextInputHandle {
    private weak var worker: TextInputWorker?
    private var waiting: [@MainActor (TextInputWorker) -> Void] = []

    func attach(_ w: TextInputWorker) {
        worker = w
        let asked = waiting
        waiting = []
        for ask in asked { ask(w) }
    }

    private func ask(_ what: @escaping @MainActor (TextInputWorker) -> Void) {
        if let worker { what(worker) } else { waiting.append(what) }
    }

    /// Commits any marked text; the control reports the result as usual.
    func commitComposition() { worker?.commitComposition() }

    /// The caret in the control, the keyboard up — as soon as the control is
    /// on screen and can have it (a sheet or a pushed screen still sliding in).
    /// `asked`: only while it still is, and what to do once it is there.
    func takeFocus(_ caret: TextCaret = .end, asked: CaretAsked? = nil) { ask { $0.takeFocus(caret, asked: asked) } }

    /// The caret is before the first character, nothing selected.
    var atStart: Bool { worker?.atStart ?? false }

    /// How often the text changed from the control's side, for who builds
    /// its view (``TextInputGate/changes``).
    var changes: Int { worker?.changes ?? 0 }

    /// `words` at the caret, in place of what is selected or round it; after a
    /// composition in progress. Reported as typed text is.
    func insert(_ words: TextSnippet) { ask { $0.insert(words) } }

    /// Shows `text` now, reported to nobody (what is left of a text the
    /// tokens were taken out of).
    func show(_ text: String) { worker?.show(text) }

    /// A command of the markdown bar on the selection.
    func mark(_ c: MarkdownEdit.Command) { worker?.mark(c) }
}

extension UITextInput {
    /// The selection as UTF-16 offsets; nil while there is none.
    var xbinSelection: Range<Int>? {
        guard let r = selectedTextRange else { return nil }
        let a = offset(from: beginningOfDocument, to: r.start), b = offset(from: beginningOfDocument, to: r.end)
        return a >= 0 && b >= a ? a..<b : nil
    }

    func xbinRange(_ r: Range<Int>) -> UITextRange? {
        guard let a = position(from: beginningOfDocument, offset: r.lowerBound), let b = position(from: beginningOfDocument, offset: r.upperBound)
        else { return nil }
        return textRange(from: a, to: b)
    }

    func xbinSelect(_ r: Range<Int>) {
        guard let range = xbinRange(r), xbinSelection != r else { return }
        selectedTextRange = range
    }
}

/// The half of a text control's coordinator that both controls share: it
/// holds the gate, and does what the handle asks. `view` is a UITextField or
/// a UITextView; both speak UITextInput, whose offsets are UTF-16 units.
@MainActor
final class TextInputWorker {
    private(set) weak var view: (any UIView & UITextInput)?
    private let read: @MainActor () -> String
    private let write: @MainActor (String) -> Void
    private var gate: TextInputGate
    private var snippets: [TextSnippet] = []
    private var wanted: TextCaret?
    /// …and whose asking that was (nil: a tap, the app).
    private var asked: CaretAsked?
    private var queued = false
    /// Where the caret was last: a field that isn't being typed in has none.
    private var lastSelection: Range<Int>?

    var max: Int?
    var onInput: (@MainActor (String) -> Void)?
    /// Too long a text was put in: it was cut at the limit.
    var onCut: (@MainActor (Int) -> Void)?
    /// The text or the selection changed (the markdown bar's pressed buttons).
    var onEdit: (@MainActor (String, Range<Int>) -> Void)?

    init(_ view: any UIView & UITextInput, value: String, read: @escaping @MainActor () -> String, write: @escaping @MainActor (String) -> Void) {
        self.view = view
        gate = TextInputGate(value: value)
        self.read = read
        self.write = write
    }

    private var composing: Bool { view?.markedTextRange != nil }

    var atStart: Bool { !composing && view?.xbinSelection == 0..<0 }

    var changes: Int { gate.changes }

    // MARK: Typing

    /// The control's text, its marked range or its selection changed.
    func sync() {
        guard let view else { return }
        let marked = composing
        if !marked { limit() }
        switch gate.changed(text: read(), composing: marked) {
        case .report(let s): onInput?(s)
        case .replace(let s): write(s)
        case .none: break
        }
        if view.isFirstResponder, let s = view.xbinSelection { lastSelection = s }
        if !marked {
            let waiting = snippets
            snippets = []
            for s in waiting { put(s) }
        }
        onEdit?(read(), selection)
    }

    /// The tile's value after a render, as it was after `asOf` changes.
    /// Returns whether it was put in.
    @discardableResult
    func tile(_ value: String, asOf: Int) -> Bool {
        guard case .replace(let s) = gate.tile(value, asOf: asOf, shown: read(), composing: composing) else { return false }
        write(s)
        lastSelection = nil
        onEdit?(read(), selection)
        return true
    }

    func show(_ text: String) {
        gate.show(text)
        if read() != text { write(text) }
        onEdit?(text, selection)
    }

    func commitComposition() {
        guard composing else { return }
        view?.unmarkText()
        sync()
    }

    /// The selection, or where it was last, or the end.
    private var selection: Range<Int> {
        let n = read().utf16.count
        let s = (view?.isFirstResponder == true ? view?.xbinSelection : nil) ?? lastSelection ?? view?.xbinSelection ?? n..<n
        return min(s.lowerBound, n)..<min(s.upperBound, n)
    }

    private func limit() {
        guard let max, let view else { return }
        let now = read()
        guard let cut = TextLimit.cut(before: gate.reported, after: now, max: max), let change = TextChange(from: now, to: cut.text) else { return }
        replace(change, in: view)
        view.xbinSelect(cut.caret..<cut.caret)
        onCut?(max)
    }

    private func replace(_ c: TextChange, in view: any UIView & UITextInput) {
        let before = read()
        if let r = view.xbinRange(c.range) { view.replace(r, withText: c.replacement) }
        // (a field nobody types in may have no ranges to replace)
        if read() == before { write(c.applied(to: before)) }
    }

    // MARK: What the handle asks

    func insert(_ words: TextSnippet) {
        if composing { snippets.append(words) } else { put(words) }
    }

    private func put(_ words: TextSnippet) { apply(words.put(into: read(), selection)) }

    func mark(_ c: MarkdownEdit.Command) {
        commitComposition()
        apply(MarkdownEdit.apply(c, to: read(), selection: selection))
    }

    /// Return in a markdown text: the next item of a list, or its end; in
    /// `code`: a line that starts where this one does. False: an ordinary
    /// line break.
    func newline(at range: Range<Int>, code: Bool = false) -> Bool {
        guard !composing, let r = code ? CodeText.newline(in: read(), selection: range) : MarkdownEdit.newline(in: read(), selection: range) else { return false }
        apply(r)
        return true
    }

    private func apply(_ r: MarkdownEdit.Result) {
        guard let view else { return }
        if let change = TextChange(from: read(), to: r.text) { replace(change, in: view) }
        view.xbinSelect(r.selection)
        lastSelection = r.selection
        sync()
    }

    // MARK: The caret

    func takeFocus(_ caret: TextCaret, asked: CaretAsked?) {
        wanted = caret
        self.asked = asked
        queue()
    }

    /// The control came into a window, was laid out, was turned on: a caret
    /// still waited for may be had now.
    func ready() { if wanted != nil { queue() } }

    /// On the next turn: inside a view update, taking the keyboard would
    /// change SwiftUI's state in the middle of it.
    private func queue() {
        guard !queued else { return }
        queued = true
        Task { @MainActor [weak self] in
            self?.queued = false
            self?.attempt()
        }
    }

    private func attempt() {
        guard let caret = wanted else { return }
        guard asked?.still() != false else { // (another view of the same node has it)
            wanted = nil
            asked = nil
            return
        }
        guard let view, view.window != nil, (view as? any TextInputWanting)?.wantsEnabled != false else { return }
        if composing { // (it has the caret already, and a text half composed at it)
            got()
            return
        }
        place(caret) // (first: the caret is what is scrolled into sight)
        let sliding = view.xbinController?.transitionCoordinator
        let has = view.isFirstResponder || view.becomeFirstResponder()
        navTrace("caret \(asked == nil ? "tapped for" : "asked for"): \(has ? "there" : "refused"), sliding \(sliding != nil)")
        guard has else {
            // it can't yet: when the screen it is on has arrived
            sliding?.animate(alongsideTransition: nil) { [weak self] _ in self?.ready() }
            return
        }
        place(caret)
        got()
        // A screen that slides in takes the keyboard from what it covers, and may take it from this one.
        sliding?.animate(alongsideTransition: nil) { [weak self] _ in
            guard let self, let view = self.view, !view.isFirstResponder, view.window != nil else { return }
            if view.becomeFirstResponder() { self.place(caret) }
        }
    }

    private func got() {
        wanted = nil
        asked?.had()
        asked = nil
    }

    private func place(_ caret: TextCaret) {
        view?.xbinSelect(caret.range(in: read().utf16.count))
    }
}

extension UIView {
    /// The view controller this view is on.
    var xbinController: UIViewController? {
        var r: UIResponder? = self
        while let x = r {
            if let c = x as? UIViewController { return c }
            r = x.next
        }
        return nil
    }

    /// The scroll view this view lies in.
    var xbinScrollView: UIScrollView? {
        var v = superview
        while let x = v {
            if let s = x as? UIScrollView { return s }
            v = x.superview
        }
        return nil
    }
}

extension UITextView {
    /// Scrolls the screen this text lies in so its caret is seen above the
    /// keyboard: a text that grows doesn't scroll itself, and nobody else
    /// does it for a text view.
    func xbinRevealCaret() {
        guard isFirstResponder, !isScrollEnabled, let window, let scroll = xbinScrollView, let at = selectedTextRange?.end else { return }
        let caret = caretRect(for: at)
        guard caret.origin.y.isFinite, caret.height.isFinite, !caret.isNull else { return }
        let line = scroll.convert(caret, from: self)
        let keyboard = scroll.convert(window.keyboardLayoutGuide.layoutFrame, from: window)
        let seen = scroll.bounds
        let top = seen.minY + scroll.adjustedContentInset.top
        let bottom = min(seen.maxY - scroll.adjustedContentInset.bottom, keyboard.height > 0 ? keyboard.minY : .infinity)
        guard let y = CaretScroll.offset(caret: Double(line.minY)...Double(max(line.minY, line.maxY)), top: Double(top), bottom: Double(bottom),
                                         now: Double(seen.minY), margin: 12) else { return }
        scroll.setContentOffset(CGPoint(x: scroll.contentOffset.x, y: max(CGFloat(y), -scroll.adjustedContentInset.top)), animated: false)
    }
}

/// Hears the keyboard come up, for as long as it is kept.
final class KeyboardWatch {
    private let token: any NSObjectProtocol

    @MainActor init(_ shown: @escaping @MainActor @Sendable () -> Void) {
        token = NotificationCenter.default.addObserver(forName: UIResponder.keyboardDidShowNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { shown() }
        }
    }

    deinit { NotificationCenter.default.removeObserver(token) }
}

extension XbinRenderContext {
    /// Whether a field may take the caret by itself: not in a still picture,
    /// a card, a kept copy or a snapshot.
    var takesFocus: Bool { options.live && !options.still && !options.inlineSheets && options.compact == nil }
}
#endif
