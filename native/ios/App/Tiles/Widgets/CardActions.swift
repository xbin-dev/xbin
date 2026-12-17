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
/// `confirm` already. `open` (an inner screen) and `web` (the tile's web
/// page at that path) go to the screen's navigation; `share` shows the
/// share sheet; `then: "refresh"` refreshes the card — its live runtime,
/// or a kept copy's runtime starts (D348, D350).
@MainActor
struct CardActionRunner {
    let workspace: WorkspaceModel
    let tile: String
    /// Opens the tile at an inner screen (`""`: its root).
    let open: (String) -> Void
    /// After a call with `then: "refresh"`: the live runtime's `refresh`
    /// (a kept copy: its runtime starts).
    let refresh: () -> Void
    /// Opens the tile's web page at a path under `/c/<tile>/` (`./`: its
    /// root) and fragment.
    var web: (_ sub: String, _ fragment: String?) -> Void = { _, _ in }

    func run(_ req: XbinActionRequest) async -> NativeActionResult? {
        let known = workspace.catalog.tiles.map(\.path)
        switch NativeAction.check(req.action, tile: tile, known: known, valued: req.valued) {
        case .failure(let why):
            print("xbin card \(tile): action refused: \(why)")
            return NativeActionResult(ok: false, status: 0, body: .string(why.reason))
        case .success(.open(let route)):
            open(route)
            return nil
        case .success(.web(let path)):
            let (sub, fragment) = Self.webTarget(path, tile: tile)
            web(sub, fragment)
            return nil
        case .success(.copy(let text)):
            UIPasteboard.general.string = text
            return nil
        case .success(.share(let text, let url, let file)):
            var items: [Any] = []
            if let text { items.append(text) }
            if let url, let u = URL(string: url) { items.append(u) }
            if let file, let f = await fetch(file) { items.append(f) }
            if !items.isEmpty { Self.presentShare(items) }
            return nil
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

    /// A checked page path (`/c/<tile>/<rest>[?query][#fragment]`) as the
    /// tile surface's sub-path (`./` for the root, so it is never empty: an
    /// empty one opens the native view) and fragment. The query is dropped
    /// (the app's tile surface has none).
    static func webTarget(_ path: String, tile: String) -> (sub: String, fragment: String?) {
        var rest = Substring(path)
        var fragment: String?
        if let h = rest.firstIndex(of: "#") { fragment = String(rest[rest.index(after: h)...]); rest = rest[..<h] }
        if let q = rest.firstIndex(of: "?") { rest = rest[..<q] }
        let prefix = "/c/\(tile)/"
        let sub = rest.hasPrefix(prefix) ? String(rest.dropFirst(prefix.count)) : ""
        return (sub.isEmpty ? "./" : sub, fragment.flatMap { $0.isEmpty ? nil : $0 })
    }

    /// A file of the tile for the share sheet, fetched with its frame token
    /// and saved under its own name (TileResource, as the runtime's share).
    private func fetch(_ path: String) async -> URL? {
        guard let token = try? await workspace.frameTokens.token(for: tile) else { return nil }
        let headers = [TileScheme.frameTokenHeader: token, TileScheme.clientHeader: AppInfo.clientHeader, "Accept": "*/*"]
        guard let r = try? await workspace.transport.send(APIRequest("GET", path, headers: headers), to: workspace.origin),
              r.isSuccess else { return nil }
        let name = TileResource.dispositionName(r.header("Content-Disposition")) ?? TileResource.shareName(path)
        let dest = FileManager.default.temporaryDirectory.appendingPathComponent(name)
        return (try? r.body.write(to: dest)) != nil ? dest : nil
    }

    /// The share sheet over whatever is on top of the key window (on iPad a
    /// popover from the window's middle).
    static func presentShare(_ items: [Any]) {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let window = scenes.flatMap(\.windows).first(where: \.isKeyWindow), var top = window.rootViewController else { return }
        while let next = top.presentedViewController, !next.isBeingDismissed { top = next }
        let vc = UIActivityViewController(activityItems: items, applicationActivities: nil)
        if let pop = vc.popoverPresentationController {
            pop.sourceView = window
            pop.sourceRect = CGRect(x: window.bounds.midX, y: window.bounds.midY, width: 1, height: 1)
            pop.permittedArrowDirections = []
        }
        top.present(vc, animated: true)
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
    /// Whether the tree has a `split` or `tabs`: its columns and tabs join
    /// the window's bars, so a kept copy of it isn't painted (the panel's
    /// own bar items went missing behind one, XbinDuoBarTests test05).
    var holdsWindowNavigation: Bool {
        var work = [self]
        while let n = work.popLast() {
            if n.type == "split" || n.type == "tabs" { return true }
            work.append(contentsOf: n.children)
        }
        return false
    }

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
