import Foundation
import Observation
import XbinCore

/// Who has which keys (`button shortcut`, rev 6, D419) in one tree: the
/// buttons on screen say theirs here, and of several with the same keys the
/// first in the tree has them — SwiftUI gives them to the last (iOS 27.2).
/// Under an open sheet, drawer or picker none has any: only the layer in
/// front counts.
@MainActor
@Observable
public final class ShortcutKeys {
    private struct Shown: Equatable {
        var keys: String
        var layer: Int
    }

    /// The buttons on screen, by node key.
    private var shown: [String: Shown] = [:]
    /// The layers up, each as often as it is.
    private var layers: [Int: Int] = [:]

    public init() {}

    /// The layer in front: 0 the screen, 1 a sheet over it, 2 one over that.
    public var front: Int { layers.keys.max() ?? 0 }

    public func raise(_ layer: Int) { layers[layer, default: 0] += 1 }

    public func lower(_ layer: Int) {
        guard let n = layers[layer] else { return }
        layers[layer] = n > 1 ? n - 1 : nil
    }

    /// `node`'s button came on screen, or its keys changed.
    public func show(_ node: String, _ keys: KeyShortcut, layer: Int) {
        let now = Shown(keys: keys.id, layer: layer)
        if shown[node] != now { shown[node] = now }
    }

    public func hide(_ node: String) { if shown[node] != nil { shown[node] = nil } }

    /// Whether `node`'s button has its keys now.
    public func has(_ node: String, in root: XbinNode?) -> Bool {
        guard let me = shown[node], me.layer == front else { return false }
        let same = Set(shown.filter { $0.value == me }.keys)
        guard same.count > 1, let root else { return true }
        // the first of them in the tree (a stack of its own: a tile's tree may be deep)
        var todo = [root]
        while let n = todo.popLast() {
            if same.contains(n.key) { return n.key == node }
            todo.append(contentsOf: n.children.reversed())
        }
        return false
    }
}
