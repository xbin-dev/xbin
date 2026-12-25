import Foundation
import XbinCore

/// What a file is, as `files` and a player say it (D419): its icon and its
/// word. The reference renderer decides the same (web/xb/media-format.js);
/// native/spec/media-vectors.json holds both.
public enum XbinFileKind: String, CaseIterable, Sendable {
    case image, video, audio, pdf, document, sheet, slides, text, code, web, archive, calendar, contact, mail, other

    /// The media type decides, a whole one before its family; else the
    /// name's extension.
    public init(name: String, mime: String?) {
        let m = (mime ?? "").split(separator: ";", omittingEmptySubsequences: false).first.map {
            $0.trimmingCharacters(in: .whitespaces).lowercased()
        } ?? ""
        if let k = Self.byMime[m] { self = k; return }
        if m.contains("/"), let k = Self.byFamily[String(m.prefix { $0 != "/" })] { self = k; return }
        self = Self.byExtension[Self.ext(name)] ?? .other
    }

    /// The extension of a file's name, lower-cased; empty without one
    /// (`.env` has none).
    public static func ext(_ name: String) -> String {
        let base = name.lastIndex { $0 == "/" || $0 == "\\" }.map { name[name.index(after: $0)...] } ?? name[...]
        guard let dot = base.lastIndex(of: "."), dot != base.startIndex else { return "" }
        return base[base.index(after: dot)...].lowercased()
    }

    /// Its icon's name (``XbinIcons``).
    public var icon: String {
        switch self {
        case .image: return "photo"
        case .video: return "video"
        case .audio: return "music"
        case .pdf, .document, .text: return "doc"
        case .sheet: return "grid"
        case .slides: return "chart"
        case .code: return "code"
        case .web: return "globe"
        case .archive: return "archive"
        case .calendar: return "calendar"
        case .contact: return "contact"
        case .mail: return "mail"
        case .other: return "file"
        }
    }

    public var symbol: String { XbinIcons.symbols[icon] ?? "doc" }

    public var word: String {
        switch self {
        case .image: return "Picture"
        case .video: return "Film"
        case .audio: return "Sound"
        case .pdf: return "PDF"
        case .document: return "Document"
        case .sheet: return "Spreadsheet"
        case .slides: return "Slides"
        case .text: return "Text"
        case .code: return "Code"
        case .web: return "Web page"
        case .archive: return "Archive"
        case .calendar: return "Calendar"
        case .contact: return "Contact"
        case .mail: return "Mail"
        case .other: return "File"
        }
    }

    private static let byFamily: [String: XbinFileKind] = ["image": .image, "video": .video, "audio": .audio, "text": .text]

    private static let byMime: [String: XbinFileKind] = [
        "application/pdf": .pdf, "image/svg+xml": .image,
        "application/msword": .document, "application/rtf": .document, "text/rtf": .document,
        "application/vnd.openxmlformats-officedocument.wordprocessingml.document": .document,
        "application/vnd.oasis.opendocument.text": .document, "application/vnd.apple.pages": .document,
        "application/vnd.ms-excel": .sheet, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": .sheet,
        "application/vnd.oasis.opendocument.spreadsheet": .sheet, "application/vnd.apple.numbers": .sheet,
        "text/csv": .sheet, "text/tab-separated-values": .sheet,
        "application/vnd.ms-powerpoint": .slides, "application/vnd.openxmlformats-officedocument.presentationml.presentation": .slides,
        "application/vnd.oasis.opendocument.presentation": .slides, "application/vnd.apple.keynote": .slides,
        "text/html": .web, "application/xhtml+xml": .web, "application/x-webarchive": .web, "multipart/related": .web,
        "application/zip": .archive, "application/gzip": .archive, "application/x-gzip": .archive, "application/x-tar": .archive,
        "application/x-7z-compressed": .archive, "application/zstd": .archive, "application/vnd.rar": .archive, "application/x-bzip2": .archive,
        "text/calendar": .calendar, "text/vcard": .contact, "text/x-vcard": .contact, "message/rfc822": .mail,
        "application/json": .code, "application/xml": .code, "text/xml": .code, "text/css": .code,
        "text/javascript": .code, "application/javascript": .code, "application/x-sh": .code, "application/yaml": .code,
    ]

    private static let byExtension: [String: XbinFileKind] = {
        let lists: [(XbinFileKind, String)] = [
            (.image, "png jpg jpeg gif webp heic heif avif bmp tif tiff svg svgz ico"),
            (.video, "mp4 m4v mov webm mkv avi mpg mpeg 3gp"),
            (.audio, "mp3 m4a aac wav aif aiff caf flac ogg oga opus"),
            (.pdf, "pdf"),
            (.document, "doc docx rtf odt pages"),
            (.sheet, "xls xlsx ods numbers csv tsv"),
            (.slides, "ppt pptx odp key"),
            (.text, "txt md markdown log text"),
            (.code, "json xml yaml yml toml js mjs ts css go py rb rs swift java kt c h cc cpp sh sql diff patch ini conf"),
            (.web, "html htm xhtml xht shtml webarchive mht mhtml"),
            (.archive, "zip gz tgz tar 7z rar bz2 xz zst"),
            (.calendar, "ics"), (.contact, "vcf"), (.mail, "eml msg"),
        ]
        var out: [String: XbinFileKind] = [:]
        for (k, l) in lists { for e in l.split(separator: " ") { out[String(e)] = k } }
        return out
    }()
}

public enum XbinFileWords {
    /// 812 B, 212 KB, 3.1 MB, 1.4 GB; empty when it isn't known.
    public static func size(_ n: Double?) -> String {
        guard let n, n.isFinite, n >= 0 else { return "" }
        if n < 1024 { return "\(Int(n)) B" }
        let kb = (n / 1024).rounded(.toNearestOrAwayFromZero)
        if kb < 1024 { return "\(Int(kb)) KB" }
        let mb = Int((n / 1_048_576 * 10).rounded(.toNearestOrAwayFromZero))
        if mb < 10240 { return "\(mb / 10).\(mb % 10) MB" }
        let gb = Int((min(n, 1e18) / 1_073_741_824 * 10).rounded(.toNearestOrAwayFromZero))
        return "\(gb / 10).\(gb % 10) GB"
    }
}

/// One of the `files` of a node.
public struct FileItem: Sendable, Equatable, Identifiable {
    /// Its place, a key of its own even where two share an `id`.
    public var index: Int
    /// The tile's `id` (its name where it gave none): what `open` and
    /// `remove` say.
    public var name: String
    public var fileID: String
    public var mime: String
    public var src: String
    public var size: Double?
    public var width: Double?
    public var height: Double?
    public var low: String
    /// 0 to 1 while it is uploaded; nil otherwise.
    public var progress: Double?
    /// Why it failed; empty: it didn't.
    public var error: String

    public var id: String { "\(index) \(fileID)" }
    public var kind: XbinFileKind { XbinFileKind(name: name, mime: mime) }

    /// A picture this size or smaller is its own thumbnail where the tile
    /// gives no `low`; a larger one keeps its icon.
    public static let smallPicture = 2.0 * 1024 * 1024

    /// What a thumbnail is drawn from; empty: the icon stands.
    public var thumbnail: String {
        guard kind == .image || !low.isEmpty else { return "" }
        if !low.isEmpty { return low }
        return error.isEmpty && (size ?? 0) <= Self.smallPicture ? src : ""
    }

    public var isUploading: Bool { error.isEmpty && progress != nil }
    /// There is a file to open, share or save.
    public var isThere: Bool { !src.isEmpty && error.isEmpty && !isUploading }

    /// The words under its name, an element each: why it failed; how far it
    /// is; else its kind and its size.
    public var facts: [String] {
        if !error.isEmpty { return [error] }
        if let progress { return ["Uploading", XbinKit.percent(progress)] }
        return [kind.word, XbinFileWords.size(size)].filter { !$0.isEmpty }
    }

    /// What VoiceOver reads: the name, then the facts.
    public var spoken: String { ([name] + facts).joined(separator: ", ") }

    public static func list(_ p: Props) -> [FileItem] {
        p.objects("files").enumerated().map { i, o in
            let q = Props(o)
            let src = q.string("src") ?? ""
            let name = q.nonEmpty("name") ?? (src.hasPrefix("data:") || src.isEmpty ? "File" : TileResource.shareName(src))
            return FileItem(index: i, name: name, fileID: q.nonEmpty("id") ?? name, mime: q.string("mime") ?? "", src: src, size: q.number("size"),
                            width: q.number("w"), height: q.number("h"), low: q.string("low") ?? "",
                            progress: q.number("progress").map { min(1, max(0, $0)) }, error: q.string("error") ?? "")
        }
    }

    public enum Style: String, Sendable {
        case list, chips, grid
        public init(_ p: Props) { self = Style(rawValue: p.string("style") ?? "") ?? .list }
    }
}
