import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

/// Runs a card's actions (D350, native/spec/tree.md §14) — what a tap or a
/// control's change does when no live handler of the tile takes it: the
/// action is checked first (``NativeAction/check(_:tile:known:valued:)``: a
/// call only to this tile's own API, a page or a file of its own), then run
/// as the tile — a call with its frame token through the workspace's
/// transport, never the person's session. The renderer asked a call's
/// `confirm` already. `open` and `web` go to the screen's navigation;
/// `then: "refresh"` to the card's runtime when it is live.
///
/// The seam the control kit needs in today's screens (TileCard): the app's
/// new screens (`nx/mobile-app`) take it over with their card chrome.
@MainActor
struct CardActionRunner {
    let workspace: WorkspaceModel
    let tile: String
    /// Opens the tile at an inner screen (`""`: its root).
    let open: (String) -> Void
    /// After a call with `then: "refresh"`: the live runtime's `refresh`.
    let refresh: () -> Void

    func run(_ req: XbinActionRequest) async -> NativeActionResult? {
        let known = workspace.catalog.tiles.map(\.path)
        switch NativeAction.check(req.action, tile: tile, known: known, valued: req.valued) {
        case .failure(let why):
            print("xbin card \(tile): action refused: \(why)")
            return NativeActionResult(ok: false, status: 0, body: .string(why.reason))
        case .success(.open(let route)):
            open(route)
            return nil
        case .success(.web):
            open("") // the tile itself: its web page is in its menu (the app's screens open it directly)
            return nil
        case .success(.copy(let text)):
            UIPasteboard.general.string = text
            return nil
        case .success(.share):
            return nil // a card has no share sheet here (the app's screens present one)
        case .success(.call(let call)):
            let r = await send(call, value: req.value)
            if r.ok && call.refreshes { refresh() }
            return r
        }
    }

    /// One request to the tile's own API with its frame token (renewed once
    /// on a 401), as TileUploader sends an upload.
    private func send(_ call: NativeAction.Call, value: JSONValue?) async -> NativeActionResult {
        let body = call.body(value: value)
        for attempt in 0..<2 {
            let token: String
            do {
                token = attempt == 0 ? try await workspace.frameTokens.token(for: tile) : try await workspace.frameTokens.renew(tile)
            } catch {
                return NativeActionResult(ok: false, status: 0, body: .string("no frame token"))
            }
            guard let origin = try? await workspace.transport.ready(), let url = origin.url(path: call.path) else {
                return NativeActionResult(ok: false, status: 0, body: .string("offline"))
            }
            var req = URLRequest(url: url)
            req.httpMethod = call.method
            req.timeoutInterval = 60
            req.setValue(token, forHTTPHeaderField: TileScheme.frameTokenHeader)
            req.setValue(AppInfo.clientHeader, forHTTPHeaderField: TileScheme.clientHeader)
            req.setValue("application/json", forHTTPHeaderField: "Accept")
            if body != nil { req.setValue("application/json", forHTTPHeaderField: "Content-Type") }
            do {
                let (data, resp) = try await workspace.transport.upload(req, from: body.map { Data($0.jsonString.utf8) } ?? Data(), delegate: nil)
                guard let h = resp as? HTTPURLResponse else { return NativeActionResult(ok: false, status: 0) }
                if h.statusCode == 401, attempt == 0 {
                    await workspace.frameTokens.invalidate(tile, token: token)
                    continue
                }
                let answer = (try? JSONValue(parsing: data)) ?? (data.isEmpty ? .null : .string(String(decoding: data, as: UTF8.self)))
                return NativeActionResult(ok: (200..<300).contains(h.statusCode), status: h.statusCode, body: answer)
            } catch {
                return NativeActionResult(ok: false, status: 0, body: .string(error.localizedDescription))
            }
        }
        return NativeActionResult(ok: false, status: 401)
    }

    /// Debug and the UI tests (`-XbinCardsKept YES`): cards never start a
    /// runtime, so every card is its kept copy.
    static var keptOnly: Bool { UserDefaults.standard.bool(forKey: "XbinCardsKept") }

    /// The box today's two-column screens give a card (D125's grid): its
    /// content inside the 10-point inset, as the kit's `xbin.native.card`.
    static func box(_ size: CardSize) -> NativeCardBox {
        let c = XbinWidgetMetrics.contentSize(size, screenWidth: 390)
        return NativeCardBox(span: size == .small ? 2 : 4, rows: .count(3), cols: 4, width: c.width, height: c.height)
    }
}

extension Node {
    /// Whether any node of the tree carries an action (a kept card takes
    /// taps only then: a classic widget's controls need its runtime).
    var hasActions: Bool {
        var work = [self]
        while let n = work.popLast() {
            if n.props["action"] != nil || (n.type == "kv" && (n.props["rows"]?.arrayValue ?? []).contains { $0["action"] != nil }) { return true }
            work.append(contentsOf: n.children)
        }
        return false
    }
}
