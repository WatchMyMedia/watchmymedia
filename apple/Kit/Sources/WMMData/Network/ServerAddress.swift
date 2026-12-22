import Foundation
import WMMModel

/// Turns what someone typed into the base URLs to try, in order, as
/// android/core/data/.../ServerAddress.kt does.
public enum ServerAddress {
    public static let defaultPort = 27587

    /// "192.168.1.20" and "nas.local" mean the server's own port over http; a
    /// name on the internet means https. A port or scheme typed is kept.
    ///
    /// Only the scheme, the host and the port matter: people paste what their
    /// browser shows (`https://tv.example.net/login`), so a path, a query and
    /// a fragment are dropped, with capitals in the host and a dot after it. A
    /// user name or a password in the address is refused: neither is part of it.
    /// So is a port that can't exist.
    public static func candidates(_ input: String) throws -> [URL] {
        let text = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !text.contains(where: \.isWhitespace) else { throw notAServerAddress }
        // A scheme is what stands before the first "://", unless that is inside a path or a query.
        let schemeEnd = text.range(of: "://").flatMap { text[..<$0.lowerBound].contains { "/?#".contains($0) } ? nil : $0.upperBound }
        let schemeGiven = schemeEnd != nil
        // "https:/tv.example.net" and "https://https://tv.example.net" leave a
        // scheme where the host goes, which would be read as a host called "https".
        let afterScheme = text[(schemeEnd ?? text.startIndex)...]
        let authority = afterScheme.prefix { !"/?#\\".contains($0) }
        if authority.hasSuffix(":"), authority.endIndex != afterScheme.endIndex { throw notAServerAddress }
        guard var components = URLComponents(string: schemeGiven ? text : "http://\(text)"),
              let scheme = components.scheme?.lowercased(), scheme == "http" || scheme == "https",
              components.user == nil, components.password == nil,
              components.port.map((1...65535).contains) ?? true,
              var host = components.host?.lowercased()
        else { throw notAServerAddress }
        if host.hasSuffix(".") { host.removeLast() }
        guard !host.isEmpty else { throw notAServerAddress }
        components.scheme = scheme
        components.host = host
        components.path = ""
        components.query = nil
        components.fragment = nil

        func with(scheme: String? = nil, port: Int?) -> URL? {
            var c = components
            if let scheme { c.scheme = scheme }
            c.port = port
            return c.url
        }

        let urls: [URL?] = if components.port != nil || (schemeGiven && scheme == "https") {
            [components.url]
        } else if schemeGiven {
            [with(port: defaultPort), components.url]
        } else if isDomain(host) {
            [with(scheme: "https", port: nil)]
        } else {
            [with(port: defaultPort)]
        }
        return urls.compactMap { $0.map(normalise) }
    }

    /// The base URL as servers are remembered: no query, no trailing slash.
    public static func normalise(_ url: URL) -> URL {
        var s = url.absoluteString
        while s.hasSuffix("/") { s.removeLast() }
        return URL(string: s) ?? url
    }

    /// Whether plain http to this host is allowed by App Transport Security:
    /// an IP address or a `.local` name. Other hosts need https.
    public static func isLocal(_ url: URL) -> Bool {
        url.host.map(isLocalNetworkHost) ?? false
    }

    /// A name with dots that is not an address or an mDNS name: probably reached through a proxy.
    static func isDomain(_ host: String) -> Bool {
        host.contains(".") && !isLocalNetworkHost(host)
    }
}
