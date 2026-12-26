import Foundation
import XbinCore

/// The native vocabulary as the SwiftUI renderer implements it: every
/// primitive with its revision, the events that report a controlled prop,
/// the token sets and the feature flags — the parts of `web/xb/vocab.js`
/// (exported as `native/spec/vocab.json`) the app needs at run time.
/// `VocabularyTests` holds this table to vocab.json, so the renderer and the
/// runtime can't drift apart silently.
///
/// ADDITIVE ONLY once shipped (docs/compat.md): a primitive the app learns
/// is added here with the view that draws it; its revision rises with the
/// props the view learns.
public enum XbinVocabulary {
    /// The vocabulary / tree format major version this renderer speaks.
    public static let version = 1

    /// Every primitive this renderer draws → its revision (`caps.prims`).
    public static let primitives: [String: Int] = [
        // D419 (what an inbox needs): separator, pager, edits, files, player,
        // map, tokenfield, and the revisions beside them.
        // 8.1 structure and navigation (rev 2, D189: screen, toolbar, list,
        // actions, sheet, split — and menu and transcript below; split rev 3,
        // D208: halves)
        "fragment": 1, "nav": 1, "screen": 4, "toolbar": 3, "section": 3, "stack": 2, "list": 3,
        // row rev 2 (D350): `action`; rev 3 (its second round): line limits,
        // a live trailing time, a time in the title, hour12; rev 4 (D414): a
        // row of a tree — level, open
        "row": 7, "actions": 4, "disclosure": 1, "tabs": 1, "tab": 1, "sheet": 3, "split": 3,
        "spacer": 1, "divider": 1, "separator": 1, "pager": 1,
        // 8.2 content (D416: image rev 2 — w, h, low)
        "text": 2, "markdown": 2, "image": 2, "icon": 1, "badge": 1, "notice": 2, "progress": 1,
        "chart": 1, "code": 1, "empty": 2, "edits": 1, "files": 1, "player": 1, "map": 1,
        // 8.3 controls (D350: button rev 3 — style, size, action; rev 4 — a
        // time in the label; toggle and picker rev 2 — action; D414: button
        // rev 5 — a gauge; a tip on field rev 2, toggle and picker rev 3 and
        // section rev 2; field rev 2 — inline)
        "button": 6, "toggle": 3, "field": 4, "picker": 4, "menu": 3, "tokenfield": 1,
        // the control kit (D350): cards and dense screens
        // (its second round: stat rev 2 — valueTone; time rev 2 — hour12; agenda)
        "grid": 1, "group": 1, "stat": 2, "kv": 1, "meter": 2, "time": 3, "avatar": 1, "stepper": 1, "slider": 1,
        "skeleton": 1, "agenda": 1,
        // 8.4 the chat family (D233, the workspace agent in the app:
        // transcript rev 3 — card, request and session as children, the
        // empty slot; question rev 2 — rows, "Something else", pages; plan
        // rev 2 — tags, numbers, a note; composer rev 2 — context chips,
        // quick replies, a hint; and card, connection, request, session;
        // request rev 2, D302: docked above the composer; D324: message,
        // thinking, toolcard and card rev 2 — `muted`, and `live` on the
        // cards; D413: composer rev 3 — its own controls, a toolbar in it;
        // D416: message rev 3 — w, h on a file)
        "transcript": 5, "message": 5, "thinking": 2, "toolcard": 3, "approval": 2, "question": 2,
        "plan": 2, "diff": 1, "activity": 1, "step": 1, "composer": 5, "steps": 1, "dock": 1,
        "card": 2, "connection": 1, "request": 3, "session": 2,
        // 8.5 escape hatches (canvas rev 2, D208: fill, zoom, link)
        "terminal": 1, "canvas": 3,
    ]

    /// Feature flags within primitives (`chart.area`, `markdown.tables`,
    /// D350's `chart.donut` and `chart.stackedBar`).
    public static let features = ["chart.area", "chart.donut", "chart.stackedBar", "markdown.tables"]

    /// Feature flags the APP fulfils, not the renderer (D350's second
    /// round): `action.link` — its action runner opens a `{link}` action's
    /// page in the system browser (``NativeCardAction``). Listed in the
    /// caps only when the app says it runs them (``caps(app:renderer:runsLinks:)``).
    public static let appFeatures = [NativeCaps.linkFeature, "open.schemes"]

    /// The primitives a card of a mobile screen may use (D350, vocab.json
    /// `card.prims`): the widget's, the kit's and the controls that work in
    /// place.
    public static let cardPrimitives: Set<String> = [
        "stack", "text", "icon", "badge", "chart", "progress", "button", "row",
        "grid", "group", "stat", "kv", "meter", "time", "avatar", "stepper", "slider", "skeleton",
        "toggle", "picker", "field", "menu", "divider", "spacer", "notice", "image", "empty", "markdown",
        "agenda",
    ]

    /// The caps to inject into each runtime document
    /// (``RuntimeScript/documentStart(caps:state:)``): everything this
    /// renderer draws.
    /// `runsLinks`: the app's action runner opens `{link}` actions
    /// (``appFeatures``) — false until it does, so a card keeps its other path.
    public static func caps(app: String, renderer: String = "swiftui", runsLinks: Bool = false) -> NativeCaps {
        NativeCaps(v: version, renderer: renderer, app: app, prims: primitives, features: features + (runsLinks ? appFeatures : []))
    }

    /// An event that carries the app-side value of a controlled prop
    /// (vocab.js `reports`, tree.md §6).
    public struct Report: Sendable, Equatable {
        /// The controlled prop.
        public let prop: String
        /// The payload field holding the value (nil: the prop's own name).
        public let from: String?
        /// A constant value instead of a payload field (`sheet` `dismiss` →
        /// `open: false`).
        public let value: JSONValue?

        public init(prop: String, from: String? = nil, value: JSONValue? = nil) {
            self.prop = prop
            self.from = from
            self.value = value
        }

        /// The reported value in `payload`.
        public func value(in payload: JSONValue) -> JSONValue? {
            if let value { return value }
            return payload[from ?? prop]
        }
    }

    /// primitive → event → the prop it reports.
    public static let reports: [String: [String: Report]] = [
        "screen": ["search": Report(prop: "search", from: "value"), "submit": Report(prop: "search", from: "value"),
                   "scope": Report(prop: "scope", from: "value")],
        "split": ["close": Report(prop: "detail", value: false), "columns": Report(prop: "columns", from: "value")],
        "section": ["toggle": Report(prop: "collapsed")],
        "disclosure": ["toggle": Report(prop: "open")],
        "tabs": ["change": Report(prop: "selected", from: "key")],
        "sheet": ["dismiss": Report(prop: "open", value: false)],
        "list": ["selecting": Report(prop: "selecting", from: "value"), "select": Report(prop: "selected", from: "keys")],
        "pager": ["change": Report(prop: "selected", from: "key")],
        "edits": ["decide": Report(prop: "decisions")],
        "tokenfield": ["input": Report(prop: "query", from: "value")],
        "toggle": ["change": Report(prop: "value")],
        "field": ["input": Report(prop: "value"), "change": Report(prop: "value"), "submit": Report(prop: "value"),
                  "month": Report(prop: "month", from: "value")],
        "picker": ["change": Report(prop: "value"), "select": Report(prop: "values")],
        "stepper": ["change": Report(prop: "value")],
        "slider": ["change": Report(prop: "value")],
        "thinking": ["toggle": Report(prop: "open")],
        "toolcard": ["toggle": Report(prop: "open")],
        "steps": ["toggle": Report(prop: "open")],
        "composer": ["input": Report(prop: "value"), "send": Report(prop: "value")],
    ]

    /// The prop `event` on a `type` node reports, if any.
    public static func report(_ type: String, _ event: String) -> Report? { reports[type]?[event] }

    /// Token sets (§10): the values a `token` prop may take.
    public static let tokens: [String: [String]] = [
        "tone": XbinTone.allCases.map(\.rawValue),
        "noticeTone": XbinNoticeTone.allCases.map(\.rawValue),
        "type": XbinTypeRole.allCases.map(\.rawValue),
        "gap": XbinGap.allCases.map(\.rawValue),
        "height": XbinHeight.allCases.map(\.rawValue),
        "icon": XbinIcons.symbols.keys.sorted(),
    ]
}
