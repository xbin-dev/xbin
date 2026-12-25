import XbinRenderer

/// Files of a tile's in the system's viewer (`xbin.native.preview`, `files`, a
/// message's file). Package M builds it; this stands in for it.
@MainActor
enum TileFilePreview {
    static func show(files: [XbinFileRef], index: Int, runtime: NativeTileRuntime) {}
}
