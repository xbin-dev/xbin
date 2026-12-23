import SwiftUI
import XbinCore
import XbinRenderer

// What the app says while it connects and loads (D395, its words are
// XbinCore's WorkspaceMark/RefreshWords): the mark in Home's header and a
// screen's title, and the same words beside the grey layout Home and a
// screen draw before they have anything to show. No spinner, nothing dims,
// nothing waits on it; the one working line (D313) while a step runs. No
// '·': two facts are two Text elements.

/// A screen's (and Home's) one quiet mark (D348, D395, D402): the step —
/// Connecting, Signing in, Loading tiles, Loading the rest — and its seconds
/// from 5 s on; a failure's word and when it tries again; Offline while the
/// phone has no network. One line, under the bar's title (``BarMarked``).
/// Home's bar has room for which part of connecting a tunnel is at; why a
/// failure happened is never in the bar: Home's error row has it whole,
/// Connection too, a tap away, and VoiceOver hears it with the word.
///
/// The word stands still: what counts beside it — the seconds, a retry's
/// countdown — has its room from the start, whatever its digits.
struct RefreshMark: View {
    let mark: WorkspaceMark
    /// Room for what the transport does and when a failure tries again
    /// (Home's bar; a screen's holds the word).
    var roomy = false
    let open: () -> Void

    var body: some View {
        HStack(spacing: 5) {
            switch mark.kind {
            case .working: EmptyView()
            case .failed:
                Image(systemName: "exclamationmark.triangle").foregroundStyle(XbinColor.warn).accessibilityHidden(true)
            case .offline:
                Image(systemName: "wifi.slash").accessibilityHidden(true)
            }
            Text(verbatim: mark.title).foregroundStyle(mark.kind == .failed ? .primary : .secondary)
                .accessibilityValue(Text(verbatim: spokenRest))
                .accessibilityIdentifier("mark-title")
            if roomy, let b = mark.brief { Text(verbatim: b).fontWeight(.regular).accessibilityIdentifier("mark-brief") }
            if roomy, let r = mark.retry {
                Text(verbatim: "trying again in 00 s").hidden()
                    .overlay(alignment: .leading) {
                        Text(verbatim: r).foregroundStyle(.secondary).fixedSize().accessibilityIdentifier("mark-retry")
                    }
                    .fontWeight(.regular).monospacedDigit()
            }
        }
        .font(.caption2.weight(.semibold))
        .foregroundStyle(.secondary)
        .dynamicTypeSize(...DynamicTypeSize.xLarge) // (the bar's height is fixed)
        .lineLimit(1)
        // hung on the words' end, out of the layout: they are centred with or without it
        .overlay(alignment: .trailing) {
            if let s = mark.seconds {
                Color.clear.frame(width: 0, height: 0).overlay(alignment: .leading) {
                    Text(verbatim: s).font(.caption2.weight(.semibold)).monospacedDigit().foregroundStyle(.tertiary).fixedSize()
                        .dynamicTypeSize(...DynamicTypeSize.xLarge)
                        .accessibilityIdentifier("mark-seconds")
                        .padding(.leading, 5)
                }
            }
        }
        .overlay(alignment: .bottom) { if mark.kind == .working { WorkingLine(color: XbinColor.accent).offset(y: 3) } }
        .fixedSize()
        .padding(8).contentShape(Rectangle()).onTapGesture(perform: open).padding(-8) // (a tap beside it counts)
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(Text("Shows how this workspace is connected"))
        .accessibilityIdentifier(Self.identifier(mark.kind))
    }

    /// What VoiceOver hears after the word: what the bar doesn't draw.
    private var spokenRest: String {
        [mark.detail, roomy ? nil : mark.retry].compactMap { $0 }.joined(separator: ", ")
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

/// The mark's words where there is room for all of them (Connection, the
/// loading layouts' line): the title, its seconds or when it tries again;
/// then the detail (what the transport does, or why it failed). Each fact
/// its own element (`mark-title`, `mark-seconds`, `mark-retry`,
/// `mark-detail`).
struct MarkLines: View {
    let mark: WorkspaceMark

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
                    Text(verbatim: r).fontWeight(.regular).monospacedDigit().foregroundStyle(.secondary)
                        .accessibilityIdentifier("mark-retry")
                }
            }
            if let d = mark.detail {
                Text(verbatim: d).fontWeight(.regular)
                    .accessibilityIdentifier("mark-detail")
            }
        }
    }
}

/// A bar's title with the workspace's mark under it (D402). The title never
/// makes room for the mark: its width and its place across the bar are the
/// same whatever the mark says; it only stands a little higher while there is
/// one. (Beside the title, each new word and each new digit moved the icon
/// and the name.) A refresh over within ``patience`` shows none.
struct BarMarked: ViewModifier {
    let workspace: WorkspaceModel
    var roomy = false
    @State private var shown = false

    static let patience = 0.4
    /// How far the title goes up and the mark's line hangs below its frame.
    static let lift: CGFloat = 8

    func body(content: Content) -> some View {
        let due = workspace.homeLoaded && workspace.mark(now: Date()) != nil
        content
            .animation(.easeInOut(duration: 0.2)) { $0.offset(y: due && shown ? -Self.lift : 0) }
            .overlay(alignment: .bottom) {
                if due, shown { WorkspaceMarkView(workspace: workspace, roomy: roomy).offset(y: Self.lift) }
            }
            // the same room with a mark or without: a bar takes no taps outside its title's own frame, and the mark is wider
            // than a short name (200 pt with a retry) and under it. No wider than this: beside an iPad's search field and
            // agent button a wider one isn't centred any more, and the name goes to the left as that button comes
            .frame(minWidth: roomy ? 180 : 110, minHeight: 44)
            .task(id: due) {
                guard due else { shown = false; return }
                try? await Task.sleep(for: .seconds(Self.patience))
                if !Task.isCancelled { shown = true }
            }
    }
}

extension View {
    /// The workspace's mark under this bar title (``BarMarked``).
    func workspaceMark(_ workspace: WorkspaceModel, roomy: Bool = false) -> some View {
        modifier(BarMarked(workspace: workspace, roomy: roomy))
    }
}

/// The mark of `workspace`, read from its model and ticking once a second
/// while something counts (a step's seconds, a retry's countdown).
private struct WorkspaceMarkView: View {
    let workspace: WorkspaceModel
    var roomy = false
    @Environment(SceneModel.self) private var scene

    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            if let m = workspace.mark(now: ctx.date) {
                RefreshMark(mark: m, roomy: roomy) { scene.showConnection = true }
            }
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
