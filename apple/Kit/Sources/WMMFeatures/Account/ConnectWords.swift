import Foundation
import WMMModel

// The words of Connect to your server, the first screen on iPhone, iPad and
// Apple TV and Add a server's first step. They are for someone who was given
// an address by the person who runs a server, so they name no networking.

public enum ConnectWords {
    public static let title = "Connect to your server"
    public static let lead = "Enter the address you were given by the person who runs it."
    public static let fieldLabel = "Server address"
    /// The address field's example, never a real server's.
    public static let example = "tv.example.net"
    public static let connect = "Connect"
    public static let tryAgain = "Try again"
    public static let connecting = "Connecting…"
    public static let cancel = "Cancel"
    public static let enterFirst = "Enter the address first."
    public static let look = "Look on this network instead"
    /// Yes and no to a link that asks to connect (``ConnectLink/question(stayingOn:)``).
    public static let addServer = "Add server"
    public static let notNow = "Not now"

    // MARK: Failures

    /// Nothing answered at a name that works from anywhere.
    public static let noAnswer = SettingsNotice(
        title: "No answer from that address",
        body: "Check the spelling with the person who runs the server. It may also be switched off."
    )
    /// Nothing answered at an address that only means something at the server's own home.
    public static let homeOnly = SettingsNotice(
        title: "That address only works at the server’s home",
        body: "Numbers like 192.168 are for people on the same Wi-Fi as the server. Ask the person who runs it for the address that works from anywhere."
    )
    /// The same, when the person said no to local network access: the
    /// sentences of ``localNetworkOffMessage``.
    public static let localNetworkOff = SettingsNotice(
        title: "Local network access is turned off for WatchMyMedia",
        body: "To use a server on this network, allow Local Network in Settings."
    )
    public static let openSettings = "Open Settings"

    // MARK: On this network

    public static let onThisNetwork = "On this network"
    public static let close = "Close"
    public static let looking = "Looking for servers…"
    /// Under the servers found.
    public static let onlyThisWiFi = "Only servers on the Wi-Fi you’re using now appear here. For one somewhere else, close this and enter its address."
    public static let noneTitle = "No servers on this Wi-Fi"
    public static let noneBody = "That’s normal if the server is in someone else’s home. Enter the address they gave you."
    public static let enterAnAddress = "Enter an address"
    public static let lookAgain = "Look again"
    /// The person said no to local network access, so looking finds nothing.
    public static let offTitle = "Local network is off for WatchMyMedia"
    public static let offBody = "The app can’t look for servers on this network until you allow Local Network in Settings. You can still enter an address."

    // MARK: Servers used before

    public static let usedBefore = "Used before"
    public static let forget = "Forget"
    public static let notSignedIn = "Not signed in"

    /// Under a server found on this network: "Signed in as Sam" or "Not signed in".
    public static func foundLine(_ saved: SavedServer?) -> String {
        guard let saved, saved.signedIn, let name = saved.userName else { return notSignedIn }
        return "Signed in as \(name)"
    }

    /// Under a server used before: "Sam · last used 3 days ago", or "Not
    /// signed in" where nobody has signed in from this device.
    public static func usedBeforeLine(_ saved: SavedServer, now: Date = .now) -> String {
        guard let name = saved.userName?.trimmingCharacters(in: .whitespaces), !name.isEmpty else { return notSignedIn }
        return "\(name) · last used \(formatAgo(saved.lastUsedAt, now: now))"
    }

    // MARK: Sign in

    /// "Sign in to Harbour House".
    public static func signInTitle(_ server: String?) -> String { "Sign in to \(server ?? "the server")" }
    public static let signInLead = "Use the username and password you were given."
    public static let username = "Username"
    public static let password = "Password"
    /// A server whose sign-in protection only its own page can answer.
    public static let signInPageLead = "This server has you sign in on its own page. Use the username and password you were given."
    public static let continueToPage = "Continue"
    public static let pageShowsCode = "The page should show this code. If it does, approve it and you’re in."
    /// "Connected to tv.example.net", at the bottom of Sign in, beside Change.
    public static func connectedTo(_ address: String) -> String { "Connected to \(address)" }
    public static let change = "Change"
}

/// Connect to your server on Apple TV: rows for the remote in place of a
/// field and a button, and On this network as a page of its own.
public enum TVConnectWords {
    public static let enterAddress = "Enter its address"
    public static let enterAddressLine = "Such as \(ConnectWords.example)"
    public static let look = "Look on this network"
    public static let lookLine = "If the server is in this home"
    public static let foundLead = "Pick your server, then sign in with your phone."
    public static let enterInstead = "Enter an address instead"
    public static let enterInsteadLine = "For a server somewhere else"
    public static let iPhoneBody = "When the address is selected, an iPhone nearby offers its keyboard."
    public static let noneLead = "\(ConnectWords.noneTitle). \(ConnectWords.noneBody)"
    public static let offLead = "Local network is off for WatchMyMedia, so it can’t look for servers. Allow it in Settings › Privacy & Security › Local Network, or enter an address."

    /// Under On this network's title.
    public static func lead(for look: ServerPickerModel.Look) -> String {
        switch look {
        case .looking, .found: foundLead
        case .none: noneLead
        case .off: offLead
        }
    }

    /// A server's line: where it is and who signed in there from this Apple
    /// TV, "On this network · Robin signed in here before"; one used before
    /// and not on this network, who and when. No address and no version.
    public static func line(for row: ServerPickerModel.Row) -> String {
        guard !row.tooOld, row.kind == .found else { return row.detail }
        guard let name = row.userName?.trimmingCharacters(in: .whitespaces), !name.isEmpty else { return ConnectWords.onThisNetwork }
        return "\(ConnectWords.onThisNetwork) · \(row.signedIn ? "\(name) is signed in here" : "\(name) signed in here before")"
    }
}
