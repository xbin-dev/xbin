#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `tokenfield` (D419): a field that holds things (the people a letter goes to).
struct TokenFieldNodeView: View {
    let node: XbinNode

    var body: some View {
        UnknownNodeView(node: node)
    }
}
#endif
