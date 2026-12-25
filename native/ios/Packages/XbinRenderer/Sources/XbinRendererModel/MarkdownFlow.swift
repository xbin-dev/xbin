import Foundation

// A markdown document as text a person can select across its paragraphs
// (`markdown` `selectable`, D419): the blocks flattened into lines, each with
// what stands before it (a quote's bar, a list's marker) and the room above
// it, as MarkdownView's stacks leave it. Lines that follow each other are
// drawn by one text view; code and tables stay views of their own between
// them. The view (SelectableText.swift) turns a line into an attributed
// paragraph.

/// What stands before a line.
public enum FlowLead: Sendable, Hashable {
    /// A quote: its bar and the room after it.
    case quote
    /// A list item: the room its marker takes; `shown` on its first line.
    case item(FlowMarker, shown: Bool)
}

public enum FlowMarker: Sendable, Hashable {
    case text(String)
    /// A task's box.
    case task(checked: Bool)

    /// As it reads in plain text.
    public var plain: String {
        switch self {
        case .text(let s): return s
        case .task(let checked): return checked ? "[x]" : "[ ]"
        }
    }

    public var spoken: String {
        if case .task(let checked) = self { return checked ? "done" : "to do" }
        return plain
    }
}

/// One paragraph of the flow.
public struct FlowLine: Sendable, Hashable {
    public enum Kind: Sendable, Hashable {
        case heading(Int)
        case body
        case rule
    }

    public var kind: Kind
    public var runs: [MarkdownRun]
    /// Outermost first.
    public var leads: [FlowLead]
    /// The room above it, in points.
    public var above: Double

    public var quoted: Bool { leads.contains(.quote) }

    /// Its words, with its marker, as they are copied.
    public var plain: String { words(\.plain) }
    /// The same as they are read out: a task is done or to do.
    public var spoken: String { words(\.spoken) }

    private func words(_ marker: (FlowMarker) -> String) -> String {
        let marks = leads.compactMap { l -> String? in if case .item(let m, true) = l { return marker(m) } else { return nil } }
        return (marks + [runs.map(\.text).joined()]).filter { !$0.isEmpty }.joined(separator: " ")
    }
}

/// A piece of the document, drawn by one view.
public enum FlowPiece: Sendable, Hashable {
    /// Lines selected as one text.
    case text([FlowLine])
    /// Code or a table, beside its leads.
    case block(MarkdownBlock, leads: [FlowLead], above: Double)

    /// What stands before it, and the room above.
    public var leads: [FlowLead] {
        switch self {
        case .text(let l): return l.first?.leads ?? []
        case .block(_, let l, _): return l
        }
    }
}

public enum MarkdownFlow {
    /// The document's pieces, top to bottom. `spacing`: between its blocks (MarkdownView's 10).
    public static func pieces(_ blocks: [MarkdownBlock], spacing: Double = 10) -> [FlowPiece] {
        var out: [FlowPiece] = []
        func add(_ l: FlowLine) {
            if case .text(var lines)? = out.last {
                lines.append(l)
                out[out.count - 1] = .text(lines)
            } else {
                out.append(.text([l]))
            }
        }
        // An item's marker is shown by the first thing drawn in it.
        func seen(_ leads: [FlowLead]) -> [FlowLead] {
            leads.map { if case .item(let m, _) = $0 { return .item(m, shown: false) } else { return $0 } }
        }
        // → the leads for what follows inside the same container
        func walk(_ blocks: [MarkdownBlock], _ leads: [FlowLead], _ spacing: Double, first: Double) -> [FlowLead] {
            var leads = leads
            for (i, b) in blocks.enumerated() {
                let above = i == 0 ? first : spacing
                switch b {
                case .heading(let level, let c):
                    add(FlowLine(kind: .heading(level), runs: Markdown.runs(c), leads: leads, above: above + (level <= 2 ? 6 : 2)))
                case .paragraph(let c):
                    add(FlowLine(kind: .body, runs: Markdown.runs(c), leads: leads, above: above))
                case .rule:
                    add(FlowLine(kind: .rule, runs: [], leads: leads, above: above))
                case .code, .table:
                    out.append(.block(b, leads: leads, above: above))
                case .quote(let c):
                    if !c.isEmpty { _ = walk(c, leads + [.quote], 8, first: above) }
                case .list(let list):
                    let gap: Double = list.loose ? 8 : 4
                    for (n, item) in list.items.enumerated() {
                        let marker: FlowMarker = item.task ? .task(checked: item.checked) : .text(list.marker(n))
                        let own = leads + [.item(marker, shown: true)]
                        let above = n == 0 ? above : gap
                        if item.blocks.isEmpty {
                            add(FlowLine(kind: .body, runs: [], leads: own, above: above))
                        } else {
                            _ = walk(item.blocks, own, gap, first: above)
                        }
                        leads = seen(leads)
                    }
                }
                leads = seen(leads)
            }
            return leads
        }
        _ = walk(blocks, [], spacing, first: 0)
        return out
    }
}
