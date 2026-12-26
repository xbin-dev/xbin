#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// `field`: a text field (text, secure, number, email, url, tel, code,
/// multiline, search), a date/time picker or a colour. The value is
/// controlled and app-owned while focused (§7.3, tree.md §6): every
/// committed change is shown at once and reported as `input {value}` — text
/// still being composed with an input method is not (``XbinTextField``,
/// ``TextInputGate``) — and the tile's value replaces it only when the tile
/// sets it (a reset, a correction), at the end of a composition in progress.
/// Focus loss (or return) reports `change` when the text changed; return
/// reports `submit`. Rev 3 (D419): the tile may put the caret in it
/// (`focus`), offer (`suggestions`), limit (`max`) and add to it (`insert`),
/// and put its own buttons over the keyboard (`toolbar`), beside the
/// markdown marks (`format`). Rev 4: what is on in a month in place (`days`,
/// `month`), and a text that is code (`mono`).
struct FieldNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinConfirm) private var confirm
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var focused = false
    @State private var atFocus: String?
    @State private var bar = InputBarModel()
    /// The suggestion chosen last: nothing is offered until the text is another.
    @State private var chosen: String?

    var body: some View {
        let p = node.props
        let kind = p.string("kind") ?? "text"
        let label = p.string("label") ?? ""
        let plain = p.bool("plain")
        VStack(alignment: .leading, spacing: 6) {
            if kind == "date" || kind == "time" || kind == "datetime" {
                DateField(kind: kind, label: label, text: text, props: p, now: { cx?.options.now ?? Date() }, month: Props.text(node.value("month")) ?? "",
                          onMonth: { cx?.emit(node, "month", ["value": .string($0)]) }) { set($0, change: true) }
            } else if kind == "color" {
                ColorField(label: label, text: text, onInput: { set($0) }, onChange: { cx?.emit(node, "change", ["value": .string($0)]) })
            } else if p.bool("inline"), kind != "multiline", !label.isEmpty, !typeSize.isAccessibilitySize {
                // rev 2 (D414): the label and the value on one line; rev 3: the value right after it (a letter's "Subject")
                let after = p.string("align") == "start"
                HStack(spacing: after ? 8 : 4) {
                    Text(verbatim: label).foregroundStyle(after ? XbinColor.muted : XbinColor.text).fixedSize(horizontal: false, vertical: true)
                        .accessibilityHidden(true) // the text field says it
                    NodeTip(node: node, label: label)
                    input(kind: kind, label: label, p: p, trailing: !after)
                        .frame(minWidth: 72, maxWidth: .infinity)
                }
            } else {
                if !label.isEmpty {
                    HStack(spacing: 4) {
                        Text(verbatim: label).font(.footnote).foregroundStyle(XbinColor.muted)
                        NodeTip(node: node, label: label)
                    }
                }
                input(kind: kind, label: label, p: p)
                    .padding(placement == .list || plain ? 0 : 10)
                    .background(placement == .list || plain ? Color.clear : XbinColor.fill,
                                in: RoundedRectangle.xbinPlate)
            }
            FieldFoot(node: node, counter: TextLimit.counter(text, max: TextLimit.max(p)))
            if focused, chosen != text {
                let offered = FieldSuggestion.list(p)
                if !offered.isEmpty { SuggestionList(suggestions: offered, plate: placement != .list) { choose($0) } }
            }
        }
        .disabled(p.bool("disabled"))
        .modifier(PlainRow(on: plain && placement == .list))
        .onChange(of: scenePhase) { _, phase in
            // Secure values never outlive the app going to the background.
            if phase == .background && kind == "secure" && !text.isEmpty { set("") }
        }
        .onChange(of: p.string("focus"), initial: true) { _, token in
            if cx?.takesFocus == true, node.memory.focus.asks(token) { handle.takeFocus(TextCaret(p.string("caret"))) }
        }
        .onChange(of: p.raw["insert"], initial: true) { _, v in
            if let words = node.memory.insert(v) { handle.insert(words) }
        }
    }

    /// What the field shows.
    private var text: String { Props.text(node.value("value")) ?? "" }

    private var handle: TextInputHandle { bar.handle }

    private func set(_ value: String, change: Bool = false) {
        cx?.emit(node, "input", ["value": .string(value)])
        if change { cx?.emit(node, "change", ["value": .string(value)]) }
    }

    private func focus(_ now: Bool) {
        focused = now
        if now {
            node.memory.focus.had()
            atFocus = text
        } else {
            commit()
        }
        if node.listens(to: "focus") { cx?.emit(node, "focus", ["value": .bool(now)]) }
    }

    /// Reports `change` when the text differs from when focus began.
    private func commit() {
        if let before = atFocus, before != text { cx?.emit(node, "change", ["value": .string(text)]) }
        atFocus = focused ? text : nil
    }

    private func submit() {
        commit()
        cx?.emit(node, "submit", ["value": .string(text)])
    }

    private func choose(_ s: FieldSuggestion) {
        handle.commitComposition()
        chosen = s.value
        set(s.value, change: true)
        if focused { atFocus = s.value }
        if node.listens(to: "suggestion") { cx?.emit(node, "suggestion", ["value": .string(s.value)]) }
    }

    /// The bar over the keyboard, when the field has more to put there than
    /// Hide keyboard.
    private func inputBar(_ p: Props, multiline: Bool) -> InputBarModel? {
        let marks = multiline && p.string("format") == "markdown"
        let own = node.children(of: "toolbar").first
        guard marks || own?.children.isEmpty == false else { return nil }
        if bar.markdown != marks { bar.markdown = marks }
        if bar.toolbar !== own { bar.toolbar = own }
        (bar.cx, bar.confirm) = (cx, confirm)
        return bar
    }

    @ViewBuilder
    private func input(kind: String, label: String, p: Props, trailing: Bool = false) -> some View {
        // No placeholder → none: iOS would show the label again in the
        // field, under the label already drawn above it.
        let style: TextInputStyle = {
            var s = Self.style(kind: kind, label: label, p: p)
            s.trailing = trailing
            return s
        }()
        let over = inputBar(p, multiline: kind == "multiline")
        let onInput: @MainActor (String) -> Void = { set($0) }
        let onFocus: @MainActor (Bool) -> Void = { focus($0) }
        let onReturn: @MainActor () -> Void = { submit() }
        let onCut: @MainActor (Int) -> Void = { UIAccessibility.post(notification: .announcement, argument: TextLimit.Counter.cut($0)) }
        let line = XbinTextField(text: text, asOf: handle.changes, style: style, handle: handle, bar: over, onInput: onInput, onFocus: onFocus, onReturn: onReturn, onCut: onCut)
        switch kind {
        case "secure":
            line.privacySensitive()
        case "multiline":
            let lines = FieldLines(p)
            let area = XbinTextArea(text: text, asOf: handle.changes, style: style, lines: lines.low...(lines.high ?? lines.low), grows: lines.high == nil,
                                    handle: handle, bar: over, onInput: onInput, onFocus: onFocus,
                                    onPasteFiles: Attach.paste(to: AttachTarget.button(for: node.key, in: cx?.model.root), cx: cx), onCut: onCut)
            if style.clear {
                HStack(alignment: .top, spacing: 6) {
                    area
                    if !text.isEmpty {
                        Button { empty() } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(XbinColor.muted) }
                            .buttonStyle(.borderless)
                            .accessibilityLabel("Clear text")
                    }
                }
            } else {
                area
            }
        case "search":
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass").foregroundStyle(XbinColor.muted)
                line
            }
        default:
            line
        }
    }

    private func empty() {
        handle.show("")
        set("")
    }

    /// The UIKit traits of a field kind.
    static func style(kind: String, label: String, p: Props) -> TextInputStyle {
        var s = TextInputStyle()
        s.placeholder = p.nonEmpty("placeholder") ?? ""
        s.accessibilityLabel = label.isEmpty ? s.placeholder : label
        s.keyboard = keyboard(kind)
        s.contentType = contentType(kind)
        let prose = kind == "text" || kind == "multiline"
        s.autocapitalization = prose ? .sentences : .none
        s.autocorrection = prose ? .default : .no
        s.returnKey = returnKey(p.string("submit")) ?? (kind == "search" ? .search : .default)
        s.secure = kind == "secure"
        // rev 3
        if let fill = p.string("autofill") { s.contentType = autofill(fill) }
        switch p.string("capitalize") {
        case "none": s.autocapitalization = .none
        case "words": s.autocapitalization = .words
        case "sentences": s.autocapitalization = .sentences
        case "characters": s.autocapitalization = .allCharacters
        default: break
        }
        if p.optionalBool("correct") == false { s.autocorrection = .no }
        s.literal = p.string("format") == "markdown" || p.optionalBool("correct") == false || kind == "code"
        if prose, p.bool("mono") { // rev 4
            s.code = true
            s.literal = true
            s.autocorrection = .no
            if p.string("capitalize") == nil { s.autocapitalization = .none }
        }
        s.clear = p.bool("clear")
        s.max = TextLimit.max(p)
        return s
    }

    static func keyboard(_ kind: String) -> UIKeyboardType {
        switch kind {
        case "number": return .decimalPad
        case "email": return .emailAddress
        case "url": return .URL
        case "search": return .webSearch
        case "tel": return .phonePad
        case "code": return .numberPad
        default: return .default
        }
    }

    static func contentType(_ kind: String) -> UITextContentType? {
        switch kind {
        case "email": return .emailAddress
        case "url": return .URL
        case "secure": return .password
        case "tel": return .telephoneNumber
        case "code": return .oneTimeCode
        default: return nil
        }
    }

    /// `autofill`: what the keyboard may fill in.
    static func autofill(_ s: String) -> UITextContentType? {
        switch s {
        case "name": return .name
        case "email": return .emailAddress
        case "tel": return .telephoneNumber
        case "address": return .fullStreetAddress
        case "organization": return .organizationName
        case "username": return .username
        case "password": return .password
        case "new-password": return .newPassword
        case "one-time-code": return .oneTimeCode
        case "url": return .URL
        default: return nil
        }
    }

    /// The return key: `go`, `send`, `done`, `search`, `next` (else the
    /// kind's default).
    static func returnKey(_ s: String?) -> UIReturnKeyType? {
        switch s ?? "" {
        case "go": return .go
        case "send": return .send
        case "done": return .done
        case "search": return .search
        case "next": return .next
        default: return nil
        }
    }
}

/// A page to write on in a list or a form: no row round it.
private struct PlainRow: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        if on { content.listRowBackground(Color.clear).listRowSeparator(.hidden) } else { content }
    }
}
#endif
