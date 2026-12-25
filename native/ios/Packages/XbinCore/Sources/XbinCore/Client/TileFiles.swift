import Foundation

// A native tile's files, sound and uploads (D419): what the app decides
// about them before it draws, loads or sends anything. The paths themselves
// go by TileResource.

// MARK: - attaching

/// Where a file to attach comes from (`button` `attach.from`).
public enum AttachSource: String, CaseIterable, Sendable, Hashable {
    case photos, camera, files
    /// Paper, through the camera, as a PDF.
    case scan

    /// What an attach button without `from` offers, and a composer's.
    public static let usual: [AttachSource] = [.photos, .camera, .files]

    /// A prop's list: the known ones, once each, in the tile's order; the
    /// usual ones when it names none.
    public static func list(_ v: JSONValue?) -> [AttachSource] {
        var out: [AttachSource] = []
        for x in v?.arrayValue ?? [] {
            if let s = x.stringValue.flatMap(AttachSource.init(rawValue:)), !out.contains(s) { out.append(s) }
        }
        return out.isEmpty ? usual : out
    }

    /// Those of `from` that can give a file `filter` accepts, on a device
    /// with or without a camera or a document scanner. Never none: Files
    /// stands in, so the button always leads somewhere.
    public static func available(_ from: [AttachSource], filter: AcceptFilter, camera: Bool, scanner: Bool) -> [AttachSource] {
        let out = from.filter {
            switch $0 {
            case .photos: return filter.allowsImages || filter.allowsVideos
            case .camera: return camera && filter.allowsImages
            case .files: return filter.allowsFiles
            case .scan: return scanner && filter.accepts(name: "scan.pdf", mime: "application/pdf")
            }
        }
        return out.isEmpty ? [.files] : out
    }

    /// Its line in the menu.
    public var title: String {
        switch self {
        case .photos: return "Photo Library"
        case .camera: return "Take Photo"
        case .files: return "Choose File"
        case .scan: return "Scan Document"
        }
    }

    public var symbol: String {
        switch self {
        case .photos: return "photo.on.rectangle"
        case .camera: return "camera"
        case .files: return "folder"
        case .scan: return "doc.viewfinder"
        }
    }
}

/// What a paste or a drop into a text control is: text, which goes into the
/// text, or a file, which is attached.
public enum PastedItem {
    /// The type to read `types` (an item provider's, best first) as a file
    /// by; nil: it is text, or nothing to attach. An item that can be read
    /// as words is words (a copied sentence comes with a picture of itself
    /// too), unless it is a file on this device.
    public static func fileType(_ types: [String], conforms: (_ type: String, _ to: String) -> Bool) -> String? {
        let real = types.filter { !$0.hasPrefix("dyn.") && !conforms($0, "public.url") }
        let words = real.contains { conforms($0, "public.text") }
        guard !words || types.contains("public.file-url") else { return nil }
        // (a picture's own bytes before what else the item offers)
        return real.first { conforms($0, "public.image") } ?? real.first { conforms($0, "public.data") || conforms($0, "public.content") }
    }

    /// The type to read an item's words by, plain text before a link's
    /// address; nil: it has none, or it is a file.
    public static func wordsType(_ types: [String], conforms: (_ type: String, _ to: String) -> Bool) -> String? {
        guard fileType(types, conforms: conforms) == nil, !types.contains("public.file-url") else { return nil }
        return types.first { conforms($0, "public.plain-text") } ?? types.first { conforms($0, "public.url") }
    }

    /// What a paste of `items` (each one's types) does with each of them:
    /// the files by their place, and the words by their place and type. No
    /// files: an ordinary paste, the text view's own.
    public static func split(_ items: [[String]], conforms: (_ type: String, _ to: String) -> Bool) -> (files: [Int], words: [(at: Int, type: String)]) {
        var files: [Int] = [], words: [(at: Int, type: String)] = []
        for (i, types) in items.enumerated() {
            if fileType(types, conforms: conforms) != nil { files.append(i) } else if let t = wordsType(types, conforms: conforms) { words.append((i, t)) }
        }
        return (files, words)
    }
}

// MARK: - the viewer

/// How a downloaded file is given to what draws it (``FileLook``): under which
/// name, and as what. Quick Look draws a page of HTML or an SVG with WebKit, and an app
/// can't tell it to run no script and to load nothing from the web; so
/// markup is shown as its text, always, whatever its name says it is.
public enum FilePreviewPlan: Sendable, Equatable {
    /// The file as it is.
    case show(String)
    /// A copy of its text that says it is UTF-8 (``text(_:)``), under this name.
    case text(String)
    /// Not for the viewer: share it.
    case shareOnly(String)

    /// The name it is written under.
    public var fileName: String {
        switch self { case .show(let n), .text(let n), .shareOnly(let n): return n }
    }

    /// - name: its real name (Content-Disposition's, else the tile's).
    /// - mime: what the server says it is.
    /// - head: its first bytes (512 are enough).
    public static func of(name: String, mime: String?, head: Data) -> FilePreviewPlan {
        var file = TileResource.fileName(name, fallback: "file")
        let m = (mime ?? "").split(separator: ";", omittingEmptySubsequences: false).first.map {
            $0.trimmingCharacters(in: .whitespaces).lowercased()
        } ?? ""
        var ext = (file as NSString).pathExtension.lowercased()
        // Quick Look goes by the extension: a name without one gets its type's
        if ext.isEmpty || ext.count > 12, let own = extensions[m] {
            ext = own
            file += "." + own
        }
        if packed.contains(ext) { return .shareOnly(file) }
        if markup.contains(ext) || markupTypes.contains(m) || m.hasSuffix("+xml") && !m.hasPrefix("application/vnd.") || looksLikeMarkup(head) { return .text(file + ".txt") }
        // words: a copy that says how they are written (a viewer guesses, and guesses Latin 1)
        if plain.contains(ext) { return .text(file) }
        // source code: the types the system doesn't know as text are text all the same
        if code.contains(ext) || ext.isEmpty && isText(head) { return .text(file + ".txt") }
        return .show(file)
    }

    /// Text with the mark that says it is UTF-8 (a viewer guesses else, and
    /// guesses wrong); bytes that aren't UTF-8 are read as Latin 1.
    public static func text(_ data: Data) -> Data {
        let mark = Data([0xEF, 0xBB, 0xBF])
        if data.starts(with: mark) || data.starts(with: [0xFF, 0xFE]) || data.starts(with: [0xFE, 0xFF]) { return data }
        if String(validating: data, as: UTF8.self) != nil { return mark + data }
        var out = mark
        for b in data { if b < 0x80 { out.append(b) } else { out.append(contentsOf: [0xC0 | b >> 6, 0x80 | b & 0x3F]) } }
        return out
    }

    static let markup: Set<String> = ["html", "htm", "shtml", "xhtml", "xht", "svg", "xml", "xsl", "xslt", "mht", "mhtml", "eml", "emlx", "rss", "atom"]
    static let markupTypes: Set<String> = ["text/html", "application/xhtml+xml", "image/svg+xml", "text/xml", "application/xml", "multipart/related", "message/rfc822"]
    /// Markup in a container: nothing to read.
    static let packed: Set<String> = ["webarchive", "svgz"]
    static let plain: Set<String> = ["txt", "text", "csv", "tsv"]
    static let code: Set<String> = Set(("json yaml yml toml js mjs ts css go py rb rs swift java kt c h cc cpp sh sql diff patch ini conf md markdown log env"
    ).split(separator: " ").map(String.init))
    static let extensions = [
        "application/pdf": "pdf", "image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/heic": "heic", "image/webp": "webp",
        "image/svg+xml": "svg", "video/mp4": "mp4", "video/quicktime": "mov", "audio/mpeg": "mp3", "audio/mp4": "m4a", "audio/wav": "wav",
        "audio/x-wav": "wav", "text/plain": "txt", "text/csv": "csv", "text/html": "html", "application/json": "json", "application/zip": "zip",
        "text/calendar": "ics", "text/vcard": "vcf", "application/rtf": "rtf",
        "application/vnd.openxmlformats-officedocument.wordprocessingml.document": "docx",
        "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": "xlsx",
        "application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
        "application/msword": "doc", "application/vnd.ms-excel": "xls", "application/vnd.ms-powerpoint": "ppt",
    ]

    /// A file whose first bytes are a page's, an SVG's or a saved mail's,
    /// under whatever name (a spreadsheet saved as a web page is `.xls`).
    static func looksLikeMarkup(_ head: Data) -> Bool {
        var bytes = head.prefix(512).filter { $0 != 0 } // (UTF-16: the zero bytes between)
        for mark: [UInt8] in [[0xEF, 0xBB, 0xBF], [0xFF, 0xFE], [0xFE, 0xFF]] where bytes.starts(with: mark) { bytes = Data(bytes.dropFirst(mark.count)) }
        let start = String(decoding: bytes, as: UTF8.self).lowercased().drop { $0.isWhitespace }
        if ["mime-version:", "from:", "received:", "content-type:"].contains(where: { start.hasPrefix($0) }) { return true }
        guard start.first == "<" else { return false }
        return ["<!doctype", "<html", "<?xml", "<svg", "<!--", "<head", "<body", "<script", "<meta", "<table", "<style"].contains { start.hasPrefix($0) }
    }

    static func isText(_ head: Data) -> Bool { !head.isEmpty && !head.prefix(512).contains { $0 == 0 } && head.prefix(512).allSatisfy { $0 >= 0x20 || (0x07...0x0D).contains($0) || $0 == 0x1B } }
}

/// Who draws a file in the viewer, by the name it is given under
/// (``FilePreviewPlan``). The viewer's pages turn with a swipe, and one over a
/// view of another process's (Quick Look's) never reaches them: so what most
/// letters bring is drawn by views of the app's own, a web view's content in
/// its own process still, and Quick Look has the rest.
public enum FileLook: Sendable, Equatable {
    /// A web view: paper, words, slides.
    case page
    /// The same, one picture in the middle.
    case picture
    /// The system's player.
    case media
    /// Quick Look, where it has more than a name for the kind: a spreadsheet
    /// (it goes sideways itself), a contact, a model.
    case system

    public static func of(_ name: String) -> FileLook {
        let ext = (name as NSString).pathExtension.lowercased()
        if papers.contains(ext) { return .page }
        if pictures.contains(ext) { return .picture }
        return played.contains(ext) ? .media : .system
    }

    static let papers: Set<String> = ["pdf", "txt", "text", "csv", "tsv", "rtf", "doc", "docx", "ppt", "pptx", "pages", "key"]
    static let pictures: Set<String> = ["png", "jpg", "jpeg", "jpe", "gif", "webp", "heic", "heif", "avif", "bmp", "tif", "tiff"]
    static let played: Set<String> = ["mp4", "m4v", "mov", "mp3", "m4a", "aac", "wav", "aif", "aiff", "caf", "flac"]

    /// The page a picture is shown on: whole and in the middle, to be pinched.
    public static func pictureHTML(_ name: String) -> String {
        let src = name.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? ""
        let alt = name.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "\"", with: "&quot;").replacingOccurrences(of: "<", with: "&lt;")
        return """
        <!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1, minimum-scale=1, maximum-scale=10">
        <style>html, body { margin: 0; height: 100% } body { display: flex; align-items: center; justify-content: center } \
        img { max-width: 100%; max-height: 100% } :root { color-scheme: light dark }</style>
        <img src="\(src)" alt="\(alt)">
        """
    }

    /// The web view's rules: nothing from the web, whatever a document names.
    /// (WebKit takes no `|` in a rule's pattern.)
    public static let noWeb = "[" + ["https?", "wss?", "ftp"].map { #"{"trigger":{"url-filter":"^\#($0)://"},"action":{"type":"block"}}"# }.joined(separator: ",") + "]"

    /// What the web view may go to: the file itself, once, and the parts the
    /// system makes of an office file. A link is never followed there.
    public static func admits(_ url: String, first: Bool, link: Bool) -> Bool {
        if link { return false }
        return first && url.hasPrefix("file:") || url.hasPrefix("x-apple-ql-id") || url == "about:blank"
    }
}

// MARK: - loading

public enum TileDownload {
    /// The largest file the app opens, shares or saves for a tile.
    public static let maxBytes = 200 << 20

    public static let tooBig = "Over \(maxBytes >> 20) MB"

    /// Why a file isn't there, in a few words.
    public static func words(status: Int) -> String {
        switch status {
        case 401, 403: return "No access"
        case 404, 410: return "The file is gone"
        case 413: return tooBig
        default: return "HTTP \(status)"
        }
    }
}

/// A server's answer to a request for part of a file.
public struct ByteRangeAnswer: Sendable, Equatable {
    /// The first byte it sends.
    public var start: Int64
    /// How long the whole file is; nil: it doesn't say.
    public var total: Int64?

    /// The request header for the bytes from `offset` (to `end`, that one
    /// not included; nil: to the last).
    public static func header(from offset: Int64, to end: Int64? = nil) -> String {
        "bytes=\(offset)-" + (end.map { String($0 - 1) } ?? "")
    }

    /// What a 206 says; nil for any other answer (a 200 sends the whole
    /// file, from its start), and for a 206 that doesn't say what it sends.
    public init?(status: Int, contentRange: String?) {
        guard status == 206, let v = contentRange?.trimmingCharacters(in: .whitespaces).lowercased(), v.hasPrefix("bytes ") else { return nil }
        let parts = v.dropFirst(6).split(separator: "/", omittingEmptySubsequences: false)
        guard parts.count == 2, let first = parts[0].split(separator: "-").first, let s = Int64(first.trimmingCharacters(in: .whitespaces)), s >= 0 else { return nil }
        start = s
        total = Int64(parts[1].trimmingCharacters(in: .whitespaces)).flatMap { $0 > 0 ? $0 : nil }
    }
}
