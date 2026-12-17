import Foundation
import XbinCore
import XbinTerm

/// A line run for the person in a shell session of theirs on a tile, one no
/// tab shows (`/ws/term?…&purpose=signin`: xbind marks it so, and it ends
/// with the shell) — the web's `signOutOwn` (agent-signin-own.js): Settings'
/// Sign out of a CLI's own login in the person's home runs the CLI's own
/// logout line there, never a file xbind or the app deletes. What it prints
/// is read for its last line alone and never logged.
@MainActor
enum HiddenShell {
    enum Failure: Error, CustomStringConvertible {
        case refused(Int), closed, timedOut
        var description: String {
            switch self {
            case .refused(let s): return "the shell for the sign-out was refused (\(s))"
            case .closed: return "the shell for the sign-out closed before it finished"
            case .timedOut: return "the sign-out did not finish in a minute"
            }
        }
    }

    /// Runs `line` and resolves with the shell's last printed line once it is gone.
    static func run(_ workspace: WorkspaceModel, tile: String, line: String, timeout: Duration = .seconds(60)) async throws -> String {
        let token = try await workspace.auth.session(replacing: nil).token
        let path = "/ws/term?cwd=" + URLComponent.encode(tile) + "&gpu=none&api=0&purpose=signin"
        return try await withCheckedThrowingContinuation { (cont: CheckedContinuation<String, Error>) in
            let run = Run(cont)
            let t = WebSocketTransport(transport: workspace.transport, path: path, token: token) { [run] e in run.event(e, line: line) }
            run.socket = t
            run.timer = Task { [run] in
                try? await Task.sleep(for: timeout)
                if !Task.isCancelled { run.end(.failure(Failure.timedOut)) }
            }
            t.start()
        }
    }

    /// One run's state: the bytes read, its one ending.
    @MainActor private final class Run {
        var socket: WebSocketTransport?
        var timer: Task<Void, Never>?
        private var cont: CheckedContinuation<String, Error>?
        private var text = ""

        init(_ c: CheckedContinuation<String, Error>) { cont = c }

        func event(_ e: TermTransportEvent, line: String) {
            switch e {
            case .opened: break
            case .message(.binary(let b)):
                text += String(decoding: b, as: UTF8.self)
                if text.utf8.count > 64 << 10 { text = String(text.suffix(16 << 10)) }
            case .message(.text(let s)):
                guard let j = try? JSONValue(parsing: Data(s.utf8)), let op = j["op"]?.stringValue else { return }
                if op == "session" { socket?.send(.binary(Array("\(line); exit\r".utf8))) }
                else if op == "exit" { end(.success(HiddenShell.lastLine(text, ran: line))) }
            case .closed(let why):
                if case .refused(let status, _) = why { end(.failure(Failure.refused(status))) } else { end(.failure(Failure.closed)) }
            }
        }

        func end(_ r: Result<String, Error>) {
            guard let c = cont else { return }
            cont = nil
            timer?.cancel()
            socket?.close()
            socket = nil
            c.resume(with: r)
        }
    }

    /// The last line the command printed, terminal escapes stripped: not the
    /// shell's own "exit" as it goes, nor the echo of the line typed (a shell
    /// in a sandbox says both after the command's output).
    nonisolated static func lastLine(_ s: String, ran line: String = "") -> String {
        let plain = s.replacingOccurrences(of: "\u{1B}\\[[0-9;?]*[A-Za-z]", with: "", options: .regularExpression)
        let typed = "\(line); exit"
        return plain.components(separatedBy: .newlines).map { $0.trimmingCharacters(in: .whitespaces) }
            .last { !$0.isEmpty && $0 != "exit" && !(!line.isEmpty && $0.hasSuffix(typed)) } ?? ""
    }
}
