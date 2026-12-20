import Foundation

/// The worker program's control address, which only this Mac reaches: the
/// program writes it to `<worker dir>/control.json` with a token, and
/// answers on loopback with `Authorization: Bearer <token>`.
struct WorkerControl: Sendable {
    let file: WorkerControlFile
    let base: URL
    let session: URLSession

    enum Failure: Error, Equatable {
        case badAddress
        /// The address answered with this status.
        case status(Int)
    }

    /// The session the app talks to the program with: nothing kept between
    /// requests, and no proxy, so the token goes only to loopback.
    static let session: URLSession = URLSession(configuration: configuration)

    static var configuration: URLSessionConfiguration {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.connectionProxyDictionary = [
            kCFNetworkProxiesHTTPEnable as String: false,
            kCFNetworkProxiesHTTPSEnable as String: false,
            kCFNetworkProxiesSOCKSEnable as String: false,
            kCFNetworkProxiesProxyAutoConfigEnable as String: false,
            kCFNetworkProxiesProxyAutoDiscoveryEnable as String: false,
        ]
        configuration.urlCache = nil
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.urlCredentialStorage = nil
        return configuration
    }

    /// How long the program gives the server to hear that it leaves.
    static let programLeaveWait: TimeInterval = 15
    /// Longer than that, so the app hears whether the server was told.
    static let leaveTimeout: TimeInterval = programLeaveWait * 2

    init(file: WorkerControlFile, session: URLSession) throws {
        guard let base = file.baseURL else { throw Failure.badAddress }
        self.file = file
        self.base = base
        self.session = session
    }

    /// The status, once its `rev` differs from `rev`: the program holds the
    /// request up to 25 s until something changes. With no `rev` it
    /// answers at once.
    func status(after rev: UInt64?) async throws -> WorkerStatus {
        var components = URLComponents(url: base.appendingPathComponent("api/control/status"), resolvingAgainstBaseURL: false)!
        if let rev {
            components.queryItems = [URLQueryItem(name: "after", value: String(rev))]
        }
        var request = URLRequest(url: components.url!)
        request.timeoutInterval = 40
        return try await send(request)
    }

    /// Changes what the server keeps for this machine, as the server's page
    /// does; the reply is the status after it.
    func change(_ settings: WorkerSettingsChange) async throws -> WorkerStatus {
        try await send(post("api/control/settings", settings))
    }

    /// Turns the request away and asks again, for a new code. As a new
    /// machine, it first makes a new key and machine id, for one whose
    /// approval another machine uses too.
    func askAgain(newMachine: Bool = false) async throws {
        if newMachine {
            try await sendIgnoringReply(post("api/control/ask-again", NewMachine()))
        } else {
            try await sendIgnoringReply(post("api/control/ask-again", Empty()))
        }
    }

    private struct NewMachine: Encodable {
        var newMachine = true
    }

    /// Follows another server, by its id from the network or an address
    /// typed: it leaves the one it followed, then asks this one to join.
    func follow(id: String?, address: String?) async throws {
        try await sendIgnoringReply(followRequest(id: id, address: address))
    }

    /// As long as Leave's wait: the program first tells the server it
    /// follows that it leaves, for up to `programLeaveWait`.
    func followRequest(id: String?, address: String?) throws -> URLRequest {
        var request = try post("api/control/server", Follow(id: id, address: address))
        request.timeoutInterval = Self.leaveTimeout
        return request
    }

    /// Hands the program the grant the server's approval page gave for its
    /// request, which it redeems for its key at once rather than at its
    /// next look. The program refuses a grant for another request.
    func redeem(_ grant: ApprovalGrant) async throws {
        try await sendIgnoringReply(post("api/control/redeem", grant))
    }

    /// Tests the video engine again, as Test Again asks.
    func retest() async throws -> WorkerStatus {
        try await send(post("api/control/retest", Empty()))
    }

    /// Leaves the server: it forgets this machine and revokes its key, and
    /// the program goes back to finding one.
    /// The status it answers with, back to finding; nil from a program
    /// that answers with none.
    func leave() async throws -> WorkerStatus? {
        let data = try await sendIgnoringReply(leaveRequest())
        return try? JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: data)
    }

    func leaveRequest() throws -> URLRequest {
        var request = try post("api/control/leave", Empty())
        request.timeoutInterval = Self.leaveTimeout
        return request
    }

    private struct Empty: Encodable {}

    private struct Follow: Encodable {
        var id: String?
        var address: String?
    }

    private func post(_ path: String, _ body: some Encodable) throws -> URLRequest {
        var request = URLRequest(url: base.appendingPathComponent(path))
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        request.httpBody = try encoder.encode(body)
        request.timeoutInterval = 15
        return request
    }

    private func send(_ request: URLRequest) async throws -> WorkerStatus {
        let data = try await sendIgnoringReply(request)
        return try JSONDecoder.watchMyMedia.decode(WorkerStatus.self, from: data)
    }

    @discardableResult
    private func sendIgnoringReply(_ request: URLRequest) async throws -> Data {
        var request = request
        request.setValue("Bearer \(file.token)", forHTTPHeaderField: "Authorization")
        let (data, response) = try await session.data(for: request, delegate: NoRedirects.shared)
        let code = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(code) else { throw Failure.status(code) }
        return data
    }

    /// Reads control.json; nil while it is missing or half written.
    static func read(from folder: URL) -> WorkerControlFile? {
        guard let data = try? Data(contentsOf: folder.appendingPathComponent("control.json")) else { return nil }
        return try? JSONDecoder().decode(WorkerControlFile.self, from: data)
    }
}

/// Follows no redirect: the token is for the program alone.
final class NoRedirects: NSObject, URLSessionTaskDelegate, Sendable {
    static let shared = NoRedirects()

    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest) async -> URLRequest? {
        nil
    }
}

/// Wakes whoever waits on it, or the next to wait when nobody does yet.
@MainActor
final class Wakeup {
    private var fired = false
    private var waiters: [UUID: CheckedContinuation<Bool, Never>] = [:]

    func fire() {
        guard !waiters.isEmpty else {
            fired = true
            return
        }
        let waiting = waiters.values
        waiters.removeAll()
        for waiter in waiting { waiter.resume(returning: true) }
    }

    /// True when woken within `time`, false when the time ran out or the
    /// task was cancelled.
    func wait(upTo time: Duration) async -> Bool {
        if fired {
            fired = false
            return true
        }
        let id = UUID()
        return await withTaskCancellationHandler {
            await withCheckedContinuation { continuation in
                waiters[id] = continuation
                Task { @MainActor [weak self] in
                    try? await Task.sleep(for: time)
                    self?.end(id)
                }
            }
        } onCancel: {
            Task { @MainActor [weak self] in self?.end(id) }
        }
    }

    private func end(_ id: UUID) {
        waiters.removeValue(forKey: id)?.resume(returning: false)
    }
}

/// Wakes on every change to a folder's entries, as when the worker program
/// writes control.json, from the file system's own events.
@MainActor
final class FolderWatch {
    private let folder: URL
    private var source: DispatchSourceFileSystemObject?
    private var cancelled = false
    private let wakeup = Wakeup()

    init(_ folder: URL) {
        self.folder = folder
        open()
    }

    /// Watches the folder once it exists: one made after the watch began,
    /// as the service's is, is watched from then on.
    private func open() {
        guard source == nil, !cancelled else { return }
        let descriptor = Darwin.open(folder.path, O_EVTONLY)
        guard descriptor >= 0 else { return }
        let source = DispatchSource.makeFileSystemObjectSource(fileDescriptor: descriptor, eventMask: [.write, .rename, .delete], queue: .main)
        source.setCancelHandler { close(descriptor) }
        self.source = source
        source.setEventHandler { [weak self, weak source] in
            MainActor.assumeIsolated {
                guard let self, let source else { return }
                // The folder itself was moved or deleted, as when it's
                // replaced: the one at its path is watched next.
                if !source.data.isDisjoint(with: [.rename, .delete]) {
                    source.cancel()
                    if self.source === source { self.source = nil }
                }
                self.wakeup.fire()
            }
        }
        source.resume()
    }

    /// Waits for the folder to change, or `time` at most: a file written in
    /// place, not renamed into it, may change nothing the folder sees.
    /// True when it changed.
    @discardableResult
    func next(orAfter time: Duration) async -> Bool {
        open()
        return await wakeup.wait(upTo: time)
    }

    func cancel() {
        cancelled = true
        source?.cancel()
    }
}
