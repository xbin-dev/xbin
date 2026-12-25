import Foundation
import Testing
@testable import XbinCore

/// What the app decides about a tile's files before it draws, loads or sends
/// one (TileFiles.swift, D419).
@Suite struct TileFilesTests {
    // MARK: attaching

    @Test func sourcesOfAnAttachButton() {
        let any = AcceptFilter(nil), pictures = AcceptFilter("image/*"), pdf = AcceptFilter(".pdf")
        #expect(AttachSource.list(nil) == [.photos, .camera, .files])
        #expect(AttachSource.list(["scan", "files", "scan", "moon"]) == [.scan, .files])
        #expect(AttachSource.list([]) == AttachSource.usual && AttachSource.list(["moon"]) == AttachSource.usual)
        func offered(_ from: [AttachSource], _ f: AcceptFilter, camera: Bool = true, scanner: Bool = true) -> [AttachSource] {
            AttachSource.available(from, filter: f, camera: camera, scanner: scanner)
        }
        #expect(offered(AttachSource.usual, any) == [.photos, .camera, .files])
        #expect(offered(AttachSource.usual, pictures) == [.photos, .camera], "as a composer has always offered them")
        #expect(offered(AttachSource.usual, pictures, camera: false) == [.photos])
        #expect(offered([.scan, .photos], any) == [.scan, .photos])
        #expect(offered([.scan, .files], pdf) == [.scan, .files] && offered([.scan, .photos], pictures) == [.photos])
        #expect(offered([.scan], any, scanner: false) == [.files], "a device without a scanner still attaches")
        #expect(offered([.photos], pdf) == [.files])
    }

    /// UTType's rules for what is asked here.
    private func conforms(_ a: String, _ b: String) -> Bool {
        let up: [String: [String]] = [
            "public.utf8-plain-text": ["public.plain-text"], "public.plain-text": ["public.text"], "public.rtf": ["public.text"], "public.html": ["public.text"],
            "public.text": ["public.data", "public.content"], "public.png": ["public.image"], "public.heic": ["public.image"], "public.jpeg": ["public.image"],
            "public.image": ["public.data", "public.content"], "com.adobe.pdf": ["public.data", "public.content"], "public.file-url": ["public.url"], "public.url": ["public.data"],
            "public.mpeg-4": ["public.data"], "public.comma-separated-values-text": ["public.text"],
        ]
        return a == b || (up[a] ?? []).contains { conforms($0, b) }
    }

    @Test func aPasteOfTextStaysText() {
        func kind(_ t: [String]) -> String? { PastedItem.fileType(t, conforms: conforms) }
        #expect(kind(["public.utf8-plain-text"]) == nil)
        #expect(kind(["public.rtf", "public.utf8-plain-text", "public.png"]) == nil, "a copied sentence with a picture of itself")
        #expect(kind(["public.url"]) == nil && kind(["public.url", "public.utf8-plain-text"]) == nil && kind([]) == nil)
        #expect(kind(["public.png"]) == "public.png")
        #expect(kind(["public.url", "public.jpeg"]) == "public.jpeg", "a picture copied from a page, with its address")
        #expect(kind(["public.heic", "public.jpeg"]) == "public.heic")
        #expect(kind(["com.adobe.pdf", "public.file-url"]) == "com.adobe.pdf" && kind(["public.mpeg-4"]) == "public.mpeg-4")
        #expect(kind(["public.plain-text", "public.file-url"]) == "public.plain-text", "a text file is a file")
        #expect(kind(["dyn.age80", "public.utf8-plain-text"]) == nil)
    }

    @Test func aPasteOfSeveralThingsIsTakenApart() {
        func split(_ items: [[String]]) -> String {
            let s = PastedItem.split(items, conforms: conforms)
            return "files \(s.files) words \(s.words.map { "\($0.at):\($0.type)" })"
        }
        #expect(split([["public.png"]]) == "files [0] words []")
        #expect(split([["public.rtf", "public.utf8-plain-text"], ["public.jpeg", "public.png"], ["public.url"]])
            == #"files [1] words ["0:public.utf8-plain-text", "2:public.url"]"#, "a picture beside words and a link")
        #expect(split([["public.plain-text", "public.file-url"]]) == "files [0] words []", "a text file from Files is a file")
        #expect(split([["public.file-url"]]) == "files [] words []", "a folder: neither")
        #expect(split([["public.utf8-plain-text"]]) == #"files [] words ["0:public.utf8-plain-text"]"#)
        #expect(split([]) == "files [] words []" && split([["dyn.age80"]]) == "files [] words []")
    }

    // MARK: the viewer

    private func plan(_ name: String, _ mime: String? = nil, _ head: String = "%PDF-1.7") -> FilePreviewPlan {
        FilePreviewPlan.of(name: name, mime: mime, head: Data(head.utf8))
    }

    @Test func markupIsShownAsItsText() {
        for (name, mime) in [("page.html", nil), ("PAGE.HTM", nil), ("logo.svg", nil), ("feed.xml", nil), ("saved.mhtml", nil), ("letter.eml", nil), ("a.xhtml", "application/xhtml+xml")] as [(String, String?)] {
            #expect(plan(name, mime) == .text(name + ".txt"), "\(name)")
        }
        // …whatever its name says it is
        #expect(plan("invoice.pdf", "text/html; charset=utf-8") == .text("invoice.pdf.txt"))
        #expect(plan("report", "text/html") == .text("report.html.txt"))
        #expect(plan("icon", "image/svg+xml") == .text("icon.svg.txt"))
        #expect(plan("table.xls", "application/vnd.ms-excel", "  \n<html xmlns:x=\"…\"><img src=https://x>") == .text("table.xls.txt"))
        #expect(plan("photo.png", "image/png", "<svg onload=…") == .text("photo.png.txt"))
        #expect(plan("letter.doc", nil, "\u{feff}<!DOCTYPE HTML>") == .text("letter.doc.txt"))
        #expect(plan("letter.doc", nil, "MIME-Version: 1.0\r\nContent-Type: multipart/related") == .text("letter.doc.txt"))
        let utf16 = Data([0xFF, 0xFE]) + Data("<html>".utf16.flatMap { [UInt8($0 & 0xFF), UInt8($0 >> 8)] })
        #expect(FilePreviewPlan.of(name: "a.doc", mime: nil, head: utf16) == .text("a.doc.txt"))
        // markup in a container: nothing to read
        #expect(plan("site.webarchive") == .shareOnly("site.webarchive") && plan("a.svgz") == .shareOnly("a.svgz"))
    }

    @Test func whoDrawsAFile() throws {
        #expect(["a.PDF", "page.html.txt", "b.docx", "c.pptx", "d.csv"].allSatisfy { FileLook.of($0) == .page })
        #expect(FileLook.of("a.JPG") == .picture && FileLook.of("b.heic") == .picture && FileLook.of("c.mov") == .media && FileLook.of("d.wav") == .media)
        #expect(["a.xlsx", "b.vcf", "c.usdz", "d", "e.svg", "f.html"].allSatisfy { FileLook.of($0) == .system })
        // nothing FilePreviewPlan hands over as text is drawn as a page of the web
        #expect(FileLook.papers.union(FileLook.pictures).isDisjoint(with: FilePreviewPlan.markup.union(FilePreviewPlan.packed)))
        let page = FileLook.pictureHTML(#"a "b" & <c>.png"#)
        #expect(page.contains(#"src="a%20%22b%22%20%26%20%3Cc%3E%2Epng" alt="a &quot;b&quot; &amp; &lt;c>.png""#), "\(page)")
        #expect(FileLook.admits("file:///x/a.pdf", first: true, link: false) && !FileLook.admits("file:///x/a.pdf", first: false, link: false))
        #expect(FileLook.admits("x-apple-ql-id2://1/slide", first: false, link: false) && !FileLook.admits("https://a.b", first: true, link: false))
        #expect(!FileLook.admits("file:///x/a.pdf", first: true, link: true))
        let rules = try #require(try JSONDecoder().decode(JSONValue.self, from: Data(FileLook.noWeb.utf8)).arrayValue)
        #expect(rules.count == 3 && !FileLook.noWeb.contains("|"), "WebKit takes no alternatives in a pattern")
    }

    @Test func theRestIsShownAsItIs() {
        #expect(plan("offer.pdf", "application/pdf") == .show("offer.pdf"))
        #expect(plan("offer", "application/pdf; x=1") == .show("offer.pdf"))
        #expect(plan("../../etc/passwd.pdf") == .show("passwd.pdf"), "a name, never a path")
        #expect(plan("letter.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "PK\u{3}\u{4}") == .show("letter.docx"))
        #expect(plan("notes.txt", "text/plain", "a < b") == .text("notes.txt") && plan("t.csv", nil, "a,b") == .text("t.csv"), "its own name; the copy says how it is written")
        #expect(plan("main.go", "text/plain", "package main") == .text("main.go.txt") && plan("README.md", nil, "# Hi") == .text("README.md.txt"))
        #expect(plan("Makefile", nil, "all:\n\techo") == .text("Makefile.txt"))
        #expect(FilePreviewPlan.of(name: "core", mime: nil, head: Data([0x7F, 0x45, 0, 1])) == .show("core"))
        #expect(plan("offer.pdf").fileName == "offer.pdf")
    }

    @Test func textCarriesItsEncoding() {
        let mark: [UInt8] = [0xEF, 0xBB, 0xBF]
        #expect(FilePreviewPlan.text(Data("zażółć".utf8)) == Data(mark) + Data("zażółć".utf8))
        #expect(FilePreviewPlan.text(Data([0x63, 0xE9])) == Data(mark) + Data("cé".utf8), "Latin 1")
        let marked = Data(mark) + Data("x".utf8)
        #expect(FilePreviewPlan.text(marked) == marked && FilePreviewPlan.text(Data([0xFF, 0xFE, 0x41, 0])) == Data([0xFF, 0xFE, 0x41, 0]))
    }

    // MARK: loading

    @Test func partsOfAFile() {
        #expect(ByteRangeAnswer.header(from: 0, to: 2) == "bytes=0-1" && ByteRangeAnswer.header(from: 500) == "bytes=500-")
        #expect(ByteRangeAnswer(status: 206, contentRange: "bytes 0-1/7340032") == ByteRangeAnswer(status: 206, contentRange: " Bytes 0-1 / 7340032"))
        let a = ByteRangeAnswer(status: 206, contentRange: "bytes 100-199/200")
        #expect(a?.start == 100 && a?.total == 200)
        #expect(ByteRangeAnswer(status: 206, contentRange: "bytes 0-1/*")?.total == nil && ByteRangeAnswer(status: 206, contentRange: "bytes 0-1/*") != nil)
        #expect(ByteRangeAnswer(status: 200, contentRange: "bytes 0-1/2") == nil, "a whole file from its start")
        for bad in [nil, "", "items 0-1/2", "bytes */200", "bytes 0-1"] as [String?] { #expect(ByteRangeAnswer(status: 206, contentRange: bad) == nil) }
        #expect(TileDownload.words(status: 404) == "The file is gone" && TileDownload.words(status: 413) == "Over 200 MB" && TileDownload.words(status: 500) == "HTTP 500")
    }
}
