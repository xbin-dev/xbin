import SwiftUI
import XbinCore
import XbinRenderer

// The approval of a start on several tiles (XbinCore's SeveralWords, which
// says what each row and each answer means): a row for every tile with its
// tick, and the one question about the tiles others can change. What the
// agent wrote is quoted and revealed, as everywhere on the sheet.

/// The tiles of a start, a row each. `toggle` nil: only shown (a decided
/// start, a plan's line). `seen` is told of each row once its end has been
/// on screen.
struct AgentTileRows: View {
    let rows: [SeveralWords.Tile]
    /// What the session it goes on in is given.
    var adds: [String] = []
    var without: Set<String> = []
    var continuing = false
    var toggle: ((String) -> Void)?
    var seen: ((String) -> Void)?

    var body: some View {
        let list = SeveralWords.order(rows, adds: adds, continuing: continuing)
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(verbatim: SeveralWords.legend).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                Text(verbatim: "\(rows.count - without.count)").font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted)
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            VStack(spacing: 0) {
                ForEach(list) { t in
                    if t.id != list.first?.id { Rectangle().fill(XbinColor.border).frame(height: 1) }
                    AgentTileRow(tile: t, on: !without.contains(t.tile) || !SeveralWords.ticks(t, continuing: continuing), facts: SeveralWords.facts(t, adds: adds, continuing: continuing), marks: toggle != nil,
                                 toggle: toggle != nil && SeveralWords.ticks(t, continuing: continuing) ? { toggle?(t.tile) } : nil)
                    if let seen {
                        Color.clear.frame(height: 1)
                            .onScrollVisibilityChange(threshold: 0.5) { if $0 { seen(t.tile) } }
                            .accessibilityHidden(true)
                    }
                }
            }
            .xbinCard()
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("approval-tiles")
    }
}

/// One tile of a start: its tick (none where it has to be in), its name and
/// path, why it is needed, and what is to know about it. The whole row is
/// the tick's target; VoiceOver reads it as one.
struct AgentTileRow: View {
    let tile: SeveralWords.Tile
    let on: Bool
    let facts: [String]
    /// The rows have ticks (a list that is only shown has none).
    var marks = true
    var toggle: (() -> Void)?
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        Button { toggle?() } label: {
            HStack(alignment: .top, spacing: 10) {
                if marks {
                    Image(systemName: on ? "checkmark.square.fill" : "square")
                        .foregroundStyle(on && toggle != nil ? XbinColor.accent : XbinColor.muted)
                        .font(.title3)
                }
                VStack(alignment: .leading, spacing: 2) {
                    let head = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2))
                                                            : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 8))
                    head {
                        Text(AgentReveal.attributed(tile.name, font: .body.weight(.semibold))).layoutPriority(1)
                        Text(AgentReveal.attributed(tile.tile, font: XbinFont.code)).foregroundStyle(XbinColor.muted)
                    }
                    if !tile.reason.isEmpty { Text(AgentReveal.attributed("“\(tile.reason)”", font: .callout)) }
                    // each fact its own element, apart on one row or one under the other
                    if !facts.isEmpty {
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 12) { ForEach(facts, id: \.self) { fact($0).fixedSize() } }
                            VStack(alignment: .leading, spacing: 2) { ForEach(facts, id: \.self) { fact($0) } }
                        }
                    }
                }
                .multilineTextAlignment(.leading)
                .opacity(on ? 1 : 0.6)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 10).padding(.vertical, 8)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .allowsHitTesting(toggle != nil)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: ([DelegationWords.revealed(tile.name), DelegationWords.revealed(tile.tile)]
            + (tile.reason.isEmpty ? [] : ["“\(DelegationWords.revealed(tile.reason))”"]) + facts.map { $0.hasSuffix("can change it") ? SeveralWords.othersSpoken(tile) : $0 }).joined(separator: ", ")))
        .accessibilityValue(!marks ? Text(verbatim: "") : Text(on ? "Ticked: it may change it" : "Unticked: left out"))
        .accessibilityAddTraits(toggle == nil ? [] : on ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("approval-tile-\(tile.tile)")
    }

    private func fact(_ f: String) -> some View {
        Text(AgentReveal.attributed(f, font: .caption)).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
    }
}

/// What xbin adds after the brief: the tiles its person left out.
struct AgentLeftOutLine: View {
    let line: String

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: SeveralWords.addsLine).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
            Text(verbatim: DelegationWords.revealed(line)).font(XbinFont.code).fixedSize(horizontal: false, vertical: true)
                .padding(8).frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.surface2, in: .xbinPlate)
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("approval-left-out")
    }
}

/// The tiles others can change, and what the session gets of its person for
/// it: the fresh home is ready, trusting them is warned and armed like
/// Allow. One answer for all of them.
struct AgentTrustRows: View {
    let trust: SeveralWords.Trust
    let trusted: Bool
    /// What widens may be chosen now.
    let armed: Bool
    /// nil: only shown.
    var set: ((Bool) -> Void)?

    var body: some View {
        let q = trust.question, n = q.tiles.count
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: trust.home ? "Home" : "Trust").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                .accessibilityAddTraits(.isHeader)
            Text(verbatim: trust.home ? TilesHomeQuestion.Words.intro(q.tiles, now: q.changeable) : trust.line + ".").font(.callout).fixedSize(horizontal: false, vertical: true)
            // (each tile has its row above: here each person stands once, with what they can change)
            VStack(alignment: .leading, spacing: 4) {
                ForEach(q.people) { p in
                    AgentChipFlow(spacing: 8) {
                        Text(verbatim: DelegationWords.revealed(p.who)).font(.callout.weight(.semibold))
                        ForEach(p.what, id: \.self) { Text(verbatim: DelegationWords.revealed($0)).font(.callout).foregroundStyle(XbinColor.muted) }
                    }
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(Text(verbatim: "\(p.who): \(p.what.joined(separator: ", "))"))
                    .accessibilityIdentifier("approval-trust-person")
                }
            }
            choice(trust.fresh.label, trust.fresh.line, on: !trusted, id: "fresh") { set?(false) }
            if q.forbidden.isEmpty {
                choice(TilesHomeQuestion.Words.trust(q.tiles), TilesHomeQuestion.Words.risk(n), on: trusted, warned: true, id: "trust") {
                    if AgentWidening.takes(widening: !trusted, armed: armed) { set?(true) }
                }
                .widens(armed: trusted || armed)
            } else {
                Text(verbatim: q.forbidden).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottom) { Rectangle().fill(XbinColor.border).frame(height: 1) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("approval-home-choice")
    }

    private func choice(_ label: String, _ line: String, on: Bool, warned: Bool = false, id: String, act: @escaping () -> Void) -> some View {
        Button(action: act) {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: on ? "smallcircle.filled.circle" : "circle").foregroundStyle(on ? XbinColor.accent : XbinColor.muted)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(verbatim: label).font(.callout.weight(.semibold))
                        if warned { Image(systemName: "exclamationmark.triangle").font(.caption).foregroundStyle(XbinColor.warn).accessibilityHidden(true) }
                    }
                    Text(verbatim: line).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 10).padding(.vertical, 7)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .background(on ? XbinColor.selection : XbinColor.surface, in: .xbinPlate)
            .overlay { RoundedRectangle.xbinPlate.strokeBorder(on ? XbinColor.accent : XbinColor.border, lineWidth: 1) }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .animation(nil, value: on) // (the press fades; the pressed one doesn't slide to its new place over the other)
        .allowsHitTesting(set != nil)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "\(label). \(line)"))
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("approval-home-\(id)")
    }
}

/// The start couldn't be read for the tiles left: once more.
struct AgentReadAgain: View {
    let read: @MainActor () async -> Void
    @State private var busy = false

    var body: some View {
        Button("Try again") {
            busy = true
            Task { await read(); busy = false }
        }
        .xbinSecondary()
        .disabled(busy)
        .accessibilityIdentifier("approval-read-again")
    }
}
