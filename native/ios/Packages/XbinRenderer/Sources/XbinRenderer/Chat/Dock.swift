#if canImport(UIKit)
import SwiftUI
import XbinRendererModel

/// `dock` (D425): what waits for the person, over the composer.
struct DockNodeView: View {
    let node: XbinNode

    var body: some View {
        VStack(alignment: .leading, spacing: 8) { ForEach(node.children) { NodeView(node: $0) } }
    }
}
#endif
