@_exported import Foundation
import Dispatch
import UIKit

// What the renderer's player uses of AVFoundation (D419, PlayerEngine.swift),
// with the iOS 27.2 SDK's isolation (AVPlayer and AVPlayerItem are main-actor
// classes whose members are mostly nonisolated). The app's stubs add theirs
// (app-stubcheck/Stubs/AVFoundation).

public struct CMTime: Sendable {
    public init(seconds: Double, preferredTimescale: Int32) {}
    public static let zero = CMTime(seconds: 0, preferredTimescale: 1), positiveInfinity = CMTime(seconds: 0, preferredTimescale: 1)
    public var isNumeric: Bool { true }
    public var seconds: Double { 0 }
}
public final class AVPartialAsyncProperty<Root>: Sendable {}
public final class AVAsyncProperty<Root, Value>: Sendable {}
open class AVAsset: NSObject, @unchecked Sendable {
    public func load<A, B>(_ a: AVAsyncProperty<AVAsset, A>, _ b: AVAsyncProperty<AVAsset, B>) async throws -> (A, B) { throw CocoaError(.fileNoSuchFile) }
}
extension AVAsyncProperty where Root == AVAsset, Value == CMTime { public static var duration: AVAsyncProperty<AVAsset, CMTime> { .init() } }
extension AVAsyncProperty where Root == AVAsset, Value == Bool { public static var isPlayable: AVAsyncProperty<AVAsset, Bool> { .init() } }
open class AVURLAsset: AVAsset, @unchecked Sendable {
    public init(url: URL, options: [String: Any]? = nil) {}
    open var resourceLoader: AVAssetResourceLoader { AVAssetResourceLoader() }
}
open class AVAssetImageGenerator: NSObject { // (not Sendable)
    public init(asset: AVAsset) {}
    open var appliesPreferredTrackTransform = false
    open var maximumSize = CGSize.zero
    open var requestedTimeToleranceBefore = CMTime.zero
    open func image(at time: CMTime) async throws -> (image: CGImage, actualTime: CMTime) { throw CocoaError(.fileNoSuchFile) }
}
open class AVAssetResourceLoader: NSObject {
    open func setDelegate(_ delegate: (any AVAssetResourceLoaderDelegate)?, queue: DispatchQueue?) {}
}
public protocol AVAssetResourceLoaderDelegate: NSObjectProtocol {
    func resourceLoader(_ resourceLoader: AVAssetResourceLoader, shouldWaitForLoadingOfRequestedResource loadingRequest: AVAssetResourceLoadingRequest) -> Bool
    func resourceLoader(_ resourceLoader: AVAssetResourceLoader, didCancel loadingRequest: AVAssetResourceLoadingRequest)
}
open class AVAssetResourceLoadingRequest: NSObject {
    open var isCancelled: Bool { false }
    open var isFinished: Bool { false }
    open var contentInformationRequest: AVAssetResourceLoadingContentInformationRequest? { nil }
    open var dataRequest: AVAssetResourceLoadingDataRequest? { nil }
    open func finishLoading() {}
    open func finishLoading(with error: (any Error)?) {}
}
open class AVAssetResourceLoadingContentInformationRequest: NSObject {
    open var contentType: String?
    open var contentLength: Int64 = 0
    open var isByteRangeAccessSupported = false
}
open class AVAssetResourceLoadingDataRequest: NSObject {
    open var requestedOffset: Int64 { 0 }
    open var requestedLength: Int { 0 }
    open var requestsAllDataToEndOfResource: Bool { false }
    open var currentOffset: Int64 { 0 }
    open func respond(with data: Data) {}
}
public struct AVAudioTimePitchAlgorithm: Sendable { public static let timeDomain = AVAudioTimePitchAlgorithm() }
@MainActor open class AVPlayerItem: NSObject {
    @objc public enum Status: Int, Sendable { case unknown, readyToPlay, failed }
    public init(asset: AVAsset) {}
    nonisolated open var status: Status { .unknown }
    nonisolated open var duration: CMTime { .zero }
    nonisolated open var audioTimePitchAlgorithm: AVAudioTimePitchAlgorithm { get { .timeDomain } set {} }
    nonisolated public static let didPlayToEndTimeNotification = Notification.Name("end")
    nonisolated public static let failedToPlayToEndTimeNotification = Notification.Name("failed")
}
@MainActor open class AVPlayer: NSObject {
    public enum TimeControlStatus: Int, Sendable { case paused, waitingToPlayAtSpecifiedRate, playing }
    nonisolated public init(playerItem item: AVPlayerItem?) {}
    nonisolated public init(url: URL) {}
    nonisolated open var timeControlStatus: TimeControlStatus { .paused }
    nonisolated open var currentItem: AVPlayerItem? { nil }
    nonisolated open var rate: Float { get { 0 } set {} }
    nonisolated open func playImmediately(atRate rate: Float) {}
    nonisolated open func pause() {}
    nonisolated open func play() {}
    nonisolated open func seek(to time: CMTime, toleranceBefore: CMTime, toleranceAfter: CMTime) {}
    nonisolated open func replaceCurrentItem(with item: AVPlayerItem?) {}
    nonisolated open func addPeriodicTimeObserver(forInterval interval: CMTime, queue: DispatchQueue?, using block: @escaping @Sendable (CMTime) -> Void) -> Any { 0 }
    nonisolated open func removeTimeObserver(_ observer: Any) {}
}
open class AVPlayerLayer: CALayer {
    open var player: AVPlayer?
    open var isReadyForDisplay: Bool { false }
}
open class AVAudioSession: NSObject {
    public struct Category: Sendable { public static let record = Category(), playback = Category() }
    public struct Mode: Sendable { public static let measurement = Mode(), `default` = Mode(), moviePlayback = Mode() }
    public struct CategoryOptions: OptionSet, Sendable {
        public let rawValue: UInt
        public init(rawValue: UInt) { self.rawValue = rawValue }
        public static let duckOthers = CategoryOptions(rawValue: 2)
    }
    public struct SetActiveOptions: OptionSet, Sendable {
        public let rawValue: UInt
        public init(rawValue: UInt) { self.rawValue = rawValue }
        public static let notifyOthersOnDeactivation = SetActiveOptions(rawValue: 1)
    }
    open class func sharedInstance() -> AVAudioSession { AVAudioSession() }
    open var category: Category { .playback }
    open var mode: Mode { .default }
    open var categoryOptions: CategoryOptions { [] }
    open func setCategory(_ category: Category, mode: Mode, options: CategoryOptions = []) throws {}
    open func setActive(_ active: Bool, options: SetActiveOptions = []) throws {}
}
