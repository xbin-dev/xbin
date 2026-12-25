import Foundation
import XbinCore

/// Where a file pasted or dropped into a text goes (D419): the `attach`
/// button of the same screen or sheet, which reports it as if it had picked it.
@MainActor
public enum AttachTarget {
    static let bounds: Set<String> = ["screen", "sheet"]

    /// The first `attach` button that can be pressed in the nearest screen or
    /// sheet around `key`; nil without one. What lies in a sheet or a screen
    /// of its own inside that one is not looked at.
    public static func button(for key: String, in root: XbinNode?) -> XbinNode? {
        guard let root, let place = path(to: key, from: root)?.last(where: { bounds.contains($0.type) }) else { return nil }
        var work = Array(place.children.reversed())
        while let n = work.popLast() {
            if n.type == "button", n.props.object("attach") != nil, !n.props.bool("disabled"), !n.props.bool("busy") { return n }
            if !bounds.contains(n.type) { work.append(contentsOf: n.children.reversed()) }
        }
        return nil
    }

    /// The nodes from the root down to `key`.
    private static func path(to key: String, from root: XbinNode) -> [XbinNode]? {
        var work: [(XbinNode, [XbinNode])] = [(root, [root])]
        while let (n, way) = work.popLast() {
            if n.key == key { return way }
            for c in n.children { work.append((c, way + [c])) }
        }
        return nil
    }
}
