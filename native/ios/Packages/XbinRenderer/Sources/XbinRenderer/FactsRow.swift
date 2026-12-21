#if canImport(UIKit)
import SwiftUI
import XbinRendererModel

/// Facts side by side, each its own `Text` (the web kit's `.bx-facts`;
/// docs/frontend-kit.md "No middle dot between facts"): "ana" and "3 min
/// ago" are two elements with the kit's gap between them, never one string
/// with a separator glyph. On a line too narrow for the next fact it moves
/// to the next line whole; a fact wider than a whole line has a line of its
/// own and ends in an ellipsis. Where they fit on one line the row is as
/// tall as one line of text. VoiceOver reads it as one sentence, the facts
/// joined by commas (``FactsWords``). Font and colour come from the
/// environment: `FactsRow(["ana", "3 min ago"]).font(.caption)
/// .foregroundStyle(.secondary)`. An empty fact is left out.
public struct FactsRow: View {
    private let texts: [Text]
    private let spoken: String

    public init(_ facts: [String]) {
        let shown = FactsWords.shown(facts)
        texts = shown.map { Text(verbatim: $0) }
        spoken = FactsWords.sentence(shown)
    }

    /// Facts already styled (a path in the code font, the agent's text with
    /// its hidden characters revealed); `spoken` is what each one says.
    public init(texts: [Text], spoken: [String]) {
        self.texts = texts
        self.spoken = FactsWords.sentence(spoken)
    }

    public var body: some View {
        FactsLayout {
            ForEach(Array(texts.enumerated()), id: \.offset) { _, t in
                t.lineLimit(1).truncationMode(.tail)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: spoken))
    }
}

/// The row's layout: ``FactsWords/held(_:maxWidth:)`` and
/// ``FactsWords/flow(_:maxWidth:)`` (tested on Linux). It takes no more
/// width than its widest line, and a fact held to the line counts as wide
/// as it draws truncated — as a Text does, so beside a flexible view (a
/// button's half of a strip) the row leaves the rest to it.
struct FactsLayout: Layout {
    private func place(_ width: CGFloat?, _ subviews: Subviews) -> ([CGSize], FlowLayoutMath.Placement) {
        let w = width.flatMap { $0.isFinite ? Double($0) : nil }
        let ideal = subviews.map { $0.sizeThatFits(.unspecified) }
        let held = FactsWords.held(ideal.map { (Double($0.width), Double($0.height)) }, maxWidth: w)
        // a fact held to the line is measured again at that width: its truncated width and height
        let given = zip(subviews, zip(ideal, held)).map { sv, pair -> CGSize in
            let (i, s) = pair
            return Double(i.width) > s.w ? sv.sizeThatFits(ProposedViewSize(width: CGFloat(s.w), height: nil)) : i
        }
        return (given, FactsWords.flow(given.map { (Double($0.width), Double($0.height)) }, maxWidth: w))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let (_, p) = place(proposal.width, subviews)
        return CGSize(width: proposal.width.flatMap { $0.isFinite ? min($0, CGFloat(p.width)) : nil } ?? CGFloat(p.width), height: CGFloat(p.height))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let (sizes, p) = place(bounds.width, subviews)
        for (i, s) in subviews.enumerated() {
            let o = p.origins[i]
            s.place(at: CGPoint(x: bounds.minX + CGFloat(o.x), y: bounds.minY + CGFloat(o.y)), anchor: .topLeading, proposal: ProposedViewSize(sizes[i]))
        }
    }
}
#endif
