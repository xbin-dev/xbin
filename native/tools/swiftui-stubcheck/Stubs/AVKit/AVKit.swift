@_exported import AVFoundation
import UIKit

// The system's film player, as the renderer uses it (D419, Player.swift).
@MainActor open class AVPlaybackSpeed: NSObject { public init(rate: Float, localizedName: String) {} }
open class AVPlayerViewController: UIViewController {
    open var player: AVPlayer?
    open var allowsPictureInPicturePlayback = true
    open var speeds: [AVPlaybackSpeed] = []
}
