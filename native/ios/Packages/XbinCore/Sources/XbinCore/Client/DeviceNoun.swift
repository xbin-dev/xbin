import Foundation

/// What the notification diagnostics (D394) call the device they run on:
/// "this iPhone", "this iPad". The app passes its own, from the device's
/// idiom (AppInfo.device); XbinCore has no UIKit. One noun for every
/// sentence of the status line, its fixes, Diagnostics and its copy.
public enum DeviceNoun: String, Sendable, Equatable, CaseIterable {
    case iPhone
    case iPad

    /// "iPhone", "iPad".
    public var name: String { rawValue }
}
