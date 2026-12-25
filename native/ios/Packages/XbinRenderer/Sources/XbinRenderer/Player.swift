#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `player` (D419): sound or film of the tile's own.
struct PlayerNodeView: View {
    let node: XbinNode

    var body: some View {
        UnknownNodeView(node: node)
    }
}
#endif
