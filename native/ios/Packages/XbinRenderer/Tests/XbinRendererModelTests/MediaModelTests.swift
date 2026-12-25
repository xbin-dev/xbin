import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// What files, a player and a map compute (D419), held to
// native/spec/media-vectors.json as the reference is (hack/xb-media.test.mjs),
// and what a player does.
@Suite struct MediaModelTests {
    private func vectors() throws -> JSONValue {
        let url = try fixtureSet().root.deletingLastPathComponent().appendingPathComponent("spec/media-vectors.json")
        return try JSONValue(parsing: Data(contentsOf: url))
    }

    private func num(_ v: JSONValue?) -> Double? { v?.doubleValue ?? v?.intValue.map(Double.init) }

    @Test func kindsSizesAndTimes() throws {
        let v = try vectors()
        for x in try #require(v["kinds"]?.arrayValue) {
            let k = XbinFileKind(name: x["name"]!.stringValue!, mime: x["mime"]?.stringValue)
            #expect([k.rawValue, k.icon, k.word] == [x["kind"], x["icon"], x["word"]].map { $0?.stringValue }, "\(x.jsonString)")
            #expect(XbinIcons.symbols[k.icon] == k.symbol)
        }
        for x in try #require(v["sizes"]?.arrayValue) { #expect(XbinFileWords.size(num(x["bytes"])) == x["words"]?.stringValue, "\(x.jsonString)") }
        for x in try #require(v["times"]?.arrayValue) { #expect(PlayerModel.time(num(x["seconds"])) == x["words"]?.stringValue, "\(x.jsonString)") }
        for x in try #require(v["rates"]?.arrayValue) {
            var m = PlayerModel()
            while m.rate != num(x["rate"]) { _ = m.on(.faster) }
            #expect(PlayerModel.rate(m.rate) == x["words"]?.stringValue)
            _ = m.on(.faster)
            #expect(m.rate == num(x["next"]))
        }
        #expect(PlayerModel.spokenTime(3723) == "1 hour 2 minutes 3 seconds" && PlayerModel.spokenTime(60) == "1 minute" && PlayerModel.spokenTime(nil) == "0 seconds")
    }

    @Test func aFilmsControlsLieOverItWhileTheyAreNeeded() {
        var m = PlayerModel(duration: 60)
        #expect(m.showsControls(touched: false, voiceOver: false), "it stands still")
        _ = m.on(.toggle); _ = m.on(.ready(60))
        #expect(m.isPlaying && !m.showsControls(touched: false, voiceOver: false), "it plays: the picture alone")
        #expect(m.showsControls(touched: true, voiceOver: false) && m.showsControls(touched: false, voiceOver: true))
        _ = m.on(.scrub(20))
        #expect(m.showsControls(touched: false, voiceOver: false), "the scrubber is held")
        _ = m.on(.scrubbed); _ = m.on(.toggle)
        #expect(m.showsControls(touched: false, voiceOver: false))
    }

    @Test func mapsHoldTheirPlaces() throws {
        for x in try #require(try vectors()["maps"]?.arrayValue) {
            let places = MapPlace.list(Props(["markers": x["markers"]!]))
            let about = Comment(rawValue: x["about"]!.stringValue!)
            guard let want = x["fit"]?.objectValue else {
                #expect(MapFit(places) == nil, about)
                continue
            }
            let fit = try #require(MapFit(places))
            for (a, k) in [(fit.x, "x"), (fit.y, "y"), (fit.width, "w"), (fit.height, "h")] { #expect(abs(a - num(want[k])!) < 1e-8, about) }
            let points = x["points"]!.arrayValue!
            #expect(points.count == places.count, about)
            for (p, q) in zip(places, points) {
                let at = fit.point(p, width: 320, height: 160)
                #expect(abs(at.x - num(q.arrayValue![0])!) < 0.01 && abs(at.y - num(q.arrayValue![1])!) < 0.01, about)
                // …and MapKit's region holds it too
                let r = fit.region
                var east = abs(p.longitude - r.longitude)
                if east > 180 { east = 360 - east }
                #expect(abs(p.latitude - r.latitude) < r.latitudeSpan / 2 && east < r.longitudeSpan / 2, about)
            }
        }
        // the poles don't break it
        let r = try #require(MapFit([MapPlace(latitude: 90, longitude: 0), MapPlace(latitude: -90, longitude: 90)])).region
        #expect(r.latitudeSpan > 0 && r.latitudeSpan <= 180 && r.latitude.isFinite)
    }

    @Test func aFileSaysWhatItIsAndHowFarItIs() throws {
        let p = Props(["files": try JSONValue(parsing: #"""
        [{"id":"1","name":"offer.pdf","mime":"application/pdf","src":"files/1","size":217088},
         {"name":"IMG_1.jpg","mime":"image/jpeg","src":"files/2","size":9000000,"w":4032,"h":3024},
         {"id":"3","name":"IMG_2.jpg","mime":"image/jpeg","src":"files/3","size":9000000,"low":"files/3?w=256"},
         {"id":"4","name":"plan.key","progress":0.424},
         {"id":"5","name":"big.mov","error":"Over 25 MB","progress":0.2},
         {"src":"files/a%20b.txt"}, 7, {"id":"7","name":"small.png","src":"files/7","size":4000}]
        """#)])
        let f = FileItem.list(p)
        #expect(f.map(\.fileID) == ["1", "IMG_1.jpg", "3", "4", "5", "a b.txt", "7"])
        #expect(f.map(\.facts) == [["PDF", "212 KB"], ["Picture", "8.6 MB"], ["Picture", "8.6 MB"], ["Uploading", "42%"], ["Over 25 MB"], ["Text"], ["Picture", "4 KB"]])
        #expect(f.map(\.thumbnail) == ["", "", "files/3?w=256", "", "", "", "files/7"], "a large picture without a small copy keeps its icon")
        #expect(f.map(\.isThere) == [true, true, true, false, false, true, true])
        #expect(f[0].spoken == "offer.pdf, PDF, 212 KB" && Set(f.map(\.id)).count == 7)
        #expect(FileItem.Style(p) == .list && FileItem.Style(Props(["style": "grid"])) == .grid)
    }

    // MARK: the player

    @Test func aPlayLoadsThenPlaysAndEnds() {
        var m = PlayerModel(duration: 200)
        #expect(m.shown == 0 && m.duration == 200 && !m.showsPause)
        #expect(m.on(.toggle) == [.load])
        #expect(m.showsPause && m.isLoading, "it plays as soon as it can: the button is a pause")
        #expect(m.on(.loaded(0.5)) == [] && m.phase == .loading(0.5))
        #expect(m.on(.ready(201)) == [.play(rate: 1)] && m.isPlaying && m.duration == 201)
        #expect(m.on(.time(12)) == [] && m.shown == 12)
        #expect(m.on(.faster) == [.rate(1.5)])
        #expect(m.on(.toggle) == [.pause] && m.phase == .paused)
        #expect(m.on(.faster) == [] && m.rate == 2, "a pause keeps the speed for the next play")
        #expect(m.on(.toggle) == [.play(rate: 2)])
        #expect(m.on(.ended) == [.pause, .reportEnded] && m.phase == .ended && m.shown == 201)
        #expect(m.on(.toggle) == [.seek(0), .play(rate: 2)] && m.shown == 0)
    }

    @Test func pauseWhileItLoadsKeepsItStill() {
        var m = PlayerModel()
        _ = m.on(.toggle)
        #expect(m.on(.toggle) == [] && !m.showsPause)
        #expect(m.on(.ready(10)) == [] && m.phase == .paused)
        _ = m.on(.toggle)
        #expect(m.isPlaying)
        // the screen went while it loaded: it doesn't begin by itself
        var n = PlayerModel()
        _ = n.on(.toggle)
        #expect(n.on(.pause) == [] && n.on(.ready(10)) == [] && n.phase == .paused)
    }

    @Test func theScrubberHoldsItsPlace() {
        var m = PlayerModel()
        #expect(m.on(.scrub(4)) == [] && m.held == nil, "how long it is isn't known: it can't be moved")
        _ = m.on(.toggle); _ = m.on(.ready(100)); _ = m.on(.time(10))
        #expect(m.on(.scrub(50)) == [] && m.shown == 50)
        #expect(m.on(.time(11)) == [] && m.shown == 50, "what plays meanwhile doesn't move it")
        #expect(m.on(.scrubbed) == [.seek(50)] && m.shown == 50 && m.held == nil)
        #expect(m.on(.skip(-80)) == [.seek(0)] && m.on(.skip(500)) == [.seek(100)])
        // before it was ever loaded, with a length the tile told: it begins there
        var n = PlayerModel(duration: 60)
        _ = n.on(.scrub(30)); #expect(n.on(.scrubbed) == [])
        _ = n.on(.toggle)
        #expect(n.on(.ready(61)) == [.seek(30), .play(rate: 1)])
        // after its end: it waits there
        _ = n.on(.ended); _ = n.on(.scrub(5))
        #expect(n.on(.scrubbed) == [.seek(5)] && n.phase == .paused)
    }

    @Test func aCallPausesItAndAFailureCanBeTriedAgain() {
        var m = PlayerModel()
        _ = m.on(.toggle); _ = m.on(.ready(100))
        #expect(m.on(.engine(playing: false)) == [] && m.phase == .paused)
        #expect(m.on(.engine(playing: true)) == [] && m.isPlaying)
        #expect(m.on(.failed("The file is gone")) == [.pause] && m.problem == "The file is gone" && !m.canSeek)
        #expect(m.on(.time(4)) == [] && m.on(.engine(playing: true)) == [] && m.problem != nil)
        #expect(m.on(.toggle) == [.load] && m.problem == nil)
        #expect(PlayerModel(duration: -1).duration == nil && PlayerModel(duration: .nan).duration == nil)
    }

    // MARK: where a pasted file goes

    @MainActor @Test func aPastedFileGoesToTheButtonOfItsScreen() throws {
        let attach = #""attach":{"path":"up/{name}"}"#
        let (_, model, _) = mounted(try node("""
        {"k":"r","t":"fragment","c":[
          {"k":"s","t":"screen","c":[
            {"k":"s.b","t":"stack","c":[{"k":"note","t":"field","p":{"kind":"multiline"}}]},
            {"k":"s.t","t":"toolbar","c":[{"k":"off","t":"button","p":{\(attach),"disabled":true}},{"k":"clip","t":"button","p":{\(attach)}},{"k":"two","t":"button","p":{\(attach)}}]},
            {"k":"sh","t":"sheet","p":{"open":true},"c":[{"k":"reply","t":"field","p":{"kind":"multiline"}},{"k":"pic","t":"button","p":{\(attach)}}]},
            {"k":"bare","t":"sheet","p":{"open":true},"c":[{"k":"lone","t":"field","p":{"kind":"multiline"}},{"k":"ok","t":"button"}]}]},
          {"k":"loose","t":"field","p":{"kind":"multiline"}}]}
        """))
        #expect(AttachTarget.button(for: "note", in: model.root)?.key == "clip", "the first that can be pressed")
        #expect(AttachTarget.button(for: "reply", in: model.root)?.key == "pic", "a sheet's own, not its screen's")
        #expect(AttachTarget.button(for: "lone", in: model.root) == nil, "never one it doesn't stand beside")
        #expect(AttachTarget.button(for: "loose", in: model.root) == nil && AttachTarget.button(for: "none", in: model.root) == nil)
    }
}
