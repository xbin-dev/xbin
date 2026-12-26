#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// `tokenfield` (D419): a field that holds things — the people a letter goes
/// to, labels. Its tokens are the tile's (`value`), changed on `add` and
/// `remove`; what is typed (`query`) is app-owned as a `field`'s value is.
/// The rules are the model's: ``TokenText`` (what a text holds),
/// ``TokenSelection`` (backspace), ``TokenFlow`` (the lines).
struct TokenFieldNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @ScaledMetric(relativeTo: .body) private var least: CGFloat = 96
    @State private var handle = TextInputHandle()
    @State private var selection = TokenSelection()
    @State private var focused = false
    @State private var picking = false

    var body: some View {
        let p = node.props
        let tokens = TokenItem.list(p.raw["value"])
        let label = p.nonEmpty("label")
        let query = query
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 8) {
                TokenLines(least: focused || !query.isEmpty || tokens.isEmpty ? least : 0) {
                    if let label { Text(verbatim: label).foregroundStyle(XbinColor.muted).accessibilityHidden(true) }
                    ForEach(tokens) { t in
                        TokenView(token: t, selected: selection.selected == t.id, tap: { tap(t) }, remove: { remove(t.id) })
                    }
                    input(tokens, label: label ?? "", p: p)
                }
                // a tap beside the tokens is a tap in the field (behind them: over them it made one element of all)
                .background {
                    Color.clear.contentShape(Rectangle())
                        .onTapGesture {
                            selection.clear()
                            if !focused { handle.takeFocus() }
                        }
                        .accessibilityHidden(true)
                }
                if let ask = contacts(p) {
                    Button { pick(ask) } label: {
                        Image(systemName: "person.crop.circle.badge.plus").foregroundStyle(XbinColor.accentText).frame(minWidth: 32, minHeight: 28)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)
                    .disabled(picking)
                    .accessibilityLabel("Contacts")
                }
            }
            if let detail = tokens.first(where: { $0.id == selection.selected })?.detail {
                Text(verbatim: detail).font(.footnote).foregroundStyle(XbinColor.muted).textSelection(.enabled)
            }
            FieldFoot(node: node)
            if focused, !query.isEmpty {
                let offered = FieldSuggestion.list(p)
                if !offered.isEmpty { SuggestionList(suggestions: offered, plate: placement != .list) { choose($0) } }
            }
        }
        // (in a list the line under it starts where the field does, not at a token's words)
        .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
        .disabled(p.bool("disabled"))
        .onChange(of: tokens.map(\.id)) { _, ids in selection.tokens(ids) }
        .onChange(of: p.string("focus"), initial: true) { _, token in
            if cx?.takesFocus == true, node.memory.focus.asks(token) { handle.takeFocus() }
        }
    }

    // MARK: Typing

    private var query: String { Props.text(node.value("query")) ?? "" }
    private var kind: TokenText.Kind { TokenText.Kind(node.props.string("kind")) }

    private func input(_ tokens: [TokenItem], label: String, p: Props) -> some View {
        XbinTextField(text: query, asOf: handle.changes, style: style(p, label: label, empty: tokens.isEmpty), handle: handle, stays: true,
                      onInput: { typed($0) },
                      onFocus: { focus($0) },
                      onReturn: { end() },
                      onBackspace: { backspace(tokens.map(\.id)) },
                      onPaste: { paste($0) })
    }

    private func style(_ p: Props, label: String, empty: Bool) -> TextInputStyle {
        var s = TextInputStyle()
        s.placeholder = empty ? p.nonEmpty("placeholder") ?? "" : ""
        s.accessibilityLabel = label.isEmpty ? p.nonEmpty("placeholder") ?? "" : label
        s.keyboard = kind == .email ? .emailAddress : kind == .tel ? .phonePad : .default
        s.autocapitalization = .none
        s.autocorrection = .no
        s.literal = true
        return s
    }

    private func report(_ rest: String) { cx?.emit(node, "input", ["value": .string(rest)]) }

    private func add(_ entries: [TokenText.Entry]) {
        for e in entries { cx?.emit(node, "add", e.payload) }
    }

    /// What is left in the field once something of it became a token.
    private func leave(_ rest: String) {
        handle.show(rest)
        if rest != query { report(rest) }
    }

    private func typed(_ text: String) {
        selection.clear()
        guard let t = TokenText.typed(text, kind) else { return report(text) }
        add(t.add)
        leave(t.rest)
    }

    private func paste(_ text: String) -> Bool {
        guard let t = TokenText.pasted(text, kind) else { return false }
        selection.clear()
        add(t.add)
        if !t.rest.isEmpty { handle.insert(TextSnippet(t.rest)) }
        return true
    }

    /// Return: what is typed is one.
    private func end() {
        guard let e = TokenText.ended(query, kind) else { return }
        add([e])
        leave("")
    }

    private func focus(_ now: Bool) {
        focused = now
        if now { node.memory.focus.had() }
        if !now {
            selection.clear()
            // left with something typed: added if it looks whole, else kept
            if TokenText.looksWhole(query, kind) { end() }
        }
        if node.listens(to: "focus") { cx?.emit(node, "focus", ["value": .bool(now)]) }
    }

    private func choose(_ s: FieldSuggestion) {
        handle.commitComposition()
        cx?.emit(node, "add", ["text": .string(s.label), "value": .string(s.value)])
        leave("")
    }

    // MARK: Tokens

    /// True: the backspace was for a token.
    private func backspace(_ ids: [String]) -> Bool {
        switch selection.backspace(atStart: handle.atStart, tokens: ids) {
        case .typing: return false
        case .select(let id):
            if let t = TokenItem.list(node.props.raw["value"]).first(where: { $0.id == id }) {
                UIAccessibility.post(notification: .announcement, argument: "\(t.spoken), selected")
            }
            return true
        case .remove(let id):
            remove(id)
            return true
        case .none: return true
        }
    }

    private func tap(_ t: TokenItem) {
        selection.tap(t.id)
        if node.listens(to: "tap") { cx?.emit(node, "tap", ["id": .string(t.id)]) }
    }

    private func remove(_ id: String) {
        if selection.selected == id { selection.clear() }
        cx?.emit(node, "remove", ["id": .string(id)])
    }

    // MARK: Contacts

    private func contacts(_ p: Props) -> XbinContactRequest? {
        guard cx?.services.pickContacts != nil, let k = XbinContactRequest.Kind(rawValue: p.string("contacts") ?? "") else { return nil }
        return XbinContactRequest(kind: k)
    }

    private func pick(_ ask: XbinContactRequest) {
        guard let run = cx?.services.pickContacts else { return }
        let typing = focused
        picking = true
        Task { @MainActor in
            let chosen = await run(ask)
            picking = false
            add(chosen.map { TokenText.Entry($0.value, name: $0.name.isEmpty ? nil : $0.name) })
            if typing { handle.takeFocus() }
        }
    }
}

/// One token: whom or what; selected, a button that removes it.
private struct TokenView: View {
    let token: TokenItem
    let selected: Bool
    let tap: () -> Void
    let remove: () -> Void
    @ScaledMetric(relativeTo: .subheadline) private var face: CGFloat = 20

    var body: some View {
        let wrong = token.tone == .danger
        let ink = selected ? XbinColor.onAccent : token.tone.map { XbinColor.toneText($0) } ?? XbinColor.text
        HStack(spacing: 0) {
            Button(action: tap) {
                HStack(spacing: 5) {
                    if wrong {
                        Image(systemName: "xmark.octagon").font(.footnote)
                    } else if let person = token.person {
                        PersonFace(person: person, size: face)
                    } else if let symbol = XbinIcons.symbol(token.icon) {
                        Image(systemName: symbol).font(.footnote)
                    }
                    Text(verbatim: token.text).lineLimit(1).truncationMode(.middle)
                }
                .padding(.leading, token.person != nil && !wrong ? 4 : 8)
                .padding(.trailing, selected ? 2 : 8)
                .padding(.vertical, 4)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text(verbatim: token.spoken))
            .accessibilityAddTraits(selected ? .isSelected : [])
            .accessibilityAction(named: Text("Remove"), remove)
            if selected {
                Button(action: remove) {
                    Image(systemName: "xmark").font(.caption2.weight(.bold)).padding(.horizontal, 8).padding(.vertical, 8).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(verbatim: "Remove \(token.text)"))
            }
        }
        .font(.subheadline)
        .foregroundStyle(ink)
        .background(selected ? XbinColor.accent : token.tone.map { XbinColor.toneBackground($0) } ?? XbinColor.fill, in: .xbinPlate)
    }
}

/// The label, the tokens and the typed text on their lines (``TokenFlow``);
/// the field is the last of them.
private struct TokenLines: Layout {
    /// What the typed text needs of a line before it goes on the next.
    var least: CGFloat

    private func place(_ width: CGFloat, _ subviews: Subviews) -> TokenFlow.Placement {
        let sizes = subviews.dropLast().map { s -> (width: Double, height: Double) in
            let ideal = s.sizeThatFits(.unspecified)
            let size = ideal.width > width ? s.sizeThatFits(ProposedViewSize(width: width, height: nil)) : ideal
            return (Double(size.width), Double(size.height))
        }
        let field = subviews.last.map { $0.sizeThatFits(ProposedViewSize(width: max(least, 40), height: nil)).height } ?? 0
        return TokenFlow.place(sizes, field: Double(least), fieldHeight: Double(field), width: Double(width), gap: 6, lineGap: 6)
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? 320
        return CGSize(width: width, height: ceil(CGFloat(place(width, subviews).height)))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (s, b) in zip(subviews, place(bounds.width, subviews).boxes) {
            s.place(at: CGPoint(x: bounds.minX + CGFloat(b.x), y: bounds.minY + CGFloat(b.y)), anchor: .topLeading,
                    proposal: ProposedViewSize(width: CGFloat(b.width), height: CGFloat(b.height)))
        }
    }
}
#endif
