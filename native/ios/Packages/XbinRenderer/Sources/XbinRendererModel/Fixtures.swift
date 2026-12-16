import Foundation
import XbinCore

/// The fixtures (`native/fixtures/<name>/expected.json`, plans/native.md
/// §17) as trees the renderer can draw — for `#Preview`s, the snapshot
/// tests and a debug gallery in the app.
public enum XbinFixtures {
    /// `native/fixtures`: `FIXTURES_DIR` / `TEST_RUNNER_FIXTURES_DIR` from
    /// the environment when set (the Apple CI passes it), else found by
    /// walking up from `filePath` (pass `#filePath`).
    public static func locate(from filePath: String = #filePath) -> FixtureSet? {
        let env = ProcessInfo.processInfo.environment
        for name in ["FIXTURES_DIR", "TEST_RUNNER_FIXTURES_DIR"] {
            if let dir = env[name], !dir.isEmpty, FileManager.default.fileExists(atPath: dir) {
                return FixtureSet(root: URL(fileURLWithPath: dir))
            }
        }
        return FixtureSet.locate(from: filePath)
    }

    /// A store with fixture `name` mounted (as the runtime's first mount).
    @MainActor
    public static func store(_ name: String, in set: FixtureSet) throws -> TreeStore {
        let fixture = try set.expected(name)
        let store = TreeStore()
        store.apply(.mount(version: fixture.version, root: fixture.root, n: 1))
        if let failure = store.failure { throw failure }
        return store
    }

    /// The card size a widget fixture is drawn at (its data.json's
    /// `widget`: its expected.json is the tile's widget tree), or nil for a
    /// screen.
    public static func widgetSize(_ name: String, in set: FixtureSet) throws -> CardSize? {
        try set.data(name)?["widget"]?.stringValue.flatMap(CardSize.init(rawValue:))
    }

    /// The box a card fixture is drawn in (its data.json's `card`,
    /// `"<span>x<rows>"`: its expected.json is the tile's card, D350) on a
    /// 390-point phone, or nil.
    public static func cardBox(_ name: String, in set: FixtureSet, screenWidth: Double = 390) throws -> NativeCardBox? {
        guard let spec = try set.data(name)?["card"]?.stringValue else { return nil }
        let parts = spec.split(separator: "x").map(String.init)
        guard parts.count == 2, let span = Int(parts[0]) else { return nil }
        let rows: NativeCardBox.Rows = parts[1] == "auto" ? .auto : .count(Int(parts[1]) ?? 3)
        return XbinCardGrid.box(span: span, rows: rows, screenWidth: screenWidth)
    }

    /// The fixture's pinned clock (data.json `now`, an ISO time or ms; the
    /// runner's default 2026-09-21T14:13:20Z) — what its `time`s read.
    public static func now(_ name: String, in set: FixtureSet) throws -> Date {
        let fallback = Date(timeIntervalSince1970: 1_790_000_000)
        guard let v = try set.data(name)?["now"] else { return fallback }
        return XbinKit.date(v) ?? fallback
    }

    /// Every primitive type used in a tree.
    public static func types(_ root: Node) -> Set<String> {
        var out: Set<String> = [root.type]
        for c in root.children { out.formUnion(types(c)) }
        return out
    }
}
