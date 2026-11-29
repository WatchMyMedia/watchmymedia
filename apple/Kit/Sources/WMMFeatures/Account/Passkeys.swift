import Foundation
import WMMModel

/// Passkeys on iPhone and iPad, from API level 36.
///
/// A passkey works only in a browser, at an https address by name (or on
/// localhost), and an app may use the phone's own passkey prompt only for
/// domains built into it, which nobody's own server is. So the app signs in
/// with one through the server's own page, with the pairing it already has:
/// "Sign in with a passkey" gets a code, the server's sign-in page opens in
/// the in-app Safari, the person signs in there (with the passkey, or the
/// password) and approves this device, and the app's poll signs it in. The
/// passkeys themselves are added and removed on the web page, which Account
/// & devices opens. Apple TV keeps its code: the phone that approves it can
/// use a passkey.
public enum Passkeys {
    /// Whether sign-in offers a passkey: the server says someone has one for
    /// the address this device reaches it at, and a browser can use one
    /// there. The server's answer comes with the look at the server the app
    /// makes anyway (GET /api/server), so it asks nothing more; it goes by
    /// the host alone, so at a plain-http address by name it can say yes
    /// where the page that opens can't use the passkey.
    public static func offered(on server: Server?) -> Bool {
        guard let server, server.features.passkeys, browserAllows(server.baseURL) else { return false }
        return server.passkeys
    }

    /// A browser makes and uses passkeys at an https address by name, and on
    /// localhost, which it trusts; never at an IP address, in any of the
    /// forms a browser reads as one, or over plain http.
    public static func browserAllows(_ address: URL) -> Bool {
        guard var host = address.host()?.lowercased() else { return false }
        // A name may end in a dot ("192.168.1.20." is still the address).
        while host.hasSuffix(".") { host.removeLast() }
        guard !host.isEmpty else { return false }
        if host == "localhost" || host.hasSuffix(".localhost") { return true }
        return address.scheme?.lowercased() == "https" && !readsAsIPv4(host) && !host.contains(":")
    }

    /// A host a browser takes for an IPv4 address: anything `inet_aton`
    /// reads, not only four decimal parts ("127.1", "2130706433",
    /// "0x7f.0.0.1", "017.0.0.1").
    static func readsAsIPv4(_ host: String) -> Bool {
        var address = in_addr()
        return host.withCString { inet_aton($0, &address) } != 0
    }

    /// The Passkeys row in Account & devices, under Change password.
    public enum Row: Hashable, Sendable {
        /// Opens the server's own Account & devices page, where they are added and removed.
        case opens(URL)
        /// The address this device uses can't have them; the row says why and can't be tapped.
        case unavailable(String)
    }

    /// The row for `server`; nil below API level 36, which has no passkeys,
    /// and unless the server says it has them on (`on`, its account status'
    /// `passkeysOn`): an admin can turn them off.
    public static func row(for server: Server?, on: Bool) -> Row? {
        guard let server, server.features.passkeys, on else { return nil }
        guard browserAllows(server.baseURL) else { return .unavailable(PasskeyWords.needsName) }
        return .opens(server.baseURL.appending(path: "settings/account"))
    }
}

/// The words for passkeys in the iPhone and iPad apps.
public enum PasskeyWords {
    /// The sign-in screen's second button.
    public static let signIn = "Sign in with a passkey"

    /// Under it: "Opens this server’s sign-in page, where your passkey works. Approve this iPhone there."
    public static func signInLine(family: String) -> String {
        "Opens this server’s sign-in page, where your passkey works. Approve this \(family) there."
    }

    /// Back from the code to the password form.
    public static let usePassword = "Use a password instead"

    /// The Passkeys row, and what it does, spoken.
    public static let title = "Passkeys"
    public static let rowLine = "Add or remove them on the server’s page"
    public static let rowHint = "Opens the server’s page in Safari"

    /// The card that pairs on the server's page: its heading and its button.
    public static let serverPageTitle = "Sign in on the server’s page"
    public static let openServerPage = "Open the sign-in page"
    public static let needsName = "Passkeys work when this server is opened at an https:// address by name."

    /// The heading over Change password and Passkeys.
    public static let passwordHeading = "Password and passkeys"
    /// Under them, where "it" would now be either.
    public static let changePasswordLine = "Changing the password signs out every device but this one."
}

extension SettingsModel {
    /// Account & devices' Passkeys row, under Change password; nil on a
    /// server below API level 36, and until the server has said it has
    /// passkeys on (``loadAccountStatus()``).
    public var passkeysRow: Passkeys.Row? { Passkeys.row(for: server, on: passkeysOn == true) }

    /// The heading over Change password: "Password and passkeys" while the
    /// Passkeys row shows, else "Password".
    public var passwordHeading: String { passkeysRow == nil ? SettingsWords.password : PasskeyWords.passwordHeading }

    /// The note under them.
    public var changePasswordLine: String { passkeysRow == nil ? SettingsWords.changePasswordLine : PasskeyWords.changePasswordLine }
}
