import Foundation

/// The words of a workspace's mark and of its Connection screen (D395),
/// written once here and shown as they are. No '·': two facts are two
/// elements, so each fact is its own string.
public enum RefreshWords {
    /// The seconds a step has lasted, from 5 s on (nil before): "7 s".
    public static func seconds(since: Date?, now: Date) -> String? {
        guard let since else { return nil }
        let n = Int(now.timeIntervalSince(since).rounded(.down))
        return n >= 5 ? "\(n) s" : nil
    }

    /// "trying again in N s" (at least 1); nil once it is due.
    public static func retryOrNil(at: Date?, now: Date) -> String? {
        guard let at, at > now else { return nil }
        return retry(at: at, now: now)
    }

    public static func retry(at: Date, now: Date) -> String {
        "trying again in \(max(1, Int(at.timeIntervalSince(now).rounded(.up)))) s"
    }

    /// The failure's headline: Can't connect, Can't sign in, Can't load.
    public static func headline(_ f: RefreshFailure, step: RefreshStep?) -> String {
        switch f {
        case .network: return "Can't connect"
        case .signIn: return "Can't sign in"
        case .http(let status, _): return status == 401 ? "Can't sign in" : "Can't load"
        case .deadline:
            // nothing answered yet: the way in; else the workspace was there and didn't load
            return step.map(\.isPreamble) ?? true ? "Can't connect" : "Can't load"
        case .other: return step == .connect ? "Can't connect" : "Can't load"
        }
    }

    /// Why, in the transport's own words: a tunnel's reason under its URL
    /// error ("reaching the workspace through its relay took longer than
    /// 30 s"), URLSession's text for a direct workspace ("Could not connect
    /// to the server."), the workspace's status, the step's deadline.
    public static func reason(_ f: RefreshFailure) -> String {
        switch f {
        case .network(let text, let reason, _): return reason.flatMap { $0.isEmpty ? nil : $0 } ?? text
        case .signIn(let s): return s
        case .http(let status, let message):
            let m = message.trimmingCharacters(in: .whitespacesAndNewlines)
            return m.isEmpty || m == APIError.statusText(status) ? "the workspace answered \(status)" : "the workspace answered \(status): \(m)"
        case .deadline(let d): return d.description
        case .other(let s): return s
        }
    }

    /// One sentence (Home's error line, `lastError`): the failure's text and
    /// the reason under it.
    public static func sentence(_ f: RefreshFailure) -> String {
        switch f {
        case .network(let text, let reason?, _) where !reason.isEmpty && reason != text:
            return "\(text) \(sentenceCase(reason))"
        default:
            return sentenceCase(reason(f))
        }
    }

    /// A step's outcome in the record: "OK", "Skipped: …", "Failed: …".
    public static func outcome(_ o: RefreshStepRecord.Outcome) -> String {
        switch o {
        case .running: return "Running"
        case .ok: return "OK"
        case .skipped(let why): return "Skipped: \(why)"
        case .failed(let f): return "Failed: \(reason(f))"
        }
    }

    /// A step's time: "120 ms", "1.4 s", "21 s".
    public static func duration(_ t: TimeInterval) -> String {
        if t < 1 { return "\(Int((t * 1000).rounded())) ms" }
        if t < 10 { return "\((t * 10).rounded() / 10) s" }
        return "\(Int(t.rounded())) s"
    }

    /// The last refresh for "Copy diagnostics": when and why, which try,
    /// each step's outcome and time, the last error.
    public static func report(_ s: RefreshStatus) -> [String] {
        guard let at = s.startedAt else { return ["last refresh: none yet"] }
        var head = "last refresh: \(TunnelLog.timestamp(at)) (\(s.why?.words ?? "")), try \(s.attempt)"
        if s.running { head += ", running" } else if let end = s.endedAt { head += ", took \(duration(end.timeIntervalSince(at)))" }
        var out = [head]
        for r in s.steps {
            let failed: Bool
            if case .failed = r.outcome { failed = true } else { failed = false }
            out.append("  \(r.step.rawValue): \(outcome(r.outcome))" + (r.duration.map { (failed ? " after " : " in ") + duration($0) } ?? ""))
        }
        if let e = s.lastError { out.append("last error: \(sentence(e))" + (s.failedStep.map { " (at \($0.rawValue))" } ?? "")) }
        return out
    }

    /// The first letter up, a full stop at the end.
    static func sentenceCase(_ s: String) -> String {
        guard !s.isEmpty else { return s }
        let up = s.prefix(1).uppercased() + s.dropFirst()
        return up.hasSuffix(".") || up.hasSuffix("?") || up.hasSuffix("!") || up.hasSuffix(")") ? up : up + "."
    }
}

/// What the mark in Home's header and a screen's title shows (D395, its
/// one working line D313): the step and, after 5 s, its seconds; a failure,
/// its reason and when it tries again; Offline when the phone has no
/// network. Nil: nothing to say. Pure: the views draw it, tests read it.
public struct WorkspaceMark: Sendable, Equatable {
    public enum Kind: Sendable, Equatable {
        /// A step runs (the moving line).
        case working
        case failed
        /// The phone has no network (NWPath).
        case offline
    }

    public var kind: Kind
    /// Connecting, Signing in, Loading tiles, Loading the rest; Can't
    /// connect, Can't sign in, Can't load; Offline.
    public var title: String
    /// "7 s", beside the title (its own element), from 5 s on.
    public var seconds: String?
    /// The second line: what the transport does now, or the failure's reason.
    public var detail: String?
    /// What the transport does, short enough for Home's bar (its own element).
    public var brief: String?
    /// "trying again in N s" (its own element, after the detail).
    public var retry: String?

    public init(kind: Kind, title: String, seconds: String? = nil, detail: String? = nil, retry: String? = nil,
                brief: String? = nil) {
        self.brief = brief
        self.kind = kind
        self.title = title
        self.seconds = seconds
        self.detail = detail
        self.retry = retry
    }

    /// `online`: the phone's network (NWPath). `transport`: what the
    /// workspace's transport reports (nil for one that reports nothing — a
    /// direct workspace; nothing here asks which kind it is, D213).
    public static func make(online: Bool, status: RefreshStatus, transport: TransportActivity?, now: Date) -> WorkspaceMark? {
        if !online { return WorkspaceMark(kind: .offline, title: "Offline") }
        if let p = status.shownPhase {
            return WorkspaceMark(kind: .working, title: p.words, seconds: RefreshWords.seconds(since: status.shownSince, now: now),
                                 detail: p == .connecting ? transport?.words : nil,
                                 brief: p == .connecting ? transport?.phase?.brief : nil)
        }
        guard let e = status.lastError else { return nil }
        // the next try: the refresh's own, or the transport's when that comes first (a tunnel's retry that comes up
        // runs the refresh again at once)
        let due = [status.retryAt, transport?.retryAt].compactMap { $0 }.filter { $0 > now }.min()
        return WorkspaceMark(kind: .failed, title: RefreshWords.headline(e, step: status.failedStep), detail: RefreshWords.reason(e),
                             retry: RefreshWords.retryOrNil(at: due, now: now))
    }

    /// One phrase for VoiceOver and the settings row: the elements in order.
    public var spoken: String { [title, seconds, detail, retry].compactMap { $0 }.joined(separator: ", ") }
}
