import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
import XbinCore

/// The one request the notification extension makes (D438; native/spec/
/// push.md §2.4): a picture, from the workspace's own address, by a link that
/// is its own credential. A GET that says nothing of the phone's — no
/// session, no cookie, no cache —, follows no redirect, is ended the moment
/// its answer can't be a picture or grows past its bound, and takes no longer
/// than its time. Foundation alone: native/tools/app-check runs it on Linux
/// against a server that does all of these.
enum NoticeFetch {
    static func get(_ url: URL, limit: Double = NoticePicture.limit) async -> Result<Data, NoticePicture.WhyError> {
        let c = URLSessionConfiguration.ephemeral
        c.httpCookieStorage = nil
        c.httpShouldSetCookies = false
        c.httpCookieAcceptPolicy = .never
        c.urlCredentialStorage = nil
        c.urlCache = nil
        c.timeoutIntervalForRequest = limit
        c.timeoutIntervalForResource = limit
        #if canImport(Darwin)
        c.waitsForConnectivity = false
        #endif
        let one = One()
        let session = URLSession(configuration: c, delegate: one, delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        return await withTaskCancellationHandler {
            await withCheckedContinuation { k in one.start(session.dataTask(with: URLRequest(url: url)), limit: limit, k) }
        } onCancel: { one.end(.failure(.init(.time))) }
    }

    /// One request's delegate, answered once.
    private final class One: NSObject, URLSessionDataDelegate, @unchecked Sendable {
        private let lock = NSLock()
        private var waiter: CheckedContinuation<Result<Data, NoticePicture.WhyError>, Never>?
        private var over = false
        private var task: URLSessionDataTask?
        private var data = Data()

        func start(_ t: URLSessionDataTask, limit: Double, _ k: CheckedContinuation<Result<Data, NoticePicture.WhyError>, Never>) {
            let late = lock.withLock { () -> Bool in
                if !over { waiter = k; task = t }
                return over
            }
            if late { return k.resume(returning: .failure(.init(.time))) }
            t.resume()
            // (its own clock as well: the bound is the notification's, whatever the session makes of a trickle)
            DispatchQueue.global().asyncAfter(deadline: .now() + limit) { [self] in end(.failure(.init(.time))) }
        }

        func end(_ r: Result<Data, NoticePicture.WhyError>) {
            let (k, t) = lock.withLock { () -> (CheckedContinuation<Result<Data, NoticePicture.WhyError>, Never>?, URLSessionDataTask?) in
                defer { waiter = nil; task = nil; over = true }
                return (waiter, task)
            }
            t?.cancel()
            k?.resume(returning: r)
        }

        func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                        newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void) {
            completionHandler(nil) // (the redirect is the answer then, and is refused as one)
        }

        func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive response: URLResponse,
                        completionHandler: @escaping @Sendable (URLSession.ResponseDisposition) -> Void) {
            let h = response as? HTTPURLResponse
            let why = NoticePicture.refusal(status: h?.statusCode ?? 0, type: h?.value(forHTTPHeaderField: "Content-Type") ?? "", length: h?.expectedContentLength)
            completionHandler(why == nil ? .allow : .cancel)
            if let why { end(.failure(.init(why))) }
        }

        func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive d: Data) {
            let large = lock.withLock { () -> Bool in
                guard data.count + d.count <= NoticePicture.maxBytes else { return true }
                data.append(d)
                return false
            }
            if large { end(.failure(.init(.size))) }
        }

        func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: (any Error)?) {
            if let error { return end(.failure(.init((error as? URLError)?.code == .timedOut ? .time : .offline))) }
            let d = lock.withLock { data }
            end(NoticePicture.refusal(d).map { .failure(.init($0)) } ?? .success(d))
        }
    }
}
