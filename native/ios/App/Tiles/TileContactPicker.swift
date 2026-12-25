@preconcurrency import Contacts
@preconcurrency import ContactsUI
import UIKit
import XbinCore
import XbinRenderer

// The person's contacts, for a tile that asks (D419: a `tokenfield`'s
// `contacts`, `xbin.native.contact`). The list is the system's own, in a
// process of its own: the app has no access to the contacts and asks for
// none — it gets who was chosen, and the tile gets their name and the one
// address or number it asked for. Never CNContactStore.

/// The picker: `pick` answers with what the person chose, [] for nothing.
@MainActor
enum TileContactPicker {
    private static var current: ContactPick?

    static func pick(_ r: XbinContactRequest) async -> [XbinContact] {
        guard current == nil, let top = front() else { return [] }
        let run = ContactPick(r)
        current = run
        defer { current = nil }
        return await run.run(over: top)
    }

    /// What is in front of the window the person is in.
    private static func front() -> UIViewController? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let window = scenes.flatMap(\.windows).first(where: \.isKeyWindow), var top = window.rootViewController else { return nil }
        while let next = top.presentedViewController, !next.isBeingDismissed { top = next }
        return top
    }
}

/// One person as the picker gave them: the name, and every address (or
/// number) of the kind asked for.
private struct ContactChoice: Sendable {
    let name: String
    let values: [(label: String, value: String)]

    init(_ c: CNContact, _ kind: XbinContactRequest.Kind) {
        name = Self.name(c)
        switch kind {
        case .email:
            values = !c.isKeyAvailable(CNContactEmailAddressesKey) ? [] : c.emailAddresses.map { (Self.label($0.label), $0.value as String) }
        case .tel:
            values = !c.isKeyAvailable(CNContactPhoneNumbersKey) ? [] : c.phoneNumbers.map { (Self.label($0.label), $0.value.stringValue) }
        }
    }

    init?(_ p: CNContactProperty) {
        let value = (p.value as? CNPhoneNumber)?.stringValue ?? p.value as? String
        guard let value else { return nil }
        name = Self.name(p.contact)
        values = [(Self.label(p.label), value)]
    }

    private static func name(_ c: CNContact) -> String {
        if c.areKeysAvailable([CNContactFormatter.descriptorForRequiredKeys(for: .fullName)]),
           let n = CNContactFormatter.string(from: c, style: .fullName), !n.isEmpty { return n }
        return c.isKeyAvailable(CNContactOrganizationNameKey) ? c.organizationName : ""
    }

    private static func label(_ l: String?) -> String { l.map { CNLabeledValue<NSString>.localizedString(forLabel: $0) } ?? "" }
}

/// One use of the picker. It ends whatever becomes of the screen: one that is
/// swiped away without telling its delegate, that goes with what it stood on
/// or never came up is nobody chosen (``ScreenAnswer``).
@MainActor
private final class ContactPick: NSObject {
    private let request: XbinContactRequest
    private var many: ManyContacts?
    private var one: OneContact?

    init(_ r: XbinContactRequest) { request = r }

    func run(over top: UIViewController) async -> [XbinContact] {
        let picker = CNContactPickerViewController()
        let key = request.kind == .email ? CNContactEmailAddressesKey : CNContactPhoneNumbersKey
        picker.displayedPropertyKeys = [key]
        picker.predicateForEnablingContact = NSPredicate(format: "\(key).@count > 0")
        let answer = ScreenAnswer<[ContactChoice]>(otherwise: [])
        let done: @MainActor @Sendable ([ContactChoice]) -> Void = { answer.say($0) }
        if request.multiple {
            many = ManyContacts(request.kind, done)
            picker.delegate = many
        } else {
            // one address: that is the choice; several: the person's card opens, a tap on one of them is
            picker.predicateForSelectionOfContact = NSPredicate(format: "\(key).@count == 1")
            one = OneContact(request.kind, done)
            picker.delegate = one
        }
        top.present(picker, animated: true)
        let isUp: @MainActor () -> Bool = { picker.presentingViewController != nil }
        let chosen = await answer.wait(isUp: isUp)
        // (the picker goes by itself; what comes next waits until it has gone)
        if isUp(), !picker.isBeingDismissed { picker.dismiss(animated: true) }
        await ScreenAnswer<Void>.gone(isUp: isUp)
        var out: [XbinContact] = []
        for c in chosen {
            guard c.values.count > 1 else {
                if let v = c.values.first { out.append(XbinContact(name: c.name, value: v.value)) }
                continue
            }
            if let v = await which(c, over: top) { out.append(XbinContact(name: c.name, value: v)) }
        }
        return out
    }

    /// Somebody with several addresses: which one. Cancel leaves them out.
    private func which(_ c: ContactChoice, over top: UIViewController) async -> String? {
        let answer = ScreenAnswer<String?>(otherwise: nil)
        let a = UIAlertController(title: c.name.isEmpty ? nil : c.name, message: nil, preferredStyle: .alert)
        for v in c.values {
            a.addAction(UIAlertAction(title: v.label.isEmpty ? v.value : "\(v.value) (\(v.label))", style: .default) { _ in answer.say(v.value) })
        }
        a.addAction(UIAlertAction(title: "Cancel", style: .cancel) { _ in answer.say(nil) })
        top.present(a, animated: true)
        let isUp: @MainActor () -> Bool = { a.presentingViewController != nil }
        let v = await answer.wait(isUp: isUp)
        await ScreenAnswer<Void>.gone(isUp: isUp) // (the next one's alert goes over the same screen)
        return v
    }
}

// Two delegates: which methods one has decides whether the list takes one
// contact or several. What the picker hands over is read where it is called
// (on the main thread), and only names and addresses go on.

private final class ManyContacts: NSObject, CNContactPickerDelegate {
    private let kind: XbinContactRequest.Kind
    private let done: @MainActor @Sendable ([ContactChoice]) -> Void

    init(_ kind: XbinContactRequest.Kind, _ done: @escaping @MainActor @Sendable ([ContactChoice]) -> Void) {
        self.kind = kind
        self.done = done
    }

    func contactPicker(_ picker: CNContactPickerViewController, didSelect contacts: [CNContact]) { answer(contacts.map { ContactChoice($0, kind) }) }
    func contactPickerDidCancel(_ picker: CNContactPickerViewController) { answer([]) }

    private func answer(_ c: [ContactChoice]) {
        let done = done
        MainActor.assumeIsolated { done(c) }
    }
}

private final class OneContact: NSObject, CNContactPickerDelegate {
    private let kind: XbinContactRequest.Kind
    private let done: @MainActor @Sendable ([ContactChoice]) -> Void

    init(_ kind: XbinContactRequest.Kind, _ done: @escaping @MainActor @Sendable ([ContactChoice]) -> Void) {
        self.kind = kind
        self.done = done
    }

    func contactPicker(_ picker: CNContactPickerViewController, didSelect contact: CNContact) { answer([ContactChoice(contact, kind)]) }
    func contactPicker(_ picker: CNContactPickerViewController, didSelect contactProperty: CNContactProperty) {
        answer([ContactChoice(contactProperty)].compactMap { $0 })
    }
    func contactPickerDidCancel(_ picker: CNContactPickerViewController) { answer([]) }

    private func answer(_ c: [ContactChoice]) {
        let done = done
        MainActor.assumeIsolated { done(c) }
    }
}
