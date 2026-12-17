import Foundation

/// The setting "Preload code" (D348): whether the app fetches the packs of
/// the tiles on the screen shown before they are opened. Requests the
/// person makes (opening a tile) are never held back by it.
public enum PreloadSetting: String, Sendable, CaseIterable, Identifiable {
    /// Unless the system asks for less data (Low Data Mode) — the default.
    case automatic
    /// Only on a path that isn't expensive (Wi-Fi, wired), and not in Low
    /// Data Mode.
    case wifiOnly
    case never

    public var id: String { rawValue }

    public static let key = "XbinPreloadCode"
    public static let fallback = PreloadSetting.automatic

    public var title: String {
        switch self {
        case .automatic: return "Automatically"
        case .wifiOnly: return "Only on Wi-Fi"
        case .never: return "Never"
        }
    }

    /// Whether to preload on a network path that is `constrained` (Low Data
    /// Mode) and `expensive` (cellular, a hotspot), and `satisfied` at all.
    public func allows(satisfied: Bool, constrained: Bool, expensive: Bool) -> Bool {
        guard satisfied else { return false }
        switch self {
        case .automatic: return !constrained
        case .wifiOnly: return !constrained && !expensive
        case .never: return false
        }
    }
}

/// The network as the app sees it (NWPathMonitor's answer, Foundation only
/// here): whether there is a way out, and what it costs.
public struct NetworkPath: Sendable, Equatable {
    public var satisfied: Bool
    public var constrained: Bool
    public var expensive: Bool

    public init(satisfied: Bool = true, constrained: Bool = false, expensive: Bool = false) {
        self.satisfied = satisfied
        self.constrained = constrained
        self.expensive = expensive
    }

    /// Until the monitor answers: online, free.
    public static let unknown = NetworkPath()
}
