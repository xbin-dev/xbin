import Foundation
import Network
import Observation
import XbinCore

/// The device's network as the app needs it (D348): whether there is a way
/// out at all (a native tile's "Offline", the screens' bar), and what it
/// costs — Low Data Mode (`isConstrained`), cellular or a hotspot
/// (`isExpensive`) — which "Preload code" weighs (``PreloadSetting``).
/// One NWPathMonitor for the app.
@MainActor
@Observable
final class NetworkWatch {
    static let shared = NetworkWatch()

    private(set) var path = NetworkPath.unknown
    @ObservationIgnored private let monitor = NWPathMonitor()

    private init() {
        monitor.pathUpdateHandler = { p in
            let next = NetworkPath(satisfied: p.status == .satisfied, constrained: p.isConstrained, expensive: p.isExpensive)
            Task { @MainActor in
                if NetworkWatch.shared.path != next { NetworkWatch.shared.path = next }
            }
        }
        monitor.start(queue: DispatchQueue(label: "dev.xbin.network-watch"))
    }

    var online: Bool { path.satisfied }

    /// Whether the person's setting lets the app preload code now.
    var mayPreload: Bool {
        PreloadSetting.current.allows(satisfied: path.satisfied, constrained: path.constrained, expensive: path.expensive)
    }
}

extension PreloadSetting {
    /// Settings → Preload code (``PreloadSetting/key`` in the app's defaults).
    static var current: PreloadSetting {
        get { UserDefaults.standard.string(forKey: key).flatMap(PreloadSetting.init(rawValue:)) ?? fallback }
        set { UserDefaults.standard.set(newValue.rawValue, forKey: key) }
    }
}
