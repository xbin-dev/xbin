import Foundation
public struct UTType: Hashable, Sendable {
    public init?(mimeType: String) {}
    public init?(filenameExtension: String) {}
    public static let item = UTType(), image = UTType(), movie = UTType(), audio = UTType(), text = UTType(), data = UTType()
    public static let jpeg = UTType(), png = UTType(), gif = UTType(), heic = UTType(), pdf = UTType()
    public static let fileURL = UTType(), html = UTType(), svg = UTType(), xml = UTType(), webArchive = UTType()
    public init?(_ identifier: String) {}
    public static let audiovisualContent = UTType(), mpeg4Movie = UTType(), mpeg4Audio = UTType()
    public static let spreadsheet = UTType(), presentation = UTType(), compositeContent = UTType(), threeDContent = UTType(), contact = UTType(), calendarEvent = UTType()
    init() {}
    public var identifier: String { "" }
    public var preferredMIMEType: String? { nil }
    public var preferredFilenameExtension: String? { nil }
    public func conforms(to other: UTType) -> Bool { false }
}
