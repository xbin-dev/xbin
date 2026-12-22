import Foundation
import XbinCore

/// What "Copy diagnostics" hands over for a workspace, any workspace (D211,
/// D395): the app's version, how requests travel and what the tunnel does
/// (when there is one), the mark, live updates, the last refresh's steps,
/// then the log — scrubbed (TunnelLog), never written to disk.
///
/// Foundation and the app's own types only: app-stubcheck compiles this file.
@MainActor
enum ConnectionReport {
    static func text(_ w: WorkspaceModel, now: Date = Date()) -> String {
        var header = [
            "xbin \(AppInfo.version) (\(AppInfo.build)) — \(AppInfo.platform) — connection diagnostics \(TunnelLog.timestamp(now))",
            "workspace \(TunnelLog.shortWorkspace(w.id)) at \(w.origin.origin)",
            "status: \(w.tunnelStatus.summary(server: w.origin))",
        ]
        header += TunnelManager.shared.diagnosticLines(for: w)
        header.append("mark: \(w.mark(now: now)?.spoken ?? "none")")
        header.append("live updates: \(w.live.words(now: now))")
        header += RefreshWords.report(w.refreshStatus)
        return TunnelLog.shared.report(header: header, workspace: w.id)
    }
}
