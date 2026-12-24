import Foundation
import XbinCore

/// How much of something is used up (D414): a ring in a bar or a composer's
/// row, a bar in a panel. The rules and the figures are the web's
/// (web/chat/gauge-model.js, chat kit revision 14; `GaugeTests` holds the two
/// to one table): it warns from 70 % and is nearly full from 90 %.
public struct XbinGauge: Sendable, Equatable {
    public static let warn = 0.7, bad = 0.9

    /// How full, 0 to 1.
    public var value: Double
    /// The colour the caller gave; nil: by how full it is (``shown``).
    public var tone: XbinTone?

    public init(value: Double, tone: XbinTone? = nil) {
        self.value = value.isFinite ? min(1, max(0, value)) : 0
        self.tone = tone
    }

    /// `used` of `of` (0 when `of` isn't known).
    public init(used: Double, of: Double, tone: XbinTone? = nil) {
        self.init(value: of > 0 ? used / of : 0, tone: tone)
    }

    /// A button's prop `gauge` (rev 5); nil without one.
    public init?(_ v: JSONValue?) {
        guard case .object(let o)? = v else { return nil }
        self.init(value: o["value"]?.doubleValue ?? 0, tone: XbinTone(Props.text(o["tone"])))
    }

    public var shown: XbinTone { tone ?? (value >= Self.bad ? .danger : value >= Self.warn ? .warn : .accent) }

    /// The arc drawn: a sliver where there is anything at all.
    public var arc: Double { value > 0 ? max(value, 0.04) : 0 }

    /// A figure in short: 980, 1.2k, 16k, 985k, 1.05M.
    public static func amount(_ x: Double) -> String {
        let v = max(0, x.isFinite ? x : 0).rounded(.toNearestOrAwayFromZero)
        if v < 1000 { return String(Int(v)) }
        if v < 9950 { return "\(trim((v / 100).rounded(.toNearestOrAwayFromZero) / 10))k" }
        if v < 999_500 { return "\(Int((v / 1000).rounded(.toNearestOrAwayFromZero)))k" }
        let m = v / 1_000_000
        return m >= 10 ? "\(Int(m.rounded(.toNearestOrAwayFromZero)))M" : "\(trim((m * 100).rounded(.toNearestOrAwayFromZero) / 100))M"
    }

    /// "16k / 985k", or "16k" where the whole isn't known.
    public static func figures(used: Double, of: Double) -> String {
        of > 0 ? "\(amount(used)) / \(amount(of))" : amount(used)
    }

    private static func trim(_ d: Double) -> String {
        d == d.rounded() ? String(Int(d)) : String(d)
    }
}

/// A prop `tip` (D414): what a control means, behind an info button — its
/// words, and the page of xbin's docs its Learn more opens.
public struct XbinTip: Sendable, Equatable {
    public let text: String
    /// `/docs/<page>.md#<section>`; nil without one, and for anything that is no page of the docs.
    public let doc: String?

    public init(text: String, doc: String? = nil) {
        self.text = text
        self.doc = doc.flatMap { Self.isDoc($0) ? $0 : nil }
    }

    public init?(_ v: JSONValue?) {
        guard case .object(let o)? = v, let t = Props.text(o["text"]), !t.isEmpty else { return nil }
        self.init(text: t, doc: Props.text(o["doc"]))
    }

    /// Nothing but a page under `/docs/`: a tile's words choose which one, never another address.
    public static func isDoc(_ s: String) -> Bool {
        guard s.hasPrefix("/docs/"), !s.contains(".."), !s.contains("//") else { return false }
        let rest = s.dropFirst(6)
        let parts = rest.split(separator: "#", maxSplits: 1, omittingEmptySubsequences: false)
        guard let page = parts.first, page.hasSuffix(".md") else { return false }
        let ok = { (c: Character) in c.isASCII && (c.isLetter || c.isNumber || c == "-" || c == "_") }
        return page.allSatisfy { ok($0) || $0 == "." || $0 == "/" } && (parts.count < 2 || parts[1].allSatisfy(ok))
    }
}

/// A composer's own controls (`composer` rev 3, a `toolbar` among its
/// children): the ones that share the row and scroll where they don't fit,
/// and the gauges, which keep its end.
@MainActor
public struct ComposerBar {
    public let controls: [XbinNode]
    public let gauges: [XbinNode]
    /// The composer's other children: chips above the box.
    public let chips: [XbinNode]

    public init(_ composer: XbinNode) {
        let all = composer.children
        let items = all.filter { $0.type == "toolbar" }.flatMap(\.children)
        gauges = items.filter { XbinGauge($0.props.raw["gauge"]) != nil }
        controls = items.filter { XbinGauge($0.props.raw["gauge"]) == nil }
        chips = all.filter { $0.type != "toolbar" }
    }

    public var isEmpty: Bool { controls.isEmpty && gauges.isEmpty }
}

/// A row of a tree (`row` rev 4, an agent's files): how deep it stands, and
/// for one that holds others whether they show.
public struct XbinTreeRow: Sendable, Equatable {
    /// 0 to 8.
    public let level: Int
    /// Nil: it holds no others.
    public let open: Bool?

    /// Nil: the row is none of a tree.
    public init?(_ p: Props) {
        let level = p.number("level"), open = p.optionalBool("open")
        guard level != nil || open != nil else { return nil }
        self.level = min(8, max(0, Int((level.flatMap { $0.isFinite ? $0 : nil } ?? 0).rounded())))
        self.open = open
    }

    /// What VoiceOver adds to a row that holds others.
    public var state: String? { open.map { $0 ? "expanded" : "collapsed" } }
}
