@_exported import Foundation
import SwiftUI
import UIKit

// The SwiftUI part of QuickLook the renderer uses (iOS 14+).
extension View {
    public func quickLookPreview(_ item: Binding<URL?>) -> some View { _V(self) }
}

// The viewer the app presents (D419, App/Tiles/TileFilePreview.swift): the
// data source is the main actor's in the SDK, the delegate and the item not.
public protocol QLPreviewItem: NSObjectProtocol {
    var previewItemURL: URL? { get }
    var previewItemTitle: String? { get }
}
extension NSURL: QLPreviewItem {
    public var previewItemURL: URL? { nil }
    public var previewItemTitle: String? { nil }
}
@MainActor public protocol QLPreviewControllerDataSource: AnyObject {
    func numberOfPreviewItems(in controller: QLPreviewController) -> Int
    func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> any QLPreviewItem
}
public protocol QLPreviewControllerDelegate: NSObjectProtocol {
    func previewControllerDidDismiss(_ controller: QLPreviewController)
    func previewController(_ controller: QLPreviewController, shouldOpen url: URL, for item: any QLPreviewItem) -> Bool
}
@MainActor open class QLPreviewController: UIViewController {
    open class func canPreview(_ item: any QLPreviewItem) -> Bool { false }
    public weak var dataSource: (any QLPreviewControllerDataSource)?
    public weak var delegate: (any QLPreviewControllerDelegate)?
    open var currentPreviewItemIndex = 0
    open func refreshCurrentPreviewItem() {}
}
