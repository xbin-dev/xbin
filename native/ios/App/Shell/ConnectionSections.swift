import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

// Connection's parts every workspace has, direct ones too (D395): what the
// app does now (the mark's words, the transport's line, live updates, Try
// again), the steps of the last refresh with their times and results, and
// the log with Copy diagnostics. ConnectionView puts them together.

/// Connection as a sheet: the mark opens it (D395).
struct ConnectionSheet: View {
    let workspace: WorkspaceModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ConnectionView(workspace: workspace)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { dismiss() }.accessibilityIdentifier("connection-done")
                    }
                }
        }
    }
}

/// What the app does with the workspace now.
struct ConnectionNowSection: View {
    let workspace: WorkspaceModel

    var body: some View {
        Section {
            TimelineView(.periodic(from: .now, by: 1)) { ctx in
                LabeledContent("Now") {
                    if let m = workspace.mark(now: ctx.date) {
                        MarkLines(mark: m, limit: 400).multilineTextAlignment(.trailing)
                    } else {
                        Text("Up to date")
                    }
                }
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("connection-now")
            }
            if let a = TunnelManager.shared.activity(of: workspace.id) {
                TimelineView(.periodic(from: .now, by: 1)) { ctx in
                    LabeledContent("Tunnel") { Text(verbatim: a.line(now: ctx.date)).multilineTextAlignment(.trailing) }
                        .accessibilityIdentifier("connection-transport")
                }
            }
            TimelineView(.periodic(from: .now, by: 1)) { ctx in
                LabeledContent("Live updates") { Text(verbatim: workspace.live.words(now: ctx.date)).multilineTextAlignment(.trailing) }
                    .accessibilityIdentifier("connection-live")
            }
            Button("Try again", systemImage: "arrow.clockwise") { Task { await workspace.refresh(.asked) } }
                .accessibilityIdentifier("connection-try-again")
            #if DEBUG
            if RefreshDebug.shared.active {
                Button("Let the held step go") { RefreshDebug.shared.release() }
                    .accessibilityIdentifier("debug-release-step")
            }
            #endif
        } header: { Text("Now") } footer: {
            Text("Try again reads the workspace again now. Live updates are how changes made elsewhere reach this app.")
        }
    }
}

/// The steps of the last refresh, each with its time and result.
struct LastRefreshSection: View {
    let workspace: WorkspaceModel

    var body: some View {
        let s = workspace.refreshStatus
        Section {
            if s.steps.isEmpty {
                Text("None yet").foregroundStyle(.secondary)
            }
            ForEach(s.steps) { RefreshStepRow(record: $0) }
        } header: { Text("Last refresh") } footer: {
            if let at = s.startedAt {
                Text(Self.summary(s, at))
            }
        }
    }

    static func summary(_ s: RefreshStatus, _ at: Date) -> String {
        var out = "Started \(at.formatted(date: .omitted, time: .standard)): \(s.why?.words ?? "")."
        if s.running {
            out += " Still running."
        } else if let end = s.endedAt {
            out += " Took \(RefreshWords.duration(end.timeIntervalSince(at)))."
        }
        if s.attempt > 1 { out += " Try \(s.attempt) in a row." }
        return out
    }
}

/// One step: its name, why it was skipped or how it failed, its time.
struct RefreshStepRow: View {
    let record: RefreshStepRecord

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            icon.frame(width: 16)
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: record.step.name)
                switch record.outcome {
                case .skipped, .failed:
                    Text(verbatim: RefreshWords.outcome(record.outcome)).font(.caption).foregroundStyle(.secondary)
                case .ok, .running:
                    EmptyView()
                }
            }
            Spacer(minLength: 8)
            if let d = record.duration {
                Text(verbatim: RefreshWords.duration(d)).font(.callout.monospacedDigit()).foregroundStyle(.secondary)
            } else {
                Text("Running").font(.callout).foregroundStyle(.secondary)
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("refresh-step:\(record.step.rawValue)")
    }

    @ViewBuilder private var icon: some View {
        switch record.outcome {
        case .ok: Image(systemName: "checkmark").foregroundStyle(XbinColor.ok)
        case .skipped: Image(systemName: "minus").foregroundStyle(.secondary)
        case .failed: Image(systemName: "exclamationmark.triangle").foregroundStyle(XbinColor.warn)
        case .running: Image(systemName: "ellipsis").foregroundStyle(.secondary)
        }
    }
}

/// What happened lately (D211, D395): the newest lines here, all of them a
/// tap away, and the lot — with the app's version and the state now, no
/// keys or tokens — copied for a bug report.
struct ConnectionLogSection: View {
    let workspace: WorkspaceModel
    @State private var events: [String] = []
    @State private var copied = false

    var body: some View {
        Section {
            ForEach(Array(events.suffix(8).enumerated()), id: \.offset) { _, line in
                Text(verbatim: line).font(.caption2.monospaced()).foregroundStyle(.secondary).textSelection(.enabled)
            }
            if events.count > 8 {
                NavigationLink {
                    TunnelEventsView(workspace: workspace)
                } label: {
                    Text("All \(events.count) events")
                }
            }
            Button(copied ? "Copied" : "Copy diagnostics", systemImage: copied ? "checkmark" : "doc.on.doc") {
                UIPasteboard.general.string = ConnectionReport.text(workspace)
                copied = true
            }
            .accessibilityIdentifier("connection-copy-diagnostics")
        } header: { Text("Diagnostics") } footer: {
            Text("What the app did lately: the refreshes and their steps, sign-ins, live updates, and for a tunnel its connects, drops and retries. The copy holds no keys or tokens — paste it into a bug report.")
        }
        .task {
            while !Task.isCancelled {
                events = TunnelLog.shared.lines(workspace: workspace.id)
                try? await Task.sleep(nanoseconds: 2_000_000_000)
            }
        }
    }
}
