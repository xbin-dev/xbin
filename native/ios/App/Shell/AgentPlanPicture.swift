import SwiftUI
import XbinCore
import XbinRenderer
import XbinRendererModel

// A line of a plan as elements (D471; docs/workspace-agent.md §The review):
// what XbinCore's PlanPicture says of it — the web chrome's model, held to it
// by vectors — drawn for a phone. A tile is its icon and name, a host a globe
// and its port, a limit a bar; what was there is struck through before the
// arrow. Each fact once: what an element is, and xbind's whole sentences,
// open under the card with its info button (what the web shows on hover).
// Names are xbind's words and the agent's choice both: a character that
// reorders or hides text is drawn as its escape (AgentReveal).

/// The web's glyph names of a plan's line as SF Symbols.
enum PlanPictureGlyph {
    static func symbol(_ name: String) -> String {
        switch name {
        case "window": return "macwindow"
        case "org": return "building.2"
        case "settings": return "slider.horizontal.3"
        case "gauge": return "gauge.with.needle"
        case "admin": return "person.badge.key" // (whose rights it takes: the app's own mark of an admin's line)
        case "agent": return XbinGlyphs.symbol("agent")
        default: return XbinIcons.symbols[name] ?? "square"
        }
    }
}

/// One element: what it is as a glyph (a tile's own icon), and its name.
struct PlanElement: View {
    let workspace: WorkspaceModel
    let element: PlanPicture.Element
    /// What stood there before: struck through, dashed.
    var gone = false

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 5) {
            if element.t == "tile" {
                PlanTileIcon(workspace: workspace, path: element.tile)
            } else if !element.icon.isEmpty {
                Image(systemName: PlanPictureGlyph.symbol(element.icon)).font(.footnote).foregroundStyle(XbinColor.muted)
            }
            Text(name).strikethrough(gone).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, 7).padding(.vertical, 3)
        .background(filled ? XbinColor.surface2 : .clear, in: .xbinPlate)
        .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.borderStrong, style: StrokeStyle(lineWidth: 1, dash: gone ? [3, 2] : [])) }
    }

    /// (a role and a value are words, not things: an edge without a fill)
    private var filled: Bool { !gone && element.t != "role" && element.t != "value" }

    private var name: AttributedString {
        let quiet = Font.subheadline
        return AgentReveal.attributed(element.dir, font: quiet, color: XbinColor.muted, names: true)
            + AgentReveal.attributed(element.name, font: quiet.weight(.semibold), color: gone ? XbinColor.muted : XbinColor.text, names: true)
            + AgentReveal.attributed(element.sub, font: quiet, color: XbinColor.muted, names: true)
    }
}

/// A tile's icon beside its name, or a window for one that isn't there yet.
struct PlanTileIcon: View {
    let workspace: WorkspaceModel
    let path: String

    var body: some View {
        TilePlate(workspace: workspace, path: path, points: 16, relativeTo: .subheadline, place: "plan") {
            Image(systemName: PlanPictureGlyph.symbol("window")).font(.footnote).foregroundStyle(XbinColor.muted)
        }
        .alignmentGuide(.firstTextBaseline) { $0[.bottom] - $0.height * 0.18 }
    }
}

/// The line: what is done, to what, and what that is joined to or becomes.
struct PlanPictureLine: View {
    let workspace: WorkspaceModel
    let picture: PlanPicture
    /// A decided line's outcome, at the line's end.
    var result: (word: String, icon: String, tone: String) = ("", "", "")

    var body: some View {
        let p = picture
        AgentChipFlow(spacing: 6, lines: 4, wraps: true) {
            if p.plain.isEmpty {
                HStack(alignment: .firstTextBaseline, spacing: 5) {
                    Image(systemName: PlanPictureGlyph.symbol(p.icon)).font(.footnote).foregroundStyle(XbinColor.muted)
                    Text(verbatim: p.verb).font(.subheadline.weight(.bold))
                }
                .padding(.vertical, 3) // (as tall as an element: on the tick's and the number's line)
                if let e = p.from { PlanElement(workspace: workspace, element: e) }
                if !p.slot.isEmpty { Text(AgentReveal.attributed(p.slot, font: XbinFont.mono(.subheadline))) }
                if let e = p.source { join("from", e) }
                ForEach(Array(p.was.enumerated()), id: \.offset) { _, e in PlanElement(workspace: workspace, element: e, gone: true) }
                ForEach(Array(p.to.enumerated()), id: \.offset) { i, e in
                    if i == 0 { HStack(spacing: 6) { arrow; PlanElement(workspace: workspace, element: e) } } else { PlanElement(workspace: workspace, element: e) }
                }
                if p.ratio > 0 { PlanGrowth(ratio: p.ratio) }
                ForEach(Array(p.through.enumerated()), id: \.offset) { i, e in
                    if i == 0 { join("through", e) } else { PlanElement(workspace: workspace, element: e) }
                }
                if let role = p.role {
                    if let before = p.roleBefore {
                        HStack(spacing: 6) { word("as"); PlanElement(workspace: workspace, element: before, gone: true) }
                        HStack(spacing: 6) { arrow; PlanElement(workspace: workspace, element: role) }
                    } else {
                        HStack(spacing: 6) { word("as"); PlanElement(workspace: workspace, element: role, gone: p.to.isEmpty && !p.was.isEmpty) }
                    }
                }
            } else {
                // (it can't be drawn: xbind's sentence)
                HStack(alignment: .firstTextBaseline, spacing: 5) {
                    Image(systemName: PlanPictureGlyph.symbol(p.icon)).font(.footnote).foregroundStyle(XbinColor.muted)
                    Text(AgentReveal.attributed(p.plain, font: .subheadline.weight(.semibold), names: true)).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
                }
                .padding(.vertical, 3)
            }
            if !result.word.isEmpty { AgentTag(text: result.word, symbol: XbinIcons.symbol(result.icon) ?? "", tone: result.tone) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var arrow: some View { Image(systemName: "arrow.right").font(.footnote).foregroundStyle(XbinColor.muted) }
    private func word(_ w: String) -> some View { Text(verbatim: w).font(.subheadline).foregroundStyle(XbinColor.muted) }
    private func join(_ w: String, _ e: PlanPicture.Element) -> some View { HStack(spacing: 6) { word(w); PlanElement(workspace: workspace, element: e) } }
}

/// How much more a raised limit is: what it was, in what it becomes.
private struct PlanGrowth: View {
    let ratio: Double

    var body: some View {
        Rectangle().fill(XbinColor.ok)
            .overlay(alignment: .leading) { Rectangle().fill(XbinColor.muted).frame(width: 44 * ratio) }
            .frame(width: 44, height: 6)
            .accessibilityHidden(true)
    }
}

/// What comes with the line, in few words: its risks, whose rights it
/// takes, what else happens, and the lines it needs (each shows that line). A
/// warning without few words stands whole, under them.
struct PlanMarks: View {
    let picture: PlanPicture
    let n: Int
    /// "admin" | "needs an admin" | "".
    var admin = ""
    var needs: [Int] = []
    var show: (Int) -> Void = { _ in }

    var body: some View {
        let short = picture.risks.filter { !$0.whole }
        if !short.isEmpty || !admin.isEmpty || !picture.marks.isEmpty || !needs.isEmpty {
            AgentChipFlow(spacing: 12, lines: 4, wraps: true) {
                ForEach(Array(short.enumerated()), id: \.offset) { _, r in mark(r.icon, r.text, XbinColor.danger, strong: true) }
                if !admin.isEmpty { mark("admin", admin, XbinColor.warn) }
                ForEach(Array(picture.marks.enumerated()), id: \.offset) { _, m in mark(m.icon, m.text, XbinColor.muted) }
                if !needs.isEmpty {
                    HStack(alignment: .firstTextBaseline, spacing: 5) {
                        mark("link", "needs", XbinColor.muted)
                        ForEach(needs, id: \.self) { k in
                            Button { show(k) } label: {
                                Text(verbatim: "\(k)").font(.footnote.monospacedDigit()).foregroundStyle(XbinColor.text)
                                    .padding(.horizontal, 7).padding(.vertical, 1)
                                    .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.borderStrong, lineWidth: 1) }
                                    .padding(.horizontal, 3).padding(.vertical, 12).contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .padding(.horizontal, -3).padding(.vertical, -12)
                            .accessibilityLabel(Text(verbatim: "Show line \(k)"))
                            .accessibilityIdentifier("changeset-needs-\(n)-\(k)")
                        }
                    }
                }
            }
            // (one element for the row; the lines it needs are buttons of their own)
            .background {
                Color.clear.accessibilityElement()
                    .accessibilityLabel(Text(verbatim: (short.map(\.text) + [admin] + picture.marks.map(\.text) + (needs.isEmpty ? [] : ["needs \(needs.map(String.init).joined(separator: ", "))"])).filter { !$0.isEmpty }.joined(separator: ", ")))
                    .accessibilityIdentifier("changeset-marks-\(n)")
            }
        }
        ForEach(Array(picture.risks.filter(\.whole).enumerated()), id: \.offset) { _, r in
            HStack(alignment: .firstTextBaseline, spacing: 5) {
                Image(systemName: PlanPictureGlyph.symbol(r.icon)).font(.footnote)
                Text(AgentReveal.attributed(r.tag == "WARNING" ? "" : r.tag + " ", font: .footnote.weight(.bold)) + AgentReveal.attributed(r.full, font: .footnote.weight(.semibold), names: true))
                    .fixedSize(horizontal: false, vertical: true)
            }
            .foregroundStyle(XbinColor.danger)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: "Warning, \(r.tag.lowercased()): \(r.full)"))
            .accessibilityIdentifier("changeset-warning-\(n)")
        }
    }

    private func mark(_ icon: String, _ text: String, _ color: Color, strong: Bool = false) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 4) {
            Image(systemName: PlanPictureGlyph.symbol(icon)).font(.caption)
            Text(verbatim: text).font(strong ? .footnote.weight(.semibold) : .footnote).fixedSize(horizontal: false, vertical: true)
        }
        .foregroundStyle(color)
        .accessibilityHidden(true)
    }
}

/// The info button of a card: what stands behind its picture, opened under it.
struct PlanDetailsButton: View {
    let n: Int
    @Binding var open: Set<Int>
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let on = open.contains(n), large = typeSize.isAccessibilitySize
        Button { if on { open.remove(n) } else { open.insert(n) } } label: {
            Image(systemName: on ? "info.circle.fill" : "info.circle").font(.body).foregroundStyle(on ? XbinColor.accent : XbinColor.muted)
                .frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        // a 44 pt target that takes no more room than its glyph (at an accessibility size the glyph is the target)
        .padding(.vertical, large ? 0 : -9).padding(.horizontal, large ? 0 : -10)
        .accessibilityLabel(Text(verbatim: "Details of line \(n)"))
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("changeset-details-\(n)")
    }
}

/// The Details: xbind's whole sentences, and what each element is.
struct PlanDetails: View {
    let workspace: WorkspaceModel
    let rows: [PlanPicture.Detail]
    let n: Int
    @ScaledMetric(relativeTo: .footnote) private var column: CGFloat = 18

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, d in
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Group {
                        if d.tile.isEmpty {
                            Image(systemName: PlanPictureGlyph.symbol(d.icon)).font(.caption)
                                .foregroundStyle(d.tone.isEmpty ? XbinColor.muted : AgentTone.color(d.tone))
                        } else {
                            PlanTileIcon(workspace: workspace, path: d.tile)
                        }
                    }
                    .frame(width: column)
                    VStack(alignment: .leading, spacing: 0) {
                        if !d.title.isEmpty { Text(AgentReveal.attributed(d.title, font: .footnote.weight(.semibold), names: true)).fixedSize(horizontal: false, vertical: true) }
                        if !d.text.isEmpty { Text(AgentReveal.attributed(d.text, font: .footnote, names: true)).foregroundStyle(d.title.isEmpty ? XbinColor.text : XbinColor.muted).fixedSize(horizontal: false, vertical: true) }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: DelegationWords.revealed([d.title, d.text].filter { !$0.isEmpty }.joined(separator: ": "))))
            }
        }
        .padding(8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.surface2, in: .xbinPlate)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: "Details of line \(n)"))
        .accessibilityIdentifier("changeset-detail-\(n)")
    }
}

/// The plan at a glance, at its top: a row for each tile, a button for each
/// of its lines — its number (filled while it is ticked), what it is, whether
/// it has a warning — that shows the line.
struct PlanContents: View {
    let workspace: WorkspaceModel
    let rows: [PlanPicture.Contents]
    let show: (Int) -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(rows) { r in
                AgentChipFlow(spacing: 6, lines: 8, wraps: true) {
                    HStack(alignment: .firstTextBaseline, spacing: 5) {
                        if r.tile.isEmpty {
                            Image(systemName: PlanPictureGlyph.symbol("home")).font(.footnote).foregroundStyle(XbinColor.muted)
                        } else {
                            PlanTileIcon(workspace: workspace, path: r.tile)
                        }
                        Text(AgentReveal.attributed(r.dir, font: .subheadline, color: XbinColor.muted, names: true) + AgentReveal.attributed(r.name, font: .subheadline.weight(.semibold), names: true))
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(.trailing, 4)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(Text(verbatim: r.tile.isEmpty ? r.name : DelegationWords.revealed(r.tile)))
                    .accessibilityAddTraits(.isHeader)
                    .accessibilityIdentifier("changeset-contents:\(r.tile)")
                    ForEach(r.steps) { step($0) }
                }
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .xbinCard()
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Contents"))
        .accessibilityIdentifier("changeset-contents")
    }

    private func step(_ s: PlanPicture.Contents.Step) -> some View {
        let on = s.state == "on" || s.state == "applied", color = on ? XbinColor.text : XbinColor.muted
        return Button { show(s.n) } label: {
            HStack(spacing: 5) {
                Text(verbatim: "\(s.n)").font(.footnote.monospacedDigit()).foregroundStyle(on ? XbinColor.onAccent : color)
                    .padding(.horizontal, 5)
                    .frame(minWidth: 24, maxHeight: .infinity)
                    .background(on ? XbinColor.accent : .clear)
                    .overlay(alignment: .trailing) { if !on { Rectangle().fill(XbinColor.border).frame(width: 1) } }
                Image(systemName: PlanPictureGlyph.symbol(s.icon)).font(.caption)
                Text(AgentReveal.attributed(s.label, font: .footnote, names: true)).fixedSize(horizontal: false, vertical: true)
                if !s.risks.isEmpty { Image(systemName: PlanPictureGlyph.symbol("warning")).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.danger) }
            }
            .foregroundStyle(color)
            .padding(.trailing, 8)
            .frame(minHeight: 32)
            .fixedSize(horizontal: false, vertical: true)
            .clipShape(.xbinPlate)
            .overlay { RoundedRectangle.xbinPlate.strokeBorder(on ? XbinColor.accent : XbinColor.borderStrong, style: StrokeStyle(lineWidth: 1, dash: s.state == "no" ? [3, 2] : [])) }
            .contentShape(Rectangle().inset(by: -4))
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "Line \(s.n): \(DelegationWords.revealed(s.said)), \(PlanPicture.stateWords(s.state).lowercased())\(s.risks.isEmpty ? "" : s.risks.count == 1 ? ", has a warning" : ", has \(s.risks.count) warnings")"))
        .accessibilityHint(Text("Shows the line"))
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("changeset-step-\(s.n)")
    }
}
