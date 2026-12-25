import XbinRenderer

/// The person's contacts in the system's own list (`xbin.native.contact`, a
/// `tokenfield`). Package F builds it; this stands in for it.
@MainActor
enum TileContactPicker {
    static func pick(_ r: XbinContactRequest) async -> [XbinContact] { [] }
}
