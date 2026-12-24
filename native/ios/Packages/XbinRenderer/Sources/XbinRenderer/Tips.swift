#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// What a screen of an agent says without a sentence (D414): an info button
// with its words, a ring for how full something is, a composer's own row of
// controls.

/// An info button after a label (a prop `tip`, and the app's own screens):
/// its words in a popover, Learn more where they have a page of the docs and
/// the app opens it. A 44 pt target that takes no more room than its glyph.
public struct XbinTipButton: View {
    let tip: XbinTip
    let label: String
    var openDocs: (@MainActor (String) -> Void)?
    @State private var open = false

    public init(_ tip: XbinTip, label: String, openDocs: (@MainActor (String) -> Void)? = nil) {
        self.tip = tip
        self.label = label
        self.openDocs = openDocs
    }

    public var body: some View {
        Button { open = true } label: {
            Image(systemName: "info.circle").font(.subheadline).foregroundStyle(XbinColor.muted)
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .padding(.vertical, -14)
        .padding(.horizontal, -8)
        .accessibilityLabel(Text(verbatim: label.isEmpty ? "About this" : "About \(label)"))
        .popover(isPresented: $open) {
            // (taller than the screen at the largest text sizes: it scrolls)
            ViewThatFits(in: .vertical) {
                words
                ScrollView { words }
            }
            .frame(idealWidth: 280, maxWidth: 320, alignment: .leading)
            .presentationCompactAdaptation(.popover)
        }
    }

    private var words: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(verbatim: tip.text).font(.subheadline).foregroundStyle(XbinColor.text)
                .fixedSize(horizontal: false, vertical: true)
            if let doc = tip.doc, let openDocs {
                Button("Learn more") {
                    open = false
                    openDocs(doc)
                }
                .font(.subheadline.weight(.semibold))
                .tint(XbinColor.accentText)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// A node's `tip`, beside its label; nothing without one.
struct NodeTip: View {
    let node: XbinNode
    let label: String
    @Environment(\.xbin) private var cx

    var body: some View {
        if let tip = XbinTip(node.props.raw["tip"]) { XbinTipButton(tip, label: label, openDocs: cx?.services.openDocs) }
    }
}

/// How full, as a small ring (the web's `ring`, chat/gauge.js). The control
/// that holds it says what it measures.
public struct XbinGaugeRing: View {
    let gauge: XbinGauge
    @ScaledMetric(relativeTo: .footnote) private var side: CGFloat = 16

    public init(_ gauge: XbinGauge) { self.gauge = gauge }

    public var body: some View {
        let line = side * 3 / 16
        ZStack {
            Circle().stroke(XbinColor.border, lineWidth: line)
            Circle().trim(from: 0, to: CGFloat(gauge.arc)).stroke(XbinColor.tone(gauge.shown), lineWidth: line)
                .rotationEffect(.degrees(-90))
        }
        .padding(line / 2)
        .frame(width: side, height: side)
        .accessibilityHidden(true)
    }
}

/// A composer's own row of controls (`composer` rev 3): under the box, on
/// one line that scrolls sideways where it is too long, the gauges at its
/// end. Each a 44 pt target in a row 32 pt high.
struct ComposerControls: View {
    let bar: ComposerBar

    var body: some View {
        HStack(spacing: 4) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 14) { ForEach(bar.controls) { NodeView(node: $0).fixedSize() } }
                    .padding(.horizontal, 2)
            }
            .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
            ForEach(bar.gauges) { NodeView(node: $0).fixedSize() }
        }
        .environment(\.xbinPlacement, .controls)
        .padding(.vertical, -6)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("composer-controls")
    }
}
#endif
