// Stubs of the XCTest and XCUITest API that native/ios/UITests uses, as the
// iOS SDK declares them (Xcode 16+: the UI-automation classes are
// @MainActor; XCTestCase and XCTAttachment are not). Written from the SDK's
// headers as remembered — see ../README.md for what a pass means.
@_exported import Foundation
#if canImport(FoundationNetworking)
@_exported import FoundationNetworking // URLSession/URLRequest off Apple platforms
#endif

// MARK: XCTest

open class XCTestCase {
    public init() {}
    /// After the class's last test.
    open class func tearDown() {}
    open func setUpWithError() throws {}
    open func tearDownWithError() throws {}
    open var continueAfterFailure: Bool = true
    open func add(_ attachment: XCTAttachment) {}
    /// XCTest's async teardown block (Xcode 13.3+): runs after the test, failed or not.
    open func addTeardownBlock(_ block: @escaping @Sendable () async throws -> Void) {}
}

public struct XCTSkip: Error {
    public init(_ message: String? = nil, file: StaticString = #filePath, line: UInt = #line) {}
}

/// One element of an XCUIElement's snapshot (a whole subtree in one query).
public protocol XCUIElementSnapshot {
    var identifier: String { get }
    var frame: CGRect { get }
    var label: String { get }
    var value: Any? { get }
    var elementType: XCUIElement.ElementType { get }
    var isEnabled: Bool { get }
    var children: [any XCUIElementSnapshot] { get }
}

public func XCTSkipIf(_ expression: @autoclosure () throws -> Bool, _ message: @autoclosure () -> String? = nil,
                      file: StaticString = #filePath, line: UInt = #line) throws {}
public func XCTSkipUnless(_ expression: @autoclosure () throws -> Bool, _ message: @autoclosure () -> String? = nil,
                          file: StaticString = #filePath, line: UInt = #line) throws {}
public func XCTAssertTrue(_ expression: @autoclosure () throws -> Bool, _ message: @autoclosure () -> String = "",
                          file: StaticString = #filePath, line: UInt = #line) {}
public func XCTAssertFalse(_ expression: @autoclosure () throws -> Bool, _ message: @autoclosure () -> String = "",
                           file: StaticString = #filePath, line: UInt = #line) {}
public func XCTAssertEqual<T: Equatable>(_ expression1: @autoclosure () throws -> T, _ expression2: @autoclosure () throws -> T,
                                         _ message: @autoclosure () -> String = "", file: StaticString = #filePath, line: UInt = #line) {}
public func XCTAssertNotEqual<T: Equatable>(_ expression1: @autoclosure () throws -> T, _ expression2: @autoclosure () throws -> T,
                                            _ message: @autoclosure () -> String = "", file: StaticString = #filePath, line: UInt = #line) {}
public func XCTAssertLessThan<T: Comparable>(_ expression1: @autoclosure () throws -> T, _ expression2: @autoclosure () throws -> T,
                                            _ message: @autoclosure () -> String = "", file: StaticString = #filePath, line: UInt = #line) {}
public func XCTAssertGreaterThan<T: Comparable>(_ expression1: @autoclosure () throws -> T, _ expression2: @autoclosure () throws -> T,
                                               _ message: @autoclosure () -> String = "", file: StaticString = #filePath, line: UInt = #line) {}
public func XCTAssertGreaterThanOrEqual<T: Comparable>(_ expression1: @autoclosure () throws -> T, _ expression2: @autoclosure () throws -> T,
                                                      _ message: @autoclosure () -> String = "", file: StaticString = #filePath, line: UInt = #line) {}
public func XCTAssertNotNil(_ expression: @autoclosure () throws -> Any?, _ message: @autoclosure () -> String = "",
                            file: StaticString = #filePath, line: UInt = #line) {}
public func XCTFail(_ message: String = "", file: StaticString = #filePath, line: UInt = #line) {}
public func XCTUnwrap<T>(_ expression: @autoclosure () throws -> T?, _ message: @autoclosure () -> String = "",
                         file: StaticString = #filePath, line: UInt = #line) throws -> T {
    guard let v = try expression() else { throw XCTSkip() }
    return v
}

open class XCTAttachment {
    public enum Lifetime: Int, Sendable { case keepAlways, deleteOnSuccess }
    public init(screenshot: XCUIScreenshot) {}
    public init(string: String) {}
    open var name: String?
    open var lifetime: Lifetime = .deleteOnSuccess
}

// MARK: XCUITest (CGVector lives in CoreGraphics, which XCTest re-exports on iOS)

/// NSPredicate(format:) — swift-corelibs-foundation marks it unavailable, so
/// run.sh renames the sources' NSPredicate( to this (same signature).
public final class StubPredicate: @unchecked Sendable {
    public init(format predicateFormat: String, _ args: any CVarArg...) {}
}

public struct CGVector: Sendable {
    public var dx: CGFloat
    public var dy: CGFloat
    public init(dx: CGFloat, dy: CGFloat) {
        self.dx = dx
        self.dy = dy
    }
}

@MainActor
open class XCUIScreenshot {
    open var pngRepresentation: Data { Data() }
    open var image: UIImage { UIImage() }
}

// MARK: UIKit and CoreGraphics (what a test reads a screenshot's pixels with)

open class UIImage: @unchecked Sendable {
    public init() {}
    public init(cgImage: CGImage) {}
    open func pngData() -> Data? { nil }
    open var cgImage: CGImage? { nil }
    open var scale: CGFloat { 1 }
}

// …and what a test puts on the clipboard to paste (D419).
public final class UIColor: @unchecked Sendable { public static let orange = UIColor(); public func setFill() {} }
public final class UIGraphicsImageRendererContext { public func fill(_ rect: CGRect) {} }
public final class UIGraphicsImageRenderer {
    public init(size: CGSize) {}
    public func image(actions: (UIGraphicsImageRendererContext) -> Void) -> UIImage { UIImage() }
}
@MainActor public final class UIPasteboard {
    public static let general = UIPasteboard()
    public var string: String?
    public var image: UIImage?
    public var items: [[String: Any]] = []
}

open class CGImage: @unchecked Sendable {
    open var width: Int { 0 }
    open var height: Int { 0 }
    open func cropping(to rect: CGRect) -> CGImage? { nil }
}

open class CGColorSpace: @unchecked Sendable {
    /// A CFString on Apple platforms.
    public static let sRGB = "kCGColorSpaceSRGB"
    public init?(name: String) {}
}

public enum CGImageAlphaInfo: UInt32, Sendable {
    case none = 0, premultipliedLast = 1, premultipliedFirst = 2, last = 3, first = 4, noneSkipLast = 5, noneSkipFirst = 6
}

open class CGContext {
    public init?(data: UnsafeMutableRawPointer?, width: Int, height: Int, bitsPerComponent: Int, bytesPerRow: Int,
                 space: CGColorSpace, bitmapInfo: UInt32) {}
    open func draw(_ image: CGImage, in rect: CGRect) {}
}

@MainActor
open class XCUIScreen {
    public static var main: XCUIScreen { XCUIScreen() }
    open func screenshot() -> XCUIScreenshot { XCUIScreenshot() }
}

@MainActor
open class XCUICoordinate {
    open func tap() {}
    open func press(forDuration duration: TimeInterval) {}
    open func press(forDuration duration: TimeInterval, thenDragTo other: XCUICoordinate) {}
    open func press(forDuration duration: TimeInterval, thenDragTo other: XCUICoordinate, withVelocity velocity: XCUIGestureVelocity,
                    thenHoldForDuration holdDuration: TimeInterval) {}
    open func withOffset(_ offsetVector: CGVector) -> XCUICoordinate { self }
}

public struct XCUIGestureVelocity: Sendable {
    public init(_ rawValue: CGFloat) {}
    public static let `default` = XCUIGestureVelocity(0), slow = XCUIGestureVelocity(0), fast = XCUIGestureVelocity(0)
}

@MainActor
public protocol XCUIElementTypeQueryProvider {
    var buttons: XCUIElementQuery { get }
    var staticTexts: XCUIElementQuery { get }
    var textFields: XCUIElementQuery { get }
    var secureTextFields: XCUIElementQuery { get }
    var textViews: XCUIElementQuery { get }
    var menuItems: XCUIElementQuery { get }
    var searchFields: XCUIElementQuery { get }
    var webViews: XCUIElementQuery { get }
    var links: XCUIElementQuery { get }
    var navigationBars: XCUIElementQuery { get }
    var tabBars: XCUIElementQuery { get }
    var toolbars: XCUIElementQuery { get }
    var alerts: XCUIElementQuery { get }
    var cells: XCUIElementQuery { get }
    var otherElements: XCUIElementQuery { get }
    var switches: XCUIElementQuery { get }
    var segmentedControls: XCUIElementQuery { get }
    var sliders: XCUIElementQuery { get }
    var images: XCUIElementQuery { get }
    var windows: XCUIElementQuery { get }
    var keyboards: XCUIElementQuery { get }
    func descendants(matching type: XCUIElement.ElementType) -> XCUIElementQuery
    func children(matching type: XCUIElement.ElementType) -> XCUIElementQuery
}

@MainActor
open class XCUIElement: XCUIElementTypeQueryProvider {
    open var debugDescription: String { "" }
    public enum ElementType: UInt, Sendable {
        case any, other, application, button, staticText, textField, secureTextField, textView, searchField, webView, cell,
             navigationBar, toolbar, tabBar, menuButton, sheet
    }
    /// (the SDK's XCUIElementTypeQueryProvider has it: an element's too)
    open var firstMatch: XCUIElement { self }
    open var exists: Bool { false }
    open var isHittable: Bool { false }
    open var isEnabled: Bool { false }
    open var label: String { "" }
    open var identifier: String { "" }
    open var value: Any? { nil }
    open var placeholderValue: String? { nil }
    open var elementType: ElementType { .any }
    open var frame: CGRect { .zero }
    open func snapshot() throws -> any XCUIElementSnapshot { throw XCTSkip() }
    open func waitForExistence(timeout: TimeInterval) -> Bool { false }
    open func waitForNonExistence(timeout: TimeInterval) -> Bool { false }
    open func tap() {}
    open func tap(withNumberOfTaps numberOfTaps: Int, numberOfTouches: Int) {}
    open func doubleTap() {}
    open func press(forDuration duration: TimeInterval) {}
    open func typeText(_ text: String) {}
    open func swipeUp() {}
    open func swipeLeft() {}
    open func swipeUp(velocity: XCUIGestureVelocity) {}
    open func swipeDown() {}
    open func swipeDown(velocity: XCUIGestureVelocity) {}
    open func pinch(withScale scale: CGFloat, velocity: CGFloat) {}
    open func coordinate(withNormalizedOffset normalizedOffset: CGVector) -> XCUICoordinate { XCUICoordinate() }
    open func screenshot() -> XCUIScreenshot { XCUIScreenshot() }
    open var buttons: XCUIElementQuery { XCUIElementQuery() }
    open var icons: XCUIElementQuery { XCUIElementQuery() }
    open var collectionViews: XCUIElementQuery { XCUIElementQuery() }
    open var scrollViews: XCUIElementQuery { XCUIElementQuery() }
    open var staticTexts: XCUIElementQuery { XCUIElementQuery() }
    open var textFields: XCUIElementQuery { XCUIElementQuery() }
    open var secureTextFields: XCUIElementQuery { XCUIElementQuery() }
    open var textViews: XCUIElementQuery { XCUIElementQuery() }
    open var menuItems: XCUIElementQuery { XCUIElementQuery() }
    open var searchFields: XCUIElementQuery { XCUIElementQuery() }
    open var webViews: XCUIElementQuery { XCUIElementQuery() }
    open var links: XCUIElementQuery { XCUIElementQuery() }
    open var navigationBars: XCUIElementQuery { XCUIElementQuery() }
    open var tabBars: XCUIElementQuery { XCUIElementQuery() }
    open var toolbars: XCUIElementQuery { XCUIElementQuery() }
    open var alerts: XCUIElementQuery { XCUIElementQuery() }
    open var cells: XCUIElementQuery { XCUIElementQuery() }
    open var otherElements: XCUIElementQuery { XCUIElementQuery() }
    open var switches: XCUIElementQuery { XCUIElementQuery() }
    open var segmentedControls: XCUIElementQuery { XCUIElementQuery() }
    open var sliders: XCUIElementQuery { XCUIElementQuery() }
    open var images: XCUIElementQuery { XCUIElementQuery() }
    open var windows: XCUIElementQuery { XCUIElementQuery() }
    open var keyboards: XCUIElementQuery { XCUIElementQuery() }
    open func descendants(matching type: ElementType) -> XCUIElementQuery { XCUIElementQuery() }
    open func children(matching type: ElementType) -> XCUIElementQuery { XCUIElementQuery() }
}

@MainActor
open class XCUIElementQuery: XCUIElementTypeQueryProvider {
    open subscript(key: String) -> XCUIElement { XCUIElement() }
    open func matching(_ predicate: StubPredicate) -> XCUIElementQuery { self }
    open func matching(identifier: String) -> XCUIElementQuery { self }
    open func containing(_ predicate: StubPredicate) -> XCUIElementQuery { self }
    open func containing(_ elementType: XCUIElement.ElementType, identifier: String?) -> XCUIElementQuery { self }
    open var firstMatch: XCUIElement { XCUIElement() }
    open var debugDescription: String { "" }
    open var element: XCUIElement { XCUIElement() }
    open var count: Int { 0 }
    open func element(boundBy index: Int) -> XCUIElement { XCUIElement() }
    open var allElementsBoundByIndex: [XCUIElement] { [] }
    open var buttons: XCUIElementQuery { self }
    open var staticTexts: XCUIElementQuery { self }
    open var textFields: XCUIElementQuery { self }
    open var secureTextFields: XCUIElementQuery { self }
    open var textViews: XCUIElementQuery { self }
    open var menuItems: XCUIElementQuery { self }
    open var searchFields: XCUIElementQuery { self }
    open var webViews: XCUIElementQuery { self }
    open var links: XCUIElementQuery { self }
    open var navigationBars: XCUIElementQuery { self }
    open var tabBars: XCUIElementQuery { self }
    open var toolbars: XCUIElementQuery { self }
    open var alerts: XCUIElementQuery { self }
    open var cells: XCUIElementQuery { self }
    open var scrollViews: XCUIElementQuery { self }
    open var otherElements: XCUIElementQuery { self }
    open var switches: XCUIElementQuery { self }
    open var segmentedControls: XCUIElementQuery { self }
    open var sliders: XCUIElementQuery { self }
    open var images: XCUIElementQuery { self }
    open var windows: XCUIElementQuery { self }
    open var keyboards: XCUIElementQuery { self }
    open func descendants(matching type: XCUIElement.ElementType) -> XCUIElementQuery { self }
    open func children(matching type: XCUIElement.ElementType) -> XCUIElementQuery { self }
}

@MainActor
open class XCUIApplication: XCUIElement {
    public override init() {}
    public init(bundleIdentifier: String) {}
    open var launchArguments: [String] = []
    open var launchEnvironment: [String: String] = [:]
    open func launch() {}
    open func activate() {}
    open func terminate() {}
    open func open(_ url: URL) {}
    public enum State: UInt, Sendable { case unknown, notRunning, runningBackgroundSuspended = 2, runningBackground, runningForeground }
    open var state: State { .unknown }
    open func wait(for state: State, timeout: TimeInterval) -> Bool { false }
}

@MainActor
open class XCUIDevice {
    public static var shared: XCUIDevice { XCUIDevice() }
    public enum Button: Int, Sendable { case home = 1 }
    open func press(_ button: Button) {}
    open var system: XCUISystem { XCUISystem() }
    // NSObject's perform (the simulator's lock button, D241's tests)
    @discardableResult open func perform(_ aSelector: Selector) -> Any? { nil }
}

// Objective-C selectors as the tests name them (there is no runtime here).
public struct Selector { public init(_ name: String) {} }
public func NSSelectorFromString(_ name: String) -> Selector { Selector(name) }

@MainActor
open class XCUISystem {
    open func open(_ url: URL) {}
}

// A radio row's selected trait (the workspace agent's grant choices, D233).
extension XCUIElement {
    public var isSelected: Bool { false }
}

public func XCTAssertLessThanOrEqual<T: Comparable>(_ expression1: @autoclosure () throws -> T, _ expression2: @autoclosure () throws -> T,
                                                    _ message: @autoclosure () -> String = "", file: StaticString = #filePath, line: UInt = #line) {}
public func XCTAssertNil(_ expression: @autoclosure () throws -> Any?, _ message: @autoclosure () -> String = "",
                         file: StaticString = #filePath, line: UInt = #line) {}

/// XCTest's expected failures (Xcode 12.5+): the non-block form covers the rest of the test.
open class XCTExpectedFailure {
    open class Options {
        public init() {}
        open var isStrict: Bool = true
    }
}
public func XCTExpectFailure(_ failureReason: String? = nil, options: XCTExpectedFailure.Options = XCTExpectedFailure.Options()) {}

// Darwin notifications (the simulator's shake: XbinUxCallsTests), Foundation's on Apple platforms.
public final class CFNotificationCenter: Sendable {}
public struct CFNotificationName: Sendable { public init(_ name: CFString) {} }
public final class CFString: ExpressibleByStringLiteral, Sendable { public init(stringLiteral value: String) {} }
public func CFNotificationCenterGetDarwinNotifyCenter() -> CFNotificationCenter! { nil }
public func CFNotificationCenterPostNotification(_ center: CFNotificationCenter!, _ name: CFNotificationName!, _ object: UnsafeRawPointer?,
                                                 _ userInfo: [AnyHashable: Any]?, _ deliverImmediately: Bool) {}
// Keys, drums and the other sideways swipe (XbinUxSTests, D419).
extension XCUIElement {
    public struct KeyModifierFlags: OptionSet, Sendable {
        public let rawValue: UInt
        public init(rawValue: UInt) { self.rawValue = rawValue }
        public static let shift = KeyModifierFlags(rawValue: 1), control = KeyModifierFlags(rawValue: 2), option = KeyModifierFlags(rawValue: 4), command = KeyModifierFlags(rawValue: 8)
    }
    public func typeKey(_ key: String, modifierFlags flags: KeyModifierFlags) {}
    public class func perform(withKeyModifiers flags: KeyModifierFlags, block: () -> Void) {}
    public func swipeRight() {}
    public func adjust(toPickerWheelValue pickerWheelValue: String) {}
    public var pickerWheels: XCUIElementQuery { XCUIElementQuery() }
}
public struct XCUIKeyboardKey: RawRepresentable, Hashable, Sendable {
    public var rawValue: String
    public init(rawValue: String) { self.rawValue = rawValue }
    public static let delete = XCUIKeyboardKey(rawValue: "\u{8}"), upArrow = XCUIKeyboardKey(rawValue: "\u{F700}")
    public static let `return` = XCUIKeyboardKey(rawValue: "\r"), escape = XCUIKeyboardKey(rawValue: "\u{1B}"), tab = XCUIKeyboardKey(rawValue: "\t")
    public static let space = XCUIKeyboardKey(rawValue: " "), downArrow = XCUIKeyboardKey(rawValue: "\u{F701}")
    public static let leftArrow = XCUIKeyboardKey(rawValue: "\u{F702}"), rightArrow = XCUIKeyboardKey(rawValue: "\u{F703}")
    public static let home = XCUIKeyboardKey(rawValue: "\u{F729}"), end = XCUIKeyboardKey(rawValue: "\u{F72B}")
    public static let pageUp = XCUIKeyboardKey(rawValue: "\u{F72C}"), pageDown = XCUIKeyboardKey(rawValue: "\u{F72D}")
}
// A turned phone and a double tap at a point (XbinUxTextTests, D419).
public enum UIDeviceOrientation: Int, Sendable { case unknown, portrait, portraitUpsideDown, landscapeLeft, landscapeRight, faceUp, faceDown }
extension XCUIDevice {
    @MainActor public var orientation: UIDeviceOrientation { get { .portrait } set {} }
}
extension XCUICoordinate {
    @MainActor public func doubleTap() {}
}
