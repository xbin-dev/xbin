// Contacts, as far as the app's contact picker reads what it was handed
// (App/Tiles/TileContactPicker.swift): no CNContactStore here on purpose —
// the app never opens the person's contacts.
@_exported import Foundation

public let CNContactEmailAddressesKey = "emailAddresses"
public let CNContactPhoneNumbersKey = "phoneNumbers"
public let CNContactOrganizationNameKey = "organizationName"

public protocol CNKeyDescriptor {}
extension String: CNKeyDescriptor {}
public final class CNPhoneNumber: NSObject { public var stringValue: String { "" } }
public final class CNLabeledValue<ValueType: AnyObject>: NSObject {
    public var label: String? { nil }
    public var value: ValueType { fatalError() }
    public class func localizedString(forLabel label: String) -> String { label }
}
public class CNContact: NSObject {
    public var emailAddresses: [CNLabeledValue<NSString>] { [] }
    public var phoneNumbers: [CNLabeledValue<CNPhoneNumber>] { [] }
    public var organizationName: String { "" }
    public func isKeyAvailable(_ key: String) -> Bool { true }
    public func areKeysAvailable(_ keys: [any CNKeyDescriptor]) -> Bool { true }
}
public final class CNContactProperty: NSObject {
    public var contact: CNContact { CNContact() }
    public var key: String { "" }
    public var value: Any? { nil }
    public var label: String? { nil }
}
public enum CNContactFormatterStyle: Int, Sendable { case fullName, phoneticFullName }
public final class CNContactFormatter: NSObject {
    public class func descriptorForRequiredKeys(for style: CNContactFormatterStyle) -> any CNKeyDescriptor { "" }
    public class func string(from contact: CNContact, style: CNContactFormatterStyle) -> String? { nil }
}
