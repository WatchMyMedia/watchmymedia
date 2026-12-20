import Foundation
import Network
import Observation

/// A WatchMyMedia server announcing itself on the network.
struct FoundServer: Identifiable, Equatable, Sendable {
    /// The announcement's own name, which no other on the network has. Two
    /// servers may announce one id (a copied database): both are listed,
    /// told apart by their addresses.
    var id: String
    /// The server's stable id, from its TXT record.
    var serverID: String
    /// Its name, which is the service's as it prints.
    var name: String
    var address: URL
    var version: String
    /// What the server runs on, such as Mac Studio, from its TXT `model`;
    /// empty from a server that doesn't say.
    var model: String = ""

    /// The address as a list shows it: the host alone, with the port when
    /// it isn't the default.
    var shownAddress: String {
        guard let host = address.host else { return address.absoluteString }
        return address.port.map { $0 == 27587 ? host : "\(host):\($0)" } ?? host
    }

    /// The line under its name: what it runs on and where, as Wi-Fi's list
    /// would say it.
    var detail: String {
        model.isEmpty ? shownAddress : "\(model) · \(shownAddress)"
    }

    var chosen: ChosenServer { ChosenServer(id: serverID, name: name, address: address.absoluteString) }
}

/// Versions, compared as the releases number them ("v3.2.3", "3.3.0").
enum Versions {
    /// -1, 0 or 1 as `a` is older, the same or newer, in semantic version
    /// order: a pre-release comes before its release, so 3.3.0-beta.1 is
    /// older than 3.3.0. Nil when either isn't a release's number (a
    /// development build).
    static func compare(_ a: String, _ b: String) -> Int? {
        guard let x = parse(a), let y = parse(b) else { return nil }
        for i in 0..<max(x.numbers.count, y.numbers.count) {
            let l = i < x.numbers.count ? x.numbers[i] : 0, r = i < y.numbers.count ? y.numbers[i] : 0
            if l != r { return l < r ? -1 : 1 }
        }
        switch (x.pre.isEmpty, y.pre.isEmpty) {
        case (true, true): return 0
        case (true, false): return 1
        case (false, true): return -1
        case (false, false): break
        }
        for (l, r) in zip(x.pre, y.pre) where l != r {
            switch (Int(l), Int(r)) {
            case let (m?, n?): return m < n ? -1 : 1
            // Numbers come before words.
            case (_?, nil): return -1
            case (nil, _?): return 1
            case (nil, nil): return l < r ? -1 : 1
            }
        }
        return x.pre.count == y.pre.count ? 0 : x.pre.count < y.pre.count ? -1 : 1
    }

    /// The very same release, its pre-release included: 3.3.0-beta.1 isn't
    /// 3.3.0.
    static func same(_ a: String, _ b: String) -> Bool {
        compare(a, b) == 0
    }

    private static func parse(_ version: String) -> (numbers: [Int], pre: [String])? {
        var v = version.trimmingCharacters(in: .whitespaces)
        if v.hasPrefix("v") { v.removeFirst() }
        // Build metadata, after +, doesn't count.
        if let plus = v.firstIndex(of: "+") { v = String(v[..<plus]) }
        let core = v.prefix { $0.isNumber || $0 == "." }
        let numbers = core.split(separator: ".").compactMap { Int($0) }
        guard !numbers.isEmpty else { return nil }
        var rest = v.dropFirst(core.count)
        if rest.first == "-" { rest = rest.dropFirst() }
        return (numbers, rest.split(separator: ".").map(String.init))
    }

    /// `version` without the v a release's tag has: v3.3.0 is 3.3.0. One
    /// v only, as the installer takes it: vv3.3.0 and V3.3.0 are no
    /// release's version.
    static func bare(_ version: String) -> String {
        version.hasPrefix("v") ? String(version.dropFirst()) : version
    }

    /// The release this app is, which build-app.sh writes into Info.plist
    /// from the tag; "dev" when run outside a bundle. The one place the app
    /// reads its version.
    static var app: String {
        Bundle.main.object(forInfoDictionaryKey: versionKey) as? String ?? "dev"
    }

    /// The release the app at `bundle` is, as it is on disk now: another
    /// than `app` once an installer has replaced it.
    static func of(bundle: URL) -> String? {
        NSDictionary(contentsOf: bundle.appendingPathComponent("Contents/Info.plist"))?[versionKey] as? String
    }

    private static let versionKey = "CFBundleShortVersionString"

    /// The oldest release a worker joins or installs: the first with the
    /// worker program this app runs. The server's floor package says the
    /// same, and server/internal/workers/testdata/worker-floor.txt holds it
    /// for the apps' tests, which keep the two equal.
    static let floor = "3.3.0"

    /// A version a release has, as the server's floor package reads one:
    /// 3.3.0 or 3.4.0-beta.1, bare, with no build suffix or spaces, and no
    /// number with a leading zero (03.3.0 is no release's, 0 alone is) or
    /// of more than nine digits.
    private static let release = #/^(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})(-(alpha|beta|rc)\.(0|[1-9]\d{0,8}))?$/#

    /// Whether `version`, with or without its tag's v, is a release's, as
    /// the server's floor package reads one. Anything else is a development
    /// build's, which the server neither updates nor turns away.
    static func isRelease(_ version: String) -> Bool {
        bare(version).wholeMatch(of: release) != nil
    }

    /// Whether `version` is at the floor or later by its numbers alone, as
    /// the server's floor package judges it: a pre-release of the floor's
    /// own version counts, since every one was made with workers joining
    /// by approval.
    private static func reachesFloor(_ version: String) -> Bool? {
        guard let numbers = parse(version)?.numbers, let floor = parse(floor)?.numbers else { return nil }
        return !numbers.lexicographicallyPrecedes(floor)
    }

    /// Whether a release is one a worker may install, by the rule the Mac's
    /// background service checks again as root: a release's version, at
    /// the floor or later.
    static func installable(_ version: String) -> Bool {
        isRelease(version) && reachesFloor(version) == true
    }

    /// Whether a server on `version` is a release below the floor, and
    /// can't be helped until it is updated. From the floor up, older than
    /// this app or newer, the Mac moves to the server's version first; a
    /// development build's version is judged by neither side.
    static func serverIsBehind(_ version: String) -> Bool {
        isRelease(version) && reachesFloor(version) == false
    }
}

/// Finds servers with Bonjour, as the iPhone and Apple TV apps do: browses
/// `_watchmymedia._tcp`, resolves each service to an address with a
/// short-lived connection, and reads its TXT record (`id`, `version`,
/// `model`).
/// It isn't apple/Kit's ServerDiscovery: that one is internal to WMMData,
/// which brings the generated API client and its packages, and the Kit
/// needs macOS 15 where this app runs on 14.
@MainActor
@Observable
final class ServerBrowser {
    private(set) var servers: [FoundServer] = []
    /// The person said no to Local Network for the app.
    private(set) var denied = false

    /// kDNSServiceErr_PolicyDenied.
    private static let policyDenied: Int32 = -65570
    @ObservationIgnored private var browser: NWBrowser?
    @ObservationIgnored private var resolved: [String: FoundServer] = [:]
    @ObservationIgnored private var resolving: [String: NWConnection] = [:]
    /// The TXT record each announcement was last resolved with.
    @ObservationIgnored private var resolvedWith: [String: [String: String]] = [:]

    /// Starts a browse, and a connection that finds an announcement's
    /// address; the tests' never touch the network.
    @ObservationIgnored private let begin: (NWBrowser) -> Void
    @ObservationIgnored private let connect: (NWConnection) -> Void

    init(begin: @escaping (NWBrowser) -> Void = { $0.start(queue: .main) },
         connect: @escaping (NWConnection) -> Void = { $0.start(queue: .main) }) {
        self.begin = begin
        self.connect = connect
    }

    /// An announcement as the browse gives it: where to find it, and its
    /// TXT record.
    typealias Announcement = (endpoint: NWEndpoint, txt: [String: String])

    var isBrowsing: Bool { browser != nil }

    func start() {
        guard browser == nil else { return }
        let browser = NWBrowser(for: .bonjourWithTXTRecord(type: "_watchmymedia._tcp", domain: nil), using: .tcp)
        browser.stateUpdateHandler = { [weak self] state in
            MainActor.assumeIsolated { self?.changed(state) }
        }
        browser.browseResultsChangedHandler = { [weak self] results, changes in
            MainActor.assumeIsolated {
                self?.changed(Self.seen(results.map { ($0.endpoint, $0.metadata) }), moved: Self.moved(changes.compactMap(\.changedService)))
            }
        }
        self.browser = browser
        begin(browser)
    }

    func stop() {
        browser?.cancel()
        browser = nil
        for connection in resolving.values { connection.cancel() }
        resolving.removeAll()
    }

    /// Looks again, as Try Again does after Local Network is turned on.
    func restart() {
        stop()
        resolved.removeAll()
        resolvedWith.removeAll()
        servers = []
        denied = false
        start()
    }

    private func changed(_ state: NWBrowser.State) {
        switch state {
        case .ready:
            denied = false
        case .waiting(let error), .failed(let error):
            if case .dns(let code) = error, code == Self.policyDenied {
                denied = true
            }
        default:
            break
        }
    }

    /// The announcements whose address is being found.
    var finding: Set<String> { Set(resolving.keys) }

    /// The services a browse found, by their announced name.
    nonisolated static func seen(_ results: [(endpoint: NWEndpoint, metadata: NWBrowser.Result.Metadata)]) -> [String: Announcement] {
        var seen: [String: Announcement] = [:]
        for (endpoint, metadata) in results {
            guard case .service(let name, _, _, _) = endpoint else { continue }
            var txt: [String: String] = [:]
            if case .bonjour(let record) = metadata { txt = record.dictionary }
            seen[name] = (endpoint, txt)
        }
        return seen
    }

    /// What the browse found now: those to find again are resolved, and
    /// those gone are dropped.
    func changed(_ seen: [String: Announcement], moved: Set<String>) {
        let again = Self.toResolve(seen: seen.mapValues(\.txt), known: Set(resolved.keys).union(resolving.keys),
                                   resolvedWith: resolvedWith, moved: moved)
        for name in again {
            if let service = seen[name] { resolve(service.endpoint, name: name, txt: service.txt) }
        }
        for gone in Set(resolved.keys).union(resolving.keys).subtracting(seen.keys) {
            resolved[gone] = nil
            resolvedWith[gone] = nil
            resolving.removeValue(forKey: gone)?.cancel()
        }
        publish()
    }

    /// The announcements to resolve: those not found or being found yet,
    /// and those whose TXT record changed (an update's new version, a new
    /// model) or that the browse says changed, as a server that moved does.
    /// A server already listed stays as it was until it's found again.
    nonisolated static func toResolve(seen: [String: [String: String]], known: Set<String>,
                                      resolvedWith: [String: [String: String]], moved: Set<String>) -> Set<String> {
        Set(seen.compactMap { name, txt in
            !known.contains(name) || resolvedWith[name] != txt || moved.contains(name) ? name : nil
        })
    }

    /// The announcements a browse reports changed, other than identical.
    nonisolated static func moved(_ changes: [(endpoint: NWEndpoint, flags: NWBrowser.Result.Change.Flags)]) -> Set<String> {
        Set(changes.compactMap { endpoint, flags in
            guard flags != .identical, case .service(let name, _, _, _) = endpoint else { return nil }
            return name
        })
    }

    /// Connects to the service to learn its address, preferring IPv4, then
    /// lets the connection go.
    private func resolve(_ endpoint: NWEndpoint, name: String, txt: [String: String]) {
        let parameters = NWParameters.tcp
        if let ip = parameters.defaultProtocolStack.internetProtocol as? NWProtocolIP.Options { ip.version = .v4 }
        let connection = NWConnection(to: endpoint, using: parameters)
        resolving.removeValue(forKey: name)?.cancel()
        resolving[name] = connection
        resolvedWith[name] = txt
        connection.stateUpdateHandler = { [weak self, weak connection] state in
            MainActor.assumeIsolated {
                guard let self, let connection, self.resolving[name] === connection else { return }
                switch state {
                case .ready:
                    self.resolving[name] = nil
                    if case .hostPort(let host, let port)? = connection.currentPath?.remoteEndpoint,
                       let found = Self.server(name: name, host: host, port: Int(port.rawValue), txt: txt) {
                        self.resolved[name] = found
                        self.publish()
                    }
                    connection.cancel()
                case .failed, .waiting:
                    self.resolving[name] = nil
                    connection.cancel()
                default:
                    break
                }
            }
        }
        connect(connection)
    }

    private func publish() {
        servers = resolved.values.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    nonisolated static func server(name: String, host: NWEndpoint.Host, port: Int, txt: [String: String]) -> FoundServer? {
        let shown: String
        switch host {
        case .ipv4(let address):
            shown = "\(address)".split(separator: "%").first.map(String.init) ?? "\(address)"
        case .ipv6(let address):
            // A link-local address needs its interface, which a URL can't carry well.
            if address.isLinkLocal { return nil }
            shown = "[\("\(address)".split(separator: "%").first.map(String.init) ?? "\(address)")]"
        case .name(let hostName, _):
            shown = hostName
        @unknown default:
            return nil
        }
        guard let url = URL(string: "http://\(shown):\(port)") else { return nil }
        let id = txt["id"].flatMap { $0.trimmingCharacters(in: .whitespaces).isEmpty ? nil : $0 } ?? name
        // The name and model as they print, as the server shows what a
        // machine says of itself; the model kept to a line's worth.
        let shownName = StatedText.clean(name)
        let model = String(StatedText.clean(txt["model"] ?? "").prefix(40)).trimmingCharacters(in: .whitespaces)
        return FoundServer(id: name, serverID: id, name: shownName.isEmpty ? shown : shownName, address: url,
                           version: Versions.bare(txt["version"] ?? ""), model: model)
    }
}

extension NWBrowser.Result.Change {
    /// The announcement a change is to, and how it changed; none for one
    /// added or removed.
    var changedService: (endpoint: NWEndpoint, flags: Flags)? {
        guard case .changed(_, let new, let flags) = self else { return nil }
        return (new.endpoint, flags)
    }
}
