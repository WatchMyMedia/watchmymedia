import Foundation
import WMMModel

/// `watchmymedia://connect?address=…&name=…`: the address of a server and
/// the username someone has there. The server's own page writes it, so that
/// nobody has to type an address, but so can anyone else: the app asks
/// before it sends anything to the address or adds it
/// (``question(stayingOn:)``), and takes nothing else from the link.
public struct ConnectLink: Hashable, Sendable {
    /// What goes in the address field: the scheme, the host and the port,
    /// with no scheme where the address means the same typed without one.
    public let address: String
    /// The address as it will be tried, for the question: without
    /// `https://`, and with `http://` where that crosses the internet
    /// unencrypted. A name in other letters is in the form the network
    /// uses (`xn--…`), so one drawn to look like another doesn't.
    public let shownAddress: String
    /// Plain http to a name that isn't one of a home network's.
    public let unencrypted: Bool
    /// The username to fill in; nil when the link has none.
    public let name: String?

    /// The longest name taken from a link, in characters.
    public static let maximumNameLength = 64

    /// Nil for an address that couldn't be typed either (``ServerAddress/candidates(_:)``).
    public init?(address: String, name: String? = nil) {
        guard let tried = try? ServerAddress.candidates(address), let base = tried.last,
              let host = base.host() else { return nil }
        let whole = base.absoluteString
        let bare = whole.split(separator: "//", maxSplits: 1).last.map(String.init) ?? whole
        self.address = (try? ServerAddress.candidates(bare)) == tried ? bare : whole
        unencrypted = base.scheme == "http" && !isLocalNetworkHost(host) && !isHomeOnlyHost(host)
        shownAddress = unencrypted ? whole : bare
        self.name = Self.plain(name)
    }

    /// One line of text, no longer than ``maximumNameLength``; nil when nothing is left of it.
    private static func plain(_ name: String?) -> String? {
        let text = (name ?? "").unicodeScalars.filter { scalar in
            // Nothing that breaks the line, or turns the rest of it around.
            let unseen: Set<Unicode.GeneralCategory> = [.control, .lineSeparator, .paragraphSeparator]
            return !unseen.contains(scalar.properties.generalCategory) && !scalar.properties.isBidiControl
        }
        let kept = String(String.UnicodeScalarView(text)).trimmingCharacters(in: .whitespaces).unicodeScalars.prefix(maximumNameLength)
        let trimmed = String(kept).trimmingCharacters(in: .whitespaces)
        return trimmed.isEmpty ? nil : trimmed
    }

    /// What the app asks of the person who opened a link.
    public struct Question: Hashable, Sendable {
        /// "Connect to tv.example.net?", or "Add tv.example.net?" when signed in.
        public var title: String
        public var body: String
        /// That the address isn't encrypted, when it isn't.
        public var warning: String?
        /// The button that goes ahead; the other is ``ConnectWords/notNow``.
        public var go: String
    }

    /// The question, by whether the device is signed in to a server
    /// (`server`, its name), which it then stays signed in to.
    public func question(stayingOn server: String?) -> Question {
        let warning = unencrypted ? httpsNudge : nil
        guard let server else {
            return Question(title: "Connect to \(shownAddress)?", body: "You opened a link to this server. Connect if you know who sent it.",
                            warning: warning, go: ConnectWords.connect)
        }
        return Question(
            title: "Add \(shownAddress)?",
            body: "You opened a link to this server. You stay signed in to \(server), and can switch between them in Servers.",
            warning: warning, go: ConnectWords.addServer)
    }
}
