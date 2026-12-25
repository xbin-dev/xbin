import EventKit
import EventKitUI
import UIKit
import XbinCore

/// `xbin.native.addEvent` (D422): the system's own sheet for a new calendar
/// entry, filled in. The system draws and saves it (iOS 17 and later, in a
/// process of its own): the app asks for no access to calendars and has none,
/// so neither it nor the tile reads one. The person sees every field, changes
/// what they like, adds it or doesn't.
@MainActor
enum TileEventSheet {
    static func present(_ e: NativeEvent, over top: UIViewController, done: @escaping @MainActor (Bool) -> Void) -> UIViewController {
        let store = EKEventStore()
        let event = EKEvent(eventStore: store)
        event.title = e.title
        event.isAllDay = e.allDay
        let (start, end) = e.dates()
        event.startDate = start
        event.endDate = end
        event.location = e.location
        event.notes = e.notes
        event.url = e.url.flatMap { URL(string: $0) }
        let vc = EventSheet()
        vc.eventStore = store
        vc.event = event
        let ending = Ending(done)
        vc.editViewDelegate = ending
        vc.ending = ending
        top.present(vc, animated: true)
        return vc
    }

    /// Says how it ended; gone without a word (the screen under it went): not added.
    @MainActor
    final class Ending: NSObject, EKEventEditViewDelegate {
        private let once: OneAnswer<Bool>

        init(_ done: @escaping @MainActor (Bool) -> Void) { once = OneAnswer(otherwise: false, done) }

        /// Swiped away, or its screen went: not added, unless it said so before.
        func gone() { once.say(false) }

        nonisolated func eventEditViewController(_ controller: EKEventEditViewController, didCompleteWith action: EKEventEditViewAction) {
            let saved = action == .saved
            MainActor.assumeIsolated {
                controller.dismiss(animated: true)
                once.say(saved)
            }
        }
    }
}

/// Keeps its delegate, which goes with it (the system's holds it weakly).
private final class EventSheet: EKEventEditViewController {
    var ending: TileEventSheet.Ending?

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        if isBeingDismissed { ending?.gone() }
    }
}
