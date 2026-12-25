import SwiftUI
import XbinCore
import XbinRenderer

/// The notification inbox (D347) in Needs you: one section per workspace
/// that has it — its live notifications by source, then by group (a
/// conversation, a session, a job), important and unread first; each row
/// the level's glyph as the web draws it (important: a bolt; normal: a dot,
/// filled while unread; quiet: a dashed one), its title, one line of its
/// body, a count when later sends collapsed into it, its age. Swipe to
/// dismiss (it goes to History), Mark read; Mark all read in the header;
/// History (30 days) with Restore. Opening a row does what a tap on its
/// notification does; a tile's buttons stand under its row (InboxRowActs). What Needs you lists above it (an agent session's
/// request, the workspace agent's approvals) isn't listed twice.
struct InboxNotificationsSection: View {
    let workspace: WorkspaceModel
    /// More than one workspace in the list: the header names this one.
    let named: Bool
    let open: (InboxRow) -> Void

    var body: some View {
        let inbox = workspace.inbox
        let rows = inbox.shown
        let sources = InboxList.grouped(rows)
        let unread = rows.contains(where: \.isUnread)
        Section {
            if !inbox.mirror.loaded {
                Text("Reading your notifications…").font(.callout).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("inbox-notifications-loading")
            } else if rows.isEmpty {
                Text("No notifications.").font(.callout).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("inbox-notifications-empty")
            }
            ForEach(sources) { src in
                InboxSourceRow(title: InboxWords.source(src.source, title: workspace.tile(src.tile)?.title), unread: src.unread,
                               workspace: workspace, tile: src.tile)
                    .listRowInsets(EdgeInsets(top: 8, leading: 16, bottom: 2, trailing: 16))
                    .listRowSeparator(.hidden, edges: .bottom)
                ForEach(src.groups) { g in
                    ForEach(g.rows) { r in
                        // the group's title rides on its first row (a row of its own would take a row's height)
                        VStack(alignment: .leading, spacing: 2) {
                            if r.id == g.rows.first?.id, !g.title.isEmpty {
                                Text(verbatim: g.title).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                                    .lineLimit(1).padding(.leading, 22)
                                    .accessibilityAddTraits(.isHeader)
                                    .accessibilityIdentifier("inbox-group:\(src.source)/\(g.key)")
                            }
                            Button { open(r) } label: { InboxRowView(row: r) }
                                .tint(.primary)
                                .accessibilityAction(named: Text(InboxWords.dismiss)) { Task { await inbox.change(.dismiss, .ids([r.id])) } }
                                .accessibilityValue(Text(verbatim: InboxWords.spoken(r)))
                                .accessibilityIdentifier("inbox-row:\(r.id)")
                            if !r.actions.isEmpty { InboxRowActs(row: r, inbox: inbox, open: open) }
                        }
                        .swipeActions(edge: .trailing) {
                            Button(InboxWords.dismiss, role: .destructive) {
                                Task { await inbox.change(.dismiss, .ids([r.id])) }
                            }
                        }
                        .swipeActions(edge: .leading) {
                            if r.isUnread {
                                Button(InboxWords.markRead) { Task { await inbox.change(.read, .ids([r.id])) } }.tint(XbinColor.accent)
                            }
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
            }
            .accessibilityIdentifier("inbox-history:\(workspace.id)")
        } header: {
            HStack(spacing: 8) {
                if named { BrandIcon(workspace: workspace, size: 18) }
                Text(InboxWords.section)
                if named { Text(verbatim: workspace.title).foregroundStyle(XbinColor.muted) }
                Spacer(minLength: 4)
                if unread {
                    Button(InboxWords.markAllRead) { Task { await inbox.change(.read, .all) } }
                        .font(.caption.weight(.semibold)).buttonStyle(.borderless)
                        .accessibilityIdentifier("inbox-read-all:\(workspace.id)")
                }
            }
            .textCase(nil)
        }
    }
}

/// A source's line over its rows: a tile's plate (D369, as the web's
/// inbox heading), its name, its unread count.
private struct InboxSourceRow: View {
    let title: String
    let unread: Int
    let workspace: WorkspaceModel
    /// The source's tile ("" for xbind's own senders).
    let tile: String

    var body: some View {
        HStack(spacing: 6) {
            if !tile.isEmpty { TilePlate(workspace: workspace, path: tile, points: 16, relativeTo: .subheadline, place: "inbox") }
            Text(verbatim: title).font(.subheadline.weight(.semibold)).foregroundStyle(XbinColor.text).lineLimit(1)
            Spacer(minLength: 4)
            if unread > 0 {
                Text(verbatim: "\(unread)").font(.caption.weight(.bold)).monospacedDigit()
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(XbinColor.accent, in: .xbinPlate).foregroundStyle(XbinColor.onAccent)
                    .accessibilityLabel(Text(verbatim: "\(unread) unread"))
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// One notification: the level's glyph, the title, a line of the body, the
/// collapsed count, the age — each its own element. A row that waits for
/// the person wears the needs-you mark (D313).
struct InboxRowView: View {
    let row: InboxRow
    var history = false

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            if history {
                Text(verbatim: InboxWords.state(row.state)).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                    .frame(minWidth: 64, alignment: .leading)
            } else {
                InboxLevelGlyph(row: row).padding(.top, 3)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: row.title.isEmpty ? "Notification" : row.title)
                    .font(.callout.weight(row.isUnread ? .semibold : .regular))
                    .foregroundStyle(row.isUnread || history ? XbinColor.text : XbinColor.muted)
                    .lineLimit(2).multilineTextAlignment(.leading)
                if history, !InboxActsLook(row).did.isEmpty {
                    Text(verbatim: InboxActsLook(row).did).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.text).lineLimit(1)
                }
                if !row.body.isEmpty {
                    Text(verbatim: row.body).font(.caption).foregroundStyle(XbinColor.muted).lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if row.count > 1 {
                Text(verbatim: "\(row.count)").font(.caption2.weight(.semibold)).monospacedDigit()
                    .padding(.horizontal, 5).padding(.vertical, 1)
                    .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(XbinColor.muted.opacity(0.6), lineWidth: 1))
                    .foregroundStyle(XbinColor.muted)
                    .accessibilityLabel(Text(verbatim: "\(row.count) times"))
            }
            Text(verbatim: InboxWords.ago(row.updated)).font(.caption.monospacedDigit()).foregroundStyle(XbinColor.muted)
        }
        .padding(.vertical, 2)
        .liveMark(row.needs && row.isLive && !history ? .needs : nil)
        .accessibilityElement(children: .combine)
        .accessibilityValue(Text(verbatim: history ? InboxWords.state(row.state) : InboxWords.spoken(row)))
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
                Image(systemName: "circle.dashed").foregroundStyle(row.isUnread ? XbinColor.accent : XbinColor.subtle)
            case .normal:
                Image(systemName: row.isUnread ? "circle.fill" : "circle").foregroundStyle(row.isUnread ? XbinColor.accent : XbinColor.subtle)
            }
        }
        .font(.system(size: 9, weight: .bold))
        .frame(width: 14, height: 14)
        .accessibilityHidden(true)
    }
}

/// History: dismissed, resolved and expired notifications of the last 30
/// days, newest first, each with Restore (it comes back read).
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
                        InboxRowView(row: r, history: true)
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
