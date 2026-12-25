import UIKit

// The document scanner, as the app uses it (D419, Tiles/TilePickers.swift).
// Its delegate protocol carries no actor in the SDK.
@MainActor open class VNDocumentCameraViewController: UIViewController {
    public class var isSupported: Bool { false }
    public weak var delegate: (any VNDocumentCameraViewControllerDelegate)?
}
public final class VNDocumentCameraScan: NSObject {
    public var pageCount: Int { 0 }
    public func imageOfPage(at index: Int) -> UIImage { UIImage(data: Data())! }
}
public protocol VNDocumentCameraViewControllerDelegate: NSObjectProtocol {
    func documentCameraViewController(_ controller: VNDocumentCameraViewController, didFinishWith scan: VNDocumentCameraScan)
    func documentCameraViewControllerDidCancel(_ controller: VNDocumentCameraViewController)
    func documentCameraViewController(_ controller: VNDocumentCameraViewController, didFailWithError error: any Error)
}
