import SwiftUI
import XbinCore
import XbinRenderer

// What the app says while it connects and loads (D395, its words are
// XbinCore's WorkspaceMark/RefreshWords): the mark in Home's header and a
// screen's title, and the same words beside the grey layout Home and a
// screen draw before they have anything to show. No spinner, nothing dims,
// nothing waits on it; the one working line (D313) while a step runs. No
// '·': two facts are two Text elements.

/// A screen's (and Home's) one quiet mark (D348, D395): the step —
/// Connecting, Signing in, Loading tiles, Loading the rest — and its
/// seconds from 5 s on; a failure with its reason and when it tries again;
/// Offline while the phone has no network. A tap opens Connection.
struct RefreshMark: View {
    let mark: WorkspaceMark
    /// A screen's title bar: less room, the reason cut shorter.
    var compact = false
    let open: () -> Void

    var body: some View {
        // the reason's line is cut to fit the bar (Connection has it whole); the rest keeps its size
        MarkLines(mark: mark, detailLimit: compact ? 22 : 30)
            .font(.caption2.weight(.semibold))
            .foregroundStyle(.secondary)
            .padding(.horizontal, 6).padding(.vertical, 3)
            .background(XbinColor.surface2, in: .xbinPlate)
            .overlay(alignment: .top) { if mark.kind == .working { WorkingLine(color: XbinColor.accent) } }
            .fixedSize()
            .layoutPriority(1)
            .contentShape(Rectangle())
            .onTapGesture(perform: open)
            .accessibilityElement(children: .contain)
            .accessibilityAddTraits(.isButton)
            .accessibilityHint(Text("Shows how this workspace is connected"))
            .accessibilityIdentifier(Self.identifier(mark.kind))
    }

    /// The identifiers the UI tests know: the working mark is the old
    /// "refreshing-mark", Offline the old "offline-mark".
    static func identifier(_ k: WorkspaceMark.Kind) -> String {
        switch k {
        case .working: return "refreshing-mark"
        case .failed: return "failed-mark"
        case .offline: return "offline-mark"
        }
    }
}

/// The mark's two lines: the title, its seconds or when it tries again;
/// then the detail (what the transport does, or why it failed). Each fact
/// its own element (`mark-title`, `mark-seconds`, `mark-retry`,
/// `mark-detail`).
struct MarkLines: View {
    let mark: WorkspaceMark
    /// The detail cut to about this many characters, at a word (nil:
    /// whole). By characters, not by a frame: the mark keeps its own size in
    /// the bar, and a frame there was laid out at the bar's first, smaller
    /// offer ("Could not conn…" seen on the simulator).
    var detailLimit: Int?

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 5) {
                if mark.kind == .offline { Image(systemName: "wifi.slash").accessibilityHidden(true) }
                Text(verbatim: mark.title).foregroundStyle(mark.kind == .failed ? .primary : .secondary)
                    .accessibilityIdentifier("mark-title")
                if let s = mark.seconds {
                    Text(verbatim: s).monospacedDigit().foregroundStyle(.tertiary).accessibilityIdentifier("mark-seconds")
                }
                if let r = mark.retry {
                    Text(verbatim: r).fontWeight(.regular).monospacedDigit().foregroundStyle(.tertiary)
                        .accessibilityIdentifier("mark-retry")
                }
            }
            if let d = mark.detail {
                Text(verbatim: detailLimit.map { Self.cut(d, $0) } ?? d).fontWeight(.regular)
                    .accessibilityLabel(Text(verbatim: d))
                    .accessibilityIdentifier("mark-detail")
            }
        }
    }

    /// `s` in at most about `n` characters, cut at a word.
    static func cut(_ s: String, _ n: Int) -> String {
        guard s.count > n else { return s }
        let head = s.prefix(n)
        let word = head.lastIndex(of: " ").map { head[..<$0] } ?? head
        return word.trimmingCharacters(in: .punctuationCharacters.union(.whitespaces)) + "…"
    }
}

/// The mark of `workspace`, read from its model and ticking once a second
/// while something counts (a step's seconds, a retry's countdown).
struct WorkspaceMarkView: View {
    let workspace: WorkspaceModel
    var compact = false
    @Environment(SceneModel.self) private var scene

    var body: some View {
        if ticks {
            TimelineView(.periodic(from: .now, by: 1)) { ctx in content(ctx.date) }
        } else {
            content(Date())
        }
    }

    private var ticks: Bool {
        let s = workspace.refreshStatus
        return s.running || s.retryAt != nil || TunnelManager.shared.activity(of: workspace.id)?.retryAt != nil
    }

    @ViewBuilder private func content(_ now: Date) -> some View {
        if let m = workspace.mark(now: now) {
            RefreshMark(mark: m, compact: compact) { scene.showConnection = true }
        }
    }
}

/// The status line beside a grey loading layout (Home or a screen with
/// nothing on the device yet): the mark's words, larger, and a tap to
/// Connection; ticking as the mark does.
struct LoadingStatusLine: View {
    let workspace: WorkspaceModel
    @Environment(SceneModel.self) private var scene

    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            let m = workspace.mark(now: ctx.date) ?? WorkspaceMark(kind: .working, title: RefreshPhase.connecting.words)
            MarkLines(mark: m)
                .font(.footnote.weight(.semibold))
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 6)
                .overlay(alignment: .top) { if m.kind == .working { WorkingLine(color: XbinColor.accent) } }
                .contentShape(Rectangle())
                .onTapGesture { scene.showConnection = true }
                .accessibilityElement(children: .contain)
                .accessibilityAddTraits(.isButton)
                .accessibilityIdentifier("loading-status")
        }
    }
}

/// Home's own layout in grey while it has nothing to show (no snapshot
/// yet): a few rows the shape of Home's, under the status line.
struct HomeLoadingRows: View {
    let workspace: WorkspaceModel

    var body: some View {
        Section {
            LoadingStatusLine(workspace: workspace)
            ForEach(0..<4, id: \.self) { i in
                HStack(spacing: 10) {
                    RoundedRectangle.xbinPlate.fill(XbinColor.surface2).frame(width: 22, height: 22)
                    RoundedRectangle.xbinPlate.fill(XbinColor.surface2).frame(width: [150, 110, 180, 90][i], height: 12)
                    Spacer()
                }
                .compactRow()
                .accessibilityHidden(true)
            }
        }
    }
}

/// A screen's layout in grey while Home hasn't loaded: two columns of card
/// shapes under the status line.
struct ScreenLoadingLayout: View {
    let workspace: WorkspaceModel

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: MobileGrid.margin) {
                LoadingStatusLine(workspace: workspace)
                LazyVGrid(columns: [GridItem(.flexible(), spacing: MobileGrid.margin), GridItem(.flexible(), spacing: MobileGrid.margin)],
                          spacing: MobileGrid.margin) {
                    ForEach(0..<4, id: \.self) { i in
                        RoundedRectangle.xbinPlate.fill(XbinColor.surface2).frame(height: i == 0 ? 120 : 90)
                    }
                }
                .accessibilityHidden(true)
            }
            .padding(MobileGrid.margin)
        }
        .background(XbinColor.background)
    }
}
