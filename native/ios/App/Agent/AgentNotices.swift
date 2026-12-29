import Observation
import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer

/// xbin's own lines at the top of a tile agent session (docs/protocol/agents.md
/// → `notice`): drawn as the web's Agent tab draws them, a quiet line; one
/// that is information alone (`info`) has a small × — "Don't show this
/// again" — that hides it by its words, here and in every later session, on
/// every device: the person's `dismissed` pref, kind `notices`, written
/// read-modify-write so every other kind and unknown key stays
/// (NoticeDismiss: the web's bx-dismiss.js rules — the key, the newest 100,
/// 180 days, renewed once 30 days old while still said). A hidden line keeps
/// its row, empty, so the transcript doesn't move.
@MainActor
@Observable
final class NoticeDismissals {
    private static var stores: [String: NoticeDismissals] = [:]
    static func of(_ w: WorkspaceModel) -> NoticeDismissals {
        if let s = stores[w.id] { return s }
        let s = NoticeDismissals(workspace: w)
        stores[w.id] = s
        return s
    }

    let workspace: WorkspaceModel
    /// The stored value (nil: not read yet — nothing hidden, nothing pruned).
    private(set) var value: XbinCore.JSONValue?
    @ObservationIgnored private var loading = false
    @ObservationIgnored private var renewed: Set<String> = []
    @ObservationIgnored private var chain: Task<Void, Never>?
    /// Changes made here, and those whose write isn't answered yet: a read
    /// that began before one, or lands while one is on its way, says the
    /// store as it was and is never shown over it (a row's load used to put
    /// a dismissed line back until the next read — 2026-12-17).
    @ObservationIgnored private var changes = 0
    @ObservationIgnored private var writing = 0

    private init(workspace: WorkspaceModel) { self.workspace = workspace }

    func load() async {
        guard !loading else { return }
        loading = true
        defer { loading = false }
        let before = changes
        guard let v = await read() else { return }
        #if DEBUG
        // forces the order a slow network makes (a test's knob, -XbinNoticeReadDelay <s>): this read's answer
        // lands after the × was tapped and its write answered
        let delay = UserDefaults.standard.double(forKey: "XbinNoticeReadDelay")
        if delay > 0 { try? await Task.sleep(for: .seconds(delay)) }
        #endif
        let stale = before != changes || writing > 0
        #if DEBUG
        NSLog("xbin-notice load %@ (hidden here %d, read %d)", stale ? "dropped: a change since" : "applied", hiddenCount(value), hiddenCount(v))
        #endif
        if !stale { value = v }
    }

    #if DEBUG
    private func hiddenCount(_ v: XbinCore.JSONValue?) -> Int { v?["notices"]?.objectValue?.count ?? 0 }
    #endif

    private func read() async -> XbinCore.JSONValue? {
        guard let r = try? await workspace.auth.send(APIRequest("GET", NoticeDismiss.path)) else { return nil }
        if r.status == 404 { return .object(NoticeDismiss.normalize(nil)) }
        guard r.isSuccess else { return nil }
        return .object(NoticeDismiss.normalize(try? r.json()))
    }

    func hidden(_ key: String) -> Bool { NoticeDismiss.isDismissed(value, key) }

    /// The × : the line's words dismissed, stored one change at a time.
    func dismiss(_ key: String) { change { NoticeDismiss.dismiss($0, key: key, at: Date()) } }

    /// A dismissal applied here and due for renewal is renewed, once a page.
    func applied(_ key: String) {
        guard hidden(key), !renewed.contains(key), NoticeDismiss.stale(value, key: key, now: Date()) else { return }
        renewed.insert(key)
        change { NoticeDismiss.isDismissed($0, key) ? NoticeDismiss.dismiss($0, key: key, at: Date()) : ($0 ?? .object(NoticeDismiss.normalize(nil))) }
    }

    /// Read, change, write — after the change before it; shown at once.
    private func change(_ f: @escaping @MainActor (XbinCore.JSONValue?) -> XbinCore.JSONValue) {
        changes += 1
        writing += 1
        value = f(value)
        let before = chain
        chain = Task { [weak self] in
            await before?.value
            guard let self else { return }
            defer { self.writing -= 1 }
            guard let cur = await self.read() else { return }
            let next = f(cur)
            let stored = (try? await self.workspace.auth.send(NoticeDismiss.write(next))).map { $0.isSuccess || $0.status == 404 } ?? false
            // the last change on its way says what is shown (an earlier one's answer would hide a later one's line again)
            if self.writing == 1 { self.value = stored ? next : cur } // not stored: shown again, never hidden here and kept nowhere
        }
    }
}

/// One notice row. One that says which session the conversation goes on from
/// opens it (docs/protocol/agents.md §A session opened again).
struct AgentNoticeRow: View {
    let workspace: WorkspaceModel
    let notice: NoticeLine
    var cwd: String?
    @State private var earlier: AgentHistoryTarget?
    /// The web's title of that press.
    static let opensEarlier = "Open the earlier session"

    var body: some View {
        let store = NoticeDismissals.of(workspace)
        let key = NoticeDismiss.offer(text: notice.text, info: notice.info)
        if let key, store.hidden(key) {
            Color.clear.frame(height: 0).onAppear { store.applied(key) }
        } else if !notice.from.isEmpty {
            Button { earlier = AgentHistoryTarget(id: notice.from) } label: {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: XbinGlyphs.symbol("info")).font(.caption).foregroundStyle(XbinColor.muted)
                    Text(verbatim: notice.text).font(.footnote).foregroundStyle(XbinColor.accentText).multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    Image(systemName: "chevron.right").font(.caption2.weight(.semibold)).foregroundStyle(XbinColor.muted)
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, 12).padding(.vertical, 4).frame(minHeight: 36)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint(Text(verbatim: Self.opensEarlier))
            .accessibilityIdentifier("agent-notice-earlier")
            .sheet(item: $earlier) { t in AgentHistorySheet(workspace: workspace, cwd: cwd, id: t.id) }
        } else {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: XbinGlyphs.symbol("info")).font(.caption).foregroundStyle(XbinColor.muted)
                Text(verbatim: notice.text).font(.footnote).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if let key {
                    Button { store.dismiss(key) } label: { Image(systemName: "xmark").font(.caption2.weight(.semibold)) }
                        .buttonStyle(.borderless)
                        .foregroundStyle(XbinColor.muted)
                        .accessibilityLabel(NoticeDismiss.label)
                        .accessibilityHint(NoticeDismiss.title)
                        .accessibilityIdentifier("agent-notice-dismiss")
                }
            }
            .padding(.horizontal, 12).padding(.vertical, 4)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("agent-notice")
            .task { await store.load() }
        }
    }
}
