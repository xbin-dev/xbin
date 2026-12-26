#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinRendererModel

// IME-aware text controls for `field` and the composer (native/spec/tree.md
// §6, plans/native.md §24). SwiftUI's TextField reports every change of its
// text, marked (composing) text included, and a value set while the user
// composes ends the composition: a Japanese reading reached the tile before
// its kanji were chosen, and a tile that rewrote it broke the input. These
// wrap UITextField/UITextView, which expose the marked range, and follow
// ``TextInputGate``: nothing is reported while text is marked, the commit
// is reported once, and a value the tile sets meanwhile waits for the end
// of the composition.

/// How an IME-aware text control looks and behaves.
struct TextInputStyle {
    var placeholder = ""
    var accessibilityLabel = ""
    var keyboard: UIKeyboardType = .default
    var contentType: UITextContentType?
    var autocapitalization: UITextAutocapitalizationType = .sentences
    var autocorrection: UITextAutocorrectionType = .default
    var returnKey: UIReturnKeyType = .default
    var secure = false
    var textStyle: UIFont.TextStyle = .body
    /// The value at the field's end (a field `inline` with its label).
    var trailing = false
    /// A button in the field empties it (rev 3).
    var clear = false
    /// Quotes and dashes stay as typed (markdown, codes).
    var literal = false
    /// Code (rev 4): fixed-width type, and nothing the keyboard knows better.
    var code = false
    /// Characters at most, as a person counts them (rev 3).
    var max: Int?
    /// Lines the placeholder may take (0: as many as it needs); past them it ends in "…".
    var placeholderLines = 0
    /// The placeholder as dark as quiet words are, not the system's grey, which glass swallows.
    var placeholderReads = false
}

/// The font, colours and traits both controls share.
@MainActor
private enum TextInputLook {
    static func font(_ s: TextInputStyle, _ size: DynamicTypeSize) -> UIFont {
        let traits = UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(size))
        let f = UIFont.preferredFont(forTextStyle: s.textStyle, compatibleWith: traits)
        guard s.code else { return f }
        if let made = code[f.pointSize] { return made }
        let made = XbinFont.monoUIFont(size: f.pointSize)
        code[f.pointSize] = made
        return made
    }

    /// The fixed-width font by its size: one that is made anew each time isn't
    /// the one the control has, and setting a font mid-composition disturbs it.
    private static var code: [CGFloat: UIFont] = [:]

    /// Applies what changed: setting a trait a first responder already has
    /// can reload the keyboard, and restyling the text mid-composition can
    /// disturb the marked text.
    static func apply(_ s: TextInputStyle, enabled: Bool, size: DynamicTypeSize, to v: UITextField) {
        let f = font(s, size)
        if v.font != f { v.font = f }
        let placeholder: String? = s.placeholder.isEmpty ? nil : s.placeholder
        if v.placeholder != placeholder { v.placeholder = placeholder }
        if v.accessibilityLabel != s.accessibilityLabel { v.accessibilityLabel = s.accessibilityLabel }
        if v.keyboardType != s.keyboard { v.keyboardType = s.keyboard }
        if v.textContentType != s.contentType { v.textContentType = s.contentType }
        if v.autocapitalizationType != s.autocapitalization { v.autocapitalizationType = s.autocapitalization }
        if v.autocorrectionType != s.autocorrection { v.autocorrectionType = s.autocorrection }
        if v.returnKeyType != s.returnKey { v.returnKeyType = s.returnKey }
        if v.isSecureTextEntry != s.secure { v.isSecureTextEntry = s.secure }
        let side: NSTextAlignment = !s.trailing ? .natural : v.effectiveUserInterfaceLayoutDirection == .rightToLeft ? .left : .right
        if v.textAlignment != side { v.textAlignment = side }
        let clear: UITextField.ViewMode = s.clear ? .always : .never
        if v.clearButtonMode != clear { v.clearButtonMode = clear }
        literal(s.literal, v.smartQuotesType, v.smartDashesType) { (v.smartQuotesType, v.smartDashesType) = ($0, $1) }
        if s.code, v.spellCheckingType != .no { (v.spellCheckingType, v.smartInsertDeleteType, v.inlinePredictionType) = (.no, .no, .no) }
        (v as? TextInputWanting)?.wantsEnabled = enabled
        if v.isEnabled != enabled { disable(v, enabled) { v.isEnabled = $0 } isOn: { v.isEnabled } }
        colors(enabled: enabled, text: v.textColor, tint: v.tintColor) { v.textColor = $0 } setTint: { v.tintColor = $0 }
    }

    /// The control turns on or off. Turned off while it has the keyboard
    /// (a session that ended under the composer, D326), UIKit resigns it
    /// on the spot — and SwiftUI, which follows the first responder for its
    /// focus, records that as a state change in the middle of the view
    /// update that called `updateUIView` ("Modifying state during view
    /// update, this will cause undefined behavior"). So the keyboard is
    /// let go of first, on the next turn of the run loop, and the control
    /// turned off then — unless it was turned on again meanwhile.
    static func disable(_ v: UIView, _ enabled: Bool, set: @escaping @MainActor @Sendable (Bool) -> Void,
                        isOn: @escaping @MainActor @Sendable () -> Bool) {
        guard !enabled, v.isFirstResponder, v is TextInputWanting else { set(enabled); return }
        Task { @MainActor [weak v] in
            guard let v, (v as? TextInputWanting)?.wantsEnabled == false, isOn() else { return }
            v.resignFirstResponder()
            set(false)
        }
    }

    private static func literal(_ on: Bool, _ quotes: UITextSmartQuotesType, _ dashes: UITextSmartDashesType,
                                _ set: (UITextSmartQuotesType, UITextSmartDashesType) -> Void) {
        if on, quotes != .no || dashes != .no { set(.no, .no) }
    }

    /// Sets the text colour (`label`, `secondaryLabel` when disabled) and
    /// the caret tint when they differ.
    private static func colors(enabled: Bool, text: UIColor?, tint: UIColor?,
                               setText: (UIColor) -> Void, setTint: (UIColor) -> Void) {
        let color: UIColor = enabled ? .label : .secondaryLabel
        if text != color { setText(color) }
        if tint != XbinColor.uiTint { setTint(XbinColor.uiTint) }
    }

    static func apply(_ s: TextInputStyle, enabled: Bool, size: DynamicTypeSize, to v: XbinTextView) {
        let f = font(s, size)
        if v.font != f { v.font = f }
        if v.placeholder != s.placeholder { v.placeholder = s.placeholder }
        if v.placeholderLines != s.placeholderLines { v.placeholderLines = s.placeholderLines }
        v.placeholderReads = s.placeholderReads
        if v.accessibilityLabel != s.accessibilityLabel { v.accessibilityLabel = s.accessibilityLabel }
        if v.keyboardType != s.keyboard { v.keyboardType = s.keyboard }
        if v.textContentType != s.contentType { v.textContentType = s.contentType }
        if v.autocapitalizationType != s.autocapitalization { v.autocapitalizationType = s.autocapitalization }
        if v.autocorrectionType != s.autocorrection { v.autocorrectionType = s.autocorrection }
        literal(s.literal, v.smartQuotesType, v.smartDashesType) { (v.smartQuotesType, v.smartDashesType) = ($0, $1) }
        if s.code, v.spellCheckingType != .no {
            (v.spellCheckingType, v.smartInsertDeleteType, v.inlinePredictionType) = (.no, .no, .no)
            v.writingToolsBehavior = .none
        }
        v.wantsEnabled = enabled
        if v.isEditable != enabled { disable(v, enabled) { v.isEditable = $0 } isOn: { v.isEditable } }
        colors(enabled: enabled, text: v.textColor, tint: v.tintColor) { v.textColor = $0 } setTint: { v.tintColor = $0 }
        v.refreshPlaceholder()
    }
}

/// A text control that remembers whether SwiftUI last asked for it on or
/// off (``TextInputLook/disable(_:_:set:isOn:)`` turns one off a moment later).
@MainActor
protocol TextInputWanting: AnyObject {
    var wantsEnabled: Bool { get set }
}

/// The one-line control's UITextField, with what it was last asked to be.
final class XbinField: UITextField, TextInputWanting {
    var wantsEnabled = true
    weak var worker: TextInputWorker?
    /// A backspace, before it does anything; true: it was taken (a token).
    var onBackspace: (@MainActor () -> Bool)?
    /// A paste of this text; true: it was taken apart (tokens).
    var onPaste: (@MainActor (String) -> Bool)?

    override func didMoveToWindow() {
        super.didMoveToWindow()
        worker?.ready()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        worker?.ready()
    }

    override func deleteBackward() {
        if markedTextRange == nil, onBackspace?() == true { return }
        super.deleteBackward()
    }

    override func paste(_ sender: Any?) {
        if let onPaste, let s = UIPasteboard.general.string, onPaste(s) { return }
        super.paste(sender)
    }
}

// MARK: - One line

/// A one-line text control (`field` text, secure, number, email, url,
/// search) over UITextField. `text` is the controlled value; `onInput` gets
/// each committed change, `onFocus` editing starting and ending, `onReturn`
/// the return key (then editing ends).
struct XbinTextField: UIViewRepresentable {
    let text: String
    /// `handle.changes` as `text` was read: a key may come before this view is on screen.
    let asOf: Int
    var style = TextInputStyle()
    var handle: TextInputHandle?
    /// The bar over the keyboard with the tile's own items (else Hide keyboard alone).
    var bar: InputBarModel?
    /// Return doesn't put the keyboard away (a tokenfield).
    var stays = false
    var onInput: @MainActor (String) -> Void
    var onFocus: @MainActor (Bool) -> Void = { _ in }
    var onReturn: (@MainActor () -> Void)?
    var onCut: (@MainActor (Int) -> Void)?
    var onBackspace: (@MainActor () -> Bool)?
    var onPaste: (@MainActor (String) -> Bool)?

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> UITextField {
        let v = XbinField()
        v.text = text
        v.borderStyle = .none
        v.backgroundColor = .clear
        let c = context.coordinator
        let w = TextInputWorker(v, value: text, read: { [weak v] in v?.text ?? "" }, write: { [weak v] in v?.text = $0 })
        c.worker = w
        v.worker = w
        c.parent = self
        XbinInputBar.set(bar, on: v)
        v.delegate = c
        v.addAction(UIAction { [weak c] _ in c?.worker?.sync() }, for: .editingChanged)
        v.setContentHuggingPriority(.defaultLow, for: .horizontal)
        v.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        return v
    }

    func updateUIView(_ v: UITextField, context: Context) {
        let c = context.coordinator
        c.parent = self
        if let f = v as? XbinField { (f.onBackspace, f.onPaste) = (onBackspace, onPaste) }
        if let w = c.worker {
            (w.max, w.onInput, w.onCut) = (style.max, onInput, onCut)
            handle?.attach(w)
        }
        XbinInputBar.set(bar, on: v)
        TextInputLook.apply(style, enabled: context.environment.isEnabled, size: context.environment.dynamicTypeSize, to: v)
        c.worker?.tile(text, asOf: asOf)
        c.worker?.ready()
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: UITextField, context: Context) -> CGSize? {
        let natural = uiView.intrinsicContentSize
        let width = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? max(natural.width, 120)
        return CGSize(width: width, height: natural.height)
    }

    @MainActor
    final class Coordinator: NSObject, UITextFieldDelegate {
        var parent: XbinTextField?
        var worker: TextInputWorker?

        // A composition that commits without changing the text (the
        // reading kept as is) changes only the marked range: the selection.
        func textFieldDidChangeSelection(_ v: UITextField) { worker?.sync() }

        func textFieldDidBeginEditing(_ v: UITextField) { parent?.onFocus(true) }

        func textFieldDidEndEditing(_ v: UITextField) {
            worker?.sync()
            parent?.onFocus(false)
        }

        func textFieldShouldReturn(_ v: UITextField) -> Bool {
            worker?.sync()
            guard let parent, let onReturn = parent.onReturn else { return true }
            onReturn()
            if !parent.stays { v.resignFirstResponder() }
            return false
        }
    }
}

// MARK: - Several lines

/// A growing text control (`field kind=multiline`, the composer) over
/// UITextView: `lines` rows tall at least, then growing with the text up
/// to its upper bound, then scrolling — or, with `grows`, growing on, its
/// caret kept in sight above the keyboard. Same reporting as
/// ``XbinTextField``; `onComposing` hears marked text come and go (the
/// composer enables send for it), and `handle` lets the caller commit a
/// composition, take the caret, put text in.
struct XbinTextArea: UIViewRepresentable {
    let text: String
    /// As ``XbinTextField/asOf``.
    let asOf: Int
    var style = TextInputStyle()
    var lines: ClosedRange<Int> = 1...6
    /// As tall as its text (`maxLines` 0).
    var grows = false
    var handle: TextInputHandle?
    /// The bar over the keyboard: the markdown marks, the tile's own items.
    var bar: InputBarModel?
    /// Hide keyboard stands beside the text (a composer's box): no bar over the keyboard for it.
    var ownHide = false
    var onInput: @MainActor (String) -> Void
    var onFocus: @MainActor (Bool) -> Void = { _ in }
    var onComposing: (@MainActor (Bool) -> Void)?
    /// Takes files pasted or dropped into it (D419, AttachButton.swift); nil: words alone.
    var onPasteFiles: (@MainActor ([NSItemProvider]) -> Void)?
    var onCut: (@MainActor (Int) -> Void)?

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> XbinTextView {
        let v = XbinTextView(frame: .zero, textContainer: nil)
        v.text = text
        v.backgroundColor = .clear
        v.textContainerInset = .zero
        v.textContainer.lineFragmentPadding = 0
        v.isScrollEnabled = false
        let c = context.coordinator
        let w = TextInputWorker(v, value: text, read: { [weak v] in v?.text ?? "" }, write: { [weak v] in v?.text = $0 })
        c.worker = w
        c.parent = self
        c.view = v
        v.worker = w
        if !ownHide { XbinInputBar.set(bar, on: v) }
        if bar?.markdown == true { v.drawMarkdown() }
        v.delegate = c
        v.setContentHuggingPriority(.defaultLow, for: .horizontal)
        v.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        return v
    }

    func updateUIView(_ v: XbinTextView, context: Context) {
        let c = context.coordinator
        c.parent = self
        c.view = v
        c.pasted.follow(v, onPasteFiles)
        v.grows = grows
        if let w = c.worker {
            (w.max, w.onInput, w.onCut) = (style.max, onInput, onCut)
            if let bar, bar.markdown { w.onEdit = { [weak bar] text, at in bar?.edited(text, at) } } else { w.onEdit = nil }
            handle?.attach(w)
        }
        if !ownHide { XbinInputBar.set(bar, on: v) }
        TextInputLook.apply(style, enabled: context.environment.isEnabled, size: context.environment.dynamicTypeSize, to: v)
        if c.worker?.tile(text, asOf: asOf) == true { c.changed(v, marked: false) }
        c.worker?.ready()
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: XbinTextView, context: Context) -> CGSize? {
        let line = (uiView.font ?? UIFont.preferredFont(forTextStyle: .body)).lineHeight
        let low = line * CGFloat(max(1, lines.lowerBound))
        let high = grows ? .greatestFiniteMagnitude : line * CGFloat(max(lines.lowerBound, lines.upperBound))
        // A stack's minimum-size probe (width 0) gets its minimum: answering
        // it at 240 made the view look rigid, and the composer shrank to it.
        if let w = proposal.width, w <= 0 { return CGSize(width: 0, height: ceil(low)) }
        let width = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? 240
        let content = max(uiView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height,
                          uiView.placeholderHeight(fitting: width))
        let overflow = content > high + 0.5
        if uiView.isScrollEnabled != overflow { uiView.isScrollEnabled = overflow }
        return CGSize(width: width, height: ceil(min(max(content, low), high)))
    }

    @MainActor
    final class Coordinator: NSObject, UITextViewDelegate {
        var parent: XbinTextArea?
        weak var view: XbinTextView?
        let pasted = PasteFiles()
        var worker: TextInputWorker?
        private var composing = false

        func textViewDidChange(_ v: UITextView) { sync(v) }

        func textViewDidChangeSelection(_ v: UITextView) { sync(v) }

        func textViewDidBeginEditing(_ v: UITextView) {
            parent?.onFocus(true)
            view?.reveal()
        }

        func textViewDidEndEditing(_ v: UITextView) {
            sync(v)
            parent?.onFocus(false)
        }

        /// Return in a list of a markdown text: the next item, or its end; in
        /// code: the next line, as far in as this one.
        func textView(_ v: UITextView, shouldChangeTextIn range: NSRange, replacementText text: String) -> Bool {
            let markdown = parent?.bar?.markdown == true
            guard text == "\n", markdown || parent?.style.code == true, let worker else { return true }
            return !worker.newline(at: range.location..<(range.location + range.length), code: !markdown)
        }

        private func sync(_ v: UITextView) {
            worker?.sync()
            changed(v, marked: v.markedTextRange != nil)
        }

        /// The text or the marked range changed: the placeholder, the
        /// height SwiftUI gives the view, and the composer's send button.
        func changed(_ v: UITextView, marked: Bool) {
            (v as? XbinTextView)?.refreshPlaceholder()
            v.invalidateIntrinsicContentSize()
            view?.reveal()
            if marked != composing {
                composing = marked
                parent?.onComposing?(marked)
            }
        }
    }
}

/// Puts the caret at the end of a text view tapped under its text; a tap on
/// the text is the system's.
@MainActor
private final class TapAnywhere: NSObject, UIGestureRecognizerDelegate {
    private weak var view: UITextView?

    func follow(_ v: UITextView) {
        view = v
        let tap = UITapGestureRecognizer(target: self, action: #selector(tapped(_:)))
        tap.cancelsTouchesInView = false
        tap.delegate = self
        v.addGestureRecognizer(tap)
    }

    @objc private func tapped(_ g: UITapGestureRecognizer) {
        guard let view, view.isEditable, view.markedTextRange == nil else { return }
        let end = view.endOfDocument
        guard g.location(in: view).y > view.caretRect(for: end).maxY, view.isFirstResponder || view.becomeFirstResponder() else { return }
        view.selectedTextRange = view.textRange(from: end, to: end)
    }

    func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
}

/// A UITextView with a placeholder (UITextView has none), hidden as soon
/// as there is any text, marked text included.
final class XbinTextView: UITextView, TextInputWanting {
    private let placeholderLabel = UILabel()
    /// What SwiftUI last asked: editable or not (applied a moment later when it means letting go of the keyboard).
    var wantsEnabled = true
    weak var worker: TextInputWorker?
    /// As tall as its text: the screen scrolls, not the view.
    var grows = false { didSet { if grows, !oldValue { watchKeyboard() } } }
    /// Takes the files of a paste; nil: words alone.
    weak var files: PasteFiles?
    private var revealing = false
    private var keyboard: KeyboardWatch?
    private var laid = CGSize.zero

    override func didMoveToWindow() {
        super.didMoveToWindow()
        worker?.ready()
    }

    /// The keyboard has come: the caret above it.
    private func watchKeyboard() { keyboard = KeyboardWatch { [weak self] in self?.reveal() } }

    /// Paste, for a file too where someone takes it (the menu and ⌘V ask this).
    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        if action == #selector(paste(_:)), isEditable, files?.offered == true { return true }
        return super.canPerformAction(action, withSender: sender)
    }

    override func paste(_ sender: Any?) {
        if files?.paste(into: self) != true { super.paste(sender) }
    }

    private var look: MarkdownLook?

    /// The marks quieter, the words as they will read (``MarkdownLook``).
    func drawMarkdown() {
        guard let content = textLayoutManager?.textContentManager as? NSTextContentStorage else { return }
        let l = MarkdownLook(quiet: XbinColor.uiShade(XbinPalette.muted))
        look = l
        content.delegate = l
    }

    /// The caret into sight, once the text has been laid out at its new height.
    func reveal() {
        guard grows, isFirstResponder, !revealing else { return }
        revealing = true
        Task { @MainActor [weak self] in
            guard let self else { return }
            self.revealing = false
            self.xbinRevealCaret()
        }
    }

    var placeholder = "" {
        didSet {
            placeholderLabel.text = placeholder
            refreshPlaceholder()
            setNeedsLayout()
        }
    }

    var placeholderReads = false {
        didSet { if placeholderReads != oldValue { placeholderLabel.textColor = placeholderReads ? XbinColor.uiShade(XbinPalette.subtle) : .placeholderText } }
    }

    var placeholderLines: Int {
        get { placeholderLabel.numberOfLines }
        set {
            placeholderLabel.numberOfLines = newValue
            setNeedsLayout()
        }
    }

    /// A tap where it has no text yet: under its last line the system's own
    /// does nothing, and a page to write on is mostly that (a field of six
    /// lines couldn't be tapped but on the first, 2026-12-26).
    private let anywhere = TapAnywhere()

    override init(frame: CGRect, textContainer: NSTextContainer?) {
        super.init(frame: frame, textContainer: textContainer)
        anywhere.follow(self)
        placeholderLabel.textColor = .placeholderText
        placeholderLabel.numberOfLines = 0
        placeholderLabel.textAlignment = .natural
        placeholderLabel.isAccessibilityElement = false
        addSubview(placeholderLabel)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { nil }

    func refreshPlaceholder() {
        placeholderLabel.font = font
        placeholderLabel.isHidden = placeholder.isEmpty || !text.isEmpty
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        worker?.ready()
        if laid != bounds.size { // (a new line: the caret's place is known now)
            laid = bounds.size
            reveal()
        }
        let inset = textContainerInset
        let pad = textContainer.lineFragmentPadding
        let width = max(0, bounds.width - inset.left - inset.right - pad * 2)
        let height = placeholderLabel.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height
        placeholderLabel.frame = CGRect(x: inset.left + pad, y: inset.top, width: width, height: height)
    }

    /// The height the shown placeholder needs at `width` (0 when it is
    /// hidden): a placeholder that wraps grows the view as text would,
    /// instead of spilling out under a one-line field ("Answer the
    /// approval above / to continue" at the large text sizes).
    func placeholderHeight(fitting width: CGFloat) -> CGFloat {
        guard !placeholder.isEmpty, text.isEmpty else { return 0 }
        placeholderLabel.font = font
        let inset = textContainerInset
        let pad = textContainer.lineFragmentPadding
        let inner = max(1, width - inset.left - inset.right - pad * 2)
        return placeholderLabel.sizeThatFits(CGSize(width: inner, height: .greatestFiniteMagnitude)).height
            + inset.top + inset.bottom
    }
}
#endif
