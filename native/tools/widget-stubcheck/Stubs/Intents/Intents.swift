import Foundation

// What Shared/NoticePictures.swift uses of Intents (D438): a message as it was
// received, donated. (None of the SDK's is marked Sendable: these aren't.)

public enum INPersonHandleType: Int, Sendable { case unknown, emailAddress, phoneNumber }

public final class INPersonHandle: NSObject {
    public init(value: String?, type: INPersonHandleType) {}
}

public final class INImage: NSObject {
    public init(imageData: Data) {}
}

public final class INPerson: NSObject {
    public init(personHandle: INPersonHandle, nameComponents: PersonNameComponents?, displayName: String?, image: INImage?,
                contactIdentifier: String?, customIdentifier: String?) {}
}

public final class INSpeakableString: NSObject {}
public final class INSendMessageAttachment: NSObject {}
public enum INOutgoingMessageType: Int, Sendable { case unknown, outgoingMessageText, outgoingMessageAudio }

open class INIntent: NSObject {}

public final class INSendMessageIntent: INIntent {
    public init(recipients: [INPerson]?, outgoingMessageType: INOutgoingMessageType, content: String?, speakableGroupName: INSpeakableString?,
                conversationIdentifier: String?, serviceName: String?, sender: INPerson?, attachments: [INSendMessageAttachment]?) {}
}

open class INIntentResponse: NSObject {}
public enum INInteractionDirection: Int, Sendable { case unspecified, outgoing, incoming }

public final class INInteraction: NSObject {
    public var direction: INInteractionDirection = .unspecified
    public var groupIdentifier: String?
    public init(intent: INIntent, response: INIntentResponse?) {}
    public func donate(completion: (@Sendable (Error?) -> Void)? = nil) {}
    public static func delete(with groupIdentifier: String, completion: (@Sendable (Error?) -> Void)? = nil) {}
}
