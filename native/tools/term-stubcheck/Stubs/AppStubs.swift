// The app types the terminal uses, as declared in App/Model (signatures only).
import Foundation
import Observation
import SwiftUI
import XbinCore
import XbinTerm

// Model/WorkspaceTransport.swift (what the terminal uses of it).
protocol WorkspaceTransport: Sendable {
    var origin: ServerOrigin { get }
    func ready() async throws -> ServerOrigin
}

@MainActor @Observable
final class WorkspaceModel {
    let auth: WorkspaceAuth
    var sessions: [TermDirectoryEntry] = []
    var origin: ServerOrigin { fatalError() }
    var transport: any WorkspaceTransport { fatalError() }
    var transportOrigin: ServerOrigin { transport.origin }
    init() { fatalError() }
    func refreshSessions() async {}
    func describe(_ error: any Error) -> String { "" }
    func open(_ s: Surface, in nav: WorkspaceNav) {}
    func name(of on: SessionTiles) -> String { "" }
}

// Model/Navigation.swift: a tile, from the list of a terminal's.
enum Surface { case tile(String) }

@MainActor @Observable
final class WorkspaceNav {}

// iOS 17's optional `@Environment(Type.self)`, and a sheet by its item (app-stubcheck's stubs have their own).
extension Environment {
    init<T: AnyObject & Observable>(_ objectType: T.Type) where Value == T? { fatalError() }
}
extension View {
    func sheet<Item: Identifiable, Content: View>(item: Binding<Item?>, onDismiss: (() -> Void)? = nil,
                                                  @ViewBuilder content: @escaping (Item) -> Content) -> some View { self }
}

// Model/SeveralTilesModel.swift, Shell/Screens/AddTiles.swift and SessionTilesView.swift: a session on several tiles.
@MainActor @Observable
final class TilePickModel: Identifiable {
    var pick: TilePick
    init(workspace: WorkspaceModel, first: String, has: [String] = []) { pick = TilePick(first: first, has: has) }
}

@MainActor @Observable
final class TilesHomeModel {
    var asking = false
    func settle(_ w: WorkspaceModel, _ on: SessionTiles) async -> Bool { true }
}

struct AddTilesSheet: View {
    let model: TilePickModel
    var add: (@MainActor () -> Void)?
    var body: some View { EmptyView() }
}

struct TilesHomeSheet: View {
    let model: TilesHomeModel
    var body: some View { EmptyView() }
}

struct SessionTilesButton: View {
    let workspace: WorkspaceModel
    let on: SessionTiles
    let open: @MainActor () -> Void
    var body: some View { EmptyView() }
}

struct SessionTilesSheet: View {
    let workspace: WorkspaceModel
    let on: SessionTiles
    var add: (@MainActor () -> Void)?
    let go: @MainActor (String) -> Void
    var body: some View { EmptyView() }
}

enum AppSettings {
    static var predictMode: String { get { "auto" } set {} }
    static var terminalFontSize: Double { get { 13 } set {} }
}

@MainActor
final class WebSocketTransport: TermTransport {
    init(transport: any WorkspaceTransport, path: String, token: String, events: @escaping @MainActor (TermTransportEvent) -> Void) {}
    func start() {}
    func send(_ m: TermWireMessage) {}
    func close() {}
}

// Shell/PanelStack.swift: whether the terminal's panel is in front.
extension EnvironmentValues {
    var panelActive: Bool { get { true } set {} }
}
