#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Files, sound, film, places and attaching in a native tile (D419), with a
/// person's own gestures: apps/ux-m writes each event it hears in its rows,
/// its backend keeps what is uploaded and says how its files were asked for.
final class XbinUxMTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = true // (each step tells something of its own: one run says it all)
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The tile at one of its parts.
    @MainActor
    private func open(_ part: String, _ args: [String] = []) async throws -> E2E {
        let e = try E2E(self)
        guard try await e.server.components().contains("apps/ux-m") else { throw XCTSkip("no apps/ux-m on this xbind (e2e-xbind.sh start)") }
        // its backend is built the first time it is asked
        let deadline = Date().addingTimeInterval(120)
        while (try? await e.server.raw("GET", "/api/apps/ux-m/asked"))?.status != 200, Date() < deadline { try await Task.sleep(for: .seconds(1)) }
        e.app.launchArguments += args
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-m#\(part)")!)
        XCTAssertTrue(e.app.staticTexts["Media \(part)"].firstMatch.waitForExistence(timeout: 60), "the tile at #\(part)")
        return e
    }

    /// How often the backend was asked for `what` ("part long.wav", "whole notes.txt").
    @MainActor private func asked(_ e: E2E, _ what: String) async throws -> Int {
        let o = try JSONSerialization.jsonObject(with: await e.server.send("GET", "/api/apps/ux-m/asked")) as? [String: Any]
        return o?[what] as? Int ?? 0
    }

    @MainActor private func file(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: "file:\(id)").firstMatch }
    @MainActor private func heard(_ e: E2E, _ start: String, _ timeout: TimeInterval = 15) -> Bool {
        e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", start)).firstMatch.waitForExistence(timeout: timeout)
    }
    @MainActor private func player(_ e: E2E, _ title: String) -> XCUIElement { e.app.otherElements.matching(NSPredicate(format: "label == %@", title)).firstMatch }

    /// What is on the screen, beside the pictures (E2E_DIR): for a step that didn't find its element.
    @MainActor private func dump(_ e: E2E, _ name: String) {
        guard let dir = ProcessInfo.processInfo.environment["E2E_DIR"], !dir.isEmpty else { return }
        try? e.app.debugDescription.write(toFile: dir + "/" + name + ".txt", atomically: true, encoding: .utf8)
    }

    /// The viewer: a PDF under the server's name; markup as its text; what
    /// it can't show says what it is and offers Share; what isn't there says
    /// so; one on its way, how far — a swipe apart, or by the bar.
    @MainActor
    func test01TheViewer() async throws {
        let e = try await open("files")
        XCTAssertTrue(file(e, "offer").waitForExistence(timeout: 20))
        XCTAssertEqual(file(e, "offer").label, "Offer.pdf, PDF, 700 B")
        XCTAssertEqual(file(e, "far").label, "far.mov, Uploading, 42%")
        e.shot("ux-m-01-files")
        let before = try await asked(e, "whole gone.pdf")
        file(e, "offer").tap()
        // (the tile's own rows are in the tree under the viewer: what is asked for is what no row says)
        let page = { (name: String) in e.app.navigationBars[name].firstMatch }
        let shows = { (name: String) in page(name).waitForExistence(timeout: 15) }
        XCTAssertTrue(shows("offer-2026.pdf"), "the viewer, under the file's real name")
        let paper = e.app.webViews.firstMatch
        XCTAssertTrue(paper.waitForExistence(timeout: 15), "the paper itself")
        _ = e.until(1) { false }
        e.shot("ux-m-02-viewer-pdf")
        dump(e, "02")
        let gone = try await asked(e, "whole gone.pdf")
        XCTAssertEqual(gone, before, "a file is fetched when its page is shown, not before")
        e.app.swipeLeft()
        XCTAssertTrue(shows("page.html"), "a swipe on")
        XCTAssertTrue(e.containing("<h1>Never drawn").waitForExistence(timeout: 15), "the page's source, not the page")
        e.shot("ux-m-03-viewer-html")
        e.app.swipeLeft()
        XCTAssertTrue(shows("notes.txt"))
        XCTAssertTrue(e.containing("Zażółć gęślą jaźń").waitForExistence(timeout: 15), "words in their own letters")
        e.shot("ux-m-04-viewer-text")
        e.app.swipeLeft()
        XCTAssertTrue(shows("core.bin"))
        let what = e.app.staticTexts["File, 11 B"].firstMatch
        XCTAssertTrue(e.until(10) { e.hittableInWindow(what) }, "what it is, in words")
        e.shot("ux-m-05-viewer-strange")
        dump(e, "05")
        let share = e.app.buttons.matching(NSPredicate(format: "label == 'Share'"))
        XCTAssertEqual((0..<share.count).filter { e.hittableInWindow(share.element(boundBy: $0)) }.count, 2, "Share, in the page and in the bar")
        e.app.swipeLeft()
        XCTAssertTrue(shows("gone.pdf"))
        let missing = e.app.staticTexts["The file is gone"].firstMatch, retry = e.app.buttons["Try again"].firstMatch
        XCTAssertTrue(e.until(15) { e.hittableInWindow(missing) && e.hittableInWindow(retry) })
        XCTAssertFalse(e.hittableInWindow(what), "each page says its own")
        e.shot("ux-m-06-viewer-gone")
        dump(e, "06")
        retry.tap()
        let again = try await eventually(e, "whole gone.pdf", over: gone + 1)
        XCTAssertGreaterThan(again, gone + 1, "asked once more")
        XCTAssertTrue(e.until(10) { e.hittableInWindow(missing) }, "and says so again")
        e.app.buttons["Next"].firstMatch.tap()
        XCTAssertTrue(shows("half.txt"), "the bar turns the page too")
        let half = e.app.staticTexts["50%"].firstMatch
        XCTAssertTrue(half.waitForExistence(timeout: 15), "a file on its way, and how far")
        XCTAssertFalse(e.app.buttons["Next"].firstMatch.isEnabled, "the last one")
        e.shot("ux-m-07-viewer-loading")
        _ = try await e.server.raw("POST", "/api/apps/ux-m/rest")
        XCTAssertTrue(e.containing("The first half.").waitForExistence(timeout: 15), "then the file")
        XCTAssertFalse(half.exists)
        e.shot("ux-m-08-viewer-came")
        // …and back: each page as it was left
        e.app.swipeRight()
        XCTAssertTrue(e.until(10) { page("gone.pdf").exists && e.hittableInWindow(retry) })
        e.app.buttons["Previous"].firstMatch.tap()
        XCTAssertTrue(e.until(10) { page("core.bin").exists && e.hittableInWindow(what) })
        e.app.buttons["Close"].firstMatch.tap()
        XCTAssertTrue(e.until(10) { !page("core.bin").exists && self.file(e, "offer").isHittable }, "back in the tile")
        // a picture, a film, and what only Quick Look knows: turned over as well
        let still = file(e, "still")
        if !e.hittableInWindow(still) { e.app.swipeUp() }
        still.tap()
        XCTAssertTrue(shows("poster.jpg"))
        XCTAssertTrue(e.app.images["poster.jpg"].firstMatch.waitForExistence(timeout: 15), "the picture")
        e.shot("ux-m-09-viewer-picture")
        e.app.swipeLeft()
        XCTAssertTrue(shows("film.mp4"))
        XCTAssertGreaterThan(moved(e, e.app.windows.firstMatch), 0.01, "the film plays")
        e.shot("ux-m-15-viewer-film")
        dump(e, "15")
        e.app.swipeLeft()
        XCTAssertTrue(shows("sums.xlsx"), "a swipe over a film")
        XCTAssertTrue(e.containing("Turnover").waitForExistence(timeout: 20), "a spreadsheet, Quick Look's")
        e.shot("ux-m-16-viewer-sheet")
        dump(e, "16")
        e.app.buttons["Next"].firstMatch.tap()
        XCTAssertTrue(shows("ada.vcf"), "the bar, where Quick Look keeps the swipe")
        let card = e.app.staticTexts.matching(NSPredicate(format: "label ENDSWITH 'B' AND label BEGINSWITH 'Contact'")).firstMatch
        XCTAssertTrue(e.until(10) { e.hittableInWindow(card) }, "a contact: what it is")
        e.shot("ux-m-17-viewer-contact")
        e.app.buttons["Previous"].firstMatch.tap()
        XCTAssertTrue(shows("sums.xlsx"))
        e.app.buttons["Previous"].firstMatch.tap()
        XCTAssertTrue(shows("film.mp4"))
        e.app.buttons["Close"].firstMatch.tap()
        XCTAssertTrue(e.until(10) { !page("film.mp4").exists }, "back in the tile")
        // a tile that listens answers itself; its remove button too
        e.app.swipeUp()
        let offers = e.app.descendants(matching: .any).matching(identifier: "file:offer")
        e.settled(offers.firstMatch)
        // (its row among the papers and its chip below: the lower one, wherever the list is; a row far off isn't in the tree)
        let chip = offers.allElementsBoundByIndex.filter { e.hittableInWindow($0) }.max { $0.frame.minY < $1.frame.minY }
        try XCTUnwrap(chip, "its chip").tap()
        e.app.swipeDown()
        XCTAssertTrue(heard(e, "open offer"))
        e.app.buttons["Remove far.mov"].firstMatch.tap()
        e.app.swipeDown() // (what it heard is at the top, out of the tree while the list is lower)
        XCTAssertTrue(heard(e, "remove far"))
    }

    @MainActor private func eventually(_ e: E2E, _ what: String, over n: Int) async throws -> Int {
        let deadline = Date().addingTimeInterval(10)
        var now = 0
        repeat {
            now = try await asked(e, what)
            if now > n { return now }
            try await Task.sleep(for: .milliseconds(300))
        } while Date() < deadline
        return now
    }

    /// A long press saves a file to Files; the attach button's menu then
    /// takes it from there, and the tile hears what its backend said.
    @MainActor
    func test02SaveToFilesAndAttachIt() async throws {
        let e = try await open("files")
        file(e, "notes").press(forDuration: 1.2)
        let save = e.app.buttons["Save to Files"].firstMatch
        XCTAssertTrue(save.waitForExistence(timeout: 10))
        XCTAssertTrue(e.app.buttons["Share"].firstMatch.exists && !e.app.buttons["Copy"].firstMatch.exists, "a text file isn't copied as a picture")
        e.shot("ux-m-10-longpress")
        save.tap()
        let put = e.app.buttons["Save"].firstMatch
        XCTAssertTrue(put.waitForExistence(timeout: 20), "where to")
        e.shot("ux-m-11-save")
        put.tap()
        if e.app.buttons["Replace"].firstMatch.waitForExistence(timeout: 3) { e.app.buttons["Replace"].firstMatch.tap() }
        XCTAssertTrue(e.until(15) { self.file(e, "notes").isHittable }, "back in the tile")
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-m#attach")!)
        XCTAssertTrue(e.app.staticTexts["Media attach"].firstMatch.waitForExistence(timeout: 20))
        let add = e.app.buttons["Add"].firstMatch
        XCTAssertTrue(add.waitForExistence(timeout: 20))
        e.settled(add)
        add.tap()
        let choose = e.app.buttons["Choose File"].firstMatch
        XCTAssertTrue(choose.waitForExistence(timeout: 10) && e.app.buttons["Photo Library"].firstMatch.exists, "its sources, a menu")
        e.shot("ux-m-12-sources")
        dump(e, "12")
        choose.tap()
        let saved = e.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH 'notes'")).firstMatch
        XCTAssertTrue(saved.waitForExistence(timeout: 20), "the file, in Files")
        e.shot("ux-m-13-files-picker")
        saved.tap()
        let opens = e.app.buttons["Open"].firstMatch
        if opens.waitForExistence(timeout: 3), opens.isHittable { opens.tap() }
        XCTAssertTrue(heard(e, "add notes.txt 27", 30), "uploaded, and the backend's answer heard")
        e.shot("ux-m-14-attached")
    }

    /// Paper through the camera: every page in one PDF, named by the moment,
    /// which the viewer opens (Debug's scanner: a simulator has no camera).
    @MainActor
    func test08ScannedPaper() async throws {
        let e = try await open("attach", ["-XbinFakeScan", "YES"])
        let paper = e.app.buttons["Paper"].firstMatch
        XCTAssertTrue(paper.waitForExistence(timeout: 20))
        paper.tap()
        XCTAssertTrue(heard(e, "paper Scan-", 20))
        let pdf = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Scan-' AND label CONTAINS 'PDF'")).firstMatch
        XCTAssertTrue(e.until(10) { pdf.exists })
        if !pdf.isHittable { e.app.swipeUp() }
        pdf.tap()
        XCTAssertTrue(e.until(20) { !pdf.isHittable }, "the viewer")
        _ = e.until(3) { false }
        e.shot("ux-m-70-scan")
    }

    /// Photos: one source opens at once, over a sheet too.
    @MainActor
    func test03PhotosOverASheet() async throws {
        let e = try await open("attach")
        e.app.buttons["Reply"].firstMatch.tap()
        let clip = e.app.buttons["Clip"].firstMatch
        XCTAssertTrue(clip.waitForExistence(timeout: 10))
        clip.tap()
        pickAPhoto(e)
        XCTAssertTrue(e.app.buttons["Clip"].firstMatch.waitForExistence(timeout: 20), "the sheet is still there")
        XCTAssertTrue(e.until(20) { e.app.buttons["Clip"].firstMatch.isEnabled }, "the photo is up")
        e.shot("ux-m-20-sheet")
        dump(e, "20")
        e.app.buttons["Close"].firstMatch.tap()
        XCTAssertTrue(heard(e, "clip Photo-"), "and the tile heard of it")
    }

    @MainActor private func count(_ e: E2E, _ start: String) -> Int { e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", start)).count }

    @MainActor private func pickAPhoto(_ e: E2E) {
        // (not the first: a simulator can't read its own flowers, a picture it never finished making)
        let photo = e.app.images.matching(NSPredicate(format: "label BEGINSWITH 'Photo'")).element(boundBy: 1)
        XCTAssertTrue(photo.waitForExistence(timeout: 30), "the photo library")
        e.shot("ux-m-21-photos")
        dump(e, "21")
        photo.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap()
        let add = e.app.navigationBars.buttons.matching(NSPredicate(format: "label IN {'Add', 'Done'}")).firstMatch
        if add.waitForExistence(timeout: 4), add.isHittable { add.tap() }
    }

    /// A picture pasted into a text is attached, words are written; words and
    /// a picture at once go where each belongs. By the edit menu, and by ⌘V.
    @MainActor
    func test04PastedPicturesAreAttached() async throws {
        let e = try await open("attach")
        let note = e.app.textViews["Note"].firstMatch
        XCTAssertTrue(note.waitForExistence(timeout: 20))
        note.tap()
        note.typeText("Look:")
        e.plugInKeyboard(pasting: " ", into: note)
        let picture = orange()
        UIPasteboard.general.image = picture
        paste(e, note)
        XCTAssertTrue(heard(e, "add Pasted-", 30), "the picture went to the screen's attach button")
        XCTAssertEqual(note.value as? String, "Look: ", "and nothing into the text")
        e.shot("ux-m-30-pasted")
        UIPasteboard.general.string = "words"
        paste(e, note)
        XCTAssertTrue(e.until(10) { (note.value as? String) == "Look: words" }, "words stay words: \(note.value ?? "")")
        XCTAssertEqual(count(e, "add "), 1)
        let png = try XCTUnwrap(picture.pngData())
        UIPasteboard.general.items = [["public.utf8-plain-text": " and more"], ["public.png": png]]
        e.app.typeKey("v", modifierFlags: .command)
        XCTAssertTrue(e.until(20) { self.count(e, "add Pasted-") == 2 }, "⌘V: the picture beside the words")
        XCTAssertTrue(e.until(10) { (note.value as? String) == "Look: words and more" }, "the words beside the picture: \(note.value ?? "")")
        e.shot("ux-m-32-pasted-both")
    }

    /// The same into a conversation's composer.
    @MainActor
    func test09PastedIntoAComposer() async throws {
        let e = try await open("talk")
        let draft = e.app.textViews["Message"].firstMatch
        XCTAssertTrue(draft.waitForExistence(timeout: 20))
        draft.tap()
        draft.typeText("Here: ")
        UIPasteboard.general.image = orange()
        paste(e, draft)
        XCTAssertTrue(e.containing("talk Pasted-").waitForExistence(timeout: 30), "the picture went up")
        XCTAssertEqual(draft.value as? String, "Here: ")
        UIPasteboard.general.string = "words"
        paste(e, draft)
        XCTAssertTrue(e.until(10) { (draft.value as? String) == "Here: words" }, "words stay words: \(draft.value ?? "")")
        e.shot("ux-m-33-pasted-composer")
    }

    /// And into the app's own composer, a coding agent's: the picture rides the next message.
    @MainActor
    func test10PastedToACodingAgent() async throws {
        let e = try E2E(self), s = e.server
        let sid = try await s.startAgent(cwd: "apps/welcome")
        addTeardownBlock { await s.end(sid) }
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(sid)")!)
        let draft = e.app.textViews["Message the agent"].firstMatch
        XCTAssertTrue(draft.waitForExistence(timeout: 60))
        draft.tap()
        draft.typeText("See: ")
        UIPasteboard.general.image = orange()
        paste(e, draft)
        XCTAssertTrue(e.containing("Pasted-").waitForExistence(timeout: 20), "the picture is attached")
        XCTAssertEqual(draft.value as? String, "See: ")
        UIPasteboard.general.string = "words"
        paste(e, draft)
        XCTAssertTrue(e.until(10) { (draft.value as? String) == "See: words" }, "words stay words: \(draft.value ?? "")")
        e.shot("ux-m-34-pasted-agent")
    }

    @MainActor private func orange() -> UIImage {
        UIGraphicsImageRenderer(size: CGSize(width: 40, height: 30)).image { c in
            UIColor.orange.setFill()
            c.fill(CGRect(x: 0, y: 0, width: 40, height: 30))
        }
    }

    @MainActor private func paste(_ e: E2E, _ field: XCUIElement) {
        // (the edit menu's items are menu items or buttons, by the system; an iPad's keyboard has a Paste of its own)
        let item = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == 'Paste' AND NOT identifier BEGINSWITH 'assistantPaste'")).firstMatch
        for _ in 0..<3 where !item.exists {
            field.tap()
            if item.waitForExistence(timeout: 2) { break }
            field.press(forDuration: 1.1)
            _ = item.waitForExistence(timeout: 3)
        }
        e.shot("ux-m-31-paste")
        if !item.exists { dump(e, "31") }
        XCTAssertTrue(item.exists, "the edit menu's Paste")
        item.tap()
    }

    /// Sound: from parts of the file, one at a time, on while scrolled away;
    /// a server without parts is waited for; what isn't there says so.
    @MainActor
    func test05Sound() async throws {
        let e = try await open("play")
        let bell = player(e, "Bell"), long = player(e, "Long"), whole = player(e, "Whole"), missing = player(e, "Missing")
        XCTAssertTrue(bell.waitForExistence(timeout: 20))
        XCTAssertEqual(long.staticTexts["player-long"].label, "1:30", "as the tile says, before it is loaded")
        e.shot("ux-m-40-players")
        bell.buttons["Play"].firstMatch.tap()
        XCTAssertTrue(heard(e, "ended", 20), "it played to its end")
        long.buttons["player-rate"].firstMatch.tap()
        XCTAssertEqual(long.buttons["player-rate"].firstMatch.value as? String, "1.5×")
        long.buttons["Play"].firstMatch.tap()
        XCTAssertTrue(long.buttons["Pause"].firstMatch.waitForExistence(timeout: 15))
        XCTAssertTrue(e.until(15) { self.seconds(long) >= 2 }, "it moves")
        e.shot("ux-m-41-playing")
        let parts = try await asked(e, "part long.wav"), wholes = try await asked(e, "whole long.wav")
        XCTAssertGreaterThan(parts, 1, "in parts")
        XCTAssertEqual(wholes, 0)
        // the scrubber
        let seek = long.sliders.firstMatch
        seek.coordinate(withNormalizedOffset: CGVector(dx: 0.05, dy: 0.5)).press(forDuration: 0.2, thenDragTo: seek.coordinate(withNormalizedOffset: CGVector(dx: 0.6, dy: 0.5)))
        XCTAssertTrue(e.until(10) { self.seconds(long) >= 20 }, "dragged on: \(seconds(long))")
        // scrolled away it goes on
        let at = seconds(long)
        e.app.swipeUp(); e.app.swipeUp()
        _ = e.until(3) { false }
        e.app.swipeDown(); e.app.swipeDown(); e.app.swipeDown()
        XCTAssertTrue(e.until(10) { long.exists && self.seconds(long) > at + 3 }, "on while away: \(seconds(long)) after \(at)")
        XCTAssertTrue(long.buttons["Pause"].firstMatch.exists)
        // another begins: this one pauses
        whole.buttons["Play"].firstMatch.tap()
        XCTAssertTrue(e.until(15) { self.seconds(whole) >= 1 }, "a server without parts: the whole file, then it plays")
        XCTAssertTrue(long.buttons["Play"].firstMatch.exists, "one at a time")
        missing.buttons["Play"].firstMatch.tap()
        XCTAssertTrue(missing.staticTexts["The file is gone"].waitForExistence(timeout: 15))
        e.shot("ux-m-42-missing")
        // the tile's screen goes: it stops
        long.buttons["Play"].firstMatch.tap()
        XCTAssertTrue(long.buttons["Pause"].firstMatch.waitForExistence(timeout: 5))
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-m#play")!)
        XCTAssertTrue(long.waitForExistence(timeout: 20))
        XCTAssertTrue(long.buttons["Play"].firstMatch.waitForExistence(timeout: 5), "it stopped with its screen")
    }

    @MainActor private func seconds(_ p: XCUIElement) -> Int {
        let t = p.staticTexts["player-at"]
        guard t.exists else { return -1 }
        return t.label.split(separator: ":").compactMap { Int($0) }.reduce(0) { $0 * 60 + $1 }
    }

    /// Film: its poster in its box, then the system's player, its picture seen;
    /// at its end the poster with a way to play it again; full screen and
    /// back, the tile still there and still listening.
    @MainActor
    func test06Film() async throws {
        let e = try await open("film")
        let play = e.app.buttons["film-play"].firstMatch
        let box = e.app.descendants(matching: .any).matching(identifier: "film-box").firstMatch
        XCTAssertTrue(play.waitForExistence(timeout: 20))
        XCTAssertTrue(box.exists)
        XCTAssertTrue(e.until(10) { self.lit(box) > 0.5 }, "its poster")
        e.shot("ux-m-50-poster")
        play.tap()
        XCTAssertTrue(e.until(15) { !play.exists }, "it plays in place")
        XCTAssertGreaterThan(moved(e, box), 0.05, "the film is seen, not its poster")
        XCTAssertGreaterThan(lit(box), 0.5, "nor a black box")
        e.shot("ux-m-53-midway")
        dump(e, "53")
        XCTAssertTrue(heard(e, "film ended", 30), "to its end")
        XCTAssertTrue(play.waitForExistence(timeout: 5) && play.label == "Play again Test card", "and again: \(play.label)")
        e.shot("ux-m-51-film")
        XCTAssertGreaterThan(lit(box), 0.5, "never black")
        play.tap()
        XCTAssertTrue(e.until(15) { !play.exists }, "again")
        // its controls show as it begins, go by themselves, and come at a touch
        let full = e.app.buttons["Full screen"].firstMatch, toggle = e.app.buttons["film-toggle"].firstMatch
        if !full.exists { box.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.15)).tap() }
        XCTAssertTrue(full.waitForExistence(timeout: 3), "its way to full screen")
        toggle.tap()
        XCTAssertTrue(e.until(3) { toggle.exists && toggle.label == "Play" }, "it stands still")
        e.shot("ux-m-55-paused")
        XCTAssertGreaterThan(lit(box), 0.5, "on its picture")
        full.tap()
        let title = e.app.staticTexts["Test card"].firstMatch
        XCTAssertTrue(e.until(10) { !e.hittableInWindow(title) }, "over the tile")
        _ = e.until(1) { false }
        e.shot("ux-m-52-full")
        dump(e, "52")
        let out = e.app.buttons.matching(NSPredicate(format: "label IN[c] {'Close', 'Done'} OR identifier CONTAINS[c] 'close'")).firstMatch
        if !out.waitForExistence(timeout: 3) || !out.isHittable { e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7)).tap() }
        XCTAssertTrue(out.waitForExistence(timeout: 5))
        out.tap()
        XCTAssertTrue(e.until(10) { e.hittableInWindow(title) && e.hittableInWindow(toggle) }, "the tile as it was")
        XCTAssertGreaterThan(lit(box), 0.5, "the film's picture is back in its box")
        e.shot("ux-m-54-back")
        if toggle.label == "Play" { toggle.tap() }
        XCTAssertTrue(e.until(20) { self.count(e, "film ended") == 2 }, "the tile lives: it heard the second end")
        XCTAssertTrue(play.waitForExistence(timeout: 5))
        XCTAssertGreaterThan(lit(box), 0.5)
    }

    /// How much of what an element shows is not black, 0 to 1.
    @MainActor private func lit(_ x: XCUIElement) -> Double {
        let p = pixels(x)
        let n = stride(from: 0, to: p.count, by: 4).reduce(0) { $0 + (max(p[$1], p[$1 + 1], p[$1 + 2]) > 24 ? 1 : 0) }
        return Double(n) / Double(max(1, p.count / 4))
    }

    /// How much of it is another picture a second on (the test card moves in a fifth of its box each second; a poster nowhere).
    @MainActor private func moved(_ e: E2E, _ x: XCUIElement) -> Double {
        let was = pixels(x)
        _ = e.until(1) { false }
        let now = pixels(x)
        guard was.count == now.count else { return 0 }
        let n = stride(from: 0, to: now.count, by: 4).reduce(0) { n, i in n + ((0..<3).contains { abs(Int(was[i + $0]) - Int(now[i + $0])) > 40 } ? 1 : 0) }
        return Double(n) / Double(max(1, now.count / 4))
    }

    /// What an element shows, 160 by 90, four bytes a pixel.
    @MainActor private func pixels(_ x: XCUIElement) -> [UInt8] {
        let w = 160, h = 90
        var bytes = [UInt8](repeating: 0, count: w * h * 4)
        guard let image = x.screenshot().image.cgImage, let space = CGColorSpace(name: CGColorSpace.sRGB) else { return [] }
        bytes.withUnsafeMutableBytes { buf in
            CGContext(data: buf.baseAddress, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4, space: space,
                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)?.draw(image, in: CGRect(x: 0, y: 0, width: w, height: h))
        }
        return bytes
    }

    /// Places: the tile hears a tap; without a listener a place offers Maps.
    @MainActor
    func test07Places() async throws {
        let e = try await open("map")
        let castles = e.app.descendants(matching: .any).matching(identifier: "place:castle")
        XCTAssertTrue(castles.firstMatch.waitForExistence(timeout: 30))
        _ = e.until(4) { false }
        e.shot("ux-m-60-maps")
        castles.element(boundBy: 0).tap()
        XCTAssertTrue(e.app.buttons["Open in Maps"].firstMatch.waitForExistence(timeout: 10))
        e.shot("ux-m-61-open-in-maps")
        e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.95)).tap()
        let gates = e.app.descendants(matching: .any).matching(identifier: "place:gate")
        XCTAssertTrue(e.until(5) { !e.app.buttons["Open in Maps"].firstMatch.exists })
        gates.element(boundBy: 1).tap()
        XCTAssertTrue(heard(e, "place gate"))
    }
}
