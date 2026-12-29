import Foundation

// A decided plan's lines as the rows of its card's table (D337): a port of
// the template's ws/plan-rows.js (planRows, rowParts), held to it by the
// vectors native/tools/delegation-words.mjs --end-words makes (`page.rows` in
// end-words.json; AgentPageCardsTests). Each line a row of elements — its
// number, the action's glyph, the tile it is about, its details each an
// element of its own, its status — from the parts of xbind's record
// (``PageWords/lines(of:templates:)``), never from its sentence: a line
// without them shows the sentence where the parts would be. None is dropped.

extension PageWords {
    /// One element of a row's details.
    public struct RowElement: Sendable, Equatable {
        /// tpl (a template: `text` its name, `of` its id) | chip (`part`:
        /// owner, harness, model, mode, asks, role, unbind, phone) | slot | arrow | prov.
        public var t: String
        public var text: String = ""
        public var part: String = ""
        public var of: String = ""
    }

    /// One line of a decided plan as its table's row.
    public struct Row: Sendable, Equatable, Identifiable {
        public var n: Int
        public var kind: String
        public var result: String
        /// parts | sentence.
        public var shape: String
        /// The action's glyph (the web's icon names) and what it does, said.
        public var actGlyph: String
        public var actLabel: String
        /// The tile it is about ("" for a sentence row).
        public var tile: String
        public var els: [RowElement]
        /// xbind's sentence, for a sentence row ("" else).
        public var text: String
        /// The outcome's glyph, tone ("", ok, warn, bad) and its short word.
        public var statusGlyph: String
        public var statusTone: String
        public var statusWord: String
        /// What the status means beyond its word, a line each under the details: (text, tone).
        public var subs: [Sub]
        public var open: Bool
        public var id: Int { n }
    }

    public struct Sub: Sendable, Equatable {
        public var text: String
        public var tone: String
    }

    /// The glyph of a tile.create line's template (no template has an icon of its own).
    public static let templateGlyph = "copy"

    private static let act: [String: (String, String)] = [
        "tile.create": ("plus", "create a tile"), "agent.start": ("grid", "start a tile agent"),
        "binding.set": ("link", "bind a slot"), "binding.remove": ("link", "unbind a slot"),
        "tile.import": ("download", "import a tile"), "import.update": ("refresh", "update an imported tile"), "import.settings": ("settings", "how an imported tile updates"),
        "import.attach": ("branch", "follow a repository"), "import.detach": ("branch", "stop following a repository"),
        "grant.add": ("key", "let a tile use another"), "grant.revoke": ("key", "take a use away"), "org.share": ("org", "share a tile with an org"),
        "limits.set": ("cpu", "raise a limit"), "access.set": ("person", "a person’s own access"), "builtin.update": ("refresh", "update a builtin"),
        "tile.disable": ("power", "switch a tile off"), "tile.delete": ("trash", "delete a tile"), // (D353)
        "screen.new": ("window", "add a screen"), "screen.layout": ("tiling", "arrange a screen"), "screen.set": ("edit", "change a screen"), // (D362)
    ]

    /// A line's row from the backend's parts of it: the tile it is about and
    /// the details after it — nil: the row shows xbind's sentence.
    public static func rowParts(_ l: JSONValue) -> (tile: String, els: [RowElement])? {
        guard let a = l["args"], a.objectValue != nil else { return nil }
        let s = { (k: String) in a[k]?.stringValue ?? "" }
        let set = { (k: String) -> Bool in
            guard let v = a[k] else { return false }
            if let b = v.boolValue { return b }
            if let t = v.stringValue { return !t.isEmpty }
            return v != .null
        }
        switch l["kind"]?.stringValue ?? "" {
        case "tile.create":
            let path = s("path"), owner = s("owner"), tpl = s("template")
            let whose = owner.isEmpty || owner.hasPrefix("user:") ? "yours" : owner.hasPrefix("org:") && owner.count > 4 ? "org \(owner.dropFirst(4))" : ""
            guard !path.isEmpty, !whose.isEmpty else { return nil }
            var els: [RowElement] = []
            if !tpl.isEmpty { els.append(RowElement(t: "tpl", text: (l["templateName"]?.stringValue).flatMap { $0.isEmpty ? nil : $0 } ?? tpl, of: tpl)) }
            els.append(RowElement(t: "chip", text: whose, part: "owner"))
            return (path, els)
        case "agent.start":
            let tile = s("tile")
            guard !tile.isEmpty else { return nil }
            let st = l["start"]?.objectValue != nil ? l["start"] : nil
            let str = { (k: String) in st?[k]?.stringValue ?? "" }
            var els: [RowElement] = []
            let on = [st?["tiles"], a["tiles"]].map { $0?.arrayValue?.count ?? 0 }.first { $0 > 1 } ?? 0 // (one agent on several: D441)
            if on > 1 { els.append(RowElement(t: "chip", text: "and \(on - 1) more tile\(on == 2 ? "" : "s")", part: "tiles")) }
            let name = str("providerName").isEmpty ? str("provider") : str("providerName")
            if !name.isEmpty { els.append(RowElement(t: "chip", text: name, part: "harness")) }
            if !str("model").isEmpty { els.append(RowElement(t: "chip", text: "model \(str("model"))", part: "model")) }
            if !str("mode").isEmpty { els.append(RowElement(t: "chip", text: "mode \(str("mode"))", part: "mode")) }
            if let asks = st?["asks"]?.boolValue { els.append(RowElement(t: "chip", text: asks ? "asks before acting" : "acts without asking", part: "asks")) }
            return (tile, els)
        case "tile.disable", "tile.delete": // the tile it switched off or deleted: the act says the rest (D353)
            let tile = s("tile")
            return tile.isEmpty ? nil : (tile, [])
        case "screen.new": // a screen it adds (D362): its name, whose, a phone's — its arrangement and the default screen are xbind's sentence
            let name = s("name"), whom = s("for")
            let whose = whom.isEmpty || whom == "me" ? "yours" : whom.hasPrefix("org:") && whom.count > 4 ? "org \(whom.dropFirst(4))" : ""
            if name.isEmpty || whose.isEmpty { return nil }
            return (name, [RowElement(t: "chip", text: whose, part: "owner")] + (a["phone"]?.boolValue == true ? [RowElement(t: "chip", text: "phone", part: "phone")] : []))
        case let k where k == "binding.set" || k == "binding.remove":
            let comp = s("component"), slot = s("slot")
            if comp.isEmpty || slot.isEmpty || set("host") || set("zone") || set("listen") || set("add") { return nil }
            let provs = a["providers"]?.arrayValue.map { $0.compactMap(\.stringValue).filter { !$0.isEmpty } } ?? (s("provider").isEmpty ? [] : [s("provider")])
            let role = (l["role"]?.stringValue).flatMap { $0.isEmpty ? nil : [RowElement(t: "chip", text: $0, part: "role")] } ?? []
            let ps = provs.map { RowElement(t: "prov", text: $0) }
            if k == "binding.remove" { return (comp, [RowElement(t: "slot", text: slot), RowElement(t: "chip", text: "unbind", part: "unbind")] + ps + role) }
            if provs.isEmpty { return nil }
            return (comp, [RowElement(t: "slot", text: slot), RowElement(t: "arrow")] + ps + role)
        default:
            return nil
        }
    }

    /// An outcome's word and what follows its first colon or comma ("lapsed", "never applied").
    private static func outcome(_ word: String) -> (String, String) {
        guard let at = word.firstIndex(where: { $0 == ":" || $0 == "," }), at > word.startIndex else { return (word, "") }
        let rest = word[word.index(after: at)...]
        return rest.first == " " ? (String(word[..<at]), String(rest.dropFirst())) : (word, "")
    }

    /// A decided plan's lines (the backend's shape) as its table's rows.
    public static func rows(_ raw: [JSONValue]) -> [Row] {
        zip(planLines(raw), raw).map { l, src in
            let parts = rowParts(src)
            let kind = src["kind"]?.stringValue ?? ""
            let (glyph, label) = act[kind] ?? ("", kind)
            // the outcome's word: its head in the status column, the rest under the details
            let waiting = l.result == "waiting"
            let (head, rest) = outcome(l.word)
            var subs: [Sub] = []
            func add(_ text: String, _ tone: String = "") { if !text.isEmpty, !subs.contains(where: { $0.text == text }) { subs.append(Sub(text: text, tone: tone)) } }
            add(waiting ? l.word : rest)
            if let held = src["held"]?.stringValue, !held.isEmpty { add(held, "warn") }
            add(l.note, ["failed", "stale"].contains(l.result) ? "bad" : "")
            add(l.picked)
            return Row(n: l.n, kind: kind, result: l.result, shape: parts == nil ? "sentence" : "parts", actGlyph: glyph, actLabel: label,
                       tile: parts?.tile ?? "", els: parts?.els ?? [], text: parts == nil ? l.text : "",
                       statusGlyph: l.glyph, statusTone: l.tone, statusWord: waiting ? "Waiting" : head.prefix(1).uppercased() + head.dropFirst(), subs: subs, open: l.open)
        }
    }
}
