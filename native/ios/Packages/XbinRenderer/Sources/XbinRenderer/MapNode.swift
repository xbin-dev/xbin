#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `map` (D419): places on a map.
struct MapNodeView: View {
    let node: XbinNode

    var body: some View {
        UnknownNodeView(node: node)
    }
}
#endif
