import Foundation
import Testing
@testable import XbinCore

/// A tile's icon (D368, D369): the row's fields, and the URL arithmetic
/// held to the web's (`web/bx-tile-icon.js`: servedSize, tileIconSrc,
/// tileIconTag's walk up a sub-path).
@Suite struct TileIconTests {
    @Test func servedSizes() {
        #expect(TileIcon.servedSize(0) == 16)
        #expect(TileIcon.servedSize(16) == 16)
        #expect(TileIcon.servedSize(16.2) == 24)
        #expect(TileIcon.servedSize(60) == 64)
        #expect(TileIcon.servedSize(130) == 180)
        #expect(TileIcon.servedSize(180) == 180)
        #expect(TileIcon.servedSize(900) == 512)
        // a 20-point plate at 3x asks for 64, a 16-point one at 2x for 32
        #expect(TileIcon.pixels(points: 20, scale: 3) == 64)
        #expect(TileIcon.pixels(points: 16, scale: 2) == 32)
        #expect(TileIcon.pixels(points: 60, scale: 3) == 180)
    }

    @Test func urlAsTheWebBuildsIt() {
        // tileIconSrc('apps/calendar', 16, 'abc', 'day')
        #expect(TileIcon.path(tile: "apps/calendar", px: 16, tag: "abc", night: false)
                == "/api/xbin/tile-icon?tile=apps/calendar&size=16&v=abc")
        #expect(TileIcon.path(tile: "apps/calendar", px: 40, tag: "abc", night: true)
                == "/api/xbin/tile-icon?tile=apps/calendar&size=48&ground=night&v=abc")
        // encodeURIComponent with the slashes put back
        #expect(TileIcon.path(tile: "user:me/My tile&x=1", px: 16, tag: "t", night: false)
                == "/api/xbin/tile-icon?tile=user%3Ame/My%20tile%26x%3D1&size=16&v=t")
        #expect(TileIcon.enc("a(b)!~*'.-_") == "a(b)!~*'.-_")
        #expect(TileIcon.enc("é#?") == "%C3%A9%23%3F")
    }

    @Test func rowFields() throws {
        let own = try #require(TileInfo(json: try JSONValue(parsing: Data(#"{"path":"apps/cal","iconImage":"0123abcd","iconOwn":true}"#.utf8))))
        #expect(own.iconImage == "0123abcd")
        #expect(own.iconOwn)
        #expect(TileIcon.state(own) == .plate(tag: "0123abcd"))
        let fallback = try #require(TileInfo(json: try JSONValue(parsing: Data(#"{"path":"apps/x","iconImage":"ff00"}"#.utf8))))
        #expect(fallback.iconImage == "ff00")
        #expect(!fallback.iconOwn)
        // an xbind before icons: no tag, the app's glyph
        let old = try #require(TileInfo(json: try JSONValue(parsing: Data(#"{"path":"apps/x","icon":"calendar"}"#.utf8))))
        #expect(old.iconImage == nil)
        #expect(TileIcon.state(old) == .none)
        #expect(TileIcon.state(nil) == .none)
        // a tag that isn't one is no tag; iconOwn without a tag means nothing
        let bad = try #require(TileInfo(json: try JSONValue(parsing: Data(#"{"path":"apps/x","iconImage":"a/b?c","iconOwn":true}"#.utf8))))
        #expect(bad.iconImage == nil)
        #expect(!bad.iconOwn)
        #expect(TileIcon.validTag("") == nil)
        #expect(TileIcon.validTag(String(repeating: "a", count: 129)) == nil)
    }

    @Test func subPathIsItsTiles() {
        let rows = ["apps/mail": TileInfo(path: "apps/mail", iconImage: "m1")]
        let find = { (p: String) in rows[p] }
        #expect(TileIcon.owner("apps/mail", in: find)?.path == "apps/mail")
        #expect(TileIcon.owner("apps/mail/compose/new", in: find)?.path == "apps/mail")
        #expect(TileIcon.owner("apps/other", in: find) == nil)
        #expect(TileIcon.owner("/x", in: find) == nil)
        #expect(TileIcon.owner("", in: find) == nil)
    }
}
