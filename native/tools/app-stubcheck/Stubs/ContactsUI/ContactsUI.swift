// ContactsUI: the system's contact list (TileContactPicker.swift). As the
// iOS 27.2 SDK has it, the delegate is nobody's actor.
import Contacts
import UIKit

@MainActor open class CNContactPickerViewController: UIViewController {
    public var displayedPropertyKeys: [String]?
    public weak var delegate: (any CNContactPickerDelegate)?
    public var predicateForEnablingContact: NSPredicate?
    public var predicateForSelectionOfContact: NSPredicate?
}
public protocol CNContactPickerDelegate: NSObjectProtocol {
    func contactPickerDidCancel(_ picker: CNContactPickerViewController)
    func contactPicker(_ picker: CNContactPickerViewController, didSelect contact: CNContact)
    func contactPicker(_ picker: CNContactPickerViewController, didSelect contactProperty: CNContactProperty)
    func contactPicker(_ picker: CNContactPickerViewController, didSelect contacts: [CNContact])
}
extension CNContactPickerDelegate {
    public func contactPicker(_ picker: CNContactPickerViewController, didSelect contact: CNContact) {}
    public func contactPicker(_ picker: CNContactPickerViewController, didSelect contactProperty: CNContactProperty) {}
    public func contactPicker(_ picker: CNContactPickerViewController, didSelect contacts: [CNContact]) {}
}
// (Linux's Foundation has no predicate strings.)
extension NSPredicate { public convenience init(format: String) { self.init(value: true) } }
