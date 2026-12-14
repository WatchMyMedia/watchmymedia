import Foundation

/// An account signed in on this Apple TV, which any of its profiles can
/// use. The accounts and the servers they are on are the box's; each
/// profile keeps which one it uses (``ProfilesRepository``).
public struct DeviceAccount: Hashable, Sendable, Identifiable {
    public var server: Server
    public var user: User
    /// The account this profile uses on its server.
    public var isThisProfiles: Bool

    public init(server: Server, user: User, isThisProfiles: Bool = false) {
        self.server = server
        self.user = user
        self.isThisProfiles = isThisProfiles
    }

    public var id: String { "\(server.id)/\(user.id)" }

    /// Whether choosing it on a profile is approved from that person's phone
    /// first. An admin, and anyone the app knows of no limit for, is: a
    /// profile that took their account would have what they have. An
    /// account an admin has limited is chosen at once. The server tells an
    /// account of one limit only, the highest quality it may play; anyone
    /// whose other limits the app can't see is approved too, which asks once
    /// more than needed rather than once less.
    public var needsApproval: Bool { user.isAdmin || user.maxQuality == nil }
}

/// What this launch is to the profile running the app.
public enum ProfileArrival: Hashable, Sendable {
    /// The profile that used the app last, or the only one there has been.
    case same
    /// Another profile used the app last: tvOS ended it at the switch and
    /// started it again as this one.
    case switched
}

/// Apple TV profiles: the app runs as the profile using the Apple TV. The
/// servers it knows and the accounts signed in on it are the box's, kept in
/// the Keychain every profile shares; which account each profile uses is
/// that profile's own. Only the Apple TV app has one (``AppServices/profiles``).
@MainActor
public protocol ProfilesRepository: AnyObject {
    /// Every account signed in on this Apple TV, the servers most recently
    /// used by this profile first, then by name.
    func accounts() -> [DeviceAccount]

    /// Makes `account` this profile's at once, and its server the one in use.
    func use(_ account: DeviceAccount) async throws

    /// A sign-in by code on `account`'s server, as sign-in's: approved, the
    /// account that approved it becomes this profile's and its server the
    /// one in use. The server in use is left alone until then.
    func pair(for account: DeviceAccount) -> AsyncStream<PairingState>

    /// A password sign-in on `account`'s server, with the same outcome.
    func signIn(for account: DeviceAccount, name: String, password: String) async throws -> User

    /// Whether `server` answers as itself at the address kept for it, asked with no sign-in.
    func answers(_ server: Server) async -> Bool

    /// Whether another profile used the app last.
    var arrival: ProfileArrival { get }

    /// How many profiles of this Apple TV have opened the app.
    var profileCount: Int { get }
}
