#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `files` (D419): the tile's files, opened in Quick Look.
struct FilesNodeView: View {
    let node: XbinNode

    var body: some View {
        UnknownNodeView(node: node)
    }
}
#endif
