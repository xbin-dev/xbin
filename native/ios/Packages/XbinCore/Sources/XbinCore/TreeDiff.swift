import Foundation

/// The ops that turn one tree into another, matched by key (D350, tree.md
/// §17): what the app applies when a runtime that said `ready()` replaces
/// the kept copy it was showing — a node whose key, type, props and events
/// are unchanged gets no op, so its view and its state stay. The runtime's
/// own diff (`web/xb/rt-diff.js`) also minimises moves; this one only keeps
/// what it can, which is all a one-off swap needs. Iterative (no recursion
/// on tile-supplied input, native/AGENTS.md).
public enum TreeDiff {
    /// The ops from `a` to `b`, applied in order to a tree holding `a`
    /// (``Tree/apply(_:)``); nil when the roots differ in key or type (mount
    /// `b` instead). Empty when the trees are equal.
    public static func ops(from a: Node, to b: Node) -> [PatchOp]? {
        guard a.key == b.key, a.type == b.type else { return nil }
        // keys carry their parent's (tree.md §3): one that moved parents is
        // another tree — mount it
        let pa = parents(a), pb = parents(b)
        for (k, p) in pb where pa[k] != nil && pa[k] != p { return nil }
        var out: [PatchOp] = []
        var work: [(Node, Node)] = [(a, b)]
        while let (x, y) = work.popLast() {
            let set = y.props.filter { x.props[$0.key] != $0.value }
            if !set.isEmpty { out.append(.set(key: y.key, props: set)) }
            let unset = x.props.keys.filter { y.props[$0] == nil }.sorted()
            if !unset.isEmpty { out.append(.unset(key: y.key, props: unset)) }
            if x.events != y.events { out.append(.events(key: y.key, events: y.events)) }
            // children: drop what went (or changed type), then place each new
            // child at its index, left to right — kept ones moved, new ones
            // inserted whole
            let next = Dictionary(y.children.map { ($0.key, $0) }, uniquingKeysWith: { f, _ in f })
            var order: [String] = []
            var kept: [String: Node] = [:]
            for c in x.children {
                if let n = next[c.key], n.type == c.type {
                    order.append(c.key)
                    kept[c.key] = c
                } else {
                    out.append(.remove(key: c.key))
                }
            }
            for (i, c) in y.children.enumerated() {
                if let old = kept[c.key] {
                    if order.firstIndex(of: c.key) != i {
                        order.removeAll { $0 == c.key }
                        order.insert(c.key, at: i)
                        out.append(.move(key: c.key, parent: y.key, index: i))
                    }
                    work.append((old, c))
                } else {
                    order.insert(c.key, at: i)
                    out.append(.insert(parent: y.key, index: i, node: c))
                }
            }
        }
        return out
    }

    static func parents(_ root: Node) -> [String: String] {
        var out: [String: String] = [root.key: ""]
        var work = [root]
        while let n = work.popLast() {
            for c in n.children {
                out[c.key] = n.key
                work.append(c)
            }
        }
        return out
    }
}
