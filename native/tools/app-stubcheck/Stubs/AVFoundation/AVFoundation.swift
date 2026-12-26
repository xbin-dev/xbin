@_exported import Foundation

// What the composer's dictation uses of AVFAudio (D241; App/Tiles/Dictation);
// the session itself is the renderer's (swiftui-stubcheck/Stubs/AVFoundation).

open class AVAudioFormat: NSObject {}
open class AVAudioTime: NSObject {}
open class AVAudioPCMBuffer: NSObject {
    open var frameLength: UInt32 { 0 }
    open var floatChannelData: UnsafePointer<UnsafeMutablePointer<Float>>? { nil }
}
public typealias AVAudioNodeTapBlock = (AVAudioPCMBuffer, AVAudioTime) -> Void
open class AVAudioNode: NSObject {
    open func installTap(onBus bus: Int, bufferSize: UInt32, format: AVAudioFormat?, block tapBlock: @escaping AVAudioNodeTapBlock) {}
    open func removeTap(onBus bus: Int) {}
    open func outputFormat(forBus bus: Int) -> AVAudioFormat { AVAudioFormat() }
}
open class AVAudioInputNode: AVAudioNode {}
open class AVAudioEngine: NSObject {
    public override init() {}
    open var inputNode: AVAudioInputNode { AVAudioInputNode() }
    open func prepare() {}
    open func start() throws {}
    open func stop() {}
}
open class AVAudioApplication: NSObject {
    public enum recordPermission: Int, Sendable { case undetermined, denied, granted }
    public typealias RecordPermission = recordPermission
    open class var shared: AVAudioApplication { AVAudioApplication() }
    open var recordPermission: RecordPermission { .undetermined }
    open class func requestRecordPermission() async -> Bool { false }
}
extension AVAudioSession { public static var interruptionNotification: Notification.Name { Notification.Name("interruption") } }
