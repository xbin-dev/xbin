#if DEBUG
import Foundation
import Observation
import SwiftUI
import XbinAgent

// What the UI tests of a conversation on a slow link (D416) read of the
// screen, and how they make the link slow for its pictures alone. A Release
// build has none of it.

/// How long a conversation took to open: ms from its screen to its last row
/// drawn, on `agent-window`. The tests report it; none holds it to a number.
@MainActor
@Observable
final class AgentOpenProbe {
    @ObservationIgnored private let born = ContinuousClock.now
    private(set) var ms = -1
    /// The list: its offset, its content's height, its own.
    var list: [Int] = []

    func drew(_ row: AgentRow, in rows: AgentRows) {
        guard ms < 0, rows.shown.last === row else { return }
        let d = ContinuousClock.now - born
        ms = Int(d.components.seconds * 1000 + d.components.attoseconds / 1_000_000_000_000_000)
    }
}

/// What was fetched of the pictures so far, on `agent-pictures`: "copies 3
/// wholes 0 waiting 2 bytes 41230".
struct PictureProbeView: View {
    let media: AgentMediaModel
    static var on: Bool { UserDefaults.standard.bool(forKey: "XbinUITesting") }
    @State private var said = ""

    var body: some View {
        Color.clear.frame(width: 1, height: 1)
            .accessibilityElement()
            .accessibilityIdentifier("agent-pictures")
            .accessibilityLabel(Text(verbatim: said))
            .task {
                while !Task.isCancelled {
                    let c = media.pictures.counts
                    said = "copies \(c.copies) wholes \(c.wholes) waiting \(c.waiting) bytes \(c.bytes)"
                    try? await Task.sleep(for: .milliseconds(200))
                }
            }
    }
}

/// `-XbinCopyDelay <ms>`, `-XbinWholeDelay <ms>`: how long a picture's copy,
/// or the picture itself, stays on its way.
struct SlowPictures: AgentTransport {
    let real: any AgentTransport

    static func over(_ real: any AgentTransport) -> any AgentTransport {
        delay(copy: true) + delay(copy: false) > 0 ? SlowPictures(real: real) : real
    }

    private static func delay(copy: Bool) -> Int { UserDefaults.standard.integer(forKey: copy ? "XbinCopyDelay" : "XbinWholeDelay") }

    private func wait(_ r: HTTPRequest) async throws {
        guard r.path.hasSuffix("/image") else { return }
        try await Task.sleep(for: .milliseconds(Self.delay(copy: r.query.contains { $0.0 == "w" })))
    }

    func send(_ r: HTTPRequest) async throws -> HTTPResponse {
        try await wait(r)
        return try await real.send(r)
    }

    func stream(_ r: HTTPRequest) async throws -> AsyncThrowingStream<Data, any Error> {
        try await wait(r)
        return try await real.stream(r)
    }
}
#endif
