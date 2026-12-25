#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// A row with a person (`row` rev 5, ``XbinRowParts``): a dot in the margin
/// while it is unread, the picture, the title in bold then with its marks and
/// — `detailPlace="title"` — the time and the chevron at the end of its line,
/// the subtitle, the text, the labels. The title gives way before the time
/// does. At the accessibility text sizes the time, the detail and the badge
/// stand under the words instead of beside them.
struct RowFullLabel: View {
    let props: Props
    let parts: XbinRowParts
    var dense = false
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.xbinCompact) private var compact
    @ScaledMetric(relativeTo: .body) private var iconSide: CGFloat = 24

    var body: some View {
        let mono = props.string("mono")
        let stacked = typeSize.isAccessibilitySize
        HStack(alignment: parts.isTall || stacked ? .top : .center, spacing: 0) {
            lead
            VStack(alignment: .leading, spacing: 2) {
                titleLine(mono, stacked: stacked)
                if stacked, parts.detailOnTitle { when(mono) }
                if props.nonEmpty("subtitle") != nil || (parts.detailOnTitle && !stacked && badge != nil) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        if let s = props.nonEmpty("subtitle") { subtitle(s, mono) }
                        if parts.detailOnTitle, !stacked, let badge {
                            Spacer(minLength: 0)
                            badge
                        }
                    }
                }
                if let text = parts.text {
                    Text(verbatim: text)
                        .font(.subheadline)
                        .foregroundStyle(XbinColor.muted)
                        .lineLimit(parts.textLines)
                        .truncationMode(.tail)
                }
                if !parts.chips.isEmpty {
                    FlowLayout(spacing: 5) {
                        ForEach(Array(parts.chips.enumerated()), id: \.offset) { Pill(text: $0.element.text, tone: $0.element.tone, small: true) }
                    }
                    .padding(.top, 3)
                }
                if stacked {
                    if !parts.detailOnTitle { when(mono, font: .body) }
                    if let badge { badge }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
            if !stacked {
                if !parts.detailOnTitle { when(mono, font: .body).padding(.leading, 12) }
                if !parts.detailOnTitle, let badge { badge.padding(.leading, 8) }
            }
            RowAccessories(props: props, gap: 8, chevron: !parts.detailOnTitle || stacked)
        }
        .accessibilityElement(children: .combine)
        .accessibilityHint(Text(verbatim: StatNodeView.leaving(props.raw["action"]) ?? ""))
        .accessibilityValue(XbinTreeRow(props)?.state ?? "")
        .accessibilityAddTraits(props.bool("selected") ? .isSelected : [])
    }

    // MARK: before the words

    @ViewBuilder
    private var lead: some View {
        if let a = parts.avatar {
            RowAvatar(person: a, side: dense ? 32 : 40, named: a.name != props.string("title"))
                .padding(.trailing, 12)
                .modifier(UnreadDot(on: parts.unread, margin: compact == nil, alignment: .leading))
        } else if props.nonEmpty("icon") != nil || XbinTreeRow(props) != nil {
            RowLead(props: props, gap: 12).modifier(UnreadDot(on: parts.unread, margin: compact == nil, alignment: .leading))
        }
    }

    // MARK: the words

    private func titleLine(_ mono: String?, stacked: Bool) -> some View {
        let dotHere = parts.unread && parts.avatar == nil && props.nonEmpty("icon") == nil && XbinTreeRow(props) == nil
        return HStack(alignment: .firstTextBaseline, spacing: 6) {
            RowTitle(props: props)
                .fontWeight(parts.unread ? .bold : nil)
                .modifier(UnreadDot(on: dotHere, margin: compact == nil, alignment: .topLeading))
            ForEach(Array(parts.marks.enumerated()), id: \.offset) { _, m in
                Image(systemName: XbinIcons.symbol(m.icon) ?? XbinIcons.placeholder)
                    .font(.footnote)
                    .foregroundStyle(m.tone.map(XbinColor.tone) ?? XbinColor.muted)
                    .fixedSize()
                    .accessibilityLabel(Text(verbatim: m.label))
                    .accessibilityHidden(m.label.isEmpty)
            }
            if parts.detailOnTitle, !stacked {
                Spacer(minLength: 2)
                when(mono)
                if props.bool("nav") {
                    Image(systemName: XbinIcons.UI.chevronForward)
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.tertiary)
                        .accessibilityHidden(true)
                }
            }
        }
    }

    private func subtitle(_ s: String, _ mono: String?) -> some View {
        WrappingText(text: s, mono: mono == "subtitle" || mono == "all")
            .font(.subheadline)
            .foregroundStyle(parts.text == nil ? XbinColor.muted : XbinColor.text)
            .lineLimit(XbinRowMetrics.lines(props.number("subtitleLines")))
            .truncationMode(.tail)
    }

    /// The detail, or the moment `detailAt`: whole on one line, whatever is
    /// beside it.
    @ViewBuilder
    private func when(_ mono: String?, font: Font = .footnote) -> some View {
        Group {
            if let at = XbinKit.date(props.raw["detailAt"]) {
                XbinMoment(at: at, format: props.string("detailFormat"), hour12: props.raw["hour12"]?.boolValue) { Text(verbatim: $0) }
            } else if let d = props.nonEmpty("detail") {
                Text(verbatim: d).monospaced(mono == "detail" || mono == "all")
            }
        }
        .font(font)
        .monospacedDigit()
        .foregroundStyle(XbinColor.muted)
        .lineLimit(1)
        .fixedSize()
        .layoutPriority(1)
    }

    private var badge: Pill? {
        props.nonEmpty("badge").map { Pill(text: $0, tone: props.tone("badgeTone") ?? props.tone()) }
    }
}

/// An unread row's dot, in the margin before `content` (on a card, which has
/// none, before it in the line).
private struct UnreadDot: ViewModifier {
    let on: Bool
    let margin: Bool
    let alignment: Alignment
    @ScaledMetric(relativeTo: .body) private var line: CGFloat = 22

    func body(content: Content) -> some View {
        if !on {
            content
        } else if margin {
            content.overlay(alignment: alignment) {
                dot.padding(.top, alignment == .topLeading ? (line - 10) / 2 : 0).offset(x: -14)
            }
        } else {
            HStack(spacing: 6) { dot; content }
        }
    }

    private var dot: some View {
        Circle().fill(XbinColor.accent).frame(width: 10, height: 10)
            .accessibilityElement().accessibilityLabel("Unread")
            .accessibilitySortPriority(1)
    }
}

/// A row's `avatar`: a round picture, else initials on their tone's tint.
struct RowAvatar: View {
    let person: XbinRowParts.Person
    let side: CGFloat
    /// Its name is read out (not when the title says it).
    let named: Bool
    @Environment(\.xbinImages) private var images
    @State private var loaded: XbinImages.Loaded?

    var body: some View {
        let letters = XbinKit.initials(person.name)
        let picture = loaded ?? (person.src.isEmpty ? nil : images?.kept(person.src))
        ZStack {
            XbinColor.toneBackground(person.tone)
            if let picture {
                Image(uiImage: picture.image).resizable().scaledToFill()
            } else if !letters.isEmpty {
                Text(verbatim: letters).font(.system(size: (side * 0.4).rounded(), weight: .semibold)).foregroundStyle(XbinColor.tone(person.tone))
            } else {
                Image(systemName: XbinIcons.symbol("person") ?? "person").font(.system(size: side * 0.45)).foregroundStyle(XbinColor.tone(person.tone))
            }
        }
        .frame(width: side, height: side)
        .clipShape(Circle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: person.name))
        .accessibilityHidden(!named || person.name.isEmpty)
        .task(id: person.src) { loaded = person.src.isEmpty ? nil : await XbinImages.load(person.src, with: images) }
    }
}
#endif
