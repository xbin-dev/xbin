#if canImport(UIKit)
import Charts
import SwiftUI
import XbinRendererModel

/// `chart` with Swift Charts: line, bar, area (unstacked, with its line) or
/// a bare spark line; x as time, number or category; y labelled as number,
/// bytes or percent exactly as the reference renderer labels it
/// (``ChartFormat``); series colours in the reference's order.
public struct XbinChart: View {
    public let model: ChartModel

    public init(model: ChartModel) { self.model = model }

    public var body: some View {
        if model.kind == .donut && !model.slices.isEmpty {
            XbinDonut(model: model) // D350: a ring of slices, drawn with shapes
        } else if model.isEmpty {
            Text("no data")
                .font(.footnote)
                .foregroundStyle(XbinColor.muted)
                .frame(maxWidth: .infinity)
                .frame(height: CGFloat(model.height))
        } else {
            let names = Self.seriesNames(model)
            let spark = model.kind == .spark
            let yKind = model.y
            let chart = Chart {
                ForEach(Array(model.series.enumerated()), id: \.offset) { si, series in
                    ForEach(Array(series.points.enumerated()), id: \.offset) { _, point in
                        ChartMarks(kind: model.kind, point: point, series: names[si])
                    }
                }
            }
            .chartForegroundStyleScale(domain: names, range: names.indices.map { XbinColor.chart($0) })
            .chartLegend(model.showsLegend ? .visible : .hidden)
            let ticks = model.yTicks
            Group {
                if spark || ticks.count < 2 {
                    chart.chartXAxis(.hidden).chartYAxis(.hidden)
                } else {
                    // The reference's y ticks (round values in the data's
                    // unit) and domain; a few x labels, since a time or
                    // number axis is labelled only at its ends and middle
                    // there.
                    chart
                        .chartYScale(domain: ticks[0]...ticks[ticks.count - 1])
                        .chartYAxis {
                            AxisMarks(values: ticks) { value in
                                AxisGridLine()
                                AxisValueLabel {
                                    if let v = value.as(Double.self) { Text(verbatim: ChartFormat.y(yKind, v)) }
                                }
                            }
                        }
                        .modifier(XAxisMarks(categories: model.x == .category))
                }
            }
            .chartOverlay { proxy in
                if !spark { ChartReading(model: model, names: names, proxy: proxy) }
            }
            .frame(height: CGFloat(model.height))
            // Axis labels grow with the text size only so far: at the
            // accessibility sizes they would squeeze the plot to nothing
            // and truncate every label.
            .dynamicTypeSize(...DynamicTypeSize.xxLarge)
            .accessibilityLabel(Text(verbatim: "\(model.kind.rawValue) chart: " + names.joined(separator: ", ")))
        }
    }

    /// Unique legend names ("" and duplicates get their index).
    static func seriesNames(_ m: ChartModel) -> [String] {
        var seen = Set<String>()
        return m.series.enumerated().map { i, s in
            var n = s.name.isEmpty ? "series \(i + 1)" : s.name
            if seen.contains(n) { n += " (\(i + 1))" }
            seen.insert(n)
            return n
        }
    }
}

/// The value where the finger is: held on the plot (a short press first, so a
/// list still scrolls and a pager still turns over it), a rule stands at the
/// nearest moment and says it with each series' value; it goes with the
/// finger, stays when it is lifted and leaves at a tap. The words stand in the
/// corner the finger isn't in.
private struct ChartReading: View {
    let model: ChartModel
    let names: [String]
    let proxy: ChartProxy
    @State private var at: Int?

    var body: some View {
        GeometryReader { geo in
            let plot = proxy.plotFrame.map { geo[$0] } ?? .zero
            let columns = model.columns
            ZStack(alignment: .topLeading) {
                Color.clear
                    .contentShape(Rectangle())
                    .gesture(ChartHold { x in read(Double(x - plot.minX), columns.map(\.x)) })
                    .onTapGesture { at = nil }
                if let at, columns.indices.contains(at), let x = place(columns[at].x) {
                    Rectangle()
                        .fill(XbinColor.muted)
                        .frame(width: 1, height: plot.height)
                        .offset(x: plot.minX + x, y: plot.minY)
                        .allowsHitTesting(false)
                    words(columns[at], span: span(columns.map(\.x)))
                        .frame(width: plot.width, alignment: x > plot.width / 2 ? .leading : .trailing)
                        .offset(x: plot.minX, y: plot.minY) // (over the plot: the axis keeps its numbers)
                        .allowsHitTesting(false)
                }
            }
        }
    }

    private func place(_ x: ChartModel.X) -> CGFloat? {
        switch x {
        case .time(let d): return proxy.position(forX: d)
        case .number(let n): return proxy.position(forX: n)
        case .category(let c): return proxy.position(forX: c)
        }
    }

    private func read(_ x: Double, _ xs: [ChartModel.X]) {
        at = ChartModel.nearest(xs.map { place($0).map(Double.init) }, to: x)
    }

    private func span(_ xs: [ChartModel.X]) -> TimeInterval {
        guard case .time(let a)? = xs.first, case .time(let b)? = xs.last else { return 0 }
        return b.timeIntervalSince(a)
    }

    private func when(_ x: ChartModel.X, span: TimeInterval) -> String {
        switch x {
        case .category(let c): return c
        case .number(let n): return ChartFormat.y(.number, n)
        case .time(let d):
            if span < 3600 { return d.formatted(date: .omitted, time: .standard) }
            if span < 2 * 86400 { return d.formatted(date: .omitted, time: .shortened) }
            return d.formatted(date: .abbreviated, time: .shortened)
        }
    }

    private func words(_ c: (x: ChartModel.X, ys: [Double?]), span: TimeInterval) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(verbatim: when(c.x, span: span)).foregroundStyle(XbinColor.muted)
            ForEach(names.indices, id: \.self) { i in
                if i < c.ys.count, let y = c.ys[i] {
                    HStack(spacing: 6) {
                        if names.count > 1 {
                            RoundedRectangle(cornerRadius: 2).fill(XbinColor.chart(i)).frame(width: 8, height: 8)
                            Text(verbatim: names[i]).foregroundStyle(XbinColor.muted).lineLimit(1)
                        }
                        Text(verbatim: ChartFormat.y(model.y, y)).fontWeight(.semibold).monospacedDigit()
                    }
                }
            }
        }
        .font(.caption)
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .background(XbinColor.surface)
        .overlay { Rectangle().stroke(XbinColor.border, lineWidth: 1) }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("chart-reading")
    }
}

/// A finger held on a chart, then moved. UIKit's long press: a list's scroll
/// and a pager's turn begin as ever where the finger moves at once, and once
/// it is held they wait for it.
private struct ChartHold: UIGestureRecognizerRepresentable {
    let onMove: @MainActor (CGFloat) -> Void

    init(onMove: @escaping @MainActor (CGFloat) -> Void) { self.onMove = onMove }

    func makeUIGestureRecognizer(context: Context) -> UILongPressGestureRecognizer {
        let g = UILongPressGestureRecognizer(target: nil, action: nil)
        g.minimumPressDuration = 0.2
        return g
    }

    func handleUIGestureRecognizerAction(_ g: UILongPressGestureRecognizer, context: Context) {
        if g.state == .began || g.state == .changed { onMove(context.converter.localLocation.x) }
    }
}

/// A time or number x axis with about three labels; categories are named
/// under their marks, without a line between any two (fourteen days would
/// stand in a cage).
private struct XAxisMarks: ViewModifier {
    let categories: Bool

    func body(content: Content) -> some View {
        if categories {
            content.chartXAxis {
                AxisMarks { _ in AxisValueLabel() }
            }
        } else {
            content.chartXAxis {
                AxisMarks(values: .automatic(desiredCount: 3))
            }
        }
    }
}

/// The marks for one point.
private struct ChartMarks: ChartContent {
    let kind: ChartModel.Kind
    let point: ChartModel.Point
    let series: String

    var body: some ChartContent {
        switch point.x {
        case .time(let d):
            PointMarks(kind: kind, x: PlottableValue.value("x", d), y: point.y, series: series)
        case .number(let n):
            PointMarks(kind: kind, x: PlottableValue.value("x", n), y: point.y, series: series)
        case .category(let c):
            PointMarks(kind: kind, x: PlottableValue.value("x", c), y: point.y, series: series)
        }
    }
}

private struct PointMarks<X: Plottable>: ChartContent {
    let kind: ChartModel.Kind
    let x: PlottableValue<X>
    let y: Double
    let series: String

    var body: some ChartContent {
        let yv = PlottableValue.value("y", y)
        let sv = PlottableValue.value("series", series)
        switch kind {
        case .bar:
            BarMark(x: x, y: yv)
                .foregroundStyle(by: sv)
                .position(by: sv)
        case .area:
            AreaMark(x: x, y: yv, stacking: .unstacked)
                .foregroundStyle(by: sv)
                .opacity(0.22)
            LineMark(x: x, y: yv)
                .foregroundStyle(by: sv)
        case .stackedBar:
            // D350: one bar per x, its series stacked (Swift Charts stacks bars of one x by default)
            BarMark(x: x, y: yv)
                .foregroundStyle(by: sv)
        case .line, .spark, .donut:
            LineMark(x: x, y: yv)
                .foregroundStyle(by: sv)
                .interpolationMethod(.monotone)
        }
    }
}
#endif
