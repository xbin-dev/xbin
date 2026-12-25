import Foundation
import SwiftUI
import UIKit
import UniformTypeIdentifiers
public struct PHPickerFilter: Sendable {
    public static let images = PHPickerFilter(), videos = PHPickerFilter()
    public static func any(of f: [PHPickerFilter]) -> PHPickerFilter { PHPickerFilter() }
}
public struct PhotosPickerSelectionBehavior: Sendable { public static let `default` = PhotosPickerSelectionBehavior() }
public struct PhotosPickerItem: Equatable, Hashable, Sendable {
    public struct EncodingDisambiguationPolicy: Sendable { public static let automatic = EncodingDisambiguationPolicy(), compatible = EncodingDisambiguationPolicy(), current = EncodingDisambiguationPolicy() }
    public var supportedContentTypes: [UTType] { [] }
    public var itemIdentifier: String? { nil }
    public func loadTransferable<T: Transferable>(type: T.Type) async throws -> T? { nil }
}
public protocol Transferable {}
extension Data: Transferable {}
extension View {
    public func photosPicker(isPresented: Binding<Bool>, selection: Binding<[PhotosPickerItem]>, maxSelectionCount: Int? = nil,
                             selectionBehavior: PhotosPickerSelectionBehavior = .default, matching filter: PHPickerFilter? = nil,
                             preferredItemEncoding: PhotosPickerItem.EncodingDisambiguationPolicy = .automatic) -> some View { _V(self) }
}

// Photos over whatever is in front (D419, Tiles/TilePickers.swift).
public struct PHPickerConfiguration: Sendable {
    public enum AssetRepresentationMode: Sendable { case automatic, current, compatible }
    public init() {}
    public var selectionLimit = 1
    public var preferredAssetRepresentationMode: AssetRepresentationMode = .automatic
    public var filter: PHPickerFilter?
}
public struct PHPickerResult: Sendable { public var itemProvider: NSItemProvider { NSItemProvider() } }
@MainActor @preconcurrency public protocol PHPickerViewControllerDelegate: AnyObject {
    func picker(_ picker: PHPickerViewController, didFinishPicking results: [PHPickerResult])
}
@MainActor public final class PHPickerViewController: UIViewController {
    public init(configuration: PHPickerConfiguration) { super.init() }
    public weak var delegate: (any PHPickerViewControllerDelegate)?
}
