import Foundation
import XbinCore

/// "Mute this tile" on a notification (D347): the tile its row is about —
/// a tile's own (`c/<tile>/…`), or, for what a tile agent session's
/// notify_user sent (sender `tile`, link `agent/<session>`), the session's
/// tile: the live directory's, else its history's.
@MainActor
enum InboxMute {
    static func tile(link: String, in w: WorkspaceModel) async -> String? {
        if link.hasPrefix("c/") {
            if case .tile(_, let path, _) = PushPayload(ws: "", kind: "tile", title: "", link: link).deepLink(appWorkspace: w.id) { return path }
            return nil
        }
        guard case .session(let session) = InboxPlace(link: link) else { return nil }
        if let cwd = w.sessions.first(where: { $0.id == session })?.cwd, !cwd.isEmpty { return cwd }
        let r = try? await w.auth.send(APIRequest("GET", "/api/xbin/agent/history/\(session)?limit=1"))
        guard let r, r.isSuccess, let cwd = (try? r.json())?["meta"]?["cwd"]?.stringValue, !cwd.isEmpty else { return nil }
        return cwd
    }
}
