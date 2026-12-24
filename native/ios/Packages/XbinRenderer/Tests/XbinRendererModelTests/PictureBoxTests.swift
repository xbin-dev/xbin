import Testing
import XbinCore
@testable import XbinRendererModel

/// D416: a picture's box is known before the picture is.
@Suite struct PictureBoxTests {
    private func box(_ p: String) throws -> PictureBox {
        let p = Props(try #require(JSONValue(parsing: p).objectValue))
        return PictureBox(height: XbinHeight(p.string("height")), w: p.number("w"), h: p.number("h"))
    }

    @Test func fromWhatTheTileSays() throws {
        #expect(try box(#"{"w": 1600, "h": 900}"#).size(in: 360) == (360, 202.5))
        #expect(try box(#"{"w": 1170, "h": 2532}"#).size(in: 390) == (390, 844))
        #expect(try box(#"{"w": 64, "h": 40}"#).size(in: 360) == (64, 40), "never enlarged")
        // a height is the tile's own choice
        #expect(try box(#"{"w": 1600, "h": 900, "height": "l"}"#) == .tall(240))
        // half a size, or none: the plate, which stays
        for p in ["{}", #"{"w": 1600}"#, #"{"w": 1600, "h": 0}"#, #"{"w": -4, "h": 9}"#] { #expect(try box(p) == .plate, "\(p)") }
    }

    @Test func aMessagesThumbnail() {
        #expect(PictureBox.thumbnail(w: 1600, h: 900, maxHeight: 150) == (220, 123.75))
        #expect(PictureBox.thumbnail(w: 900, h: 1600, maxHeight: 150) == (84.375, 150))
        #expect(PictureBox.thumbnail(w: 4000, h: 500, maxHeight: 150) == (220, 110), "a panorama is cropped to 2:1")
        #expect(PictureBox.thumbnail(w: 20, h: 20, maxHeight: 150) == (44, 44))
        #expect(PictureBox.thumbnail(w: 0, h: 0, maxHeight: 150) == (200, 112.5))
    }

    @Test func aFilesSizeIsRead() throws {
        let j = try JSONValue(parsing: #"{"files": [{"name": "a.png", "mime": "image/png", "src": "a", "w": 1600, "h": 900}, {"name": "b.png", "mime": "image/png", "src": "b"}]}"#)
        let files = Props(try #require(j.objectValue)).objects("files")
        #expect(files.count == 2 && files[0]["w"]?.doubleValue == 1600)
    }
}
