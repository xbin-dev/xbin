import SwiftUI
import XbinCore
import XbinRenderer

// What a start's acceptance of the person's sign-in, a denial with words
// and a decision of several at once draw (D268, D269) — the app's chrome,
// from xbind's reading and the person's own list; what each says and
// decides is XbinCore's (StartWords, RowWords, PlanWords, DecideWords: the
// web chrome's modules, held to them by vectors). Nothing a model wrote is
// drawn as markup or a link. Every fact is an element of its own: no "·"
// joins two.

/// The red warning of a start whose approval is the acceptance of the saved
/// sign-in it names (D268): the badge, "This session runs on your …
/// sign-in.", the sign-in's name from the person's own list as a chip of its
/// own (and refused, where its coding agent refused it), and the risk. On
/// the sheet and a plan's line, `optOut` adds the one quiet control "Start
/// without my sign-in" — taken, it says what the session runs on instead and
/// offers "Use my sign-in"; a row never has it. Either way the caller's
/// Start (Apply) waits again: what it sends changed.
struct AgentSignInWarning: View {
    let words: StartWords.OfferWords
    let name: String
    var refused: String = ""
    /// Started without the sign-in (the opt-out taken).
    var without = false
    /// The opt-out's toggle (nil: none — a row's warning).
    var optOut: ((Bool) -> Void)?
    /// The identifiers' prefix ("approval", "inbox-…", "changeset-…").
    var id = "approval"

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if without {
                Text(verbatim: words.optedOut).font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("\(id)-signin-opted-out")
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    AgentChipFlow(spacing: 6) {
                        AgentTag(text: "YOUR SIGN-IN", symbol: "exclamationmark.triangle", tone: "danger")
                        Text(verbatim: words.fact).font(.callout.weight(.semibold)).fixedSize(horizontal: false, vertical: true)
                        if !name.isEmpty { AgentTag(text: name, symbol: "key") }
                        if !name.isEmpty, !refused.isEmpty { AgentTag(text: refused, symbol: "exclamationmark.triangle", tone: "danger") }
                    }
                    Text(verbatim: words.risk).font(.caption).fixedSize(horizontal: false, vertical: true)
                }
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.dangerBackground, in: .xbinPlate)
                .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.danger, lineWidth: 1) }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: ["Your sign-in", words.fact, name, refused, words.risk].filter { !$0.isEmpty }.joined(separator: ". ")))
                .accessibilityIdentifier("\(id)-signin-warning")
            }
            if let optOut {
                // the one quiet control; it re-arms Start (the caller's), and is never held itself
                Button { optOut(!without) } label: {
                    Text(verbatim: without ? words.optIn : words.optOut).font(.callout).frame(minHeight: 44, alignment: .leading).contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .accessibilityIdentifier("\(id)-signin-\(without ? "back" : "without")")
            }
        }
    }
}

/// "Ask for changes…" opened (D269): one field, "What should change?", what
/// happens with the words (or why they can't go: too long), and the quiet
/// "Deny and tell my agent" ("Reject and tell my agent"). The words are the
/// person's own, sent only by their tap on that button — Return in the
/// field is a new line, nothing is decided from the keyboard.
struct AgentNoteBox: View {
    @Binding var text: String
    /// NOTE.deny or NOTE.reject.
    let label: String
    /// The button answers (a row's: armed like its Deny).
    var armed = true
    var working = false
    var id = "approval"
    let send: (String) -> Void
    @FocusState private var focused: Bool

    var body: some View {
        let v = DecideWords.noteOf(text)
        VStack(alignment: .leading, spacing: 4) {
            Text(verbatim: DecideWords.Note.label).font(.caption.weight(.semibold))
            TextEditor(text: $text)
                .font(.callout)
                .frame(minHeight: 72, maxHeight: 140)
                .padding(4)
                .background(XbinColor.surface2, in: .xbinPlate)
                .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.borderStrong, lineWidth: 1) }
                .focused($focused)
                .accessibilityLabel(Text(verbatim: DecideWords.Note.label))
                .accessibilityIdentifier("\(id)-note-field")
            Text(verbatim: v.too > 0 ? DecideWords.Note.long(v.too) : DecideWords.Note.hint).font(.caption)
                .foregroundStyle(v.too > 0 ? XbinColor.danger : XbinColor.muted)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("\(id)-note-hint")
            HStack {
                Button { if let n = v.note, armed, !working { send(n) } } label: { Text(verbatim: label).frame(minHeight: 36) }
                    .xbinSecondary()
                    .disabled(v.note == nil || !armed || working)
                    .accessibilityHint(armed ? Text(verbatim: "") : Text("Available in a moment"))
                    .accessibilityIdentifier("\(id)-deny-note")
                Spacer(minLength: 0)
            }
        }
        .onAppear { focused = true }
    }
}

/// "Ask for changes…": the quiet control beside Deny that opens the field.
struct AgentAskChanges: View {
    let open: Bool
    var id = "approval"
    var disabled = false
    let toggle: () -> Void

    var body: some View {
        Button(action: toggle) {
            Text(verbatim: DecideWords.Note.ask).font(.callout).frame(minHeight: 44, alignment: .leading).contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(disabled)
        .accessibilityAddTraits(open ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("\(id)-ask-changes")
    }
}

/// The bar over a selection of Needs you (D269): the selection's sign-in
/// warning (D268) — the badge, "n of these run on your sign-in", a chip per
/// distinct sign-in, the plural risk — why Allow selected isn't offered,
/// Clear selection, Deny selected (n) and Allow selected (n). Its buttons
/// are armed like Allow and never answer Return; Allow selected is the
/// acceptance of each sign-in it names.
struct AgentSelectionBar: View {
    let bar: DecideWords.Bar
    /// The person's names for the sign-ins the warning names, by id.
    let names: (String) -> String
    let armed: Bool
    let working: Bool
    let clear: () -> Void
    let deny: () -> Void
    let allow: () -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let w = bar.signin {
                VStack(alignment: .leading, spacing: 4) {
                    AgentChipFlow(spacing: 6) {
                        AgentTag(text: "YOUR SIGN-IN", symbol: "exclamationmark.triangle", tone: "danger")
                        Text(verbatim: w.fact).font(.callout.weight(.semibold)).accessibilityIdentifier("inbox-bar-signin-fact")
                        ForEach(w.ids, id: \.self) { sid in
                            let n = names(sid)
                            if !n.isEmpty { AgentTag(text: n, symbol: "key") }
                        }
                    }
                    Text(verbatim: w.risk).font(.caption).fixedSize(horizontal: false, vertical: true)
                }
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.dangerBackground, in: .xbinPlate)
                .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.danger, lineWidth: 1) }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: (["Your sign-in", w.fact] + w.ids.map(names).filter { !$0.isEmpty } + [w.risk]).joined(separator: ". ")))
                .accessibilityIdentifier("inbox-bar-signin")
            }
            if !bar.why.isEmpty {
                Text(verbatim: bar.why).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("inbox-bar-why")
            }
            let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8)) : AnyLayout(HStackLayout(spacing: 8))
            layout {
                Button(DecideWords.Group.clear, action: clear).buttonStyle(.borderless).frame(minHeight: 44)
                    .accessibilityIdentifier("inbox-bar-clear")
                if !typeSize.isAccessibilitySize { Spacer(minLength: 4) }
                Button { if armed, !working { deny() } } label: { Text(verbatim: bar.deny).frame(minHeight: 36) }
                    .xbinSecondary()
                    .disabled(!armed || working)
                    .accessibilityHint(armed ? Text(verbatim: "") : Text("Available in a moment"))
                    .accessibilityIdentifier("inbox-bar-deny")
                if !bar.allow.isEmpty {
                    Button { if armed, !working { allow() } } label: { Text(verbatim: bar.allow).frame(minHeight: 36) }
                        .xbinPrimary()
                        .disabled(!armed || working)
                        .accessibilityHint(armed ? Text(verbatim: "") : Text("Available in a moment"))
                        .accessibilityIdentifier("inbox-bar-allow")
                }
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.selection, ignoresSafeAreaEdges: .bottom)
        .overlay(alignment: .top) { Rectangle().fill(XbinColor.accent).frame(height: 1) }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Selection")
        .accessibilityIdentifier("inbox-bar")
    }
}

/// A row's select box (D269): its own element, before the row's title;
/// dimmed where the row can't be selected now.
struct AgentSelectBox: View {
    let on: Bool
    let enabled: Bool
    let title: String
    let id: String
    let toggle: () -> Void

    var body: some View {
        Button(action: toggle) {
            Image(systemName: on ? "checkmark.square.fill" : "square").font(.title3)
                .foregroundStyle(!enabled ? XbinColor.muted : on ? XbinColor.accent : XbinColor.text)
                .frame(minWidth: 32, minHeight: 36, alignment: .topLeading).contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(!enabled)
        .accessibilityLabel(Text(verbatim: "\(DecideWords.Group.select): \(title)"))
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("inbox-pick:\(id)")
    }
}

/// xbin's standing lines under a brief's text, where xbind marked them at
/// its end (D270: `briefStanding`) — ONE element, closed until its person
/// opens it, "xbin's standing lines"; open, the lines exactly as the brief
/// carries them (each hidden character its escape, as everywhere) and what
/// they are. Not measured against a row, never clipped; once the text above
/// them is whole they count as shown with it (closed or open). Nothing for a
/// brief xbind marked none in.
struct AgentStandingLines: View {
    let standing: String
    var id = "approval"
    @State private var open = false

    var body: some View {
        if !standing.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                Button { open.toggle() } label: {
                    Label { Text(verbatim: DelegationWords.Standing.label) } icon: { Image(systemName: open ? "chevron.down" : "chevron.right") }
                        .font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                        .frame(minHeight: 44, alignment: .leading).contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .accessibilityAddTraits(open ? [.isButton, .isSelected] : .isButton)
                .accessibilityHint(Text(verbatim: DelegationWords.Standing.note))
                .accessibilityIdentifier("\(id)-standing")
                if open {
                    Text(AgentReveal.attributed(DelegationWords.standingLines(standing), font: XbinFont.code))
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(8).frame(maxWidth: .infinity, alignment: .leading)
                        .background(XbinColor.surface2, in: .xbinPlate)
                        .accessibilityIdentifier("\(id)-standing-lines")
                    Text(verbatim: DelegationWords.Standing.note).font(.caption).foregroundStyle(XbinColor.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }
}
