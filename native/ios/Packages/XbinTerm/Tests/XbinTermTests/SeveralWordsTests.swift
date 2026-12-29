import Foundation
import Testing
@testable import XbinTerm

/// The words and the list of a session on several tiles, against the web's
/// own (web/several.js; native/tools/several-words.mjs writes the file).
@Suite struct SeveralWordsTests {
    static func web(_ key: String) throws -> Any {
        let url = try #require(Bundle.module.url(forResource: "several-words", withExtension: "json"))
        let all = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        return try #require(all[key])
    }

    @Test func whatASetIsCalled() throws {
        for s in try #require(Self.web("sets") as? [[String: Any]]) {
            let all = try #require(s["tiles"] as? [String]), on = SessionTiles(all[0], all)
            #expect(on.name == s["name"] as? String && on.countWords == s["count"] as? String)
            #expect(all.map(on.label(of:)) == s["labels"] as? [String])
            if on.several { #expect(on.worksWords == s["works"] as? String) }
        }
    }

    @Test func theList() throws {
        let first = try #require(Self.web("first") as? String)
        let data = try JSONSerialization.data(withJSONObject: Self.web("list"))
        let list = try #require(TilePickList.decode(data))
        #expect(try SessionTiles.most == Self.web("most") as? Int)
        #expect(try list.rows.map(\.relation) == Self.web("relations") as? [String])
        #expect(try list.rows.map(\.othersWord) == Self.web("others") as? [String])
        let groups = TilePick(first: first, list: list).groups
        let presses = try #require(Self.web("presses") as? [[String: Any]])
        #expect(groups.map(\.words) == presses.map { $0["label"] as? String } && groups.map(\.id) == presses.map { $0["key"] as? String })
        #expect(groups.map(\.tiles) == presses.map { $0["tiles"] as? [String] })
        for r in try #require(Self.web("rows") as? [[String: Any]]) {
            #expect(TilePick(first: first, picked: r["ticked"] as? [String] ?? [], list: list).shown.map(\.tile) == r["order"] as? [String])
        }
    }
}
