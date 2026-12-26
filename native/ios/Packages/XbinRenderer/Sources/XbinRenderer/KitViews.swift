#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// The control kit (D350, docs/native.md §The control kit): grid, group,
// stat, kv, agenda, meter, time, avatar, stepper, slider, skeleton — drawn as the
// reference renderer draws them (web/xb/render-kit.js), tokens only, Base
// Two's square corners, Dynamic Type throughout. What they compute is
// XbinRendererModel's XbinKit (held to native/spec/kit-vectors.json). A tap
// or a change goes through the context's act(): the tile's handler while
// the runtime is live, else the node's action, which the app runs.

/// `grid`: children in equal columns (1–6, default 2), row by row.
struct GridNodeView: View {
    let node: XbinNode

    var body: some View {
        let p = node.props
        let cols = max(1, min(6, Int((p.number("columns") ?? 2).rounded())))
        let gap = CGFloat(XbinGap(p.string("gap"))?.points ?? 8)
        let kids = node.children
        let rows = stride(from: 0, to: kids.count, by: cols).map { Array(kids[$0..<min($0 + cols, kids.count)]) }
        Grid(alignment: .topLeading, horizontalSpacing: gap, verticalSpacing: gap) {
            ForEach(rows.indices, id: \.self) { r in
                GridRow(alignment: .top) {
                    ForEach(rows[r]) { c in
                        NodeView(node: c).frame(maxWidth: .infinity, alignment: .topLeading)
                    }
                    ForEach(0..<(cols - rows[r].count)) { _ in Color.clear.frame(height: 0) }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .environment(\.xbinPlacement, .free)
    }
}

/// `group`: an inset panel — the inset surface with a hairline, or its
/// tone's tint with a rule down the leading edge.
struct GroupNodeView: View {
    let node: XbinNode

    var body: some View {
        let p = node.props
        let tone = XbinTone(p.string("tone"))
        VStack(alignment: .leading, spacing: 6) {
            if let title = p.nonEmpty("title") {
                Text(verbatim: title).font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.muted)
                    .accessibilityAddTraits(.isHeader)
            }
            ForEach(node.children) { NodeView(node: $0) }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(tone.map { XbinColor.toneBackground($0) } ?? XbinColor.surface2, in: RoundedRectangle.xbinPlate)
        .overlay(alignment: .leading) {
            if let tone { Rectangle().fill(XbinColor.tone(tone)).frame(width: 2) }
        }
        .overlay {
            if tone == nil { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 0.5) }
        }
        .environment(\.xbinPlacement, .free)
        .accessibilityElement(children: .contain)
    }
}

/// A tappable kit element's busy state while its action runs.
private struct Busy: ViewModifier {
    let on: Bool
    func body(content: Content) -> some View { content.opacity(on ? 0.55 : 1) }
}

/// `stat`: a label, the value large with its unit, how it moved (an arrow
/// in the delta's tone), a sparkline.
struct StatNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    /// Beside other things it keeps its own width (a chart beside it gets the rest).
    @Environment(\.xbinInHStack) private var inHStack
    @State private var running = false

    var body: some View {
        let p = node.props
        let tappable = p.raw["action"] != nil || node.listens(to: "tap")
        let tone = XbinTone(p.string("deltaTone")) ?? .muted
        let value = p.string("value") ?? ""
        let content = VStack(alignment: .leading, spacing: 1) {
            if let label = p.nonEmpty("label") {
                Text(verbatim: label).font(.footnote).foregroundStyle(XbinColor.muted).lineLimit(1)
            }
            HStack(alignment: .firstTextBaseline, spacing: 4) {
                // rev 2 (D350's second round): the value in its tone ("Needs you 3" in warn)
                Text(verbatim: value).font(.title2.weight(.semibold)).monospacedDigit().lineLimit(1)
                    .foregroundStyle(XbinTone(p.string("valueTone")).map(XbinColor.tone) ?? XbinColor.text)
                if let unit = p.nonEmpty("unit") { Text(verbatim: unit).font(.subheadline).foregroundStyle(XbinColor.muted).lineLimit(1) }
                if running { ProgressView().controlSize(.mini) }
            }
            if p.nonEmpty("delta") != nil || p.string("trend") != nil {
                HStack(spacing: 3) {
                    if let t = p.string("trend") { Image(systemName: Self.trendSymbol(t)).font(.caption2.weight(.bold)) }
                    if let d = p.nonEmpty("delta") { Text(verbatim: d).monospacedDigit() }
                }
                .font(.footnote)
                .foregroundStyle(XbinColor.tone(tone))
                .lineLimit(1)
            }
            if let spark = Self.spark(p), !spark.isEmpty {
                XbinChart(model: spark).frame(height: 20).padding(.top, 3).accessibilityHidden(true)
            }
        }
        .frame(maxWidth: inHStack ? nil : .infinity, alignment: .leading)
        .fixedSize(horizontal: inHStack, vertical: false)
        .modifier(Busy(on: running))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: [p.nonEmpty("label"), XbinKit.figure(p.raw["value"], unit: p.string("unit")), p.nonEmpty("delta"),
                                            Self.leaving(p.raw["action"])]
            .compactMap { $0 }.joined(separator: ", ")))
        if tappable {
            Button { cx?.act(node, "tap", confirm: confirm) { running = $0 } } label: { content.contentShape(Rectangle()) }
                .buttonStyle(.plain)
                .disabled(running)
                .accessibilityAddTraits(.isButton)
        } else {
            content
        }
    }

    /// A link action's words for VoiceOver: where a tap goes (tree.md §14).
    static func leaving(_ action: JSONValue?) -> String? {
        guard let a = action, case .success(.link(let l)) = NativeCardAction.check(a, tile: "") else { return nil }
        return l.accessibilityWords
    }

    static func trendSymbol(_ t: String) -> String {
        switch t {
        case "up": return "arrow.up.right"
        case "down": return "arrow.down.right"
        default: return "arrow.right"
        }
    }

    /// The sparkline: the stat's recent values as a spark chart in the delta's tone.
    static func spark(_ p: Props) -> ChartModel? {
        let values = p.array("spark").compactMap { $0.doubleValue ?? $0.intValue.map(Double.init) }
        guard values.count >= 2 else { return nil }
        var m = ChartModel(props: Props(["kind": "spark", "x": "number",
                                         "series": [["name": "", "points": .array(values.enumerated().map { [.int(Int64($0.offset)), .double($0.element)] })]]]))
        m.height = 20
        return m
    }
}

/// `kv`: label/value lines, aligned, a hairline between them; a row with
/// an action (or a tile listening to `tap`) is a button, its glyph saying
/// what a tap does (copy, share, or a chevron).
struct KVNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    @State private var running: Int?

    var body: some View {
        let rows = node.props.array("rows")
        VStack(spacing: 0) {
            ForEach(rows.indices, id: \.self) { i in
                if i > 0 { Rectangle().fill(XbinColor.border).frame(height: 0.5) }
                row(rows[i], i)
            }
        }
        .frame(maxWidth: .infinity)
        .accessibilityElement(children: .contain)
    }

    @ViewBuilder
    private func row(_ r: JSONValue, _ i: Int) -> some View {
        let action = r["action"]
        let tappable = action != nil || node.listens(to: "tap")
        let tone = XbinTone(Props.text(r["tone"]))
        let label = Props.text(r["label"]) ?? ""
        let value = Props.text(r["value"]) ?? ""
        let line = HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(verbatim: label).foregroundStyle(XbinColor.muted).lineLimit(1).layoutPriority(1)
            Spacer(minLength: 4)
            Text(verbatim: value)
                .font(r["mono"]?.boolValue == true ? XbinFont.mono(.subheadline) : .subheadline)
                .foregroundStyle(tone.map(XbinColor.tone) ?? (tappable ? XbinColor.accentText : XbinColor.text))
                .monospacedDigit().lineLimit(1)
            if running == i {
                ProgressView().controlSize(.mini)
            } else if let g = Self.glyph(action) {
                Image(systemName: g).font(.caption).foregroundStyle(XbinColor.muted)
            }
        }
        .font(.subheadline)
        .padding(.vertical, 4)
        .frame(minHeight: 26)
        .contentShape(Rectangle())
        if tappable {
            Button {
                cx?.act(node, "tap", ["index": .int(Int64(i))], confirm: confirm) { running = $0 ? i : nil }
            } label: { line }
                .buttonStyle(.plain)
                .disabled(running != nil)
                .accessibilityLabel(Text(verbatim: [label, value, StatNodeView.leaving(action)].compactMap { $0 }.joined(separator: ", ")))
        } else {
            line.accessibilityElement(children: .combine)
        }
    }

    static func glyph(_ action: JSONValue?) -> String? {
        guard let a = action else { return nil }
        if a["copy"] != nil { return XbinIcons.symbol("copy") }
        if a["share"] != nil { return XbinIcons.symbol("share") }
        if a["link"] != nil { return XbinIcons.symbol("external") } // it leaves the app
        if a["call"] != nil { return nil }
        return XbinIcons.symbol("forward")
    }
}

/// `meter`: a bar with its label and figure, or a ring with the figure
/// beside it.
struct MeterNodeView: View {
    let node: XbinNode

    var body: some View {
        let p = node.props
        let f = XbinKit.fraction(p.number("value"), max: p.number("max"))
        let figure = p.string("detail") ?? XbinKit.percent(f)
        let color = XbinColor.tone(XbinTone(p.string("tone")) ?? .accent)
        let label = p.nonEmpty("label")
        let marks = XbinKit.marks(p.raw["marks"], max: p.number("max")) // rev 2 (D414)
        Group {
            if p.string("kind") == "ring" {
                HStack(spacing: 8) {
                    ZStack {
                        Circle().stroke(XbinColor.fill, style: StrokeStyle(lineWidth: 5))
                        Circle().trim(from: 0, to: CGFloat(f)).stroke(color, style: StrokeStyle(lineWidth: 5))
                            .rotationEffect(.degrees(-90))
                    }
                    .padding(2.5)
                    .frame(width: 44, height: 44)
                    VStack(alignment: .leading, spacing: 0) {
                        if let label { Text(verbatim: label).font(.footnote).lineLimit(1) }
                        Text(verbatim: figure).font(.headline).monospacedDigit().lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            } else {
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        if let label { Text(verbatim: label).lineLimit(1) }
                        Spacer(minLength: 8)
                        Text(verbatim: figure).foregroundStyle(XbinColor.muted).monospacedDigit().lineLimit(1)
                    }
                    .font(.footnote)
                    GeometryReader { g in
                        ZStack(alignment: .leading) {
                            Rectangle().fill(XbinColor.fill)
                            Rectangle().fill(color).frame(width: g.size.width * CGFloat(f))
                            ForEach(Array(marks.enumerated()), id: \.offset) { _, m in
                                Rectangle().fill(XbinColor.text).frame(width: 1.5).offset(x: g.size.width * CGFloat(m.at))
                            }
                        }
                    }
                    .frame(height: 6)
                    .clipShape(RoundedRectangle(cornerRadius: 1))
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: label ?? "meter"))
        .accessibilityValue(([figure] + marks.map(\.label).filter { !$0.isEmpty }).joined(separator: ", "))
    }
}

/// `time`: a moment the app formats in the reader's locale and keeps
/// current — relative words redraw as time passes, without a render.
struct TimeNodeView: View {
    let node: XbinNode

    var body: some View {
        let p = node.props
        let at = XbinKit.date(p.raw["at"])
        let font = XbinTypeRole(p.string("style")).map(XbinFont.font) ?? .body
        let color = XbinTone(p.string("tone")).map(XbinColor.tone) ?? XbinColor.text
        Group {
            if let at {
                // rev 2 (D350's second round): hour12 puts the time on the kit's own clock
                let moment = XbinMoment(at: at, format: p.string("format"), hour12: p.raw["hour12"]?.boolValue) { Text(verbatim: $0) }
                if p.string("format") == "timer" { moment.accessibilityAddTraits(.updatesFrequently) } else { moment }
            } else {
                Text(verbatim: "")
            }
        }
        .font(font)
        .foregroundStyle(color)
        .monospacedDigit()
        .lineLimit(1)
    }

    /// What a `time` shows: relative words (the date past 6 days), else the
    /// locale's time, date or both — on the kit's clock with `hour12`.
    static func text(_ at: Date, _ format: String?, now: Date, locale: Locale, hour12: Bool? = nil) -> String {
        XbinKit.timeText(at, format: format, hour12: hour12, now: now, locale: locale)
    }
}

/// A moment the app formats and keeps current (`time`, a row's `detailAt`
/// and `titleAt`, a button's `labelAt`, an agenda's lines): the words at the
/// pinned clock (previews, snapshots), else redrawn as relative words
/// change. `content` draws the words.
struct XbinMoment<Content: View>: View {
    let at: Date
    let format: String?
    var hour12: Bool?
    var fallback = "relative"
    @ViewBuilder let content: (String) -> Content
    @Environment(\.xbin) private var cx
    @Environment(\.locale) private var locale

    var body: some View {
        if format == "timer" {
            // rev 3 (D419): each second from the moment's own, while it is on
            // screen (a TimelineView rests when it isn't); read out as words
            if let pinned = cx?.options.now {
                content(words(pinned)).accessibilityLabel(Text(verbatim: XbinKit.timerWords(at, now: pinned)))
            } else {
                TimelineView(.periodic(from: XbinKit.timerTick(at, now: Date()), by: 1)) { ctx in
                    content(words(ctx.date)).accessibilityLabel(Text(verbatim: XbinKit.timerWords(at, now: ctx.date)))
                }
            }
        } else if let pinned = cx?.options.now {
            content(words(pinned))
        } else if (format ?? fallback) == "relative" {
            TimelineView(.periodic(from: .now, by: XbinKit.refreshInterval(at, now: Date()))) { ctx in content(words(ctx.date)) }
        } else {
            content(words(Date()))
        }
    }

    private func words(_ now: Date) -> String {
        XbinKit.timeText(at, format: format, hour12: hour12, now: now, locale: locale, fallback: fallback)
    }
}

/// `agenda` (D350's second round): a schedule — a line each, its time (the
/// app's words, default `time`; `label` before it or instead of it) muted in
/// a column as wide as the widest, the title left-aligned after it with its
/// quiet detail under it, a hairline between lines; a line with an action
/// (or a tile listening to `tap`) is a button, its glyph saying what a tap
/// does — as the reference's (render-kit.js).
struct AgendaNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    @State private var running: Int?

    var body: some View {
        let rows = node.props.array("rows")
        let h12 = node.props.raw["hour12"]?.boolValue
        Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: 10, verticalSpacing: 0) {
            ForEach(rows.indices, id: \.self) { i in
                if i > 0 { Rectangle().fill(XbinColor.border).frame(height: 0.5).gridCellUnsizedAxes(.horizontal) }
                line(rows[i], i, hour12: h12)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
    }

    @ViewBuilder
    private func line(_ r: JSONValue, _ i: Int, hour12: Bool?) -> some View {
        let action = r["action"]
        let tappable = action != nil || node.listens(to: "tap")
        let label = Props.text(r["label"])
        let at = XbinKit.date(r["at"])
        let title = Props.text(r["title"]) ?? ""
        let detail = Props.text(r["detail"]).flatMap { $0.isEmpty ? nil : $0 }
        let tone = XbinTone(Props.text(r["tone"]))
        let tap: @MainActor () -> Void = {
            guard tappable, running == nil else { return }
            cx?.act(node, "tap", ["index": .int(Int64(i))], confirm: confirm) { running = $0 ? i : nil }
        }
        GridRow {
            Group {
                if let at {
                    XbinMoment(at: at, format: Props.text(r["format"]), hour12: hour12, fallback: "time") { w in
                        Text(verbatim: [label, w].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " "))
                    }
                } else {
                    Text(verbatim: label ?? "")
                }
            }
            .font(.subheadline).monospacedDigit().foregroundStyle(XbinColor.muted).lineLimit(1).fixedSize()
            VStack(alignment: .leading, spacing: 1) {
                Text(verbatim: title).font(.subheadline).foregroundStyle(tone.map(XbinColor.tone) ?? XbinColor.text).lineLimit(1)
                if let detail { Text(verbatim: detail).font(.footnote).foregroundStyle(XbinColor.muted).lineLimit(1) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Group {
                if running == i {
                    ProgressView().controlSize(.mini)
                } else if let g = KVNodeView.glyph(action) {
                    Image(systemName: g).font(.caption).foregroundStyle(XbinColor.muted)
                } else {
                    Color.clear.frame(width: 0, height: 0)
                }
            }
        }
        .padding(.vertical, 4)
        .frame(minHeight: 26)
        .contentShape(Rectangle())
        .onTapGesture { tap() }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(tappable ? .isButton : [])
        .accessibilityAction { tap() }
        .accessibilityHint(Text(verbatim: StatNodeView.leaving(action) ?? ""))
    }
}


/// `avatar`: its picture, else its initials on its tone's tint — square
/// corners (Base Two).
struct AvatarNodeView: View {
    let node: XbinNode
    @Environment(\.xbinImages) private var images
    @State private var loaded: XbinImages.Loaded?

    var body: some View {
        let p = node.props
        let size: CGFloat = ["s": 24, "l": 44][p.string("size") ?? ""] ?? 32
        let tone = XbinTone(p.string("tone")) ?? .accent
        let letters = XbinKit.initials(p.string("name"))
        let src = p.string("src") ?? ""
        ZStack {
            XbinColor.toneBackground(tone)
            if let image = loaded?.image {
                Image(uiImage: image).resizable().scaledToFill()
            } else if !letters.isEmpty {
                Text(verbatim: letters).font(.system(size: (size * 0.42).rounded(), weight: .semibold)).foregroundStyle(XbinColor.tone(tone))
            } else {
                Image(systemName: XbinIcons.symbol("person") ?? "person").font(.system(size: size * 0.5)).foregroundStyle(XbinColor.tone(tone))
            }
        }
        .frame(width: size, height: size)
        .clipShape(RoundedRectangle.xbinPlate)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: p.nonEmpty("name") ?? "avatar"))
        .accessibilityAddTraits(.isImage)
        .task(id: src) { loaded = src.isEmpty ? nil : await XbinImages.load(src, with: images) }
    }
}

/// `stepper`: − value +, square; the label beside it (or, without one,
/// the control takes the width). VoiceOver adjusts it as one element.
struct StepperNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinConfirm) private var confirm
    @State private var running = false

    var body: some View {
        let p = node.props
        let value = node.value("value")?.doubleValue ?? node.value("value")?.intValue.map(Double.init)
        let (lo, hi, st) = (p.number("min"), p.number("max"), p.number("step"))
        let off = p.bool("disabled") || running
        let shown = value.map { XbinKit.figure(.double($0), unit: p.string("unit")) } ?? "—"
        let label = p.nonEmpty("label")
        let go: (Int) -> Void = { dir in
            guard !off, XbinKit.canStep(value, dir, min: lo, max: hi) else { return }
            cx?.act(node, "change", ["value": .double(XbinKit.step(value, dir, min: lo, max: hi, step: st))], confirm: confirm) { running = $0 }
        }
        HStack(spacing: 10) {
            // among a form's rows its label is as theirs are
            if let label { Text(verbatim: label).font(placement == .list || placement == .card ? .body : .subheadline).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading) }
            HStack(spacing: 0) {
                stepButton("minus", enabled: !off && XbinKit.canStep(value, -1, min: lo, max: hi)) { go(-1) }
                Rectangle().fill(XbinColor.border).frame(width: 1)
                Group {
                    if running { ProgressView().controlSize(.small) } else { Text(verbatim: shown).font(.headline).monospacedDigit().lineLimit(1) }
                }
                .frame(minWidth: 52, maxWidth: label == nil ? .infinity : nil)
                .padding(.horizontal, 4)
                .foregroundStyle(off ? XbinColor.muted : XbinColor.text)
                Rectangle().fill(XbinColor.border).frame(width: 1)
                stepButton("plus", enabled: !off && XbinKit.canStep(value, 1, min: lo, max: hi)) { go(1) }
            }
            .frame(height: 30)
            .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
            .fixedSize(horizontal: label != nil, vertical: false)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: label ?? "value"))
        .accessibilityValue(shown)
        .accessibilityAdjustableAction { dir in
            switch dir {
            case .increment: go(1)
            case .decrement: go(-1)
            @unknown default: break
            }
        }
    }

    private func stepButton(_ name: String, enabled: Bool, _ tap: @escaping () -> Void) -> some View {
        Button(action: tap) {
            Image(systemName: XbinIcons.symbol(name) ?? name).font(.subheadline.weight(.semibold)).frame(width: 34, height: 30)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(enabled ? XbinColor.accentText : XbinColor.muted.opacity(0.45))
        .disabled(!enabled)
    }
}

/// `slider`: a label and the figure over the system slider; its change is
/// reported when the finger lifts.
struct SliderNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    @State private var dragging: Double?
    @State private var running = false

    var body: some View {
        let p = node.props
        let (lo, hi, st) = (p.number("min") ?? 0, max(p.number("max") ?? 1, p.number("min") ?? 0), p.number("step"))
        let tile = node.value("value")?.doubleValue ?? node.value("value")?.intValue.map(Double.init)
        let v = XbinKit.snap(dragging ?? tile, min: lo, max: hi, step: st)
        let off = p.bool("disabled") || running
        let figure = XbinKit.figure(.double(v), unit: p.string("unit"))
        let binding = mainBinding(get: { dragging ?? v }, set: { dragging = $0 })
        let editing: (Bool) -> Void = { on in
            guard !on, let d = dragging else { return }
            let final = XbinKit.snap(d, min: lo, max: hi, step: st)
            dragging = nil
            cx?.act(node, "change", ["value": .double(final)], confirm: confirm) { running = $0 }
        }
        VStack(alignment: .leading, spacing: 2) {
            HStack {
                if let label = p.nonEmpty("label") { Text(verbatim: label).lineLimit(1) }
                Spacer(minLength: 8)
                if running { ProgressView().controlSize(.mini) } else { Text(verbatim: figure).foregroundStyle(XbinColor.muted).monospacedDigit() }
            }
            .font(.subheadline)
            Group {
                if let st, st > 0 {
                    Slider(value: binding, in: lo...hi, step: st, onEditingChanged: editing)
                } else {
                    Slider(value: binding, in: lo...hi, onEditingChanged: editing)
                }
            }
            .disabled(off)
            .accessibilityLabel(Text(verbatim: p.nonEmpty("label") ?? "value"))
            .accessibilityValue(figure)
        }
        .opacity(off && !running ? 0.55 : 1)
    }
}

/// `skeleton`: the house grey loading shapes (D313) — never a spinner, and
/// still (no shimmer to stop for Reduce Motion).
struct SkeletonNodeView: View {
    let node: XbinNode

    var body: some View {
        let p = node.props
        let lines = max(1, min(12, Int((p.number("lines") ?? 3).rounded())))
        Group {
            switch p.string("kind") {
            case "row":
                HStack(spacing: 10) {
                    bar(nil, 28).frame(width: 28)
                    VStack(alignment: .leading, spacing: 6) { bar(0.58, 10); bar(0.34, 8) }
                }
            case "stat":
                VStack(alignment: .leading, spacing: 5) { bar(0.44, 8); bar(0.62, 20); bar(0.30, 8) }
            case "chart":
                bar(nil, 48)
            default:
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(0..<lines) { i in bar(i == lines - 1 && lines > 1 ? 0.62 : i % 2 == 1 ? 0.92 : 1, 10) }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Loading"))
    }

    /// A grey bar `share` of the width (nil: all of it), `height` tall.
    private func bar(_ share: Double?, _ height: CGFloat) -> some View {
        GeometryReader { g in
            RoundedRectangle(cornerRadius: 1).fill(XbinColor.fill).frame(width: share.map { g.size.width * CGFloat($0) } ?? g.size.width)
        }
        .frame(height: height)
    }
}

/// `chart kind="donut"` (D350): the first series' slices round a ring, the
/// legend beside it with each value.
struct XbinDonut: View {
    let model: ChartModel

    var body: some View {
        let slices = model.slices
        let d = CGFloat(min(model.height, 120))
        let w = max(6, (d * 0.16).rounded())
        HStack(spacing: 12) {
            ZStack {
                Circle().stroke(XbinColor.fill, style: StrokeStyle(lineWidth: w))
                ForEach(slices.indices, id: \.self) { i in
                    let from = slices[..<i].reduce(0) { $0 + $1.share }
                    Circle().trim(from: CGFloat(from), to: CGFloat(from + slices[i].share) - 0.004)
                        .stroke(XbinColor.chart(i), style: StrokeStyle(lineWidth: w))
                        .rotationEffect(.degrees(-90))
                }
            }
            .padding(w / 2 + 2)
            .frame(width: d, height: d)
            VStack(alignment: .leading, spacing: 3) {
                ForEach(slices.indices, id: \.self) { i in
                    HStack(spacing: 6) {
                        Rectangle().fill(XbinColor.chart(i)).frame(width: 9, height: 9)
                        Text(verbatim: slices[i].label).lineLimit(1)
                        Spacer(minLength: 4)
                        Text(verbatim: ChartFormat.y(model.y, slices[i].value)).foregroundStyle(XbinColor.muted).monospacedDigit()
                    }
                }
            }
            .font(.footnote)
            .frame(maxWidth: .infinity, alignment: .leading)
            .layoutPriority(1)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "donut chart: " + slices.map { "\($0.label) \(ChartFormat.y(model.y, $0.value))" }.joined(separator: ", ")))
    }
}

// MARK: - The card (D350): its state and the app's words over a kept copy

/// A card's state as the app draws it in its own look (`cardState`,
/// tree.md §15): `loading` the grey shapes (never a spinner), `error` and
/// `empty` one line. The app lays it over the card's body in place of the
/// tile's tree.
public struct XbinCardStateView: View {
    public let state: NativeCardState

    public init(state: NativeCardState) { self.state = state }

    public var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            switch state.state {
            case .loading?, nil:
                SkeletonNodeView(node: XbinNode(key: "#state-stat", type: "skeleton", props: ["kind": "stat"]))
                SkeletonNodeView(node: XbinNode(key: "#state-text", type: "skeleton", props: ["kind": "text", "lines": 2]))
            case .error?, .empty?:
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: state.state == .error ? "exclamationmark.circle" : (XbinIcons.symbol("info") ?? "info.circle"))
                    Text(verbatim: state.words)
                }
                .font(.footnote)
                .foregroundStyle(state.state == .error ? XbinColor.tone(.danger) : XbinColor.muted)
            }
        }
        .padding(XbinCardGrid.inset)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .accessibilityElement(children: .combine)
    }
}

/// What the app says over a kept card whose newest tree needs a newer app
/// (an `unsupported` error for the widget): a quiet bar at the card's
/// bottom, the kept copy showing above it.
public struct XbinCardUpdateNotice: View {
    public init() {}

    public var body: some View {
        HStack(spacing: 6) {
            Image(systemName: XbinIcons.symbol("download") ?? "arrow.down.circle")
            Text(verbatim: NativeCardWords.updateApp).lineLimit(2)
        }
        .font(.caption)
        .foregroundStyle(XbinColor.muted)
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.surface2)
    }
}
#endif
