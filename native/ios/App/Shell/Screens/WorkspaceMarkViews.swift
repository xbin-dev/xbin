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
/// Connecting, Signing in, Loading tiles, Loading the rest — its seconds
/// from 5 s on and, under it, what the transport does; a failure's word
/// and, under it, when it tries again; Offline while the phone has no
/// network. The reason is never in the bar: Home's error row has it whole,
/// a screen has it a tap away in Connection, VoiceOver hears it with the
/// word. A tap opens Connection.
///
/// The bar's title comes first (its layout priority, the caller's): the
/// mark gives way — its second line, then its seconds, then its word,
/// never cut mid-word — down to its least form, which it never loses: the
/// 14 pt working line, the warning glyph, `wifi.slash`. So a title gives up
/// at most `lead` + 14 pt for it. With `wordLast` (Home), a working step's
/// least form is its word: it is transient and what D395 is for, and the
/// title is cut in the middle for it until the step ends. The space before
/// the mark is its own (`lead`), so the caller's stack has none.
struct RefreshMark: View {
    let mark: WorkspaceMark
    var lead: CGFloat = 6
    var wordLast = false
    let open: () -> Void

    var body: some View {
        ViewThatFits(in: .horizontal) {
            plate(second: second, seconds: true).padding(.leading, lead)
            if let d = second, mark.kind == .working, d.count > 24 { plate(second: MarkLines.cut(d, 24), seconds: true).padding(.leading, lead) }
            plate(second: nil, seconds: true).padding(.leading, lead)
            plate(second: nil, seconds: false).padding(.leading, lead)
            if !(wordLast && mark.kind == .working) { least.padding(.leading, lead) }
        }
        .contentShape(Rectangle())
        .onTapGesture(perform: open)
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(Text("Shows how this workspace is connected"))
        .accessibilityIdentifier(Self.identifier(mark.kind))
    }

    /// The second line in the bar: what the transport does while a step
    /// runs, when a failure tries again.
    private var second: String? {
        switch mark.kind {
        case .working: return mark.detail
        case .failed: return mark.retry
        case .offline: return nil
        }
    }

    private func plate(second: String?, seconds: Bool) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 5) {
                if mark.kind == .offline { Image(systemName: "wifi.slash").accessibilityHidden(true) }
                Text(verbatim: mark.title).foregroundStyle(mark.kind == .failed ? .primary : .secondary)
                    .accessibilityValue(Text(verbatim: spokenRest(second: second, seconds: seconds)))
                    .accessibilityIdentifier("mark-title")
                if seconds, let s = mark.seconds {
                    Text(verbatim: s).monospacedDigit().foregroundStyle(.tertiary).accessibilityIdentifier("mark-seconds")
                }
            }
            if let second {
                Text(verbatim: second).fontWeight(.regular).monospacedDigit().foregroundStyle(mark.kind == .failed ? .tertiary : .secondary)
                    .accessibilityLabel(Text(verbatim: mark.kind == .failed ? (mark.retry ?? second) : (mark.detail ?? second)))
                    .accessibilityIdentifier(mark.kind == .failed ? "mark-retry" : "mark-detail")
            }
        }
        .font(.caption2.weight(.semibold))
        .foregroundStyle(.secondary)
        .padding(.horizontal, 6).padding(.vertical, 3)
        .background(XbinColor.surface2, in: .xbinPlate)
        .overlay(alignment: .top) { if mark.kind == .working { WorkingLine(color: XbinColor.accent) } }
        .fixedSize()
    }

    /// What VoiceOver hears after the word: what the bar doesn't draw of
    /// it — the reason always, the seconds and the second line when given way.
    private func spokenRest(second drawn: String?, seconds: Bool) -> String {
        var rest: [String] = []
        if !seconds, let s = mark.seconds { rest.append(s) }
        switch mark.kind {
        case .failed:
            if let d = mark.detail { rest.append(d) }
            if drawn == nil, let r = mark.retry { rest.append(r) }
        case .working:
            if drawn == nil, let d = mark.detail { rest.append(d) }
        case .offline:
            break
        }
        return rest.joined(separator: ", ")
    }

    /// No room even for the word: the working line alone, or the state's
    /// glyph — never nothing (14 pt).
    @ViewBuilder private var least: some View {
        Group {
            switch mark.kind {
            case .working:
                Color.clear.frame(width: 14, height: 18).overlay(alignment: .center) { WorkingLine(color: XbinColor.accent).frame(height: 2) }
            case .failed:
                Image(systemName: "exclamationmark.triangle").font(.caption2.weight(.semibold)).foregroundStyle(XbinColor.warn)
                    .frame(width: 14, height: 18)
            case .offline:
                Image(systemName: "wifi.slash").font(.caption2.weight(.semibold)).foregroundStyle(.secondary).frame(width: 14, height: 18)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: mark.spoken))
        .accessibilityIdentifier("mark-least")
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
    /// The space before the mark (part of it: the caller's stack has none).
    var lead: CGFloat = 6
    /// A working step's word is its least form (Home): RefreshMark.
    var wordLast = false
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
            RefreshMark(mark: m, lead: lead, wordLast: wordLast) { scene.showConnection = true }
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
