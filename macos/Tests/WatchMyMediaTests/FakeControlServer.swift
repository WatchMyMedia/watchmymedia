import Foundation
import Network
@testable import WatchMyMedia

/// The worker program's status as a fake sends it, with the fields the program's
/// control address gives.
struct FakeStatus: Encodable {
    struct Server: Encodable {
        var id = "srv-robin"
        var name = "Robin's server"
        var address = "http://192.0.2.10:27587"
        var version = "3.3.0"
    }

    struct Update: Encodable {
        var version: String
        var state: String?
        var error: String?
        var detail: String?
        var retryAt: String?
    }

    var rev: UInt64 = 1
    var state = "finding"
    var server: Server?
    var code: String?
    var expiresAt: String?
    var plays = 0
    var maxPlays = 0
    var measuredPlays = 7
    var paused = false
    var name = "Robin's Mac mini"
    var encoder: String? = "h264_videotoolbox"
    var gpu: String? = "Apple M4"
    var retryAt: String?
    var duplicateFrom: String?
    var keepAwake: Bool?
    var error: String?
    var update: Update?
    var servers: [Server]?
    /// False, or left out when on.
    var autoUpdate: Bool?
    /// The waiting request's id.
    var request: String?
}

/// A stand-in for the worker program's control address on loopback: it
/// checks the token, holds a status request until `rev` differs from the
/// one asked after (up to `hold`), and records what it was sent.
final class FakeControlServer: @unchecked Sendable {
    let token: String
    var hold: TimeInterval = 25
    private let queue = DispatchQueue(label: "fake-control")
    private let listener: NWListener
    private var status: FakeStatus
    private var held: [(after: UInt64, connection: NWConnection)] = []
    private var connections: [NWConnection] = []
    private var log: [(method: String, path: String, body: String)] = []

    init(status: FakeStatus = FakeStatus(), token: String = UUID().uuidString) throws {
        self.status = status
        self.token = token
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
        listener = try NWListener(using: parameters)
    }

    var port: UInt16 { listener.port?.rawValue ?? 0 }
    var file: WorkerControlFile { WorkerControlFile(address: "127.0.0.1:\(port)", token: token) }

    /// Starts listening; returns once the port is known.
    func start() async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            // Handled on `queue`, once: the handler goes as it answers.
            listener.stateUpdateHandler = { [listener] state in
                switch state {
                case .ready:
                    listener.stateUpdateHandler = nil
                    continuation.resume()
                case .failed(let error):
                    listener.stateUpdateHandler = nil
                    continuation.resume(throwing: error)
                default:
                    break
                }
            }
            listener.newConnectionHandler = { [weak self] connection in self?.accept(connection) }
            listener.start(queue: queue)
        }
    }

    func stop() {
        queue.sync {
            listener.cancel()
            for connection in connections { connection.cancel() }
            connections.removeAll()
            held.removeAll()
        }
    }

    /// Writes control.json for this server into `folder`, as the program
    /// does when it starts.
    func writeControlFile(into folder: URL) throws {
        let json = #"{"address":"127.0.0.1:\#(port)","token":"\#(token)"}"#
        try Data(json.utf8).write(to: folder.appendingPathComponent("control.json"), options: .atomic)
    }

    /// Changes the status: its rev goes up and held requests are answered.
    func update(_ change: (inout FakeStatus) -> Void) {
        queue.sync { apply(change) }
    }

    var current: FakeStatus { queue.sync { status } }

    /// The error Leave answers with, such as left_offline when the server
    /// couldn't be told.
    var leaveError: String? {
        get { queue.sync { leaveErrorOnQueue } }
        set { queue.sync { leaveErrorOnQueue = newValue } }
    }
    private var leaveErrorOnQueue: String?

    /// Refuses a change of server, as a program that couldn't take it.
    var refuseServer: Bool {
        get { queue.sync { refuseServerOnQueue } }
        set { queue.sync { refuseServerOnQueue = newValue } }
    }
    private var refuseServerOnQueue = false

    /// Takes a change of server and closes the connection without an
    /// answer, as one the app stopped waiting for: with `takes`, the
    /// status then follows that server, as the program that took it.
    /// Leave's status goes out this long before its answer, as the real
    /// program's can.
    var leaveAnswersAfter: Double {
        get { queue.sync { leaveAnswersAfterOnQueue } }
        set { queue.sync { leaveAnswersAfterOnQueue = newValue } }
    }
    private var leaveAnswersAfterOnQueue = 0.0

    var loseServerAnswer: (takes: Bool, server: FakeStatus.Server)? {
        get { queue.sync { loseServerAnswerOnQueue } }
        set { queue.sync { loseServerAnswerOnQueue = newValue } }
    }
    private var loseServerAnswerOnQueue: (takes: Bool, server: FakeStatus.Server)?

    /// Leave answers 200 with no body, as no program should.
    var leaveSaysNothing: Bool {
        get { queue.sync { leaveSaysNothingOnQueue } }
        set { queue.sync { leaveSaysNothingOnQueue = newValue } }
    }
    private var leaveSaysNothingOnQueue = false

    /// Sends every request on to this address, as something else
    /// listening on the program's port might.
    var redirect: String? {
        get { queue.sync { redirectOnQueue } }
        set { queue.sync { redirectOnQueue = newValue } }
    }
    private var redirectOnQueue: String?

    /// The grant the server's page gave for this program's request: only
    /// it redeems, as the program redeems only its own request's.
    var grant: ApprovalGrant? {
        get { queue.sync { grantOnQueue } }
        set { queue.sync { grantOnQueue = newValue } }
    }
    private var grantOnQueue: ApprovalGrant?

    /// Names another machine on the server has: a rename to one is
    /// refused, as the program refuses it (409 name_taken).
    var takenNames: Set<String> {
        get { queue.sync { takenNamesOnQueue } }
        set { queue.sync { takenNamesOnQueue = newValue } }
    }
    private var takenNamesOnQueue: Set<String> = []

    /// How long a settings change waits to be answered, as a program on a
    /// busy Mac might: the change itself is made at once.
    var settingsReplyDelay: TimeInterval {
        get { queue.sync { settingsReplyDelayOnQueue } }
        set { queue.sync { settingsReplyDelayOnQueue = newValue } }
    }
    private var settingsReplyDelayOnQueue: TimeInterval = 0

    /// Settings changes answered so far.
    var settingsAnswered: Int { queue.sync { settingsAnsweredOnQueue } }
    private var settingsAnsweredOnQueue = 0

    /// The requests so far, as "METHOD /path body".
    var requests: [String] {
        queue.sync { log.map { "\($0.method) \($0.path)\($0.body.isEmpty ? "" : " " + $0.body)" } }
    }

    var heldCount: Int { queue.sync { held.count } }

    // MARK: HTTP

    private func accept(_ connection: NWConnection) {
        connections.append(connection)
        connection.stateUpdateHandler = { [weak self, weak connection] state in
            guard let self, let connection else { return }
            if case .cancelled = state { self.forget(connection) }
            if case .failed = state { self.forget(connection) }
        }
        connection.start(queue: queue)
        read(connection, Data())
    }

    private func forget(_ connection: NWConnection) {
        held.removeAll { $0.connection === connection }
        connections.removeAll { $0 === connection }
    }

    private func read(_ connection: NWConnection, _ buffer: Data) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: 65536) { [weak self] data, _, complete, error in
            guard let self else { return }
            var buffer = buffer
            if let data { buffer.append(data) }
            if let request = Self.parse(buffer) {
                self.handle(connection, request)
            } else if !complete, error == nil {
                self.read(connection, buffer)
            } else {
                connection.cancel()
            }
        }
    }

    private struct Request {
        var method: String
        var path: String
        var query: [String: String]
        var headers: [String: String]
        var body: Data
    }

    private static func parse(_ data: Data) -> Request? {
        guard let end = data.range(of: Data("\r\n\r\n".utf8)) else { return nil }
        let head = String(decoding: data[..<end.lowerBound], as: UTF8.self).components(separatedBy: "\r\n")
        let line = head[0].split(separator: " ")
        guard line.count >= 2 else { return nil }
        var headers: [String: String] = [:]
        for header in head.dropFirst() {
            let parts = header.split(separator: ":", maxSplits: 1)
            if parts.count == 2 { headers[parts[0].lowercased()] = parts[1].trimmingCharacters(in: .whitespaces) }
        }
        let length = Int(headers["content-length"] ?? "0") ?? 0
        let body = data[end.upperBound...]
        guard body.count >= length else { return nil }
        let target = URLComponents(string: String(line[1]))
        var query: [String: String] = [:]
        for item in target?.queryItems ?? [] { query[item.name] = item.value }
        return Request(method: String(line[0]), path: target?.path ?? String(line[1]), query: query, headers: headers, body: Data(body.prefix(length)))
    }

    private func handle(_ connection: NWConnection, _ request: Request) {
        log.append((request.method, request.path, String(decoding: request.body, as: UTF8.self)))
        if let redirect = redirectOnQueue {
            reply(connection, 307, Data(), location: redirect)
            return
        }
        guard request.headers["authorization"] == "Bearer \(token)" else {
            reply(connection, 401, Data(#"{"error":"token"}"#.utf8))
            return
        }
        switch (request.method, request.path) {
        case ("GET", "/api/control/status"):
            if let after = request.query["after"].flatMap(UInt64.init), after == status.rev {
                held.append((after, connection))
                // The client closing its end lets go of the request, as
                // the program's server does when the app cancels a poll.
                connection.receive(minimumIncompleteLength: 1, maximumLength: 1) { [weak self] _, _, complete, error in
                    guard complete || error != nil else { return }
                    self?.forget(connection)
                    connection.cancel()
                }
                queue.asyncAfter(deadline: .now() + hold) { [weak self] in
                    guard let self, self.held.contains(where: { $0.connection === connection }) else { return }
                    self.held.removeAll { $0.connection === connection }
                    self.reply(connection, 200, self.statusBody())
                }
            } else {
                reply(connection, 200, statusBody())
            }
        case ("POST", "/api/control/settings"):
            if let change = try? JSONSerialization.jsonObject(with: request.body) as? [String: Any],
               let name = change["name"] as? String, takenNamesOnQueue.contains(name) {
                reply(connection, 409, Data(#"{"error":"name_taken"}"#.utf8))
                return
            }
            apply { status in
                guard let change = try? JSONSerialization.jsonObject(with: request.body) as? [String: Any] else { return }
                if let paused = change["paused"] as? Bool { status.paused = paused; status.state = paused ? "paused" : "joined" }
                if let max = change["maxPlays"] as? Int { status.maxPlays = max }
                if let name = change["name"] as? String { status.name = name }
                // True, or left out when off, as the program reports it.
                if let awake = change["keepAwake"] as? Bool { status.keepAwake = awake ? true : nil }
                // False, or left out when on.
                if let auto = change["autoUpdate"] as? Bool { status.autoUpdate = auto ? nil : false }
            }
            let body = statusBody()
            let answer = { [self] in
                reply(connection, 200, body)
                settingsAnsweredOnQueue += 1
            }
            if settingsReplyDelayOnQueue > 0 {
                queue.asyncAfter(deadline: .now() + settingsReplyDelayOnQueue, execute: answer)
            } else {
                answer()
            }
        case ("POST", "/api/control/redeem"):
            // Its own request's grant joins it; another's is not_mine.
            if let body = try? JSONSerialization.jsonObject(with: request.body) as? [String: String],
               body["request"] == grantOnQueue?.request, body["grant"] == grantOnQueue?.grant {
                changed(connection) { $0.state = "testing"; $0.code = nil }
            } else {
                reply(connection, 409, Data(#"{"error":"not_mine"}"#.utf8))
            }
        case ("POST", "/api/control/server") where loseServerAnswerOnQueue != nil:
            let lost = loseServerAnswerOnQueue!
            connection.cancel()
            queue.asyncAfter(deadline: .now() + 0.2) { [self] in
                apply { status in
                    if lost.takes { status.server = lost.server; status.state = "asking"; status.code = "K7QX" }
                    else { status.state = "joined" }
                }
            }
        case ("POST", "/api/control/server") where refuseServerOnQueue:
            reply(connection, 500, Data(#"{"error":"failed"}"#.utf8))
        case ("POST", "/api/control/server"), ("POST", "/api/control/ask-again"):
            reply(connection, 200, statusBody())
        case ("POST", "/api/control/retest"):
            changed(connection) { $0.state = "testing"; $0.error = nil }
        case ("POST", "/api/control/leave"):
            // It forgets the server and its key, and looks for another.
            let error = leaveErrorOnQueue
            if leaveSaysNothingOnQueue {
                apply { $0.state = "finding"; $0.server = nil; $0.code = nil; $0.plays = 0; $0.error = error }
                reply(connection, 200, Data())
                return
            }
            apply { $0.state = "finding"; $0.server = nil; $0.code = nil; $0.plays = 0; $0.error = error }
            let body = statusBody()
            queue.asyncAfter(deadline: .now() + leaveAnswersAfterOnQueue) { self.reply(connection, 200, body) }
        default:
            reply(connection, 404, Data())
        }
    }

    /// Changes the status, on `queue`, and answers the held polls with it.
    private func apply(_ change: (inout FakeStatus) -> Void) {
        change(&status)
        status.rev += 1
        let waiting = held
        held.removeAll()
        for request in waiting { reply(request.connection, 200, statusBody()) }
    }

    /// A request that changes the status, answered with it as the program does.
    private func changed(_ connection: NWConnection, _ change: (inout FakeStatus) -> Void) {
        apply(change)
        reply(connection, 200, statusBody())
    }

    private func statusBody() -> Data {
        (try? JSONEncoder().encode(status)) ?? Data()
    }

    private func reply(_ connection: NWConnection, _ code: Int, _ body: Data, location: String? = nil) {
        var head = "HTTP/1.1 \(code) \(code == 200 ? "OK" : "Status")\r\n"
        if let location { head += "Location: \(location)\r\n" }
        head += "Content-Type: application/json\r\nContent-Length: \(body.count)\r\nConnection: close\r\n\r\n"
        connection.send(content: Data(head.utf8) + body, completion: .contentProcessed { _ in connection.cancel() })
    }
}
