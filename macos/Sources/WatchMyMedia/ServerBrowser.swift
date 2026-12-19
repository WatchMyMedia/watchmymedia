import Foundation
import Network
import Observation

/// A WatchMyMedia server announcing itself on the network.
struct FoundServer: Identifiable, Equatable, Sendable {
    /// The announcement's own name, which no other on the network has. Two
    /// servers may announce one id (a copied database): both are listed,
    /// told apart by their addresses.
    var id: String { name }
    /// The server's stable id, from its TXT record.
    var serverID: String
    /// Its name, which is the service's.
    var name: String
    var address: URL
    var version: String

    /// The address as a list shows it: the host alone, with the port when
    /// it isn't the default.
    var shownAddress: String {
        guard let host = address.host else { return address.absoluteString }
        return address.port.map { $0 == 27587 ? host : "\(host):\($0)" } ?? host
    }

    var chosen: ChosenServer { ChosenServer(id: serverID, name: name, address: address.absoluteString) }
}

/// Versions, compared as the releases number them ("v3.2.3", "3.3.0").
enum Versions {
    /// -1, 0 or 1 as `a` is older, the same or newer; nil when either isn't
    /// a release's number (a development build).
    static func compare(_ a: String, _ b: String) -> Int? {
        guard let x = parts(a), let y = parts(b) else { return nil }
        for i in 0..<max(x.count, y.count) {
            let l = i < x.count ? x[i] : 0, r = i < y.count ? y[i] : 0
            if l != r { return l < r ? -1 : 1 }
        }
        return 0
    }

    private static func parts(_ version: String) -> [Int]? {
        var v = version.trimmingCharacters(in: .whitespaces)
        if v.hasPrefix("v") { v.removeFirst() }
        // A pre-release's own suffix doesn't count.
        v = String(v.prefix { $0.isNumber || $0 == "." })
        let parts = v.split(separator: ".").compactMap { Int($0) }
        return parts.isEmpty ? nil : parts
    }

    /// The release this app is, which build-app.sh writes into Info.plist.
    static var app: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "dev"
    }

    /// Whether a server on `version` is behind this app, and can't be
    /// helped until it is updated. One ahead is fine: the app updates
    /// itself first.
    static func serverIsBehind(_ version: String, app: String = Versions.app) -> Bool {
        compare(version, app) == -1
    }
}

/// Finds servers with Bonjour, as the iPhone and Apple TV apps do: browses
/// `_watchmymedia._tcp`, resolves each service to an address with a
/// short-lived connection, and reads its TXT record (`id`, `version`).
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

    var isBrowsing: Bool { browser != nil }

    func start() {
        guard browser == nil else { return }
        let browser = NWBrowser(for: .bonjourWithTXTRecord(type: "_watchmymedia._tcp", domain: nil), using: .tcp)
        browser.stateUpdateHandler = { [weak self] state in
            MainActor.assumeIsolated { self?.changed(state) }
        }
        browser.browseResultsChangedHandler = { [weak self] results, _ in
            MainActor.assumeIsolated { self?.changed(results) }
        }
        self.browser = browser
        browser.start(queue: .main)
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

    private func changed(_ results: Set<NWBrowser.Result>) {
        var present = Set<String>()
        for result in results {
            guard case .service(let name, _, _, _) = result.endpoint else { continue }
            present.insert(name)
            guard resolved[name] == nil, resolving[name] == nil else { continue }
            var txt: [String: String] = [:]
            if case .bonjour(let record) = result.metadata { txt = record.dictionary }
            resolve(result.endpoint, name: name, txt: txt)
        }
        for gone in Set(resolved.keys).union(resolving.keys).subtracting(present) {
            resolved[gone] = nil
            resolving.removeValue(forKey: gone)?.cancel()
        }
        publish()
    }

    /// Connects to the service to learn its address, preferring IPv4, then
    /// lets the connection go.
    private func resolve(_ endpoint: NWEndpoint, name: String, txt: [String: String]) {
        let parameters = NWParameters.tcp
        if let ip = parameters.defaultProtocolStack.internetProtocol as? NWProtocolIP.Options { ip.version = .v4 }
        let connection = NWConnection(to: endpoint, using: parameters)
        resolving[name] = connection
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
        connection.start(queue: .main)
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
        return FoundServer(serverID: id, name: name, address: url, version: txt["version"] ?? "")
    }
}
