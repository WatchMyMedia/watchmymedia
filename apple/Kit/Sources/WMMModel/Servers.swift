import Foundation
import Observation

/// A WatchMyMedia server as GET /api/server describes it.
public struct Server: Hashable, Sendable, Codable, Identifiable {
    /// Stable random ID; servers are remembered by it, not by address.
    public var id: String
    public var name: String
    /// Normalised base URL without a trailing slash, such as http://192.168.1.20:27587.
    public var baseURL: URL
    public var version: String
    public var apiLevel: Int
    public var setupRequired: Bool
    /// The server wants a browser check (Cloudflare Turnstile or Google
    /// reCAPTCHA) before a password sign-in, which apps cannot show: sign in
    /// by pairing instead.
    public var turnstile: Bool
    /// Someone has a passkey for the address the app reaches the server at
    /// (API level 36). Passkeys work only in a browser, so the app offers
    /// to sign in through the server's own page.
    public var passkeys: Bool

    public init(id: String, name: String, baseURL: URL, version: String, apiLevel: Int, setupRequired: Bool = false, turnstile: Bool = false, passkeys: Bool = false) {
        self.id = id
        self.name = name
        self.baseURL = baseURL
        self.version = version
        self.apiLevel = apiLevel
        self.setupRequired = setupRequired
        self.turnstile = turnstile
        self.passkeys = passkeys
    }

    private enum CodingKeys: String, CodingKey {
        case id, name, baseURL, version, apiLevel, setupRequired, turnstile, passkeys
    }

    /// A server kept by an older version of the app has no `passkeys`: read
    /// as false until the next look at the server, rather than failing and
    /// forgetting every saved server.
    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decode(String.self, forKey: .name)
        baseURL = try c.decode(URL.self, forKey: .baseURL)
        version = try c.decode(String.self, forKey: .version)
        apiLevel = try c.decode(Int.self, forKey: .apiLevel)
        setupRequired = try c.decode(Bool.self, forKey: .setupRequired)
        turnstile = try c.decode(Bool.self, forKey: .turnstile)
        passkeys = try c.decodeIfPresent(Bool.self, forKey: .passkeys) ?? false
    }

    public var tooOld: Bool { !features.supported }

    /// "192.168.1.20:27587" or "home.example.net": the address without the scheme.
    public var displayAddress: String {
        var s = baseURL.absoluteString
        for prefix in ["https://", "http://"] where s.hasPrefix(prefix) { s.removeFirst(prefix.count) }
        return s
    }
}

/// An IPv4 address such as "192.168.1.20".
public func isIPv4Address(_ host: String) -> Bool {
    let parts = host.split(separator: ".", omittingEmptySubsequences: false)
    return parts.count == 4 && parts.allSatisfy { p in !p.isEmpty && p.count <= 3 && p.allSatisfy(\.isNumber) }
}

/// A host App Transport Security lets the app reach over plain http: an IP
/// address (v4 or v6), a `.local` name or localhost. Other names need https.
public func isLocalNetworkHost(_ host: String) -> Bool {
    let h = host.lowercased()
    return h.hasSuffix(".local") || h == "localhost" || isIPv4Address(h) || h.contains(":")
}

/// A host an Apple TV on the same network should reach, for AirPlay:
/// a private IPv4 address (10/8, 172.16/12, 192.168/16) or
/// a `.local` name. Not a tailnet name or address, loopback, or a public
/// name, which needs the router to loop it back (hairpin NAT).
public func isLANHost(_ host: String) -> Bool {
    let h = host.lowercased()
    if h.hasSuffix(".local") { return true }
    guard isIPv4Address(h) else { return false }
    let octets = h.split(separator: ".").compactMap { Int($0) }
    guard octets.count == 4, octets.allSatisfy({ $0 <= 255 }) else { return false }
    return octets[0] == 10 || (octets[0] == 172 && (16...31).contains(octets[1])) || (octets[0] == 192 && octets[1] == 168)
}

/// A host that only means something at the server's own home: an address of a
/// home network (IPv4 10/8, 172.16/12, 192.168/16 and link-local; IPv6 unique
/// local and link-local), a `.local` name, or a name with no dots. When one
/// doesn't answer, the person is likely somewhere else, and spelling it again
/// won't help. An IPv6 address may be in brackets, as URLs have it.
public func isHomeOnlyHost(_ host: String) -> Bool {
    if isLANHost(host) { return true }
    let h = host.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
    if h.contains(":") {
        // The first group: fc00::/7 is fc and fd, fe80::/10 is fe8 to feb.
        let first = h.split(separator: ":", maxSplits: 1, omittingEmptySubsequences: false).first ?? ""
        guard first.count == 4 else { return h == "::1" }
        return ["fc", "fd", "fe8", "fe9", "fea", "feb"].contains { first.hasPrefix($0) }
    }
    if isIPv4Address(h) { return h.hasPrefix("169.254.") || h.hasPrefix("127.") }
    return !h.isEmpty && !h.contains(".")
}

/// Why a server on this network can't be reached when the person said no to
/// Local Network for this app, worded as the Android app words its
/// equivalent (LocalNetworkGate.kt).
public let localNetworkOffMessage = "Local network access is turned off for WatchMyMedia. To use a server on this network, allow Local Network in Settings."

/// A server found on the local network over Bonjour (`_watchmymedia._tcp`).
public struct DiscoveredServer: Hashable, Sendable, Identifiable {
    public var id: String
    public var name: String
    public var baseURL: URL
    public var version: String
    public var apiLevel: Int

    public init(id: String, name: String, baseURL: URL, version: String, apiLevel: Int) {
        self.id = id
        self.name = name
        self.baseURL = baseURL
        self.version = version
        self.apiLevel = apiLevel
    }
}

/// A server this device has used, with the account signed in on it, if any.
public struct SavedServer: Hashable, Sendable, Codable, Identifiable {
    public var server: Server
    public var userName: String?
    public var signedIn: Bool
    public var lastUsedAt: Date

    public init(server: Server, userName: String?, signedIn: Bool, lastUsedAt: Date) {
        self.server = server
        self.userName = userName
        self.signedIn = signedIn
        self.lastUsedAt = lastUsedAt
    }

    public var id: String { server.id }
}

/// Servers: found on the network, remembered, and the one in use. Methods
/// throw ``APIError`` or ``ServerTooOldError``.
@MainActor
public protocol ServerRepository: AnyObject, Observable {
    /// Servers announcing themselves on this network while discovery runs.
    var discovered: [DiscoveredServer] { get }

    /// Servers used before, most recent first.
    var saved: [SavedServer] { get }

    /// The server in use, or nil before one is chosen.
    var current: SavedServer? { get }

    /// Whether this app may use the local network; false after the person
    /// said no to the system's prompt (discovery then finds nothing).
    var localNetworkDenied: Bool { get }

    /// Whether the person has asked to look for servers on this network on
    /// this device before, kept with its other local settings. The first
    /// browse makes iOS and tvOS ask for local network access, so nothing
    /// browses by itself until this is true; there is no way to ask the
    /// system what the answer was.
    var lookedOnNetwork: Bool { get }

    /// The person asked to look: from now on a screen may browse as it opens.
    func rememberLooked()

    /// Browses the network. The first time on a device the system asks for
    /// local network access, so only a person's own tap starts it until
    /// ``lookedOnNetwork``. Starts and stops are counted: browsing ends when
    /// every start has had its stop.
    func startDiscovery()

    func stopDiscovery()

    /// Looks an address up (GET /api/server) without choosing it. Accepts
    /// "192.168.1.20", "nas.local:27587", "tv.example.net" and what a browser
    /// shows (`https://tv.example.net/login`), and fills in the scheme and the
    /// default port. Throws ``ServerUnreachableError`` when nothing answers.
    func probe(_ address: String) async throws -> Server

    /// Makes `server` the one in use.
    func select(_ server: Server) async throws

    /// The server in use at an address on this network (``isLANHost(_:)``),
    /// for an Apple TV that cannot reach the address in use: its own address
    /// when that is one, else one found over Bonjour that answers GET
    /// /api/server with the same `id`. Browses for a few seconds; nil when
    /// nothing turns up.
    func localAddress() async -> URL?

    /// Forgets a remembered server and its sign-in.
    func forget(serverID: String) async

    /// Asks the server in use who it is again (GET /api/server), so its
    /// version and API level follow an upgrade; quiet when it cannot be reached.
    func refreshCurrent() async

    /// Whether the server in use answered the last ``refreshCurrent()``: nil
    /// before one has, or for a server since chosen. The check gives up within
    /// seconds, so a screen can show what works offline (the offline Home)
    /// before its own request times out.
    var reachable: Bool? { get }
}

extension ServerRepository {
    public var reachable: Bool? { nil }
}
