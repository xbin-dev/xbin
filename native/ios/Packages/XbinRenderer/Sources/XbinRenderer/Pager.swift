#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `pager` (D419): its children side by side, one at a time.
struct PagerNodeView: View {
    let node: XbinNode

    var body: some View {
        UnknownNodeView(node: node)
    }
}
#endif
