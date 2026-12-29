import Foundation

// A session opened again (docs/protocol/agents.md §A session opened again) has
// a log of its own: its agent replays the conversation into it as it starts,
// under other seqs, without what xbin said in between. So that a reader keeps
// their place, the rows of the new log that are the ones on screen keep their
// names in the list (`AgentRows.goOn`): this says which they are.

enum SameRows {
    /// What a row is in whatever log: a call its agent's own id for it, a
    /// message or a thought its words. nil: a row no replay has (xbin's lines,
    /// a turn's end, what was asked and answered).
    enum Mark: Hashable {
        case call(String)
        case message(MessageRole, String)
        case thought(String)
        case plan([String])
    }

    static func mark(_ it: TranscriptItem) -> Mark? {
        switch it {
        case .tool(let t): return .call(t.toolCallId)
        case .message(let m):
            let words = trim(m.text)
            return .message(m.role, words.isEmpty ? m.files.map(\.name).joined(separator: "\n") : words)
        case .thought(let t): return .thought(trim(t.text))
        case .plan(let p): return .plan(p.entries.map(\.content))
        default: return nil
        }
    }

    /// The rows of `new` that are rows of `old`, by their ids (new → old):
    /// the same marks in the same order, as many as there are.
    static func pairs(old: [TranscriptItem], new: [TranscriptItem]) -> [String: String] {
        let a = old.compactMap { i in mark(i).map { (i.id, $0) } }
        let b = new.compactMap { i in mark(i).map { (i.id, $0) } }
        var gone = Set<Int>(), came = Set<Int>()
        for c in b.map(\.1).difference(from: a.map(\.1)) {
            switch c {
            case .remove(let at, _, _): gone.insert(at)
            case .insert(let at, _, _): came.insert(at)
            }
        }
        let stay = a.indices.filter { !gone.contains($0) }, are = b.indices.filter { !came.contains($0) }
        return Dictionary(zip(are, stay).map { (b[$0].0, a[$1].0) }, uniquingKeysWith: { x, _ in x })
    }
}
