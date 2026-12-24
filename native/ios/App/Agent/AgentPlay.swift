#if DEBUG
import SwiftUI
import UIKit
import XbinAgent

// A Debug build's `-XbinAgentPlay <file>` (D411; the precedent is
// `-XbinAgentDemo`): a session's log played in the Agent tab, where the test
// xbind has no agent that would write it — a workflow of sixty agents that
// moves once a second, a permission one of them waits for. The file (a UI
// test writes it; a simulator reads its Mac's files):
//
//   {"id": "play", "session": {…the session's row…},
//    "events": [{"seq": 1, "type": …, "data": …, "at": 1500}, …],
//    "probe": {"from": 3, "quiet": 6, "moving": 12, "scroll": true}}
//
// `at`: ms after the log is first read (none: there from the start); with
// `after`, ms after that permission was answered. Every route of that
// session is answered here — its row, its events, the follow stream, the
// answer to a permission (logged as resolved) — and everything else goes to
// the workspace. `probe`: what the updates cost (AgentPlayProbe, below). A
// Release build has none of this.

final class AgentPlay: AgentTransport, @unchecked Sendable {
    static let on = UserDefaults.standard.string(forKey: "XbinAgentPlay").map { !$0.isEmpty } ?? false
    static let shared: AgentPlay? = {
        guard let file = UserDefaults.standard.string(forKey: "XbinAgentPlay"), !file.isEmpty,
              let data = try? Data(contentsOf: URL(fileURLWithPath: file)), let j = try? JSONValue.parse(data) else { return nil }
        return AgentPlay(j)
    }()

    /// `real`, the played session's routes answered here.
    static func over(_ real: any AgentTransport) -> any AgentTransport {
        guard let play = shared else { return real }
        return Route(play: play, real: real)
    }

    private struct Route: AgentTransport {
        let play: AgentPlay
        let real: any AgentTransport
        func send(_ r: HTTPRequest) async throws -> HTTPResponse { play.isMine(r) ? try await play.send(r) : try await real.send(r) }
        func stream(_ r: HTTPRequest) async throws -> AsyncThrowingStream<Data, any Error> {
            play.isMine(r) ? try await play.stream(r) : try await real.stream(r)
        }
    }

    private struct Line {
        /// Seconds after `start` — after the permission `after` was answered, while that is set.
        var due: Double
        var after: String
        var event: AgentEvent
    }

    private let id: String
    private let session: XbinAgent.JSONValue
    let probe: XbinAgent.JSONValue?
    private let lock = NSLock()
    private var log: [Line]
    private var start: Double?

    private init(_ j: XbinAgent.JSONValue) {
        id = j["id"]?.string ?? "play"
        session = j["session"] ?? .object(JSONObject())
        probe = j["probe"]
        log = (j["events"]?.array ?? []).compactMap { e in
            AgentEvent(json: e).map { Line(due: (e["at"]?.double ?? 0) / 1000, after: e["after"]?.string ?? "", event: $0) }
        }
    }

    /// Seconds since the log was first read (nil: not yet).
    var time: Double? { lock.withLock { start.map { Self.now - $0 } } }

    private func isMine(_ r: HTTPRequest) -> Bool { r.path.contains("/term/sessions/\(id)") }

    private static var now: Double { ProcessInfo.processInfo.systemUptime }

    /// What is there now after `since`.
    private func events(since: UInt64) -> [AgentEvent] {
        lock.withLock {
            if start == nil { start = Self.now }
            let t = Self.now - start!
            return log.prefix { $0.after.isEmpty && $0.due <= t }.map(\.event).filter { $0.seq > since }
        }
    }

    func send(_ r: HTTPRequest) async throws -> HTTPResponse {
        func ok(_ v: XbinAgent.JSONValue) -> HTTPResponse { HTTPResponse(status: 200, body: v.data) }
        let q = Dictionary(r.query, uniquingKeysWith: { a, _ in a })
        if r.path.hasSuffix("/events") {
            let list = q["before"] == nil ? events(since: UInt64(q["since"] ?? "") ?? 0) : []
            return ok(["events": .array(list.map(\.json)), "hasOlder": false, "next": .number(Double(list.last?.seq ?? 0)), "state": [:]])
        }
        if r.method == "POST", let pid = r.path.components(separatedBy: "/permissions/").last, pid != r.path {
            let option = r.body.flatMap { try? XbinAgent.JSONValue.parse($0) }?["optionId"] ?? "allow"
            lock.withLock {
                // logged after what is there; the rest of the log moves on by one, and what waited for it is due from now
                let t = start.map { Self.now - $0 } ?? 0, at = log.firstIndex { !$0.after.isEmpty || $0.due > t } ?? log.count
                let answered: XbinAgent.JSONValue = ["pid": .string(pid), "optionId": option, "by": "user:e2e"]
                let line = Line(due: t, after: "", event: AgentEvent(seq: at > 0 ? log[at - 1].event.seq + 1 : 1, type: "permission.resolved", data: answered))
                let rest = log[at...].map { l in
                    let e = l.event, mine = l.after == pid
                    return Line(due: mine ? t + l.due : l.due, after: mine ? "" : l.after, event: AgentEvent(seq: e.seq + 1, ts: e.ts, type: e.type, data: e.data))
                }
                log = log[..<at] + [line] + rest
            }
            return ok([:])
        }
        return ok(["session": session, "permissions": []])
    }

    func stream(_ r: HTTPRequest) async throws -> AsyncThrowingStream<Data, any Error> {
        let since = UInt64(r.query.first { $0.0 == "since" }?.1 ?? "") ?? 0
        return AsyncThrowingStream { cont in
            let task = Task { [self] in
                var last = since
                while !Task.isCancelled {
                    for e in events(since: last) {
                        cont.yield(e.json.data + Data("\n".utf8))
                        last = e.seq
                    }
                    try? await Task.sleep(for: .milliseconds(50))
                }
                cont.finish()
            }
            cont.onTermination = { _ in task.cancel() }
        }
    }
}

#if canImport(Darwin)
/// What the played updates cost, said once at the end in an element a test
/// reads (`agent-play-probe`): how many frames came late while the
/// transcript scrolled with nothing arriving (`quiet` seconds) and then with
/// the updates (`moving`), the longest gap of each in ms, and how often each
/// part of a workflow's card was drawn meanwhile. The app scrolls by itself:
/// a test's own gestures and reads stop the main thread for longer than
/// anything measured here.
struct AgentPlayProbe: UIViewRepresentable {
    func makeUIView(context: Context) -> AgentPlayProbeView { AgentPlayProbeView() }
    func updateUIView(_ v: AgentPlayProbeView, context: Context) {}
}

final class AgentPlayProbeView: UIView {
    private var link: CADisplayLink?
    private var last: CFTimeInterval = 0
    private var gaps: [[Double]] = [[], []]
    private var down = false
    private weak var scroll: UIScrollView?

    override func didMoveToWindow() {
        super.didMoveToWindow()
        isAccessibilityElement = true
        accessibilityIdentifier = "agent-play-probe"
        accessibilityLabel = "measuring"
        link?.invalidate()
        link = nil
        guard window != nil, AgentPlay.shared?.probe != nil else { return }
        let l = CADisplayLink(target: self, selector: #selector(frame(_:)))
        l.add(to: .main, forMode: .common)
        link = l
    }

    @objc private func frame(_ l: CADisplayLink) {
        guard let p = AgentPlay.shared, let o = p.probe, let t = p.time else { return }
        let from = o["from"]?.double ?? 3, quiet = o["quiet"]?.double ?? 0, moving = o["moving"]?.double ?? 0
        let now = CACurrentMediaTime()
        defer { last = now }
        guard t >= from else { return }
        if t >= from + quiet + moving { return finish() }
        let part = t < from + quiet ? 0 : 1
        if gaps[part].isEmpty, part == 1 || quiet == 0 { FlowDraws.counts = [:] }
        gaps[part].append((now - last) * 1000)
        if o["scroll"]?.bool == true { step() }
    }

    private func step() {
        if scroll == nil { scroll = window.flatMap { Self.widest(in: $0) } }
        guard let s = scroll else { return }
        let lo = -s.adjustedContentInset.top, hi = s.contentSize.height - s.bounds.height + s.adjustedContentInset.bottom
        guard hi > lo else { return }
        let y = s.contentOffset.y + (down ? 9 : -9)
        if y <= lo { down = true } else if y >= hi { down = false }
        s.contentOffset.y = min(max(y, lo), hi)
    }

    private static func widest(in v: UIView) -> UIScrollView? {
        var best: UIScrollView?
        func look(_ v: UIView) {
            if let s = v as? UIScrollView, !(s is UITextView), s.contentSize.height > s.bounds.height,
               s.bounds.width * s.bounds.height > (best.map { $0.bounds.width * $0.bounds.height } ?? 0) { best = s }
            v.subviews.forEach(look)
        }
        look(v)
        return best
    }

    private func finish() {
        link?.invalidate()
        link = nil
        func said(_ g: [Double]) -> String {
            let usual = g.sorted().dropFirst(g.count / 2).first ?? 0
            return "\(g.count) frames, late \(g.filter { $0 > usual * 1.5 }.count), longest \(Int((g.max() ?? 0).rounded()))"
        }
        let draws = FlowDraws.counts.sorted { $0.key < $1.key }.map { "\($0.key) \($0.value)" }.joined(separator: ", ")
        accessibilityLabel = "quiet: \(said(gaps[0])); moving: \(said(gaps[1])); drawn: \(draws)"
    }
}
#endif
#endif
