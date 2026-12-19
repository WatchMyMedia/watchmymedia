import Foundation

/// What `watchmymedia worker` says about itself on its control address
/// (`GET /api/control/status`). The Go, Swift and Windows sides decode one
/// golden file, server/internal/workers/testdata/control-status.json, so
/// they can't drift apart.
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
    /// The H.264 encoder it converts with, such as h264_videotoolbox;
    /// empty until it has tested them.
    var encoder: String
    /// What it converts on; nil for its processor.
    var gpu: String?
    var error: Fault?
    /// The server's version, when it runs a newer release than this one.
    var update: Update?

    /// The server it joins or asks. The program leaves out what it
    /// doesn't know yet, such as the id of a server named by its address.
    struct Server: Decodable, Equatable, Sendable {
        var id: String
        var name: String
        var address: String
        var version: String

        init(id: String, name: String, address: String, version: String) {
            self.id = id
            self.name = name
            self.address = address
            self.version = version
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
            name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
            address = try c.decode(String.self, forKey: .address)
            version = try c.decodeIfPresent(String.self, forKey: .version) ?? ""
        }

        private enum CodingKeys: String, CodingKey { case id, name, address, version }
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
        /// The machine's GPU can't be used.
        case noGPU = "no_gpu"
        /// Nobody approved it within ten minutes; asking again gets a new code.
        case expired
        case unknown

        init(from decoder: Decoder) throws {
            let raw = try decoder.singleValueContainer().decode(String.self)
            self = Fault(rawValue: raw) ?? .unknown
        }
    }

    init(rev: UInt64, state: State, server: Server?, code: String?, expiresAt: Date?, plays: Int, maxPlays: Int,
         measuredPlays: Int, paused: Bool, name: String, encoder: String, gpu: String?, error: Fault?, update: Update?) {
        self.rev = rev
        self.state = state
        self.server = server
        self.code = code
        self.expiresAt = expiresAt
        self.plays = plays
        self.maxPlays = maxPlays
        self.measuredPlays = measuredPlays
        self.paused = paused
        self.name = name
        self.encoder = encoder
        self.gpu = gpu
        self.error = error
        self.update = update
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(rev: try c.decode(UInt64.self, forKey: .rev),
                  state: try c.decode(State.self, forKey: .state),
                  server: try c.decodeIfPresent(Server.self, forKey: .server),
                  code: try c.decodeIfPresent(String.self, forKey: .code),
                  expiresAt: try c.decodeIfPresent(Date.self, forKey: .expiresAt),
                  plays: try c.decode(Int.self, forKey: .plays),
                  maxPlays: try c.decode(Int.self, forKey: .maxPlays),
                  measuredPlays: try c.decode(Int.self, forKey: .measuredPlays),
                  paused: try c.decode(Bool.self, forKey: .paused),
                  name: try c.decode(String.self, forKey: .name),
                  encoder: try c.decodeIfPresent(String.self, forKey: .encoder) ?? "",
                  gpu: try c.decodeIfPresent(String.self, forKey: .gpu),
                  error: try c.decodeIfPresent(Fault.self, forKey: .error),
                  update: try c.decodeIfPresent(Update.self, forKey: .update))
    }

    private enum CodingKeys: String, CodingKey {
        case rev, state, server, code, expiresAt, plays, maxPlays, measuredPlays, paused, name, encoder, gpu, error, update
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
    var paused: Bool?
    var maxPlays: Int?
    var name: String?
}

/// Where the program's control address is, from `<worker dir>/control.json`.
struct WorkerControlFile: Decodable, Equatable, Sendable {
    var address: String
    var token: String

    var baseURL: URL? { WorkerStatus.url(for: address) }
}
