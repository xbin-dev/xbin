import SwiftUI
import XbinCore
import XbinRenderer

// A plan's line that disables or deletes a tile (D353; the owner: "very
// red, danger danger danger wrapped around approval dialog"), as the plan's
// sheet (AgentChangeSet.swift) draws it — the app's port of the web's
// agent-danger.js, its rules and words XbinCore's DangerWords:
//
//   - the frame: the whole sheet inside a red border, a hazard-striped band
//     at its top and its bottom saying DANGER again and again — still,
//     never moving, whatever the person's motion setting;
//   - a plain headline, xbind's facts as a list, the agent's reason marked
//     as the agent's;
//   - the confirmation on the line: the tile's path typed (a delete: no
//     autocorrection, no capitals) or a toggle naming the tile (a disable);
//     and the red button under it, at the line's leading edge, disabled
//     until it is confirmed and armed a moment after — never the sheet's
//     default, never where Apply stands: the bar's primary place holds
//     Decline.
//
// Nothing here decides: the sheet sends what the person confirmed, and
// xbind checks it again.

/// Diagonal stripes, one in two of a band's width.
struct HazardStripes: Shape {
    var width: CGFloat = 10

    func path(in rect: CGRect) -> Path {
        var p = Path()
        let h = rect.height
        var x = rect.minX - h
        while x < rect.maxX + h {
            p.move(to: CGPoint(x: x, y: rect.maxY))
            p.addLine(to: CGPoint(x: x + width, y: rect.maxY))
            p.addLine(to: CGPoint(x: x + width + h, y: rect.minY))
            p.addLine(to: CGPoint(x: x + h, y: rect.minY))
            p.closeSubpath()
            x += width * 2
        }
        return p
    }
}

/// The hazard band at a danger sheet's top and bottom: stripes of the
/// danger colour and a dark one, the word DANGER on the dark. One element
/// for VoiceOver ("Danger"): the headline says what is asked.
struct AgentHazardBand: View {
    let edge: String

    var body: some View {
        // the band's size is the sheet's width and 26 pt — never the words': they are overlays, clipped (a ZStack would
        // take the row of words' own width and widen the whole sheet past the screen)
        XbinColor.hazardDark
            .frame(maxWidth: .infinity, minHeight: 26, maxHeight: 26)
            .overlay { HazardStripes().fill(XbinColor.danger) }
            .overlay(alignment: .leading) {
                HStack(spacing: 28) {
                    ForEach(0..<10, id: \.self) { _ in
                        Text(verbatim: DangerWords.band).font(.caption2.weight(.bold)).foregroundStyle(XbinColor.hazardInk)
                            .padding(.horizontal, 8).padding(.vertical, 2)
                            .background(XbinColor.hazardDark)
                    }
                }
                .fixedSize()
                .padding(.leading, 12)
            }
            .clipped()
            .dynamicTypeSize(...DynamicTypeSize.xxxLarge) // (chrome: at the largest sizes the words it is about keep the room)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: "Danger"))
            .accessibilityIdentifier("danger-band-\(edge)")
    }
}

extension View {
    /// The whole sheet inside a red border (on: a danger line waits).
    func agentDangerFrame(_ on: Bool) -> some View {
        overlay { if on { Rectangle().strokeBorder(XbinColor.danger, lineWidth: 3).allowsHitTesting(false).accessibilityHidden(true) } }
    }
}

/// The plain headline: "The workspace agent wants to DELETE the tile apps/x".
struct AgentDangerHeadline: View {
    let set: AdminChangeSet

    var body: some View {
        Label { Text(verbatim: DangerWords.heading(set)).font(.title3.weight(.bold)).fixedSize(horizontal: false, vertical: true) }
            icon: { Image(systemName: "exclamationmark.triangle.fill") }
            .foregroundStyle(XbinColor.danger)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: DangerWords.heading(set)))
            .accessibilityAddTraits(.isHeader)
            .accessibilityIdentifier("danger-heading")
    }
}

/// What the red button does, and whether it may be pressed now.
struct AgentDangerGo {
    let label: String
    /// Confirmed: what was typed is the path, or the toggle is on — and no typo beside it.
    let ready: Bool
    let armed: Bool
    let go: () -> Void
}

/// One line that disables or deletes a tile: xbind's facts, the agent's
/// reason, its confirmation; and on the last such line the red button.
struct AgentDangerCard: View {
    let item: AdminChangeSet.Item
    @Binding var given: String
    /// An admin's line ("admin"), as the review tags it; "" none.
    var adminTag = ""
    var working = false
    var go: AgentDangerGo?

    private var del: Bool { item.kind == "tile.delete" }
    private var tile: String { DangerWords.tile(item) }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                AgentTag(text: DangerWords.verb(item), symbol: del ? "trash" : "power", tone: "danger")
                Text(verbatim: tile).font(XbinFont.code.weight(.semibold))
                if !adminTag.isEmpty { AgentTag(text: adminTag, symbol: "person.badge.key", tone: "warn") }
            }
            .accessibilityElement(children: .combine)
            ForEach(item.warnings, id: \.self) { raw in
                let w = DelegationWords.warning(raw)
                VStack(alignment: .leading, spacing: 3) {
                    AgentTag(text: w.tag, symbol: XbinIcons.symbol(w.icon) ?? "exclamationmark.triangle", tone: "danger")
                    Text(verbatim: w.text).font(.callout.weight(.semibold))
                }
                .accessibilityElement(children: .combine)
            }
            if !item.blocked.isEmpty {
                Label { Text(verbatim: "Can't be applied. \(item.blocked)") } icon: { Image(systemName: "lock") }
                    .font(.callout).foregroundStyle(XbinColor.warn)
            }
            if !item.effects.isEmpty {
                Text(verbatim: DangerWords.facts.uppercased()).font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted)
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(item.effects, id: \.self) { f in
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(verbatim: "•").accessibilityHidden(true)
                            Text(verbatim: f).fixedSize(horizontal: false, vertical: true)
                        }
                        .font(.callout)
                    }
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("danger-facts-\(item.n)")
            }
            if item.before != nil || item.after != nil {
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: "Now: \(item.before ?? "—")")
                    Text(verbatim: "After: \(item.after ?? "—")")
                }
                .font(.callout)
            }
            if item.blocked.isEmpty, item.effects.isEmpty { // (xbind's facts say it already: the web's rule)
                Text(verbatim: DangerWords.stays(item)).font(.callout).fixedSize(horizontal: false, vertical: true)
            }
            if !item.why.isEmpty { AgentQuote(label: DangerWords.reason, text: item.why) }
            if item.blocked.isEmpty { confirm }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.dangerBackground, in: .xbinPlate)
        .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.danger, lineWidth: 2) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("danger-card-\(item.n)")
    }

    @ViewBuilder private var confirm: some View {
        VStack(alignment: .leading, spacing: 8) {
            Rectangle().fill(XbinColor.danger).frame(height: 1).accessibilityHidden(true)
            if del {
                Text(verbatim: DangerWords.type(item)).font(.callout.weight(.semibold))
                TextField(DangerWords.type(item), text: $given)
                    .font(XbinFont.code)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .disabled(working)
                    .padding(10)
                    .overlay { RoundedRectangle.xbinPlate.strokeBorder(DangerWords.confirmed(item, given) ? XbinColor.danger : XbinColor.borderStrong, lineWidth: 1) }
                    .accessibilityLabel(Text(verbatim: DangerWords.type(item)))
                    .accessibilityIdentifier("danger-type-\(item.n)")
            } else {
                Toggle(isOn: Binding(get: { DangerWords.confirmed(item, given) }, set: { given = $0 ? tile : "" })) {
                    Text(verbatim: DangerWords.tick(item)).font(.callout.weight(.semibold))
                }
                .tint(XbinColor.danger)
                .disabled(working)
                .accessibilityIdentifier("danger-tick-\(item.n)")
            }
            if let go {
                // the line's own button, at its leading edge: never the sheet's default, never where Apply stands
                Button {
                    if go.ready, go.armed, !working { go.go() }
                } label: {
                    Label { Text(verbatim: go.label).multilineTextAlignment(.leading) } icon: { Image(systemName: del ? "trash" : "power") }
                        .frame(minHeight: 44)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
                .tint(XbinColor.danger)
                .foregroundStyle(XbinColor.dangerInk)
                .disabled(!go.ready || !go.armed || working)
                .accessibilityIdentifier("danger-go")
            }
        }
    }
}

/// The bar under a danger sheet: Decline at the primary place — the
/// default —, the other ticked lines' quiet Apply beside it (never a danger
/// line), "Ask for changes…" over them, and why nothing can be applied while
/// the agent is stopped.
struct AgentDangerBar: View {
    /// "Apply 2 other changes — not this" ("" none ticked).
    var others = ""
    var armed: Bool
    var working: Bool
    var stopped = ""
    var askOpen = false
    var onAsk: (() -> Void)?
    let onDecline: () -> Void
    let onOthers: () -> Void
    @Environment(\.dynamicTypeSize) private var typeSize
    @ScaledMetric private var scaled: CGFloat = 44
    private var height: CGFloat { min(scaled, 76) }

    var body: some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: 8)) : AnyLayout(HStackLayout(spacing: 10))
        VStack(spacing: 6) {
            if !stopped.isEmpty {
                Label { Text(verbatim: stopped).font(.callout).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true) }
                    icon: { Image(systemName: "pause.circle").foregroundStyle(XbinColor.warn) }
                    .padding(8).frame(maxWidth: .infinity, alignment: .leading)
                    .background(XbinColor.warnBackground, in: .xbinPlate)
                    .accessibilityIdentifier("danger-stopped")
            }
            if let onAsk {
                HStack {
                    AgentAskChanges(open: askOpen, id: "changeset", disabled: working, toggle: onAsk)
                    Spacer(minLength: 0)
                }
            }
            layout {
                if !others.isEmpty, stopped.isEmpty {
                    Button { if armed, !working { onOthers() } } label: { Text(verbatim: others).multilineTextAlignment(.center).frame(maxWidth: .infinity, minHeight: height) }
                        .xbinSecondary()
                        .disabled(!armed || working)
                        .accessibilityIdentifier("danger-others")
                }
                Button(action: onDecline) { Text(verbatim: DangerWords.decline).frame(maxWidth: .infinity, minHeight: height) }
                    .xbinPrimary()
                    .disabled(working)
                    .accessibilityIdentifier("danger-decline")
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 10)
        .frame(maxWidth: .infinity)
        .background(XbinColor.surface, ignoresSafeAreaEdges: .bottom)
        .overlay(alignment: .top) { Rectangle().fill(XbinColor.border).frame(height: 1) }
    }
}
