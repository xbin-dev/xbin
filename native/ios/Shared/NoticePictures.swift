import Foundation
#if canImport(ImageIO)
import ImageIO
#endif
import Intents
import UIKit
import UniformTypeIdentifiers
import UserNotifications
import XbinCore

/// A notification's picture (D438; native/spec/push.md §2.4; the rules:
/// XbinCore's NoticePicture): fetched by the extension from the workspace's
/// own address through the link its payload carries (NoticeFetch), else the tile's icon
/// from the payload; decoded here and encoded again, so iOS is handed no
/// bytes that came from elsewhere; drawn at the alert's end, or — where the
/// notification is from a person — as their message, with their avatar.
/// Compiled into the extension, and into the app for its Debug draw
/// (`-XbinDrawPushInApp`) and its own list.
///
/// Every step may fail and none costs the notification: it goes with the text,
/// the buttons and the row it was drawn with (`base`), and the outcome says
/// what came of the picture.
enum NoticePictures {
    /// Seconds iOS may take over a donation.
    static let donation: Double = 3

    /// The picture for `p`: its own, or its tile's icon.
    static func find(_ p: PushPayload, address: String?) async -> (png: Data?, outcome: NoticePictureOutcome) {
        var why: NoticePicture.Why?
        if !p.picture.isEmpty {
            switch NoticePicture.url(token: p.picture, address: address) {
            case .failure(let e): why = e.why
            case .success(let url):
                switch await NoticeFetch.get(url) {
                case .failure(let e): why = e.why
                case .success(let d):
                    if let cg = decode(d), let png = encode(cg) { return (png, NoticePictureOutcome(.own)) }
                    why = .bad
                }
            }
        }
        if let i = p.icon, let cg = decode(i), let png = encode(cg) { return (png, NoticePictureOutcome(.icon, why: why)) }
        return (nil, NoticePictureOutcome(.none, why: why))
    }

    /// The pixels of a PNG or a JPEG no larger than its bounds (its header is
    /// asked first: nothing larger is decoded).
    static func decode(_ d: Data) -> CGImage? {
        #if canImport(ImageIO)
        guard NoticePicture.refusal(d) == nil,
              let src = CGImageSourceCreateWithData(d as CFData, [kCGImageSourceShouldCache: false] as CFDictionary),
              let props = CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any],
              let w = props[kCGImagePropertyPixelWidth] as? Int, let h = props[kCGImagePropertyPixelHeight] as? Int,
              (1...NoticePicture.maxSide).contains(w), (1...NoticePicture.maxSide).contains(h) else { return nil }
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: max(w, h),
        ]
        return CGImageSourceCreateThumbnailAtIndex(src, 0, options as CFDictionary)
        #else
        return nil // (the stub checks: Linux has no ImageIO)
        #endif
    }

    private static func encode(_ cg: CGImage) -> Data? {
        #if canImport(ImageIO)
        let out = NSMutableData()
        guard let dst = CGImageDestinationCreateWithData(out as CFMutableData, UTType.png.identifier as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(dst, cg, nil)
        return CGImageDestinationFinalize(dst) ? out as Data : nil
        #else
        return nil
        #endif
    }

    /// `base` with the picture: as a person's message where `p` names one,
    /// else at the alert's end. `person`: whether iOS took it so (nil: nobody
    /// is named).
    static func dress(_ base: UNNotificationContent, _ p: PushPayload, app: String, png: Data?) async -> (content: UNNotificationContent, person: Bool?) {
        var person: Bool?
        if !p.person.isEmpty {
            if let c = await message(base, p, app: app, png: png) { return (c, true) }
            person = false
        }
        guard let png, let a = attachment(png), let c = base.mutableCopy() as? UNMutableNotificationContent else { return (base, person) }
        c.attachments = [a]
        return (c, person)
    }

    /// Apple's communication notification: the intent of the message as it was
    /// received, donated, and the content updated from it (its title becomes
    /// the person's name, so the title's words go under it). nil: iOS refused
    /// any of it, or gave back a content that isn't this notification whole.
    private static func message(_ base: UNNotificationContent, _ p: PushPayload, app: String, png: Data?) async -> UNNotificationContent? {
        let words = NoticePerson.words(person: p.person, title: base.title, subtitle: base.subtitle)
        guard let c = base.mutableCopy() as? UNMutableNotificationContent else { return nil }
        c.title = words.title
        c.subtitle = words.subtitle
        let id = NoticePerson.handle(app: app, tile: p.tile, person: p.person)
        let sender = INPerson(personHandle: INPersonHandle(value: id, type: .unknown), nameComponents: nil, displayName: p.person,
                              image: png.map { INImage(imageData: $0) }, contactIdentifier: nil, customIdentifier: id)
        // (its words stay in the notification: the donation says who and where, never what)
        let intent = INSendMessageIntent(recipients: nil, outgoingMessageType: .outgoingMessageText, content: nil, speakableGroupName: nil,
                                         conversationIdentifier: base.threadIdentifier, serviceName: nil, sender: sender, attachments: nil)
        let i = INInteraction(intent: intent, response: nil)
        i.direction = .incoming
        i.groupIdentifier = app
        guard await donated(i), let out = try? c.updating(from: intent) else { return nil }
        guard out.body == c.body, out.categoryIdentifier == c.categoryIdentifier, out.threadIdentifier == c.threadIdentifier,
              out.userInfo["nid"] as? String == c.userInfo["nid"] as? String, out.userInfo["app"] as? String == app else { return nil }
        return out
    }

    /// iOS took the donation, within its time.
    private static func donated(_ i: INInteraction) async -> Bool {
        await withCheckedContinuation { c in
            let once = Once(c)
            i.donate { once.answer($0 == nil) }
            DispatchQueue.global().asyncAfter(deadline: .now() + donation) { once.answer(false) }
        }
    }

    private final class Once: @unchecked Sendable {
        private let lock = NSLock()
        private var waiter: CheckedContinuation<Bool, Never>?
        init(_ c: CheckedContinuation<Bool, Never>) { waiter = c }

        func answer(_ v: Bool) {
            let w = lock.withLock { defer { waiter = nil }; return waiter }
            w?.resume(returning: v)
        }
    }

    /// The picture as iOS takes one: a file it moves into its own keeping.
    private static func attachment(_ png: Data) -> UNNotificationAttachment? {
        let file = FileManager.default.temporaryDirectory.appendingPathComponent("notice-\(UUID().uuidString).png")
        guard (try? png.write(to: file)) != nil else { return nil }
        guard let a = try? UNNotificationAttachment(identifier: "picture", url: file, options: [UNNotificationAttachmentOptionsTypeHintKey: UTType.png.identifier]) else {
            try? FileManager.default.removeItem(at: file)
            return nil
        }
        return a
    }

    /// What iOS was told of the people a workspace's notifications named (the
    /// workspace was removed from the app).
    static func forget(app: String) { INInteraction.delete(with: app) { _ in } }
}
