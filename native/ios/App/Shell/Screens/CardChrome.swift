import SwiftUI
import XbinCore
import XbinRenderer
import XbinTerm

/// The chrome the app draws on every card of a mobile screen (D348), never
/// the tile: a 28-point title bar — the tile's name, its state marks, a
/// chevron — over the card's body. Tapping the bar opens the tile. The
/// marks: what it reported (`xbin.status`, its glyph), its badge, what runs
/// there (terminals, agents), whether it is partitioned or paused; on the
/// bar's top edge the one "working" mark (a coding agent at work, its
/// backend building) or the one "needs you" mark (D313) — in words for
/// VoiceOver too.
struct CardTitleBar: View {
    let workspace: WorkspaceModel
    let tile: TileInfo
    /// The body shows a kept copy drawn then (the bar says so).
    var keptAt: Date? = nil
    /// The tile's own live mark (`meta({live})`, D350).
    var live: LiveMark? = nil
    let open: () -> Void

    var body: some View {
        let meta = workspace.tileMeta[tile.path]
        let status = workspace.statuses[tile.path]
        let sessions = workspace.tileSessions[tile.path]
        let needsYouSessions = (sessions?.needsYou ?? 0) > 0
        // a tile's own `xbin.native.meta({live})` (D350) joins the app's two marks
        let needsYou = needsYouSessions || live == .needs
        let agentWorking = (sessions?.busy ?? 0) > 0 || live == .agent
        let working = !needsYou && (agentWorking || live == .work || workspace.building[tile.path] != nil)
        HStack(spacing: 6) {
            // the bar's name: its button for VoiceOver (the marks beside it are elements of their own)
            Text(verbatim: Self.title(meta, tile))
                .font(.footnote.weight(.semibold))
                .foregroundStyle(XbinColor.text)
                .lineLimit(1)
                .truncationMode(.tail)
                .accessibilityLabel(Text(verbatim: Self.title(meta, tile)))
                .accessibilityValue(Text(verbatim: Self.spoken(status: status, badge: meta?.badge, sessions: sessions, working: working,
                                                               needsYou: needsYou, tile: tile)))
                .accessibilityHint(Text("Opens the tile"))
                .accessibilityAddTraits([.isHeader, .isButton])
                .accessibilityAction { open() }
                .accessibilityIdentifier("card-bar:\(tile.path)")
            Spacer(minLength: 4)
            if let keptAt { KeptMark(at: keptAt) }
            if let badge = meta?.badge { TileBadge(text: badge) }
            if let sessions, !sessions.isEmpty { SessionsBadge(sessions: sessions) }
            if tile.isPaused { PausedBadge() }
            if tile.isPartitioned { PartitionMark(size: 8, label: tile.partition?.markTitle) }
            if let status { StatusDot(status: status) }
            Image(systemName: "chevron.forward")
                .font(.caption2.weight(.semibold))
                .foregroundStyle(.tertiary)
                .accessibilityHidden(true)
        }
        .padding(.horizontal, MobileGrid.inset)
        .frame(maxWidth: .infinity, minHeight: MobileGrid.titleBar, maxHeight: MobileGrid.titleBar, alignment: .leading)
        .background(needsYou ? XbinColor.warn.opacity(0.14) : XbinColor.surface2)
        .overlay(alignment: .top) {
            if needsYou {
                Rectangle().fill(XbinColor.warn).frame(height: 2).accessibilityHidden(true)
            } else if working {
                WorkingLine(color: agentWorking ? XbinColor.partAgent : XbinColor.accent)
            }
        }
        .overlay(alignment: .bottom) { Rectangle().fill(XbinColor.border).frame(height: 1).accessibilityHidden(true) }
        .contentShape(Rectangle())
        .onTapGesture(perform: open)
        .accessibilityElement(children: .contain)
    }

    /// The name on the bar: what the tile calls itself now (its meta), else
    /// its manifest title, else its path made readable.
    static func title(_ meta: TileMeta?, _ tile: TileInfo) -> String {
        if let t = meta?.title?.trimmingCharacters(in: .whitespacesAndNewlines), !t.isEmpty { return t }
        return tile.title
    }

    /// The marks in words, one phrase each (VoiceOver reads them in order).
    static func spoken(status: TileStatuses.Status?, badge: String?, sessions: TileSessions?, working: Bool, needsYou: Bool,
                       tile: TileInfo) -> String {
        var out: [String] = []
        if needsYou { out.append("needs you") } else if working { out.append("working") }
        if let s = status { out.append(s.message.isEmpty ? s.level : "\(s.level): \(s.message)") }
        if let badge { out.append(badge) }
        if let sessions, !sessions.isEmpty { out.append(sessions.spoken) }
        if tile.isPaused { out.append(TilePartition.pausedText) }
        if tile.isPartitioned { out.append(tile.partition?.markTitle ?? TilePartition.markText) }
        return out.joined(separator: ", ")
    }
}

/// The body of a tile's card when the tile draws none of its own (D348):
/// its status line — what it reported, or its backend building — or
/// nothing. A tap anywhere on such a card opens the tile. SEAM (the control
/// kit): a tile's `xbin.native.cardState({state, text})` is drawn here.
struct DefaultCardBody: View {
    let workspace: WorkspaceModel
    let tile: TileInfo

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            if let phase = workspace.building[tile.path] {
                Text(phase == .starting ? "Starting…" : "Building…").font(.caption).foregroundStyle(XbinColor.accent).lineLimit(1)
            } else if let status = workspace.statuses[tile.path], !status.message.isEmpty {
                Text(verbatim: status.message).font(.caption).foregroundStyle(.secondary).lineLimit(3)
            }
        }
        .padding(MobileGrid.inset)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

/// A placed card whose tile is switched off in the workspace, or gone (or
/// not shared with the person): its name in a quiet bar and the reason —
/// nothing loads, nothing opens (D348).
struct StaticCard: View {
    let title: String
    let words: String

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(verbatim: title)
                .font(.footnote.weight(.semibold))
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .padding(.horizontal, MobileGrid.inset)
                .frame(maxWidth: .infinity, minHeight: MobileGrid.titleBar, maxHeight: MobileGrid.titleBar, alignment: .leading)
                .background(XbinColor.surface2)
                .accessibilityAddTraits(.isHeader)
            Text(verbatim: words)
                .font(.caption)
                .foregroundStyle(.secondary)
                .padding(MobileGrid.inset)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
        .opacity(0.8)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("static-card")
    }
}

/// The title bar's word for a card that shows a kept copy (taps on it do
/// nothing until the tile runs): a clock and "kept", the age for VoiceOver.
struct KeptMark: View {
    let at: Date

    var body: some View {
        HStack(spacing: 3) {
            Image(systemName: "clock.arrow.circlepath")
            Text("kept")
        }
        .font(.caption2.weight(.semibold))
        .foregroundStyle(.secondary)
        .fixedSize()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Showing a kept copy from \(KeptCopyNote.age(at)); it takes no taps until the tile runs"))
        .accessibilityIdentifier("kept-copy")
    }
}

/// What a card says while it shows a kept copy of the tile's own card —
/// drawn as it last was, taking no taps until the tile runs again (the
/// control kit makes such a card act without its runtime; until then the
/// card says so plainly).
struct KeptCopyNote: View {
    let at: Date

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: "clock.arrow.circlepath")
            Text("Kept copy")
            Text(verbatim: Self.age(at)).foregroundStyle(.tertiary)
        }
        .font(.caption2)
        .foregroundStyle(.secondary)
        .padding(.horizontal, 6).padding(.vertical, 2)
        .background(XbinColor.surface, in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Showing a kept copy; it takes no taps until the tile runs"))
        .accessibilityIdentifier("kept-copy")
    }

    /// "just now", "3 min ago", "2 h ago", "4 d ago" — when the copy was drawn.
    static func age(_ at: Date, now: Date = Date()) -> String {
        let s = max(0, now.timeIntervalSince(at))
        if s < 60 { return "just now" }
        if s < 3600 { return "\(Int(s / 60)) min ago" }
        if s < 86_400 { return "\(Int(s / 3600)) h ago" }
        return "\(Int(s / 86_400)) d ago"
    }
}
