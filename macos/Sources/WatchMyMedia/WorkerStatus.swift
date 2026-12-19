import Foundation

/// What `watchmymedia worker` says about itself on its control address
/// (`GET /api/control/status`). The Go, Swift and Windows sides decode the
/// same golden files in server/internal/workers/testdata (one with every
/// field, one with only those always sent), so they can't drift apart.
struct WorkerStatus: Decodable, Equatable, Sendable {
    /// Goes up each time anything here changes; a long poll waits for it.
    var rev: UInt64
    var state: State
    var server: Server?
    /// The code an admin approves, while the program waits for one.
    var code: String?
    var expiresAt: Date?
    var plays: Int
    /// The limit set on either side; 0 takes what the machine measured.
    var maxPlays: Int
    var measuredPlays: Int
    var paused: Bool
    /// What the server lists the machine as.
    var name: String
    /// ffmpeg's id for the H.264 encoder it converts with, such as
    /// h264_videotoolbox: for the log, not for display. Nil until it has
    /// tested.
    var encoder: String?
    /// The graphics card's name as the system reports it; nil when it
    /// converts on its processor.
    var gpu: String?
    var error: Fault?
    /// The server's version, when it runs a newer release than this one.
    var update: Update?
    /// Turned away: when it may ask again. Busy: when it asks again by
    /// itself.
    var retryAt: Date?
    /// With `duplicate`: the other address the server sees this machine's
    /// approval from.
    var duplicateFrom: String?
    /// Keep awake while plugged in, as the program keeps it: true, or
    /// absent when off. Only the program run before anyone logs in acts
    /// on it; the app holds the Mac awake for its own.
    var keepAwake: Bool?
    /// The servers announced on the network, as the program last saw them.
    var servers: [Server]?

    /// While it looks for the server it follows by id, the announcements of
    /// that id when there are two or more: another machine may pose as the
    /// server, so the program joins none of them until it's told which.
    var twins: [Server] {
        guard state == .finding, let id = server?.id, !id.isEmpty else { return [] }
        let same = (servers ?? []).filter { $0.id == id }
        return same.count > 1 ? same : []
    }

    /// The server it joins or asks. The program leaves out what it
    /// doesn't know yet, such as the id of a server named by its address.
    struct Server: Decodable, Equatable, Sendable {
        var id: String?
        var name: String?
        var address: String
        var version: String?
    }

    struct Update: Decodable, Equatable, Sendable {
        var version: String
    }

    enum State: String, Decodable, Equatable, Sendable, CaseIterable {
        case finding, asking, waiting
        case turnedAway = "turned_away"
        case testing, joined, paused
        case needsUpdate = "needs_update"
        case unreachable, removed, stopping
        /// A state from a newer program than this app knows.
        case unknown

        init(from decoder: Decoder) throws {
            let raw = try decoder.singleValueContainer().decode(String.self)
            self = State(rawValue: raw) ?? .unknown
        }
    }

    /// The faults setup draws, each with its fix.
    enum Fault: String, Decodable, Equatable, Sendable, CaseIterable {
        /// The server lets in only machines on its own network.
        case notLocal = "not_local"
        /// The server didn't answer.
        case noAnswer = "no_answer"
        /// Five machines are already waiting to be approved.
        case busy
        /// The server runs another version.
        case version
        /// It would convert on its processor, which the server holds until an
        /// admin allows it; Test Again retests the graphics card.
        case noGPU = "no_gpu"
        /// Nobody approved it within ten minutes; asking again gets a new code.
        case expired
        /// The server no longer knows this machine, or answers with another
        /// key: the state is removed, and asking again asks afresh.
        case serverChanged = "server_changed"
        /// Another copy of this machine's key has joined, from another address.
        case duplicate
        /// It reached the server through a proxy on the server's own machine.
        case proxied
        /// Leaving forgot the key here, but the server couldn't be told.
        case leftOffline = "left_offline"
        case unknown

        init(from decoder: Decoder) throws {
            let raw = try decoder.singleValueContainer().decode(String.self)
            self = Fault(rawValue: raw) ?? .unknown
        }
    }

    /// How many plays it takes at once: the limit set, else what it measured.
    var limit: Int { maxPlays > 0 ? maxPlays : measuredPlays }

    /// The server's own address, as a URL a browser opens.
    var serverURL: URL? { server.flatMap { WorkerStatus.url(for: $0.address) } }

    /// An address given with or without its scheme.
    static func url(for address: String) -> URL? {
        let trimmed = address.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty else { return nil }
        return URL(string: trimmed.contains("://") ? trimmed : "http://" + trimmed)
    }
}

/// A change to the settings both sides keep (`POST /api/control/settings`).
/// What is nil is left as it is.
struct WorkerSettingsChange: Encodable, Equatable, Sendable {
    /// Plays at once, as the server's page takes it: 0 is automatic.
    static let maxPlaysRange = 0...64

    var paused: Bool?
    var maxPlays: Int?
    var name: String?
    /// Only for the program run before anyone logs in, which keeps the
    /// Mac awake itself.
    var keepAwake: Bool?

    /// What `status` says, for a program that takes over from another.
    init(keeping status: WorkerStatus) {
        self.init(paused: status.paused, maxPlays: status.maxPlays, name: status.name)
    }

    init(paused: Bool? = nil, maxPlays: Int? = nil, name: String? = nil, keepAwake: Bool? = nil) {
        self.paused = paused
        self.maxPlays = maxPlays
        self.name = name
        self.keepAwake = keepAwake
    }

    func with(keepAwake: Bool) -> WorkerSettingsChange {
        var change = self
        change.keepAwake = keepAwake
        return change
    }

    /// Only what `status` doesn't say already; nil when that is nothing.
    func differing(from status: WorkerStatus) -> WorkerSettingsChange? {
        let change = WorkerSettingsChange(paused: paused == status.paused ? nil : paused,
                                          maxPlays: maxPlays == status.maxPlays ? nil : maxPlays,
                                          name: name == status.name ? nil : name,
                                          keepAwake: keepAwake.flatMap { $0 == (status.keepAwake ?? false) ? nil : $0 })
        return change == WorkerSettingsChange() ? nil : change
    }
}

/// Where the program's control address is, from `<worker dir>/control.json`.
struct WorkerControlFile: Decodable, Equatable, Sendable {
    var address: String
    var token: String

    /// The program's address: plain http on this Mac's loopback, and
    /// nothing else, whatever the file says.
    var baseURL: URL? {
        guard let url = WorkerStatus.url(for: address), url.scheme == "http",
              let host = url.host, Self.isLoopback(host) else { return nil }
        return url
    }

    /// 127.0.0.0/8 or ::1, written as numbers: a name could resolve
    /// anywhere.
    static func isLoopback(_ host: String) -> Bool {
        let host = host.trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
        var v4 = in_addr()
        if inet_pton(AF_INET, host, &v4) == 1 { return UInt32(bigEndian: v4.s_addr) >> 24 == 127 }
        var v6 = in6_addr()
        guard inet_pton(AF_INET6, host, &v6) == 1 else { return false }
        return withUnsafeBytes(of: &v6) { Array($0) } == Array(repeating: 0, count: 15) + [1]
    }
}
