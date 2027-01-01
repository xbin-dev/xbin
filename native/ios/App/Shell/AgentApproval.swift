import SwiftUI
import XbinCore
import XbinRenderer

// The grant (D233; docs/workspace-agent.md §How approvals work): the app's
// own sheet for one approval request, built from what xbind answers for the
// request's id (`GET /delegate/requests/<id>`, the device's session) and
// from nothing else — the agent's view supplied the id, and that is all.
//
// The rules it keeps:
//   - Allow is not armed until 600 ms after the sheet is fully shown, and
//     only while the app is in front; a change of the choice arms it again.
//     No default action allows.
//   - The agent's own words are quoted, labelled unchecked; nothing of the
//     request is rendered as markdown, a link or an image — verbatim text.
//   - Deny left, Allow right, equal width, at the bottom; stacked (Allow
//     below) at accessibility sizes. Allow is always the primary button and
//     Deny (Go back) the quiet one, in the same places on every sheet
//     (D250): a warned approval (the wider grant) colours Allow as the
//     danger it is, and never promotes Deny.
//   - "Always, every change to <tile>" is a second sheet, armed late, which
//     asks Face ID.
//   - A tile agent's start leads with its mode, a neutral tag and one plain
//     line: acting without asking is the ordinary default (D251), never a
//     warning; its Allow is the ordinary primary "Start".
//   - Where xbind offers a pick (D250's `choices`), the start is PICKED here
//     as on the web (D253): Coding agent, Model and Mode — each with where
//     its value came from, its own element — "Remember for this tile", the
//     mode's chip and its plain line; a follow-up continues the agent's own
//     session first ("Send"), "Start a new session instead" the second
//     choice. A message to a tile agent is shown whole and sent with Send.
//     What the sheet sends is StartWords.sheetBody — the web's, by vectors.
//   - A text is allowed only once all of it has been on screen: a clipped
//     one after Show all, a message once its end has been in view too.
//   - An end of the person's sessions (D321; the app's since D325) draws
//     each session xbind previews as a line of its own, every one ticked;
//     unticking one keeps it, and Allow — "End N sessions" for the ticked
//     count, unarmed at zero — sends exactly the ids still ticked with
//     `knows: ["end"]` (EndWords.approveBody, the web's by vectors). Each
//     tick changes what Allow sends, so it is armed again after each.
//   - A start on several tiles draws a row for each with a tick; unticking
//     one reads the start again for the tiles left, and Allow waits for that
//     answer — and until every row has been on screen. What it sends names
//     the tiles left and says all were shown (`knows: ["tiles"]`,
//     SeveralWords). Where others can change some of them, one question —
//     a fresh home, or trust them — is answered here (AgentTrustRows).
//   - What WIDENS the grant is armed like Allow (the web chrome's
//     WidenGuard): a standing choice, "until I take it back" — dimmed and
//     inert for 600 ms after the sheet shows, while another sheet covers it
//     and while the app is not in front. Narrowing (back to Once, to one
//     hour) is never held up.

/// A grant sheet's size where sheets are cards (an iPad): at the
/// accessibility text sizes a page, not the system's form — the form's card
/// left a band of two or three lines between the trusted bar and the
/// decision bar, both grown with the text, to read a request through (an
/// iPad at the largest size, 2026-12-01). Below those sizes, and on a phone
/// (its sheets fill the width either way), the system's own.
///
/// And whether the sheet is a low one (`agentLowSheet`): on an iPhone Duo's
/// outer screen the two bars took all of it at the largest size, so that a
/// start on several tiles, which waits for its last row, couldn't be allowed
/// (2026-12-29). There they stop growing at the largest ordinary size.
struct GrantSheetSizing: ViewModifier {
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var low = false

    func body(content: Content) -> some View {
        let sheet = content
            .environment(\.agentLowSheet, low)
            .onGeometryChange(for: Bool.self) { $0.size.height < 740 } action: { low = $0 }
        if typeSize.isAccessibilitySize { sheet.presentationSizing(.page) } else { sheet }
    }
}

private struct AgentLowSheetKey: EnvironmentKey { static let defaultValue = false }

extension EnvironmentValues {
    /// The grant sheet around this has little height (GrantSheetSizing).
    var agentLowSheet: Bool {
        get { self[AgentLowSheetKey.self] }
        set { self[AgentLowSheetKey.self] = newValue }
    }
}

/// The bar that says whose sheet this is: xbin's, asking this person.
/// Where a tile is: its path and its org, each its own element in the code
/// font, the agent's text with its hidden characters shown.
struct AgentTilePlace: View {
    let path: String
    let org: String

    var body: some View {
        let parts = [path, org].filter { !$0.isEmpty }
        FactsRow(texts: parts.map { Text(AgentReveal.attributed($0, font: XbinFont.code)) }, spoken: parts.map { DelegationWords.revealed($0) })
            .foregroundStyle(XbinColor.muted)
    }
}

struct AgentTrustedBar: View {
    let title: String
    let asking: String
    var position: String = ""
    var close: (() -> Void)?
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.agentLowSheet) private var low

    var body: some View {
        // At accessibility sizes the words take the bar's width, and the
        // place and Not now a line of their own under them: nothing is cut.
        let big = typeSize.isAccessibilitySize && !low
        let layout = big ? AnyLayout(VStackLayout(alignment: .leading, spacing: 6)) : AnyLayout(HStackLayout(spacing: 8))
        layout {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "shield.lefthalf.filled").accessibilityHidden(true)
                Text(verbatim: "\(title), asking \(asking)").font(.caption.weight(.bold)).lineLimit(big ? nil : 2)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityLabel(Text(verbatim: "\(title.lowercased()), asking \(asking)"))
                    .accessibilityIdentifier("approval-bar")
            }
            if !big { Spacer(minLength: 4) }
            HStack(spacing: 12) {
                if !position.isEmpty {
                    Text(verbatim: position).font(.caption.monospacedDigit())
                        .accessibilityLabel(Text(verbatim: "Request \(position)"))
                }
                if let close {
                    // a whole 44 pt target at every size (it was 28 below
                    // the accessibility sizes); the bar's padding gives way
                    Button(action: close) {
                        Text("Not now").font(.caption.weight(.semibold))
                            .frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
                    }
                        .buttonStyle(.plain)
                        // (the web's ×, D266: exactly "later" — it waits in the list; a swipe down does the same)
                        .accessibilityLabel("Close, decide later")
                        .accessibilityHint("Leaves it waiting. Nothing is allowed or denied.")
                        .accessibilityIdentifier("approval-later")
                }
            }
        }
        .padding(.horizontal, 14).padding(.vertical, close == nil || big ? 10 : 2)
        .frame(maxWidth: .infinity, alignment: .leading)
        .foregroundStyle(XbinColor.background)
        // Up under the status bar, never sideways: on an iPhone Duo the
        // system's vertical bar (its time, its signal) sits at the sheet's
        // side, and this band drawn under it hid them (dark at the largest
        // text, 2026-11-16). The decision bar keeps the same width.
        .background(XbinColor.text, ignoresSafeAreaEdges: .top)
        // The bar is chrome, like a navigation bar: it grows with the text
        // up to a point, so at the largest sizes the request under it keeps
        // most of the sheet.
        .dynamicTypeSize(...(low ? DynamicTypeSize.xxxLarge : .accessibility2))
        .accessibilityElement(children: .contain)
    }
}

/// A labelled row of an approval: the label beside the value, or above it
/// at accessibility sizes.
struct ApprovalRow<Content: View>: View {
    let label: String
    @ViewBuilder var content: Content
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2))
                                                  : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 10))
        layout {
            Text(verbatim: label).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                .frame(width: typeSize.isAccessibilitySize ? nil : 64, alignment: .leading)
            VStack(alignment: .leading, spacing: 3) { content }.frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, 8)
        .overlay(alignment: .bottom) { Rectangle().fill(XbinColor.border).frame(height: 1) }
        .accessibilityElement(children: .combine)
    }
}

/// The agent's own text, quoted and labelled as unchecked.
struct AgentQuote: View {
    let label: String
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(verbatim: label).font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted)
            AgentHiddenNote(text: text)
            Text(AgentReveal.attributed(text, font: .callout.italic()))
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.surface2)
        .overlay(alignment: .leading) { Rectangle().fill(XbinColor.borderStrong).frame(width: 3) }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "\(label.replacingOccurrences(of: " — ", with: ", ")): "
            + (DelegationWords.reveal(text).hidden > 0 ? "\(DelegationWords.hiddenNote). " : "") + DelegationWords.revealed(text)))
    }
}

/// What the agent wrote is never drawn as it came: each character that
/// reorders or hides text (bidi controls, zero-width ones, other controls
/// and format characters) is its escape, ⟨U+202E⟩, a chip of its own —
/// never interpreted (DelegationWords.reveal, the web chrome's rule).
enum AgentReveal {
    /// `names`: the text names tiles, hosts or addresses. A line may then end
    /// after any of their marks, so none is broken inside a word with a hyphen
    /// that isn't its own.
    static func attributed(_ text: String, font: Font, color: Color? = nil, names: Bool = false) -> AttributedString {
        var out = AttributedString()
        for p in DelegationWords.reveal(text).parts {
            switch p {
            case .text(let t):
                var a = AttributedString(names ? breakable(t) : t)
                a.font = font
                if let color { a.foregroundColor = color }
                out += a
            case .hidden(let code):
                var a = AttributedString("⟨\(code)⟩")
                a.font = .caption2.monospaced().weight(.bold)
                a.foregroundColor = XbinColor.warn
                a.backgroundColor = XbinColor.warnBackground
                out += a
            }
        }
        return out
    }

    private static func breakable(_ t: String) -> String {
        var out = "", mark = false
        for c in t {
            if mark, c.isLetter || c.isNumber || c == "*" { out.append("\u{200b}") }
            out.append(c)
            mark = ".,:/#-_".contains(c)
        }
        return out
    }
}

/// Above text of the agent's that holds a hidden character: the line that
/// says so (nothing when it holds none).
struct AgentHiddenNote: View {
    let text: String

    var body: some View {
        if DelegationWords.reveal(text).hidden > 0 {
            Label { Text(verbatim: DelegationWords.hiddenNote).font(.caption.weight(.semibold)) } icon: { Image(systemName: "exclamationmark.triangle") }
                .foregroundStyle(XbinColor.warn)
                .accessibilityIdentifier("agent-hidden-note")
        }
    }
}

/// A square tag: a glyph and a word in a tone.
struct AgentTag: View {
    let text: String
    var symbol: String = ""
    var tone: String = ""

    var body: some View {
        HStack(spacing: 4) {
            if !symbol.isEmpty { Image(systemName: symbol).font(.caption2.weight(.bold)) }
            Text(verbatim: text).font(.caption2.weight(.bold))
        }
        .padding(.horizontal, 6).padding(.vertical, 2)
        .foregroundStyle(tone.isEmpty ? XbinColor.muted : AgentTone.color(tone))
        .overlay { RoundedRectangle.xbinPlate.strokeBorder(tone.isEmpty ? XbinColor.borderStrong : AgentTone.color(tone), lineWidth: 1) }
    }
}

/// When Allow may be pressed: armed a moment after the sheet is fully
/// shown, disarmed whenever the app leaves the front or the choice changes.
@MainActor
@Observable
final class AgentArming {
    private(set) var armed = false
    /// The rule (XbinCore's ArmingClock, tested there): shown since when.
    @ObservationIgnored private var clock = ArmingClock()
    @ObservationIgnored private var token = 0

    /// Arms after `AgentChoices.armSeconds` (plus `settle`, the sheet's own
    /// slide), unless disarmed or re-armed meanwhile.
    func arm(settle: Double = 0) {
        armed = false
        token += 1
        let t = token
        let delay = Self.seconds
        clock.shown(at: Date().addingTimeInterval(settle))
        Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64((delay + settle) * 1e9))
            guard let self, self.token == t else { return }
            // (a timer that fired early arms nothing: the clock decides)
            if let left = self.clock.remaining(at: Date(), delay: delay), left > 0 {
                try? await Task.sleep(nanoseconds: UInt64(left * 1e9))
                guard self.token == t else { return }
            }
            self.armed = self.clock.isArmed(at: Date(), delay: delay)
        }
    }

    func disarm() {
        token += 1
        clock.covered()
        armed = false
    }

    /// The delay — `AgentChoices.armSeconds`. A Debug build's UI tests
    /// stretch it (`-XbinAgentArmSeconds 6`) to see Allow unarmed for
    /// certain, however long a test's own query takes; never shorter.
    static var seconds: Double {
        #if DEBUG
        let s = UserDefaults.standard.double(forKey: "XbinAgentArmSeconds")
        if s > AgentChoices.armSeconds { return s }
        #endif
        return AgentChoices.armSeconds
    }
}

extension View {
    /// A control that WIDENS what the agent may do — a standing choice, a
    /// longer duration, "start without asking", the admin opt-in — answers
    /// like Allow: dimmed and inert until `armed` (600 ms after it shows,
    /// not under another sheet, the app in front), and VoiceOver says why.
    /// A control that narrows is never passed through this.
    func widens(armed: Bool) -> some View {
        disabled(!armed)
            .accessibilityHint(armed ? Text(verbatim: "") : Text("Available in a moment"))
    }
}

/// How long a standing approval lasts: two options side by side. "Until I
/// take it back" widens "for one hour", so it is armed like Allow; the
/// other way is never held.
struct AgentDurationPicker: View {
    @Binding var duration: String
    /// Whether what widens may be chosen now.
    var armed: Bool
    /// The options' identifiers' prefix.
    var id: String
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: 6)) : AnyLayout(HStackLayout(spacing: 6))
        layout {
            ForEach(DelegationWords.durations, id: \.id) { d in
                let on = duration == d.id
                let widening = AgentWidening.widens(fromDuration: duration, toDuration: d.id)
                Button {
                    if AgentWidening.takes(widening: widening, armed: armed) { duration = d.id }
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: on ? "smallcircle.filled.circle" : "circle").foregroundStyle(on ? XbinColor.accent : XbinColor.muted)
                        Text(verbatim: d.label).font(.callout.weight(on ? .semibold : .regular)).multilineTextAlignment(.leading)
                        Spacer(minLength: 0)
                    }
                    .padding(.horizontal, 10)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    .background(on ? XbinColor.selection : XbinColor.surface, in: .xbinPlate)
                    .overlay { RoundedRectangle.xbinPlate.strokeBorder(on ? XbinColor.accent : XbinColor.border, lineWidth: 1) }
                }
                .buttonStyle(.plain)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: d.label))
                .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
                .accessibilityIdentifier("\(id)-\(d.id)")
                // (outermost: the element made above is the one that is dimmed)
                .widens(armed: !widening || armed)
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("How long")
    }
}

/// Deny and Allow at the bottom of a sheet: Deny left, Allow right, equal
/// width; stacked with Allow below at accessibility sizes. Allow is the
/// primary button, Deny the quiet one, always (D250); `warned` (the wider
/// grant) colours Allow as the danger it is — Deny is never promoted.
struct AgentDecisionBar: View {
    let deny: String
    let allow: String
    var allowSpoken: String = ""
    var warned = false
    /// The buttons' identifiers' prefix (a sheet over another names its own).
    var id = "approval"
    var armed: Bool
    var working: Bool
    /// Why nothing can be allowed now (the agent is stopped: off, paused,
    /// held, no agent): said in the place of Allow, and Deny is the filled
    /// button. "": Allow is there.
    var stopped: String = ""
    /// What holds Allow back for now ("Show all of the text to allow it"),
    /// said above the buttons; "" none. `onNote`: the words are the press that does it.
    var note: String = ""
    var onNote: (() -> Void)?
    /// A warning above the buttons, in xbin's words — a start that would
    /// begin signed out (D267); "" none.
    var banner: String = ""
    /// Allow is the secondary choice (starting signed out: the sheet's own
    /// words for it, never the ordinary primary).
    var quietAllow = false
    /// "Ask for changes…" beside Deny (D269): its field is open; nil, no
    /// such control (a Try again, an xbind that takes no words).
    var askOpen = false
    var onAsk: (() -> Void)?
    let onDeny: () -> Void
    let onAllow: () -> Void
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.agentLowSheet) private var low
    /// A full touch target that grows with the text — to a point: at the
    /// largest sizes two stacked buttons must still leave the sheet its words.
    @ScaledMetric private var scaled: CGFloat = 44
    private var height: CGFloat { min(scaled, low ? 52 : 76) }

    var body: some View {
        let layout = typeSize.isAccessibilitySize && !low ? AnyLayout(VStackLayout(spacing: 8)) : AnyLayout(HStackLayout(spacing: 10))
        Group {
            if stopped.isEmpty {
                VStack(spacing: 6) {
                    if !banner.isEmpty {
                        Label { Text(verbatim: banner).font(.callout).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true) }
                            icon: { Image(systemName: "exclamationmark.triangle").foregroundStyle(XbinColor.warn) }
                            .padding(8)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(XbinColor.warnBackground, in: .xbinPlate)
                            .dynamicTypeSize(...DynamicTypeSize.accessibility2)
                            .accessibilityElement(children: .combine)
                            .accessibilityIdentifier("\(id)-signed-out")
                    }
                    if !note.isEmpty, let onNote {
                        Button(action: onNote) {
                            Text(verbatim: note).font(.callout.weight(.semibold)).multilineTextAlignment(.trailing).fixedSize(horizontal: false, vertical: true)
                                .frame(maxWidth: .infinity, minHeight: 36, alignment: .trailing)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain).foregroundStyle(XbinColor.accentText)
                        .dynamicTypeSize(...DynamicTypeSize.accessibility2)
                        .accessibilityIdentifier("\(id)-note")
                    } else if !note.isEmpty {
                        Text(verbatim: note).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .trailing).multilineTextAlignment(.trailing)
                            // (chrome, like the trusted bar: at the largest sizes the text it is about keeps the room)
                            .dynamicTypeSize(...DynamicTypeSize.accessibility2)
                            .accessibilityIdentifier("\(id)-note")
                    }
                    if let onAsk { askRow(onAsk) }
                    layout {
                        denyButton
                        allowButton
                    }
                }
            } else {
                // why nothing can be allowed, the whole width, and Deny under it (and its words: denying is never held)
                VStack(spacing: 8) {
                    stoppedLine
                    if let onAsk { askRow(onAsk) }
                    denyButton
                }
            }
        }
        // (at the largest sizes a button's words no longer fitted its line: "Apply 1 chan…"; in a low sheet the words
        // it is about keep the room)
        .dynamicTypeSize(...(low ? DynamicTypeSize.xxxLarge : .accessibility3))
        .padding(.horizontal, 14).padding(.vertical, 10)
        .frame(maxWidth: .infinity)
        .background(XbinColor.surface, ignoresSafeAreaEdges: .bottom)
        .overlay(alignment: .top) { Rectangle().fill(XbinColor.border).frame(height: 1) }
    }

    /// "Ask for changes…", the quiet control on Deny's side.
    private func askRow(_ toggle: @escaping () -> Void) -> some View {
        HStack {
            AgentAskChanges(open: askOpen, id: id, disabled: working, toggle: toggle)
            Spacer(minLength: 0)
        }
    }

    @ViewBuilder private var denyButton: some View {
        let b = Button(action: onDeny) { Text(verbatim: deny).frame(maxWidth: .infinity, minHeight: height) }
            .disabled(working)
        // the quiet one — the filled one only where nothing can be allowed and it is the sheet's one button
        Group { if !stopped.isEmpty { b.xbinPrimary() } else { b.xbinSecondary() } }
            .accessibilityIdentifier("\(id)-deny")
    }

    /// Where Allow would be: why it isn't, in xbin's words — never a button.
    private var stoppedLine: some View {
        Label { Text(verbatim: stopped).font(.callout).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true) }
            icon: { Image(systemName: "pause.circle").foregroundStyle(XbinColor.warn) }
            .padding(8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(XbinColor.warnBackground, in: .xbinPlate)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("\(id)-stopped")
    }

    @ViewBuilder private var allowButton: some View {
        let b = Button {
            // Not armed: the tap does nothing (it may have been meant for
            // what the sheet covered a moment ago).
            if armed, !working { onAllow() }
        } label: {
            Text(verbatim: allow).multilineTextAlignment(.center).frame(maxWidth: .infinity, minHeight: height)
        }
        .disabled(!armed || working)
        .accessibilityLabel(Text(verbatim: allowSpoken.isEmpty ? allow : allowSpoken))
        Group { if warned { b.xbinPrimary().tint(XbinColor.danger) } else if quietAllow { b.xbinSecondary() } else { b.xbinPrimary() } }
            .accessibilityIdentifier("\(id)-allow")
    }
}

/// The approval of one request.
struct AgentApprovalSheet: View {
    let workspace: WorkspaceModel
    let id: String

    @Environment(SceneModel.self) private var scene
    @Environment(\.scenePhase) private var phase
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var request: DelegateRequest?
    @State private var loaded = false
    @State private var choice: GrantChoice.ID = .once
    @State private var duration = ""
    @State private var arming = AgentArming()
    /// What widens the grant (a standing choice, a longer duration) is armed
    /// like Allow — but not re-armed by a change of the choice itself.
    @State private var widen = AgentArming()
    @State private var working = false
    @State private var problem: String?
    @State private var wider = false
    @State private var showAll = false
    @State private var showAllBrief = false
    /// Counts the foot's presses for it: the text comes into view.
    @State private var toText = 0
    private static let text = "approval-text"
    /// A start's coding agent, model and mode as the person picks them here
    /// (D250, the app's since D253); nil for anything but a start.
    @State private var pick: StartPick?
    /// A start's own "Use my … sign-in for this session", ticked (D267, the
    /// app's since D266): never by default, never remembered; another coding
    /// agent picked, or a continue, unticks it (the offer is that agent's).
    @State private var signinTick = false
    /// "Start without my sign-in" (D268): the person starts it without the
    /// sign-in its Start would accept — reset with the coding agent picked
    /// (the offer is that agent's), a continue, another request.
    @State private var without = false
    /// "Ask for changes…" (D269): nil closed, else the words so far.
    @State private var note: String?
    /// A message's end has been on screen (the whole-text rule, D253).
    @State private var reachedEnd = false
    /// An end's sessions the person unticked, by id (D321): every one starts
    /// ticked; reset with another request, or one read again.
    @State private var kept: Set<String> = []
    /// A start on several tiles: the request as it first came (its rows
    /// stand while `request` is read again for the ticks left), the tiles
    /// unticked, the ones `request` was read for, the rows that have been on
    /// screen, and "Trust these tiles" chosen.
    @State private var whole: DelegateRequest?
    @State private var off: Set<String> = []
    @State private var drawnFor: [String] = []
    /// Reading it for them failed: `problem` says why.
    @State private var unread = false
    @State private var seenTiles: Set<String> = []
    @State private var trusts = false
    /// A 409's refusal: the agent stopped while the sheet was open.
    @State private var refusal = ""
    /// Where a request that no longer waits was decided ("on the web",
    /// "from a notification on this iPhone", D241).
    @State private var place = ""

    /// Why nothing can be allowed now ("" when it can): xbind's 409, else the state.
    private var stop: String { refusal.isEmpty ? DelegationWords.stopRefusal(workspace.agent.state) : refusal }

    /// What this workspace's xbind takes (D253): what the sheet sends it.
    private var takes: Set<String> { workspace.agent.takes }

    /// The saved sign-in this start's Start accepts here (D268): its warning
    /// is drawn — not where the tile asks for its trust, a line this app
    /// doesn't draw (the web's sheet's): from here such a start runs without it.
    private func accepts(_ r: DelegateRequest, _ p: StartPick) -> StartWords.SigninWith? {
        guard r.isDecidable, let sw = StartWords.signinWith(r, pick: p, takes: takes), !asksTrust(r, sw) || trusts else { return nil }
        return sw
    }

    /// The sign-in waits for the person's trust: in one tile (a line the web's sheet has), or in the
    /// tiles of a start on several (asked here).
    private func asksTrust(_ r: DelegateRequest, _ sw: StartWords.SigninWith) -> Bool { sw.trust != nil || SeveralWords.trust(picked(r)) != nil }

    /// The start as decided here goes without the sign-in its Start would
    /// accept: its person started it without, or its tile asks a trust this
    /// app doesn't draw (`signin: false`, said — the sheet says it runs without).
    private func startsWithout(_ r: DelegateRequest) -> Bool {
        guard let pick, let sw = StartWords.signinWith(r, pick: pick, takes: takes) else { return false }
        return without || (asksTrust(r, sw) && !trusts)
    }

    // MARK: On several tiles

    /// The question about tiles others can change, where this start asks it.
    private func homeAsked(_ r: DelegateRequest) -> SeveralWords.Trust? {
        SeveralWords.asksHome(r, continuing: continues) ? SeveralWords.trust(picked(r)) : nil
    }

    /// The rows; none for a start on one tile, or anything else.
    private var tileRows: [SeveralWords.Tile] { (whole ?? request).map(SeveralWords.tiles) ?? [] }
    private var continues: Bool { request.map { r in pick.map { StartWords.startView(r, $0).continuing } ?? false } ?? false }
    /// The tiles still ticked.
    private var tilesLeft: [String] { SeveralWords.left(tileRows, without: off, continuing: continues) }
    /// Why the tiles hold Allow back ("" they don't).
    private var tilesHold: String {
        guard tileRows.count > 1 else { return "" }
        if unread { return SeveralWords.unread }
        return drawnFor != tilesLeft ? SeveralWords.reading : tileRows.allSatisfy { seenTiles.contains($0.tile) } ? "" : SeveralWords.unseen
    }

    /// The request as it came, every tile of it ticked (tried again: those it was allowed for).
    private func take(_ r: DelegateRequest?) {
        request = r
        whole = r
        off = r.flatMap { $0.isDecidable ? workspace.agent.takenOut[$0.id] : nil } ?? [] // (what was taken out stays out when the sheet is opened again)
        drawnFor = r.map(SeveralWords.tiles)?.map(\.tile) ?? []
        unread = false
        seenTiles = []
        trusts = false
    }

    /// Reads the start again for the tiles left: its models, its network, its home and its text are theirs.
    private func redraw() async {
        let want = tilesLeft
        guard want.count > 0, want != drawnFor, let r = request, r.isDecidable else { return }
        arming.disarm()
        unread = false
        let (next, why) = await workspace.agent.request(id, tiles: want)
        guard want == tilesLeft else { return } // (another tick since: its own answer comes)
        unread = next == nil
        guard let next else { problem = why; return } // (Allow waits: the foot's press, or another tick, asks again)
        problem = nil
        if let p = pick { pick = StartWords.repick(p, next) }
        request = next
        drawnFor = want
        arming.arm()
    }

    var body: some View {
        VStack(spacing: 0) {
            AgentTrustedBar(title: "XBIN: APPROVAL", asking: workspace.userLabel, position: position) { scene.agentReview = nil }
            if let r = request {
                ScrollViewReader { at in
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) { content(r) }
                        // (the trust answer changes the sign-in's row over it: at once, no choice sliding over the other)
                        .animation(nil, value: trusts)
                        .padding(.horizontal, 14).padding(.vertical, 14)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .onChange(of: toText) { _, _ in withAnimation(.snappy) { at.scrollTo(Self.text, anchor: .top) } }
                }
                if r.isDecidable { buttons(r) } else { doneBar }
            } else if loaded {
                AgentStateView(title: "Nothing to approve", text: AgentNoticeWords.gone404, more: "", retry: nil)
                doneBar
            } else {
                ProgressView().controlSize(.large).frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(XbinColor.background)
        .presentationDetents([.large])
        .modifier(GrantSheetSizing())
        .presentationDragIndicator(.hidden)
        .interactiveDismissDisabled(working)
        .task(id: id) {
            take(await workspace.agent.request(id))
            pick = request.flatMap { $0.kind == .session ? StartWords.pickOf($0) : nil }
            signinTick = false
            without = false
            note = nil
            kept = []
            loaded = true
            if let r = request {
                await workspace.agent.readSignInNames(for: [StartWords.signInIdOf(r), pick.map { StartWords.tickableSignIn(r, pick: $0, takes: takes) } ?? "",
                                                            pick.flatMap { StartWords.signinWith(r, pick: $0, takes: takes)?.id } ?? ""])
            }
            if let r = request, !r.isDecidable { place = await AgentNotifications.shared.placeOf(r, in: workspace) }
            duration = AgentChoices.duration(for: choice)
            arming.arm(settle: 0.4) // the sheet's own slide comes first
            widen.arm(settle: 0.4)
        }
        .onChange(of: phase) { _, p in
            if p == .active { arming.arm(); widen.arm() } else { arming.disarm(); widen.disarm() }
        }
        .onChange(of: choice) { _, c in
            duration = AgentChoices.duration(for: c)
            arming.arm()
        }
        // (what Allow means changed with the duration too — and with a start's pick)
        .onChange(of: duration) { _, _ in arming.arm() }
        .onChange(of: pick) { old, new in
            // the sign-in offered is that coding agent's: another one picked, a continue or a new session, unticks it
            if old?.harness != new?.harness || old?.cont != new?.cont {
                signinTick = false
                without = false // (the sign-in its Start accepts is that coding agent's: D268)
                widen.arm() // (its line is another one now: it waits again before it can be ticked)
            }
            arming.arm()
        }
        .onChange(of: signinTick) { _, _ in arming.arm() }
        // an end's ticks: what Allow sends changed under it — it waits again (the web's toggle re-arms)
        .onChange(of: kept) { _, _ in arming.arm() }
        // the tiles left: the start is another one, read again before it can be allowed; the trust answer is what Allow sends
        .task(id: tilesLeft) { await redraw() }
        .onChange(of: off) { _, o in if let r = whole { workspace.agent.takenOut[r.id] = o.isEmpty ? nil : o } }
        .onChange(of: trusts) { _, _ in arming.arm() }
        // started without the sign-in, or with it again: what Start sends changed — it waits again (D268)
        .onChange(of: without) { _, _ in arming.arm() }
        // Something covers the sheet: nothing under it is armed.
        .onChange(of: wider) { _, up in
            if up { arming.disarm(); widen.disarm() } else { arming.arm(); widen.arm() }
        }
        .sheet(isPresented: $wider) {
            if let r = request {
                AgentWiderSheet(workspace: workspace, request: r, duration: $duration, stopped: DelegationWords.stopLine(stop)) { ok in
                    wider = false
                    if ok { send(r, choice: .tile) }
                }
            }
        }
    }

    /// "1 of 3" among what waits.
    private var position: String {
        let pending = workspace.agent.requests
        guard pending.count > 1, let i = pending.firstIndex(where: { $0.id == id }) else { return "" }
        return "\(i + 1) of \(pending.count)"
    }

    @ViewBuilder private func content(_ r: DelegateRequest) -> some View {
        // a start's heading says whether it continues a session or is tried again (the web's sheetHeading)
        let h = r.kind == .session && r.isDecidable ? whole.flatMap { SeveralWords.heading($0, left: tilesLeft.count, continuing: continues) } ?? StartWords.sheetHeading(r, StartWords.startView(r, pick ?? StartWords.pickOf(r))) : StartWords.sheetHeading(r)
        Text(AgentReveal.heading(h)) // a tile's or a tool's name is never drawn as it came (reveal)
            .accessibilityLabel(Text(verbatim: DelegationWords.revealed(h.plain)))
            .accessibilityAddTraits(.isHeader)
            .accessibilityIdentifier("approval-heading")
        if !r.isDecidable {
            Label { Text(verbatim: r.kind == .unknown ? DelegationWords.unknownState.text : DelegationWords.settled(r)) } icon: { Image(systemName: "info.square") }
                .font(.callout.weight(.semibold))
                .accessibilityIdentifier("approval-settled")
            if !place.isEmpty {
                Text(verbatim: "Already decided \(place).").font(.callout).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("approval-decided-where")
            }
        }
        if r.isPending, r.kind == .unknown { // a kind this app can't show (a newer xbind's): decided on the web
            Label { Text(verbatim: DelegationWords.unknownKindOnWeb) } icon: { Image(systemName: "info.square") }
                .font(.callout.weight(.semibold))
                .accessibilityIdentifier("approval-unknown-kind")
        }
        if r.preview["readWeb"]?.boolValue == true { AgentReadWebBanner() }
        if let line = r.replaces?.line, !line.isEmpty { AgentReplacesBanner(line: line) }
        // (on several tiles what it is for comes first: the rows say what of it each tile is)
        let first = tileRows.count > 1 && !r.summary.isEmpty
        if first { AgentQuote(label: "The agent's own words, not checked by xbin", text: r.summary) }
        switch r.kind {
        case .session: sessionRows(r)
        case .message: messageRows(r)
        case .call, .template: callRows(r)
        case .web, .mcp: AgentNetRows(request: r)
        case .end: endRows(r)
        case .unknown: EmptyView() // a newer xbind's kind: said above, never decided here
        }
        if !r.summary.isEmpty, !first { AgentQuote(label: "The agent's own words, not checked by xbin", text: r.summary) }
        if r.kind == .call || r.kind == .mcp, r.isPending { choices(r) }
        if let problem {
            Label { Text(verbatim: problem) } icon: { Image(systemName: "exclamationmark.octagon") }
                .font(.callout).foregroundStyle(XbinColor.danger)
                .accessibilityIdentifier("approval-problem")
        }
        FactsRow(footer(r)).font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted)
    }

    /// When it was asked and when it expires, and whether such a request is
    /// asked every time: each fact its own element (the web sheet's foot).
    private func footer(_ r: DelegateRequest) -> [String] {
        let asked = DelegationWords.asked(created: r.created, expires: r.isPending ? r.expires : nil)
        if r.kind == .call || r.kind == .mcp { return asked }
        return asked + ["asked every time"]
    }

    // MARK: A tile call, a tile's creation

    @ViewBuilder private func callRows(_ r: DelegateRequest) -> some View {
        let t = DelegationWords.tile(r)
        let sends = DelegationWords.sends(r, all: showAll)
        VStack(alignment: .leading, spacing: 0) {
            if r.kind == .call {
                ApprovalRow(label: "Tile") {
                    Text(AgentReveal.attributed(t.name, font: .body.weight(.semibold)))
                    AgentTilePlace(path: t.path, org: t.org)
                    let level = DelegationWords.levelWords(r.preview["level"]?.stringValue ?? "")
                    if !level.isEmpty { Text(verbatim: level).font(.caption).foregroundStyle(XbinColor.muted) }
                }
            }
            ApprovalRow(label: "Action") {
                Text(verbatim: "\(r.method) \(r.target)").font(XbinFont.code).textSelection(.enabled)
                    .accessibilityLabel(Text(verbatim: "\(r.method) \(r.target)"))
            }
            ApprovalRow(label: "Sends") {
                if !sends.text.isEmpty {
                    AgentHiddenNote(text: r.body)
                    Text(AgentReveal.attributed(sends.clipped ? sends.text + "…" : sends.text, font: XbinFont.code))
                        .textSelection(.enabled)
                        .padding(8).frame(maxWidth: .infinity, alignment: .leading)
                        .background(XbinColor.surface2, in: .xbinPlate)
                        .id(Self.text)
                    if sends.clipped { Button("Show all") { showAll = true }.font(.caption).accessibilityIdentifier("approval-show-all") }
                }
                Text(verbatim: sends.note).font(.caption).foregroundStyle(XbinColor.muted)
                if sends.binary {
                    Label("Allowing this allows bytes nobody could read.", systemImage: "exclamationmark.triangle")
                        .font(.caption.weight(.semibold)).foregroundStyle(XbinColor.warn)
                }
            }
            if r.kind == .call {
                ApprovalRow(label: "Undo") { Text(AgentReveal.attributed(DelegationWords.undoWords(r), font: .callout)) }
            }
        }
    }

    /// The three ways to allow: radio rows, Once first; the third is WIDER.
    @ViewBuilder private func choices(_ r: DelegateRequest) -> some View {
        let all = DelegationWords.grantChoices(r)
        VStack(alignment: .leading, spacing: 6) {
            Text("Allow").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
            ForEach(all) { c in
                // Once narrows and is never held; a standing choice widens.
                let widening = AgentWidening.widens(from: choice, to: c.id)
                Button {
                    if AgentWidening.takes(widening: widening, armed: widen.armed) { choice = c.id }
                } label: {
                    HStack(alignment: .top, spacing: 10) {
                        Image(systemName: choice == c.id ? "smallcircle.filled.circle" : "circle")
                            .foregroundStyle(choice == c.id ? XbinColor.accent : XbinColor.muted)
                        VStack(alignment: .leading, spacing: 2) {
                            // (the tag under the words at accessibility sizes: neither is cut)
                            let row = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4)) : AnyLayout(HStackLayout(spacing: 6))
                            row {
                                Text(verbatim: c.label).font(.body.weight(.semibold)).multilineTextAlignment(.leading)
                                if c.wider { AgentTag(text: "WIDER", symbol: "exclamationmark.triangle", tone: "warn") }
                            }
                            Text(verbatim: c.text).font(.caption).foregroundStyle(XbinColor.muted).multilineTextAlignment(.leading)
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(10)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    .background(choice == c.id ? XbinColor.selection : XbinColor.surface, in: .xbinPlate)
                    .overlay { RoundedRectangle.xbinPlate.strokeBorder(choice == c.id ? XbinColor.accent : XbinColor.border, lineWidth: 1) }
                }
                .buttonStyle(.plain)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: "\(c.label)\(c.wider ? ", wider" : ""). \(c.text)"))
                .accessibilityAddTraits(choice == c.id ? [.isButton, .isSelected] : .isButton)
                .accessibilityIdentifier("approval-choice-\(c.id.rawValue)")
                .widens(armed: !widening || widen.armed)
            }
            if choice == .call || choice == .tool {
                AgentDurationPicker(duration: $duration, armed: widen.armed, id: "approval-duration")
            }
        }
    }

    // MARK: A tile agent's start

    /// The start as picked so far (the request itself without choices).
    private func picked(_ r: DelegateRequest) -> DelegateRequest {
        guard r.kind == .session, let pick else { return r }
        return StartWords.picked(r, pick)
    }

    @ViewBuilder private func sessionRows(_ r: DelegateRequest) -> some View {
        let p = pick ?? StartWords.pickOf(r)
        let v = StartWords.startView(r, p)
        let s = DelegationWords.sessionRows(StartWords.picked(r, p))
        let t = DelegationWords.tile(r)
        let several = tileRows, trust = homeAsked(r)
        if let cont = v.cont, r.isDecidable { AgentContinueChoice(cont: cont, continuing: v.continuing, signInName: workspace.agent.signInName(cont.signInId),
                                                                  signInRefused: workspace.agent.signInRefused(cont.signInId)) { yes in
            pick = StartWords.contChoice(p, r, yes)
        } }
        if several.count > 1 {
            AgentTileRows(rows: several, adds: SeveralWords.adds(r), without: off, continuing: v.continuing,
                          toggle: r.isDecidable && !working ? { t in if off.remove(t) == nil { off.insert(t) } } : nil,
                          seen: r.isDecidable ? { seenTiles.insert($0) } : nil)
        }
        VStack(alignment: .leading, spacing: 0) {
            if !v.pickers.isEmpty, r.isDecidable {
                // the person's pick (D250, D253): each picker, where its value came from, the mode's chip and line
                ForEach(v.pickers) { pk in
                    AgentPickerRow(picker: pk, modeChip: pk.id == "mode" ? v.modeChip : "", fact: pk.id == "mode" ? v.fact : "") { value in
                        pick = StartWords.choose(p, r, field: pk.id, value: value)
                    }
                }
                if v.remember.shown {
                    AgentRememberRow(label: v.remember.label, note: v.remember.note, on: p.remember) { on in
                        var next = p
                        next.remember = on
                        pick = next
                    }
                }
            } else if !v.continuing {
                // The mode leads: it is what stands between the brief and a change.
                ApprovalRow(label: "Mode") {
                    AgentTag(text: s.modeTag).accessibilityIdentifier("approval-mode-chip")
                    Text(verbatim: s.modeText).font(.callout)
                    if !s.resumed.isEmpty { // a bypass mode it ran in last, not taken (D251 review M2)
                        Text(verbatim: s.resumed).font(.callout).foregroundStyle(XbinColor.danger).accessibilityIdentifier("approval-resumed")
                    }
                    if !s.modeName.isEmpty { Text(verbatim: s.modeName).font(XbinFont.code).foregroundStyle(XbinColor.muted) }
                }
            }
            if several.count < 2 {
                ApprovalRow(label: "Tile") {
                    Text(AgentReveal.attributed(t.name, font: .body.weight(.semibold)))
                    AgentTilePlace(path: t.path, org: t.org)
                }
            }
            if v.pickers.isEmpty, !v.continuing {
                ApprovalRow(label: "Coding agent") { Text(verbatim: s.agent).font(.callout) }
            }
            if !s.signIn.isEmpty, !v.continuing {
                // what the session runs on, in xbin's words (D230) — the coding agent PICKED's offer: where its Start accepts
                // the sign-in it names (D268), the red warning and the quiet "Start without my sign-in"; a start an older
                // xbind filed goes in only by the person's tick, here where xbind asks no trust (D267), on the web's sheet
                // where it does
                let tick = r.isDecidable ? StartWords.tickableSignIn(r, pick: p, takes: takes) : ""
                let ps = StartWords.picked(r, p).session
                if let sw = accepts(r, p) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(verbatim: "Sign-in").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                        AgentSignInWarning(words: StartWords.offerWords(name: sw.name, without: ps["signIn"]?.stringValue ?? ""),
                                           name: workspace.agent.signInName(sw.id), refused: workspace.agent.signInRefused(sw.id),
                                           without: without, optOut: { without = $0 })
                    }
                    .padding(.vertical, 8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .overlay(alignment: .bottom) { Rectangle().fill(XbinColor.border).frame(height: 1) }
                    .accessibilityElement(children: .contain)
                    .accessibilityIdentifier("approval-signin")
                } else if !tick.isEmpty {
                    let who = ps["providerName"]?.stringValue ?? ps["provider"]?.stringValue ?? ""
                    ApprovalRow(label: "Sign-in") {
                        AgentSignInTick(words: StartWords.offerWords(name: who, without: ps["signIn"]?.stringValue ?? ""),
                                        name: workspace.agent.signInName(tick), refused: workspace.agent.signInRefused(tick),
                                        on: signinTick, armed: widen.armed) { signinTick = $0 }
                    }
                    .accessibilityIdentifier("approval-signin")
                } else {
                    ApprovalRow(label: "Sign-in") {
                        Text(verbatim: s.signIn).font(.callout)
                        if !s.signInHolds.isEmpty { Text(verbatim: s.signInHolds).font(.callout).foregroundStyle(XbinColor.muted) }
                        // a saved sign-in on a tile not only theirs is a line ticked on the web, with the tile's trust line:
                        // from here the session has none
                        if !s.signInTrust.isEmpty, trust == nil {
                            if !s.signInTrustWhose.isEmpty { Text(verbatim: s.signInTrustWhose).font(.callout.weight(.semibold)) }
                            Text(verbatim: s.signInTrust).font(.callout).foregroundStyle(XbinColor.muted)
                        }
                        // signed out with nothing saved: the app has no sign-in of its own to offer here (D267)
                        if StartWords.picked(r, p).session["signIn"]?.stringValue == "needed", s.signInTrust.isEmpty {
                            Text(verbatim: DelegationWords.signInOnWeb).font(.callout).foregroundStyle(XbinColor.muted)
                        }
                    }
                    .accessibilityIdentifier("approval-signin")
                }
            }
            if let trust, r.isDecidable {
                AgentTrustRows(trust: trust, trusted: trusts, armed: widen.armed) { trusts = $0 }
            } else if !s.home.isEmpty, !v.continuing {
                // which home it has (D255): a fact — the choice is the web's sheet's Home line; allowed here, a start on a
                // tile not trusted has the tile's fresh home
                ApprovalRow(label: "Home") { Text(verbatim: s.home).font(.callout) }
                    .accessibilityIdentifier("approval-home")
            }
            if !v.continuing { // (a new start's: a continued session keeps its own, which its chips say)
                ApprovalRow(label: "Network") { Text(verbatim: s.network).font(.callout) }
                ApprovalRow(label: "Other tiles") { Text(verbatim: s.others).font(.callout) }
            }
        }
        // (the box: the text above xbin's standing lines where xbind marked them, D270 — the lines one closed element under it)
        let brief = DelegationWords.briefShown(s, all: showAllBrief), long = DelegationWords.lengthNote(brief)
        let left = SeveralWords.leftOut(r)
        VStack(alignment: .leading, spacing: 4) {
            Text(verbatim: "What it will be told, \(StartWords.Sheet.sent)").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
            if !s.briefBy.isEmpty { Text(verbatim: s.briefBy).font(.caption).accessibilityIdentifier("approval-brief-by") }
            AgentHiddenNote(text: s.brief)
            Text(AgentReveal.attributed(s.brief.isEmpty ? "Nothing: it starts without a first message." : brief.clipped ? brief.box + "…" : brief.box, font: XbinFont.code))
                .textSelection(.enabled)
                .padding(8).frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.surface2, in: .xbinPlate)
            if !long.isEmpty { Text(verbatim: long).font(.caption).foregroundStyle(XbinColor.muted) }
        }
        .id(Self.text)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("approval-brief")
        AgentStandingLines(standing: brief.standing)
        if !left.isEmpty { AgentLeftOutLine(line: left) } // (its last line)
        if brief.clipped { Button("Show all") { showAllBrief = true }.font(.caption).accessibilityIdentifier("approval-brief-show-all") }
        AgentDetails(call: v.details)
        Text(verbatim: s.comes).font(.callout).foregroundStyle(XbinColor.muted)
    }

    // MARK: A message to a tile agent

    /// A message to a tile agent that acts without asking (D250; decided
    /// here since D253): the whole text, sent exactly so, once — one plain
    /// approval, the session's facts as chips (D251).
    @ViewBuilder private func messageRows(_ r: DelegateRequest) -> some View {
        let m = StartWords.messageView(r)
        let t = DelegationWords.tile(r)
        let text = DelegationWords.clipText(m.text, all: showAll)
        VStack(alignment: .leading, spacing: 0) {
            if r.tiles.count > 1 {
                ApprovalRow(label: SeveralWords.legend) { Text(AgentReveal.attributed(r.tiles.joined(separator: ", "), font: XbinFont.code)) }
            } else {
                ApprovalRow(label: "Tile") {
                    Text(AgentReveal.attributed(t.name, font: .body.weight(.semibold)))
                    Text(AgentReveal.attributed(t.path, font: XbinFont.code)).foregroundStyle(XbinColor.muted)
                }
            }
            AgentLabelledChips(label: StartWords.Sheet.agentRow, chips: m.agent, signInName: workspace.agent.signInName(m.signInId),
                               signInRefused: workspace.agent.signInRefused(m.signInId))
                .accessibilityIdentifier("approval-message-agent")
        }
        VStack(alignment: .leading, spacing: 4) {
            Text(verbatim: "\(StartWords.Sheet.messageRow), \(StartWords.Sheet.sentOnce)").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
            AgentHiddenNote(text: m.text)
            Text(AgentReveal.attributed(text.clipped ? text.text + "…" : text.text, font: XbinFont.code))
                .textSelection(.enabled)
                .padding(8).frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.surface2, in: .xbinPlate)
            if text.clipped { Text(verbatim: DelegationWords.clipNote(text)).font(.caption).foregroundStyle(XbinColor.muted) }
        }
        .id(Self.text)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("approval-message")
        if text.clipped {
            Button("Show all") { showAll = true; reachedEnd = false }.font(.caption).accessibilityIdentifier("approval-message-show-all")
        } else {
            // the end of the text: once it has been in view, all of it has been on screen (the whole-text rule, D253)
            Color.clear.frame(height: 1)
                .onScrollVisibilityChange(threshold: 0.5) { seen in if seen { reachedEnd = true } }
                .accessibilityHidden(true)
        }
        Text(verbatim: m.why).font(.callout).foregroundStyle(XbinColor.muted)
        AgentDetails(call: "\(r.method) \(r.target)")
    }

    // MARK: An end of the person's sessions

    /// Each session the end names (xbind's preview, D321): a line of its own
    /// — what it is, its name quoted, where, since when, last active, whether
    /// it works or waits for you, each a fact of its own — and a tick, every
    /// one ticked; unticking keeps it. A decided end shows the ticks as its
    /// person left them, read-only.
    @ViewBuilder private func endRows(_ r: DelegateRequest) -> some View {
        let rows = EndWords.rows(r)
        let open = r.isPending
        let left = open ? kept : EndWords.keptOf(r)
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: EndWords.group).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                .accessibilityAddTraits(.isHeader)
            ForEach(rows) { row in
                AgentEndLine(row: row, on: !left.contains(row.id), enabled: open && !working) { on in
                    if on { kept.remove(row.id) } else { kept.insert(row.id) }
                }
            }
            Text(verbatim: EndWords.fact).font(.callout).foregroundStyle(XbinColor.muted)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("approval-end-fact")
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("approval-ends")
    }

    // MARK: Deciding

    private func buttons(_ r: DelegateRequest) -> some View {
        let v = r.kind == .session ? StartWords.startView(r, pick ?? StartWords.pickOf(r)) : nil
        // a start that would begin signed out (D267): said above the buttons, and starting so is the secondary choice, in
        // its own words — started without the sign-in its Start would accept (D268), the words for that
        let off = startsWithout(r)
        let out = stop.isEmpty ? StartWords.signedOutStart(r, pick: pick, signinTicked: ticked(r), without: off, takes: takes) : ""
        // an end's Allow follows its ticks, and nothing ticked is nothing to allow (D321)
        let ends = r.kind == .end ? EndWords.ticked(r, kept: kept).count : -1
        let label = !out.isEmpty ? StartWords.SignedOut.start : r.isRetryable ? DelegationWords.tryAgain : ends >= 0 ? EndWords.label(ends)
            : v?.label ?? DelegationWords.allowLabel(r, choice: choice)
        let held = unread(r) || ends == 0 || !tilesHold.isEmpty
        // an older xbind that couldn't hold this to what the sheet shows: declined here, never sent otherwise (D253)
        let older = StartWords.olderRefusal(r, pick: pick, takes: takes)
        // "Ask for changes…" (D269): a request's, never a Try again's — where this xbind takes the words
        let asks = r.isPending && workspace.agent.takesNote
        return VStack(spacing: 0) {
            if asks, note != nil {
                AgentNoteBox(text: Binding(get: { note ?? "" }, set: { note = $0 }), label: DecideWords.Note.deny, working: working) { words in deny(r, note: words) }
                    .padding(.horizontal, 14).padding(.vertical, 8)
                    .background(XbinColor.surface)
                    .overlay(alignment: .top) { Rectangle().fill(XbinColor.border).frame(height: 1) }
            }
            AgentDecisionBar(deny: "Deny", allow: label,
                             allowSpoken: v != nil || r.kind == .message || r.kind == .end || !out.isEmpty ? label : DelegationWords.allowSpoken(r, choice: choice),
                             armed: arming.armed && !held && older.isEmpty, working: working,
                             stopped: DelegationWords.stopLine(stop),
                             note: !older.isEmpty ? older : ends == 0 ? EndWords.none
                                 : !tilesHold.isEmpty ? tilesHold
                                 : held && r.kind != .unknown ? (clipped(r) ? StartWords.Sheet.unread : StartWords.Sheet.reachEnd) : "",
                             onNote: !older.isEmpty || ends == 0 ? nil : unread ? { Task { await redraw() } }
                                 : tilesHold.isEmpty && clipped(r) ? { showAllOfIt(r) } : nil,
                             banner: out.isEmpty ? "" : off && StartWords.signinWith(r, pick: pick, takes: takes) != nil ? StartWords.SignedOut.without(out) : StartWords.SignedOut.line(out),
                             quietAllow: !out.isEmpty,
                             askOpen: note != nil, onAsk: asks ? { note = note == nil ? "" : nil } : nil,
                             onDeny: { deny(r) },
                             onAllow: {
                                 // The wider grant is never one tap: its own sheet, Go back first.
                                 if r.kind == .call, choice == .tile { wider = true } else { send(r, choice: choice) }
                             })
        }
    }

    /// The start's own sign-in line is ticked, and xbind offers it as the
    /// sheet shows it now (StartWords.tickableSignIn).
    private func ticked(_ r: DelegateRequest) -> Bool {
        guard signinTick, let pick else { return false }
        return !StartWords.tickableSignIn(r, pick: pick, takes: takes).isEmpty
    }

    /// The text an approval sends or binds (a start's brief, a message, a
    /// call's or a new tile's body, a page's address, a tool's arguments) as
    /// this sheet shows it now: the part on screen, and whether it is
    /// clipped. A page's address and a tool's arguments are shown whole.
    private func onScreen(_ r: DelegateRequest) -> (text: String, clipped: Bool) {
        switch r.kind {
        case .session:
            // (all of the brief once the text above xbin's standing lines is whole: the lines are drawn with it — D270)
            let c = DelegationWords.briefShown(DelegationWords.sessionRows(picked(r)), all: showAllBrief)
            return (c.text, c.clipped)
        case .message:
            let c = DelegationWords.clipText(StartWords.messageView(r).text, all: showAll)
            return (c.text, c.clipped)
        case .call, .template:
            let c = DelegationWords.sends(r, all: showAll)
            return (c.binary ? "" : c.text, c.clipped)
        case .web: return (DelegationWords.webOf(r).url, false)
        case .mcp: return (DelegationWords.mcpOf(r).arguments, false)
        case .end, .unknown: return ("", false) // (an end's lines are drawn whole: it binds no text)
        }
    }

    /// The foot's "Show all of the text to allow it": all of it, and the text in view.
    private func showAllOfIt(_ r: DelegateRequest) {
        if r.kind == .session { showAllBrief = true } else { showAll = true; reachedEnd = false }
        toText += 1
    }

    private func clipped(_ r: DelegateRequest) -> Bool {
        switch r.kind {
        case .session, .message: return onScreen(r).clipped
        case .call, .template: return DelegationWords.sends(r, all: showAll).clipped
        default: return false
        }
    }

    /// A text is allowed only once all of it was on screen (D251 review H1):
    /// a brief or a body this sheet still clips holds Allow back until Show
    /// all; a message also until its end has been in view (D253).
    private func unread(_ r: DelegateRequest) -> Bool {
        switch r.kind {
        case .session, .call, .template: return clipped(r)
        case .message: return clipped(r) || !reachedEnd
        case .unknown: return true // nothing of it is shown here: never allowed here (D252)
        default: return false
        }
    }

    private var doneBar: some View {
        Button { scene.agentReview = nil } label: { Text("Done").frame(maxWidth: .infinity, minHeight: 44) }
            .xbinSecondary()
            .padding(.horizontal, 14).padding(.vertical, 10)
            .accessibilityIdentifier("approval-done")
    }

    private func send(_ r: DelegateRequest, choice: GrantChoice.ID) {
        working = true
        problem = nil
        // every kind: the pick, the start's own sign-in tick, and the text as it is on screen now (all of it, once Show
        // all) — xbind allows only all of it (D252, D266); a Try again only what a retry takes. The web's sheet and the
        // app's rows send the same (sheetBody, D253)
        let takes = workspace.agent.takes
        guard StartWords.olderRefusal(r, pick: pick, takes: takes).isEmpty else { working = false; return }
        if r.kind == .end {
            // exactly the sessions still ticked, and that the sheet showed each one (knows end) — nothing at all with
            // none ticked (D321; EndWords.approveBody, the web sheet's by vectors)
            guard let body = EndWords.approveBody(r, kept: kept) else { working = false; problem = EndWords.none; return }
            Task {
                let out = await workspace.agent.approve(id: r.id, body: body)
                working = false
                settle(out, allowed: true)
            }
            return
        }
        let start = r.kind == .session || r.kind == .message
        // a start whose Start accepts the sign-in it names (D268): the word and the sign-in shown — or signin: false,
        // started without it
        let base = start ? DelegationWords.approveBody(picked(r), choice: .once, signin: ticked(r), without: startsWithout(r), takes: takes)
            : DelegationWords.approveBody(r, choice: choice, duration: duration, takes: takes)
        var body = StartWords.sheetBody(r, pick: pick, onScreen: onScreen(r).text, base: base, takes: takes)
        if tileRows.count > 1 {
            guard tilesHold.isEmpty else { working = false; return }
            body = SeveralWords.answer(body, homeAsked(r), trusted: trusts)
            body = SeveralWords.body(body, left: tilesLeft, of: tileRows)
        }
        Task {
            let out = r.isRetryable ? await workspace.agent.retry(id: r.id, body: body)
                : await workspace.agent.approve(id: r.id, body: body, standing: !start && choice != .once)
            working = false
            settle(out, allowed: true)
        }
    }

    /// Deny — with `note`, "Deny and tell my agent" (D269): the person's words.
    private func deny(_ r: DelegateRequest, note words: String = "") {
        working = true
        problem = nil
        Task {
            let out = await workspace.agent.deny(r, note: words)
            working = false
            settle(out, allowed: false)
        }
    }

    private func settle(_ out: DelegateOutcome, allowed: Bool) {
        switch out {
        case .done:
            workspace.agent.takenOut[id] = nil
            if allowed { Haptics.settle() }
            next()
        case .gone(let why):
            // Decided elsewhere, expired or withdrawn meanwhile: show what it is now.
            problem = "It no longer waits: \(why)"
            Task { request = await workspace.agent.request(id) }
        case .failed(let why), .stepUp(let why, _):
            problem = why
        case .unseen:
            problem = "xbin wants this body approved as unseen bytes. Open it again."
        case .stopped(let why, _):
            // stopped meanwhile: the reason shows where Allow was, and nothing is sent again
            refusal = why
        case .changed(_, let why):
            // what the sheet showed changed since (D250 review L2): nothing was decided — read the request again, show
            // it as it is now (the picks, Show all and the delay start over), and say what changed, in xbind's words
            Task {
                guard let fresh = await workspace.agent.request(id) else { problem = "It no longer waits: \(why)"; return }
                take(fresh)
                pick = fresh.kind == .session ? StartWords.pickOf(fresh) : nil
                signinTick = false
                without = false
                showAll = false
                showAllBrief = false
                reachedEnd = false
                kept = []
                choice = .once
                problem = why
                arming.arm()
            }
        }
    }

    /// One request at a time: the next that waits shows after a decision.
    private func next() {
        if let n = workspace.agent.requests.first(where: { $0.id != id && $0.isPending }) {
            scene.agentReview = .request(n.id)
        } else {
            scene.agentReview = nil
        }
    }
}

/// A request or a proposal that replaced an earlier one in one step (D265):
/// xbind's sentence, as it is — never the agent's words, never markup.
struct AgentReplacesBanner: View {
    let line: String

    var body: some View {
        Label { Text(verbatim: line).font(.callout).fixedSize(horizontal: false, vertical: true) } icon: { Image(systemName: "arrow.triangle.2.circlepath") }
            .padding(10).frame(maxWidth: .infinity, alignment: .leading)
            .background(XbinColor.surface2, in: .xbinPlate)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("approval-replaces")
    }
}

/// One session an end names, as a tick (D321): what it is and its name —
/// someone's words, quoted and revealed — the tile, and each fact its own
/// element (started, last active, working or waits for you, opened by
/// another agent). The whole line is the tick's target; VoiceOver reads it
/// as one, selected while ticked. Re-ticking one is not held back: Allow
/// waits again after every change of the ticks (its sheet's `kept`).
struct AgentEndLine: View {
    let row: EndWords.Row
    let on: Bool
    var enabled = true
    let toggle: (Bool) -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    private var facts: [String] { row.parts + (row.by.isEmpty ? [] : [row.by]) }

    var body: some View {
        Button { if enabled { toggle(!on) } } label: {
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: on ? "checkmark.square.fill" : "square")
                    .foregroundStyle(on ? XbinColor.accent : XbinColor.muted)
                    .font(.title3)
                VStack(alignment: .leading, spacing: 3) {
                    let head = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2))
                                                            : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 6))
                    head {
                        Text(verbatim: row.kind).font(.body.weight(.semibold))
                        if !row.name.isEmpty { Text(AgentReveal.attributed("“\(row.name)”", font: .body)) }
                    }
                    if !row.tile.isEmpty { Text(AgentReveal.attributed(row.place, font: XbinFont.code)).foregroundStyle(XbinColor.muted) }
                    // each fact its own element, apart on one row or one under the other (no "·" in new UI)
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 12) { ForEach(facts, id: \.self) { fact($0).fixedSize() } }
                        VStack(alignment: .leading, spacing: 2) { ForEach(facts, id: \.self) { fact($0) } }
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(10)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .background(on ? XbinColor.selection : XbinColor.surface, in: .xbinPlate)
            .overlay { RoundedRectangle.xbinPlate.strokeBorder(on ? XbinColor.accent : XbinColor.border, lineWidth: 1) }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: ([row.kind] + (row.name.isEmpty ? [] : ["“\(DelegationWords.revealed(row.name))”"]) + [row.place] + facts)
            .filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityValue(Text(on ? "Ticked: it ends" : "Unticked: it stays open"))
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
        .accessibilityHint(enabled ? Text(on ? "Untick to keep this session open." : "Tick to end this session too.") : Text(verbatim: ""))
        .accessibilityIdentifier("approval-end-\(row.id)")
        .disabled(!enabled)
    }

    private func fact(_ f: String) -> some View {
        Text(verbatim: f).font(.caption.monospacedDigit())
            .foregroundStyle(f == "waits for you" ? XbinColor.warn : XbinColor.muted)
    }
}

/// The wider grant's second step: what "every change" means, for how long,
/// and two buttons — Go back, the quiet one on the left, and Allow every
/// change on the right in the danger colour, which is armed late and asks
/// Face ID (D250: the same places as every sheet).
struct AgentWiderSheet: View {
    let workspace: WorkspaceModel
    let request: DelegateRequest
    @Binding var duration: String
    /// Why nothing can be allowed now ("" when it can).
    var stopped: String = ""
    /// true: allow (after Face ID); false: go back.
    let done: (Bool) -> Void

    @Environment(\.scenePhase) private var phase
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var arming = AgentArming()
    /// "Until I take it back" widens "for one hour": armed like Allow.
    @State private var widen = AgentArming()
    @State private var working = false
    @State private var refused = false

    var body: some View {
        let w = DelegationWords.widerWords(request)
        VStack(spacing: 0) {
            AgentTrustedBar(title: "XBIN: APPROVAL", asking: workspace.userLabel)
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    HStack(spacing: 8) {
                        AgentTag(text: "WIDER", symbol: "exclamationmark.triangle", tone: "warn")
                        Spacer()
                    }
                    Text(AgentReveal.attributed(w.heading, font: .title3.weight(.semibold))).accessibilityAddTraits(.isHeader)
                        .accessibilityIdentifier("wider-heading")
                    Text(AgentReveal.attributed(w.means, font: .body))
                    AgentDurationPicker(duration: $duration, armed: widen.armed, id: "wider-duration")
                    if refused {
                        Label("It wasn't you, so nothing was allowed.", systemImage: "faceid").font(.callout).foregroundStyle(XbinColor.danger)
                    }
                }
                .padding(14)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            AgentDecisionBar(deny: w.back, allow: w.allow, allowSpoken: DelegationWords.allowSpoken(request, choice: .tile),
                             warned: true, id: "wider", armed: arming.armed, working: working, stopped: stopped,
                             onDeny: { done(false) }, onAllow: allow)
        }
        .background(XbinColor.background)
        // (at accessibility sizes the words and the two stacked buttons need the whole height)
        .presentationDetents(typeSize.isAccessibilitySize ? [.large] : [.medium, .large])
        .modifier(GrantSheetSizing())
        .interactiveDismissDisabled(working)
        .onAppear {
            // the whole tile, however the first sheet's duration stood: one hour unless the person widens it here
            duration = AgentChoices.duration(for: .tile)
            arming.arm(settle: 0.4)
            widen.arm(settle: 0.4)
        }
        .onChange(of: phase) { _, p in
            if p == .active { arming.arm(); widen.arm() } else { arming.disarm(); widen.disarm() }
        }
        .onChange(of: duration) { _, _ in arming.arm() }
    }

    /// Face ID first — a local gate: it is the person holding the phone.
    /// It is never the server's recent sign-in.
    private func allow() {
        working = true
        refused = false
        Task {
            let ok = AgentChoices.biometricsForWider ? await AgentGate.confirm("Allow every change to \(DelegationWords.tile(request).name)") : true
            working = false
            if ok { done(true) } else { refused = true; arming.arm() }
        }
    }
}

/// The local gate (Face ID, Touch ID, else the passcode) before the wider
/// grant and before admin changes are sent. Debug builds' UI tests answer
/// it with `-XbinAgentGate allow|deny` (a simulator has no face).
@MainActor
enum AgentGate {
    static func confirm(_ reason: String) async -> Bool {
        #if DEBUG
        switch UserDefaults.standard.string(forKey: "XbinAgentGate") {
        case "allow": return true
        case "deny": return false
        default: break
        }
        #endif
        return await AppLock.unlock(reason: reason)
    }
}
