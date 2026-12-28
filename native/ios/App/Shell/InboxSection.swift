import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

/// The notification inbox (D347, D438) in Needs you: one section per
/// workspace that has it — what waits for the person, what they must know,
/// what finished (the web's words: Needs you, Take note, Quiet), important
/// ones first in each. A row is the picture of what
/// it is from (its tile's icon, the picture its tile sent, a person's), its
/// title, a line of its body, where it is from, its age. Dismiss, by a swipe,
/// puts it away on the person's phones and nowhere else; a row that isn't
/// quiet stays until then, or until it is done — opened, it is only drawn as
/// seen. History (30 days) says how each ended, with Restore. Opening a row
/// does what a tap on its notification does; a tile's buttons stand under its
/// row (InboxRowActs). What Needs you lists above it (an agent session's
/// request, the workspace agent's approvals) isn't listed twice.
struct InboxNotificationsSection: View {
    let workspace: WorkspaceModel
    /// More than one workspace in the list: the header names this one.
    let named: Bool
    let open: (InboxRow) -> Void

    var body: some View {
        let inbox = workspace.inbox
        let rows = inbox.shown
        let parts = InboxList.parts(rows)
        // (an xbind with `inbox/1` alone: reading a row ends it)
        let reads = inbox.stands != true
        Section {
            if !inbox.mirror.loaded {
                Text("Reading your notifications…").font(.callout).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("inbox-notifications-loading")
            } else if rows.isEmpty {
                Text("No notifications.").font(.callout).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("inbox-notifications-empty")
            }
            ForEach(parts) { part in
                InboxPartHead(part: part, dismissAll: part.sort == .finished && part.rows.count > 1 ? { Task { await inbox.dismiss(part.rows.map(\.id)) } } : nil)
                    .listRowInsets(EdgeInsets(top: 10, leading: 16, bottom: 0, trailing: 16))
                    .listRowSeparator(.hidden, edges: .bottom)
                ForEach(part.rows) { r in
                    VStack(alignment: .leading, spacing: 4) {
                        Button { open(r) } label: { InboxRowView(row: r, workspace: workspace) }
                            .tint(.primary)
                            .accessibilityAction(named: Text(InboxWords.dismiss)) { Task { await inbox.dismiss([r.id]) } }
                            .accessibilityValue(Text(verbatim: InboxWords.spoken(r)))
                            .accessibilityIdentifier("inbox-row:\(r.id)")
                        if !r.actions.isEmpty { InboxRowActs(row: r, inbox: inbox, open: open) }
                    }
                    .swipeActions(edge: .trailing) {
                        Button(InboxWords.dismiss, role: .destructive) { Task { await inbox.dismiss([r.id]) } }
                    }
                    .swipeActions(edge: .leading) {
                        if r.isUnread, reads || r.level == .quiet {
                            Button(InboxWords.markRead) { Task { await inbox.change(.read, .ids([r.id])) } }.tint(XbinColor.accent)
                        }
                    }
                }
            }
            if !inbox.problem.isEmpty {
                Label { Text(verbatim: inbox.problem) } icon: { Image(systemName: "exclamationmark.octagon") }
                    .font(.callout).foregroundStyle(XbinColor.danger)
            }
            NavigationLink { InboxHistoryView(workspace: workspace) } label: {
                HStack {
                    Label(InboxWords.history, systemImage: "clock.arrow.circlepath")
                    Spacer(minLength: 4)
                    Text("30 days").font(.caption).foregroundStyle(XbinColor.muted)
                }
                .frame(minHeight: 32)
            }
            .accessibilityIdentifier("inbox-history:\(workspace.id)")
        } header: {
            HStack(spacing: 8) {
                if named { BrandIcon(workspace: workspace, size: 18) }
                Text(InboxWords.section)
                if named { Text(verbatim: workspace.title).foregroundStyle(XbinColor.muted) }
                Spacer(minLength: 4)
                if reads, rows.contains(where: \.isUnread) {
                    Button(InboxWords.markAllRead) { Task { await inbox.change(.read, .all) } }
                        .font(.caption.weight(.semibold)).buttonStyle(.borderless)
                        .accessibilityIdentifier("inbox-read-all:\(workspace.id)")
                }
            }
            .textCase(nil)
        }
    }
}

/// A part's heading: what its rows are to the person, how many, and — over
/// what finished — Dismiss all.
private struct InboxPartHead: View {
    let part: InboxPart
    let dismissAll: (() -> Void)?

    var body: some View {
        HStack(spacing: 6) {
            HStack(spacing: 6) {
                Text(verbatim: InboxWords.part(part.sort)).font(.subheadline.weight(.semibold)).foregroundStyle(XbinColor.text).lineLimit(1)
                Text(verbatim: "\(part.rows.count)").font(.subheadline.monospacedDigit()).foregroundStyle(XbinColor.muted)
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            .accessibilityIdentifier("inbox-part:\(part.sort)")
            Spacer(minLength: 4)
            if let dismissAll {
                Button(InboxWords.dismissAll, action: dismissAll).font(.caption.weight(.semibold)).buttonStyle(.borderless)
                    .accessibilityIdentifier("inbox-dismiss-all")
            }
        }
    }
}

/// One notification: the picture of what it is from; its title; a line of the
/// body; where it is from; at the end the level's glyph, the age and the
/// collapsed count — each its own element. A row that waits for the person
/// wears the needs-you mark (D313). In History: how it ended, no glyph.
struct InboxRowView: View {
    let row: InboxRow
    let workspace: WorkspaceModel
    var history = false

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            InboxPicture(row: row, workspace: workspace)
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: row.title.isEmpty ? "Notification" : row.title)
                    .font(.callout.weight(row.isNew ? .semibold : .regular))
                    .foregroundStyle(row.isUnread || history ? XbinColor.text : XbinColor.muted)
                    .lineLimit(2).multilineTextAlignment(.leading)
                if history {
                    let did = InboxActsLook(row).did
                    FactsRow((did.isEmpty ? [] : [did]) + InboxWords.ended(row, device: workspace.record.deviceId ?? "", noun: AppInfo.device))
                        .font(.caption.weight(.semibold)).foregroundStyle(XbinColor.text)
                }
                if !row.body.isEmpty {
                    Text(verbatim: row.body).font(.caption).foregroundStyle(XbinColor.muted).lineLimit(1)
                }
                FactsRow([InboxWords.source(row.source, title: workspace.tile(row.tile)?.title), row.group?.title ?? ""])
                    .font(.caption).foregroundStyle(XbinColor.muted)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            VStack(alignment: .trailing, spacing: 3) {
                HStack(spacing: 3) {
                    if !history { InboxLevelGlyph(row: row) }
                    Text(verbatim: InboxWords.ago(row.updated)).font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted)
                }
                if row.count > 1 {
                    Text(verbatim: "\(row.count)").font(.caption2.weight(.semibold)).monospacedDigit()
                        .padding(.horizontal, 5).padding(.vertical, 1)
                        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.muted.opacity(0.6), lineWidth: 1))
                        .foregroundStyle(XbinColor.muted)
                        .accessibilityLabel(Text(verbatim: "\(row.count) times"))
                }
            }
        }
        .padding(.vertical, 4)
        // (the mark's tint a little wider than the row, so its picture stands in line with the others')
        .padding(.horizontal, 8)
        .liveMark(row.needs && row.isLive && !history ? .needs : nil)
        .padding(.horizontal, -8)
        .accessibilityElement(children: .combine)
        .accessibilityValue(Text(verbatim: history ? InboxWords.state(row.state) : InboxWords.spoken(row)))
    }
}

/// What a notification is from: the picture its tile sent, with the tile's
/// icon small on it; else the tile's icon; the workspace agent's glyph; the
/// workspace's mark.
struct InboxPicture: View {
    let row: InboxRow
    let workspace: WorkspaceModel
    @ScaledMetric(relativeTo: .callout) private var side: CGFloat = 32
    @State private var image: UIImage?

    var body: some View {
        Group {
            if let image = image ?? InboxPictures.shared.kept(row.picture, in: workspace) {
                Image(uiImage: image).resizable().interpolation(.high).scaledToFill()
                    .frame(width: side, height: side)
                    // (whom it is from is round, as the phone draws them: docs/design.md rule 4)
                    .clipShape(RoundedRectangle(cornerRadius: row.person.isEmpty ? XbinShapes.radius : side / 2))
                    .overlay(alignment: .bottomTrailing) {
                        if !row.tile.isEmpty { TilePlate(workspace: workspace, path: row.tile, points: 13, relativeTo: .callout, place: "inbox-from").offset(x: 3, y: 3) }
                    }
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(Text(verbatim: row.person.isEmpty ? "Picture" : row.person))
                    .accessibilityIdentifier("inbox-picture:\(row.id)")
            } else if !row.tile.isEmpty {
                TilePlate(workspace: workspace, path: row.tile, points: 32, relativeTo: .callout, place: "inbox") {
                    Image(systemName: "square.grid.2x2").foregroundStyle(XbinColor.muted)
                }
            } else if row.sender == "wsagent" {
                AgentGlyph(size: side * 0.75).foregroundStyle(XbinColor.partAgent)
            } else {
                BrandIcon(workspace: workspace, size: side * 0.85)
            }
        }
        .frame(width: side, height: side)
        .task(id: row.picture) { image = await InboxPictures.shared.load(row.picture, in: workspace) }
    }
}

/// The pictures tiles sent with their notifications, read with the person's
/// session (a new send has a new path: nothing is asked twice); in memory
/// alone.
@MainActor
final class InboxPictures {
    static let shared = InboxPictures()
    private var kept: [String: UIImage] = [:]
    private var failed: [String: Date] = [:]

    private func key(_ path: String, _ w: WorkspaceModel) -> String { w.id + path }

    func kept(_ path: String, in w: WorkspaceModel) -> UIImage? { path.isEmpty ? nil : kept[key(path, w)] }

    func load(_ path: String, in w: WorkspaceModel) async -> UIImage? {
        guard !path.isEmpty else { return nil }
        let k = key(path, w)
        if let i = kept[k] { return i }
        if let at = failed[k], Date().timeIntervalSince(at) < 60 { return nil }
        guard let r = try? await w.auth.send(APIRequest("GET", path)),
              NoticePicture.refusal(status: r.status, type: r.header("content-type") ?? "", length: Int64(r.body.count)) == nil,
              let cg = NoticePictures.decode(r.body) else {
            failed[k] = Date()
            return nil
        }
        let i = UIImage(cgImage: cg)
        if kept.count >= 200 { kept.removeAll() }
        kept[k] = i
        return i
    }
}

/// The level's glyph, as the web's inbox draws it.
struct InboxLevelGlyph: View {
    let row: InboxRow

    var body: some View {
        Group {
            switch row.level {
            case .important:
                Image(systemName: "bolt.fill").foregroundStyle(row.isUnread ? XbinColor.warn : XbinColor.subtle)
            case .quiet:
                Image(systemName: "circle.dashed").foregroundStyle(row.isNew ? XbinColor.accent : XbinColor.subtle)
            case .normal:
                Image(systemName: row.isNew ? "circle.fill" : "circle").foregroundStyle(row.isNew ? XbinColor.accent : XbinColor.subtle)
            }
        }
        .font(.system(size: 9, weight: .bold))
        .frame(width: 14, height: 14)
        .accessibilityHidden(true)
    }
}

/// History: how the notifications of the last 30 days ended — dismissed and
/// where, done, expired —, newest first, each with Restore (back on this
/// person's phones, standing again).
struct InboxHistoryView: View {
    let workspace: WorkspaceModel
    @State private var busy = false

    var body: some View {
        let inbox = workspace.inbox
        List {
            Section {
                if inbox.historyLoaded && inbox.history.isEmpty {
                    Text(InboxWords.historyEmpty).foregroundStyle(XbinColor.muted)
                        .accessibilityIdentifier("inbox-history-empty")
                }
                ForEach(inbox.history) { r in
                    HStack(spacing: 8) {
                        InboxRowView(row: r, workspace: workspace, history: true)
                        Button(InboxWords.restore) { Task { await inbox.change(.restore, .ids([r.id])) } }
                            .buttonStyle(.borderless).font(.callout.weight(.semibold))
                            .accessibilityLabel(Text(verbatim: "\(InboxWords.restore) \(r.title)"))
                            .accessibilityIdentifier("inbox-restore:\(r.id)")
                    }
                    .swipeActions(edge: .trailing) {
                        Button(InboxWords.restore) { Task { await inbox.change(.restore, .ids([r.id])) } }.tint(XbinColor.accent)
                    }
                    // (a container: its own identifier, the Restore button keeps its)
                    .accessibilityElement(children: .contain)
                    .accessibilityIdentifier("inbox-history-row:\(r.id)")
                }
                if !inbox.historyCursor.isEmpty {
                    Button("Load older") {
                        busy = true
                        Task { await inbox.loadHistory(more: true); busy = false }
                    }
                    .disabled(busy)
                }
            } footer: {
                Text(InboxWords.historyFooter)
            }
        }
        .concreteBackground()
        .navigationTitle(InboxWords.history)
        .refreshable { await inbox.loadHistory() }
        .task { await inbox.loadHistory() }
    }
}

#if DEBUG
/// The UI tests' probe (`-XbinInboxProbe YES`, Debug builds only): an
/// element whose label is what the phone holds — each delivered
/// notification's title, thread, interruption level and row, and the badge
/// (InboxNotifications.probe) — read again every second.
struct InboxProbe: View {
    static var asked: Bool { UserDefaults.standard.bool(forKey: "XbinInboxProbe") }
    @State private var text = ""

    var body: some View {
        Text(verbatim: text.isEmpty ? "-" : text).font(.system(size: 2)).opacity(0.02).frame(width: 4, height: 4)
            .allowsHitTesting(false)
            .accessibilityLabel(Text(verbatim: text.isEmpty ? "-" : text))
            .accessibilityIdentifier("inbox-probe")
            .task {
                while !Task.isCancelled {
                    text = await InboxNotifications.shared.probe()
                    try? await Task.sleep(nanoseconds: 1_000_000_000)
                }
            }
    }
}
#endif
