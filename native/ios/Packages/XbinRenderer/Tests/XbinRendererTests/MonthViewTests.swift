// The month in place (`field` `calendar`, rev 4) as the system's calendar
// view draws it: what is on is said after the day, it takes no more of the
// screen than it needs, and only what turns it besides the tile's own
// `month` is told.
//
// The hosted run alone (XbinSnapshots): without a scene nothing is laid out.
#if XBIN_SNAPSHOT_HOST
import Foundation
import SwiftUI
import Testing
import UIKit
import XbinCore
import XbinRenderer

@MainActor
@Suite(.serialized) struct MonthViewTests {
    /// The field alone in a list screen, on a window; what the tile hears.
    @MainActor final class Stage {
        let store = TreeStore()
        var heard: [String] = []
        let window: UIWindow
        private var n = 1

        init(_ scene: UIWindowScene, days: String, kind: String = "date") throws {
            store.apply(.mount(version: 1, root: try Node(parsing: #"""
            {"k":"r","t":"screen","p":{"title":"Month","style":"list","large":false},"c":[
              {"k":"f","t":"field","p":{"kind":"\#(kind)","calendar":true,"value":"2027-03-11\#(kind == "date" ? "" : "T09:30")","days":\#(days)},"e":["change","month"]},
              {"k":"l","t":"list","p":{"style":"plain"},"c":[{"k":"a","t":"row","p":{"title":"Under it"}}]}]}
            """#), n: 1))
            window = UIWindow(windowScene: scene)
            window.frame = CGRect(x: 0, y: 0, width: 390, height: 844)
            let c = UIHostingController(rootView: XbinTreeView(store: store, send: { [weak self] call in
                if case .event("f", let type, let payload, _, _) = call { self?.heard.append("\(type) \(payload["value"]?.stringValue ?? "")") }
            }))
            window.rootViewController = c
            window.isHidden = false
            c.view.layoutIfNeeded()
        }

        func set(_ props: [String: JSONValue]) {
            n += 1
            store.apply(.patch([.set(key: "f", props: props)], n: n))
        }

        var calendar: UICalendarView? { RowVoiceOverTests.elements(window).lazy.compactMap { $0 as? UICalendarView }.first }

        /// What VoiceOver reads of a day in March ("Thursday, 11 March", or March 11, by the simulator's region).
        func says(_ day: Int) -> String {
            RowVoiceOverTests.elements(window).filter { $0.isAccessibilityElement && ($0.accessibilityLabel ?? "").contains("March") }
                .filter { ($0.accessibilityLabel ?? "").split { !$0.isNumber }.contains { $0 == "\(day)" } }
                .map { [$0.accessibilityLabel, $0.accessibilityValue].compactMap(\.self).joined(separator: " ") }.joined(separator: " / ")
        }

        /// Until it holds, at most four seconds.
        func until(_ what: () -> Bool) async -> Bool {
            for _ in 0..<200 {
                if what() { return true }
                try? await Task.sleep(for: .milliseconds(20))
            }
            return what()
        }
    }

    private static var scene: UIWindowScene? { UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first }

    @Test func whatIsOnIsSaidAfterTheDay() async throws {
        RowVoiceOverTests.wakeAccessibility()
        let s = try Stage(#require(Self.scene), days: #"[{"day":"2027-03-11","count":3,"label":"3 events"}]"#)
        #expect(await s.until { s.says(11).contains("3 events") }, "\(s.says(11))")
        #expect(!s.says(12).contains("event"))
        s.set(["days": [["day": "2027-03-12", "count": 1, "label": "1 event"]]])
        #expect(await s.until { s.says(12).contains("1 event") && !s.says(11).contains("event") }, "\(s.says(12)), \(s.says(11))")
        s.window.isHidden = true
    }

    @Test func onlyWhatTheTileDidNotAskIsTold() async throws {
        let s = try Stage(#require(Self.scene), days: "[]")
        let shows = { (m: Int) in s.calendar?.visibleDateComponents.month == m }
        #expect(await s.until { shows(3) })
        s.set(["value": "2027-05-08"])
        #expect(await s.until { shows(5) && s.heard == ["month 2027-05"] }, "a day set in another month: \(s.heard)")
        s.set(["month": "2027-03"])
        #expect(await s.until { shows(3) })
        s.set(["month": "2027-04"])
        #expect(await s.until { shows(4) })
        try? await Task.sleep(for: .milliseconds(600)) // (a turn still being told of would come by now)
        #expect(s.heard == ["month 2027-05"], "the tile's own turns are no news to it: \(s.heard)")
        s.window.isHidden = true
    }
}
#endif
