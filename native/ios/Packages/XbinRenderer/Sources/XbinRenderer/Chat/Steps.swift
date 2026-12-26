#if canImport(UIKit)
import SwiftUI
import XbinRendererModel

/// `steps` (D425): what was done on the way to an answer, folded to one line.
struct StepsNodeView: View {
    let node: XbinNode

    var body: some View {
        VStack(alignment: .leading, spacing: 8) { ForEach(node.children) { NodeView(node: $0) } }
    }
}
#endif
