#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `edits` (D419): a suggested rewrite, accepted or rejected change by change.
struct EditsNodeView: View {
    let node: XbinNode

    var body: some View {
        UnknownNodeView(node: node)
    }
}
#endif
