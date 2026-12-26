import Foundation
import XbinCore

/// A `chart` node's data, cleaned the way the reference renderer cleans it
/// (web/xb/render-chart.js): points without a finite y (or, for number and
/// time axes, a finite x) are dropped; category x values are their text.
public struct ChartModel: Sendable, Equatable {
    /// D350: `donut` (the first series' points are slices, `[label, value]`)
    /// and `stackedBar` (a bar per x, a segment per series).
    public enum Kind: String, Sendable, CaseIterable { case line, bar, area, spark, donut, stackedBar }
    public enum XKind: String, Sendable, CaseIterable { case time, number, category }
    public enum YKind: String, Sendable, CaseIterable { case number, bytes, percent }

    public enum X: Sendable, Hashable {
        /// `x: time` — ms since the epoch.
        case time(Date)
        case number(Double)
        case category(String)
    }

    public struct Point: Sendable, Hashable {
        public var x: X
        public var y: Double
    }

    public struct Series: Sendable, Equatable {
        public var name: String
        public var points: [Point]
    }

    public var kind: Kind
    public var x: XKind
    public var y: YKind
    /// Points: the `height` token, else 36 for a spark line and 160 others.
    public var height: Double
    public var series: [Series]

    public var isEmpty: Bool { series.allSatisfy { $0.points.isEmpty } }

    /// Whether the chart shows a legend (more than one series, not a spark).
    public var showsLegend: Bool { kind != .spark && series.count > 1 }

    public init(props: Props) {
        kind = Kind(rawValue: props.string("kind") ?? "") ?? .line
        // a donut's points are [label, value]: categories, whatever `x` says
        x = kind == .donut ? .category : XKind(rawValue: props.string("x") ?? "") ?? .number
        y = YKind(rawValue: props.string("y") ?? "") ?? .number
        height = XbinHeight(props.string("height"))?.points ?? (kind == .spark ? 36 : 160)
        let xk = x
        series = props.array("series").map { s in
            let name = Props.text(s["name"]) ?? ""
            let points: [Point] = (s["points"]?.arrayValue ?? []).compactMap { p in
                guard let a = p.arrayValue, a.count >= 2 else { return nil }
                guard let yv = ChartModel.number(a[1]), yv.isFinite else { return nil }
                switch xk {
                case .category:
                    return Point(x: .category(Props.text(a[0]) ?? ""), y: yv)
                case .number:
                    guard let xv = ChartModel.number(a[0]), xv.isFinite else { return nil }
                    return Point(x: .number(xv), y: yv)
                case .time:
                    guard let xv = ChartModel.number(a[0]), xv.isFinite else { return nil }
                    return Point(x: .time(Date(timeIntervalSince1970: xv / 1000)), y: yv)
                }
            }
            return Series(name: name, points: points)
        }
    }

    /// JavaScript's `Number(v)` for the values a point may hold (`null`
    /// and `""` are 0, like the reference renderer's).
    static func number(_ v: JSONValue) -> Double? {
        switch v {
        case .int(let i): return Double(i)
        case .double(let d): return d
        case .string(let s):
            let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
            return t.isEmpty ? 0 : Double(t)
        case .bool(let b): return b ? 1 : 0
        case .null: return 0
        default: return nil
        }
    }

    /// The y range of all points (a stacked chart's: zero to its tallest
    /// stack).
    public var yRange: ClosedRange<Double>? {
        if kind == .stackedBar {
            guard let top = stacks.map(\.total).max() else { return nil }
            return 0...top
        }
        let ys = series.flatMap { $0.points.map(\.y) }
        guard let lo = ys.min(), let hi = ys.max() else { return nil }
        return lo...hi
    }

    /// A donut's slices (D350): the first series' points with a value above
    /// zero, as labels and values, and each one's share of the whole.
    public var slices: [(label: String, value: Double, share: Double)] {
        let pts = (series.first?.points ?? []).filter { $0.y > 0 }
        let total = pts.reduce(0) { $0 + $1.y }
        return pts.map { p in
            let label: String
            switch p.x {
            case .category(let c): label = c
            case .number(let n): label = ChartFormat.y(.number, n)
            case .time(let d): label = "\(d)"
            }
            return (label, p.y, total > 0 ? p.y / total : 0)
        }
    }

    /// A stacked bar chart's stacks (D350): each x in order (categories as
    /// they come, numbers and times sorted) and the sum of its series'
    /// values above zero.
    public var stacks: [(x: X, total: Double)] {
        var xs: [X] = []
        for s in series { for p in s.points where !xs.contains(p.x) { xs.append(p.x) } }
        if x != .category {
            xs.sort { a, b in
                switch (a, b) {
                case (.number(let l), .number(let r)): return l < r
                case (.time(let l), .time(let r)): return l < r
                default: return false
                }
            }
        }
        return xs.map { xv in (xv, series.reduce(0) { $0 + max(0, $1.points.first { $0.x == xv }?.y ?? 0) }) }
    }

    /// What a finger held on the chart reads (web/xb/chart-read.js
    /// `columns`): its moments from left to right, each with every series'
    /// value there (nil: that series has none). A category keeps its first
    /// place, numbers and times are in order.
    public var columns: [(x: X, ys: [Double?])] {
        var xs: [X] = []
        var by: [X: [Double?]] = [:]
        for (i, s) in series.enumerated() {
            for p in s.points {
                if by[p.x] == nil {
                    xs.append(p.x)
                    by[p.x] = Array(repeating: nil, count: series.count)
                }
                by[p.x]?[i] = p.y
            }
        }
        if x != .category {
            xs.sort { a, b in
                switch (a, b) {
                case (.number(let l), .number(let r)): return l < r
                case (.time(let l), .time(let r)): return l < r
                default: return false
                }
            }
        }
        return xs.map { ($0, by[$0] ?? []) }
    }

    /// The index of the place nearest to `at` (`nearest` there); nil of none.
    public static func nearest(_ places: [Double?], to at: Double) -> Int? {
        var best: Int?
        for (i, p) in places.enumerated() {
            guard let p, p.isFinite else { continue }
            if let b = best, let q = places[b], abs(q - at) <= abs(p - at) { continue }
            best = i
        }
        return best
    }

    /// The y axis's tick values, the reference renderer's (`frame()` in
    /// web/xb/render-chart.js): round steps over the data — from zero for
    /// area and bar charts — two of them under 120 points of height, four
    /// otherwise; bytes step in their own binary unit (2 GB, 4 GB, … — not
    /// 1.86 GB for 2·10⁹ bytes). Empty for a spark line or no data. The
    /// first and last tick are the axis's domain.
    public var yTicks: [Double] {
        guard kind != .spark, let r = yRange else { return [] }
        let zero = kind == .area || kind == .bar || kind == .stackedBar
        var unit = 1.0
        if y == .bytes {
            let m = max(abs(r.lowerBound), abs(r.upperBound))
            while unit * 1024 <= m { unit *= 1024 }
        }
        let lo = (zero ? min(0, r.lowerBound) : r.lowerBound) / unit
        let hi = (zero ? max(0, r.upperBound) : r.upperBound) / unit
        return ChartModel.nice(lo, hi, count: height < 120 ? 2 : 4).map { $0 * unit }
    }

    /// Round tick values covering `lo...hi` in about `count` steps of 1, 2,
    /// 2.5 or 5 × 10ⁿ (the reference's `nice()`); of nothing but zeros 0 to 1.
    public static func nice(_ lo: Double, _ hi: Double, count: Int = 4) -> [Double] {
        var lo = lo, hi = hi
        if lo == 0 && hi == 0 { hi = 1 }
        if !(hi > lo) {
            let d = abs(lo) == 0 ? 1 : abs(lo)
            lo -= d / 2
            hi += d / 2
        }
        let raw = (hi - lo) / Double(max(1, count))
        let mag = pow(10, (log10(raw)).rounded(.down))
        let step = [1, 2, 2.5, 5, 10].map { $0 * mag }.first { $0 >= raw } ?? raw
        let a = (lo / step).rounded(.down) * step
        let b = (hi / step).rounded(.up) * step
        var ticks: [Double] = []
        var v = a
        while v <= b + step / 2 && ticks.count < 64 {
            // `+v.toPrecision(12)`: drop the float noise of repeated adds.
            ticks.append(Double(String(format: "%.12g", v)) ?? v)
            v += step
        }
        return ticks
    }
}

/// Axis label formats, the reference renderer's (`fmtY`, `compact`,
/// `bytes`), so both renderers label a chart alike.
public enum ChartFormat {
    /// A y value: `bytes` → `4.3 GB`, `percent` (a fraction) → `42%`, else
    /// compact (`18.4K`, `0.52`).
    public static func y(_ kind: ChartModel.YKind, _ v: Double) -> String {
        switch kind {
        case .bytes: return bytes(v)
        case .percent: return precision(v * 100, 3) + "%"
        case .number: return compact(v)
        }
    }

    /// `18422` → `18.4K`, `0.004` → `4.0e-3`, `0` → `0`.
    public static func compact(_ v: Double) -> String {
        let a = abs(v)
        if a >= 1e12 { return precision(v / 1e12, 3) + "T" }
        if a >= 1e9 { return precision(v / 1e9, 3) + "G" }
        if a >= 1e6 { return precision(v / 1e6, 3) + "M" }
        if a >= 1e3 { return precision(v / 1e3, 3) + "K" }
        if a == 0 { return "0" }
        if a < 0.01 { return exponential(v) }
        return precision(v, 3)
    }

    /// Binary units: `4617089843` → `4.3 GB`.
    public static func bytes(_ v: Double) -> String {
        let units = ["B", "KB", "MB", "GB", "TB", "PB"]
        var i = 0
        var x = abs(v)
        while x >= 1024 && i < units.count - 1 {
            x /= 1024
            i += 1
        }
        let n = i == 0 ? String(Int64(x.rounded())) : precision(x, 3)
        return (v < 0 ? "-" : "") + n + " " + units[i]
    }

    /// JavaScript's `String(+v.toPrecision(p))`: `p` significant digits,
    /// trailing zeros dropped.
    public static func precision(_ v: Double, _ p: Int) -> String {
        guard v.isFinite else { return "" }
        if v == 0 { return "0" }
        let e = Int((log10(abs(v))).rounded(.down))
        let k = p - 1 - e
        // Scale by an exact power of ten in the direction that keeps it
        // exact (1e-9 is not; 1e9 is).
        let r: Double
        if k >= 0 {
            let s = pow(10, Double(k))
            r = (v * s).rounded() / s
        } else {
            let s = pow(10, Double(-k))
            r = (v / s).rounded() * s
        }
        return Props.number(r.isFinite ? r : v)
    }

    /// JavaScript's `v.toExponential(1)`: `0.004` → `4.0e-3`.
    public static func exponential(_ v: Double) -> String {
        guard v.isFinite, v != 0 else { return "0.0e+0" }
        var e = Int((log10(abs(v))).rounded(.down))
        var m = v / pow(10, Double(e))
        m = (m * 10).rounded() / 10
        if abs(m) >= 10 {
            m /= 10
            e += 1
        }
        let mant = String(format: "%.1f", m)
        return mant + "e" + (e < 0 ? "-" : "+") + String(abs(e))
    }
}
