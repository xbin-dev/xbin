#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `separator` (D419): a line with a word on it, between rows or messages.
struct SeparatorNodeView: View {
    let node: XbinNode

    var body: some View {
        UnknownNodeView(node: node)
    }
}
#endif
