import Foundation
import os
import Security
import WMMModel

/// An account signed in on the Apple TV, as the box keeps it: its server,
/// as last seen by a profile that uses it, and its sign-in.
struct BoxAccount: Codable, Equatable, Sendable {
    var server: Server
    var credential: StoredCredential

    func matches(serverID: String, userID: Int) -> Bool {
        server.id == serverID && credential.user.id == userID
    }
}

/// What the box keeps of its profiles: each profile that has opened the app,
/// the one that did last, and the device's name, which is the box's.
struct BoxProfiles: Codable, Equatable, Sendable {
    /// A profile deleted from the Apple TV stays here: nothing says it went.
    var ids: [String] = []
    var last: String?
    var deviceName: String?
}

/// What a profile keeps for itself: an ID of its own, made at its first
/// launch, and which account it uses on each server.
struct ProfileChoices: Codable, Equatable, Sendable {
    var id: String
    /// User IDs by server ID.
    var accounts: [String: Int] = [:]
}

/// The storage that knows about profiles, beyond ``LocalStorage``.
@MainActor
protocol ProfileKeeping: LocalStorage {
    /// Every account on the box.
    func boxAccounts() -> [BoxAccount]
    /// The account on the box for `serverID` and `userID`, if it is there.
    func boxCredential(serverID: String, userID: Int) -> StoredCredential?
    /// The user this profile uses on `serverID`.
    func chosenUser(serverID: String) -> Int?
    var arrival: ProfileArrival { get }
    var profileCount: Int { get }
}

/// Apple TV profiles. The app runs as the profile using the Apple TV
/// (`runs-as-current-user-with-user-independent-keychain`), and tvOS keeps
/// each profile's UserDefaults and Keychain apart. So the box's part goes
/// in the Keychain every profile shares (`box`): the device's ID and name,
/// every account signed in here with its server, and the profiles that have
/// opened the app. A profile's part goes in its own UserDefaults: the
/// servers it has used (``StoredState``, as before) and which account it
/// uses on each (``ProfileChoices``).
///
/// A profile reads its sign-in on a server from the box by the account it
/// chose there. Signing that account out removes it from the box, so every
/// profile that used it finds nothing at its next launch and chooses again.
/// Signing in as another account on the same server keeps the one before on
/// the box for the profiles that use it.
///
/// Sign-ins and the device ID kept before profiles are in the Keychain of
/// whoever used the app then (`own`): each moves to the box as it is read,
/// as that profile's.
@MainActor
final class ProfileStorage: ProfileKeeping {
    private static let accountsItem = "accounts"
    private static let profilesItem = "profiles"
    private static let deviceIDItem = "device-id"
    private static let choicesKey = "media.watchmy.client.profile"
    private static let log = Logger(subsystem: "media.watchmy.client", category: "profiles")

    private let box: DeviceStorage
    private let own: DeviceStorage
    private let defaults: UserDefaults
    private var choices: ProfileChoices
    /// The state as last loaded or saved, for the servers new accounts are kept with.
    private var state: StoredState?
    let arrival: ProfileArrival
    let profileCount: Int

    /// - Parameters:
    ///   - box: the Keychain every profile shares, through ``DeviceStorage``.
    ///   - own: this profile's Keychain and UserDefaults, as the app kept them before profiles.
    ///   - defaults: this profile's UserDefaults, for its choices.
    init(box: DeviceStorage, own: DeviceStorage, defaults: UserDefaults) {
        self.box = box
        self.own = own
        self.defaults = defaults
        let choices = defaults.data(forKey: Self.choicesKey).flatMap { try? JSONDecoder().decode(ProfileChoices.self, from: $0) }
            ?? ProfileChoices(id: UUID().uuidString.lowercased())
        self.choices = choices
        var arrival = ProfileArrival.same
        var count = 1
        if var profiles = Self.profiles(box) {
            if !profiles.ids.contains(choices.id) { profiles.ids.append(choices.id) }
            if let last = profiles.last, last != choices.id { arrival = .switched }
            profiles.last = choices.id
            count = profiles.ids.count
            if let data = Self.encode(profiles) { box.setItem(data, account: Self.profilesItem) }
        }
        self.arrival = arrival
        profileCount = count
        saveChoices()
    }

    /// What the box keeps of its profiles; nil only while it can't be read.
    private static func profiles(_ box: DeviceStorage) -> BoxProfiles? {
        switch decode(BoxProfiles.self, box.item(profilesItem)) {
        case .found(let profiles)?: profiles
        case .missing?, nil: BoxProfiles()
        case .unavailable?: nil
        }
    }

    #if os(tvOS)
    /// The Apple TV's storage: profiles when the app has the entitlement,
    /// as before (one Keychain of its own) when the system refuses the
    /// shared Keychain, so a build without the entitlement still keeps its sign-ins.
    static func live() -> any LocalStorage {
        let own = DeviceStorage()
        let box = DeviceStorage(keychain: UserIndependentKeychain())
        let probe = box.setItem(Data("1".utf8), account: "probe")
        guard probe == errSecSuccess else {
            log.error("the shared Keychain refused a write (\(probe)); keeping one sign-in for the Apple TV")
            return own
        }
        box.setItem(nil, account: "probe")
        return ProfileStorage(box: box, own: own, defaults: .standard)
    }
    #endif

    // MARK: LocalStorage

    func loadState() -> StoredState {
        var loaded = own.loadState()
        if let name = Self.profiles(box)?.deviceName {
            loaded.deviceName = name
        }
        state = loaded
        return loaded
    }

    func saveState(_ state: StoredState) {
        own.saveState(state)
        self.state = state
        // The device's name is the box's.
        if let name = state.deviceName, var profiles = Self.profiles(box), profiles.deviceName != name {
            profiles.deviceName = name
            if let data = Self.encode(profiles) { box.setItem(data, account: Self.profilesItem) }
        }
        // A server's name, address or level as this profile last saw it, for every profile's list.
        guard case .found(var accounts) = readAccounts() else { return }
        var changed = false
        for stored in state.servers {
            for i in accounts.indices where accounts[i].server.id == stored.server.id && accounts[i].server != stored.server {
                accounts[i].server = stored.server
                changed = true
            }
        }
        if changed { writeAccounts(accounts) }
    }

    func readCredential(serverID: String) -> CredentialRead {
        let accounts: [BoxAccount]
        switch readAccounts() {
        case .unavailable: return .unavailable
        case .found(let read): accounts = read
        case .missing: accounts = []
        }
        if let userID = choices.accounts[serverID] {
            if let account = accounts.first(where: { $0.matches(serverID: serverID, userID: userID) }) {
                return .found(account.credential)
            }
            // Signed out of the box since, on another profile: this one chooses again.
            choices.accounts[serverID] = nil
            saveChoices()
            return .missing
        }
        // A sign-in from before profiles, in this profile's own Keychain.
        let read = own.readCredential(serverID: serverID)
        if case .found(let credential) = read, let server = server(serverID, in: accounts) {
            var moved = accounts.filter { !$0.matches(serverID: serverID, userID: credential.user.id) }
            moved.append(BoxAccount(server: server, credential: credential))
            if writeAccounts(moved) == errSecSuccess {
                choices.accounts[serverID] = credential.user.id
                saveChoices()
                own.setCredential(nil, serverID: serverID)
            }
        }
        return read
    }

    func setCredential(_ credential: StoredCredential?, serverID: String) {
        let accounts: [BoxAccount]
        switch readAccounts() {
        case .unavailable:
            Self.log.error("the box's accounts couldn't be read; the sign-in is not kept")
            return
        case .found(let read): accounts = read
        case .missing: accounts = []
        }
        if let credential {
            var kept = accounts.filter { !$0.matches(serverID: serverID, userID: credential.user.id) }
            guard let server = server(serverID, in: accounts) else {
                Self.log.error("a sign-in for a server this profile doesn't know is not kept")
                return
            }
            kept.append(BoxAccount(server: server, credential: credential))
            if kept != accounts { writeAccounts(kept) }
            choices.accounts[serverID] = credential.user.id
        } else {
            if let userID = choices.accounts[serverID] {
                writeAccounts(accounts.filter { !$0.matches(serverID: serverID, userID: userID) })
            }
            choices.accounts[serverID] = nil
            own.setCredential(nil, serverID: serverID)
        }
        saveChoices()
    }

    /// The box's, moved from this profile's own Keychain the first time.
    func deviceID() -> String {
        switch box.item(Self.deviceIDItem) {
        case .found(let data):
            if let id = String(data: data, encoding: .utf8), !id.isEmpty { return id }
        case .missing:
            if case .found(let data) = own.item(Self.deviceIDItem), let id = String(data: data, encoding: .utf8), !id.isEmpty,
               box.setItem(data, account: Self.deviceIDItem) == errSecSuccess {
                own.setItem(nil, account: Self.deviceIDItem)
                return id
            }
        case .unavailable:
            break
        }
        return box.deviceID()
    }

    // MARK: ProfileKeeping

    func boxAccounts() -> [BoxAccount] {
        guard case .found(let accounts) = readAccounts() else { return [] }
        return accounts
    }

    func boxCredential(serverID: String, userID: Int) -> StoredCredential? {
        boxAccounts().first { $0.matches(serverID: serverID, userID: userID) }?.credential
    }

    func chosenUser(serverID: String) -> Int? { choices.accounts[serverID] }

    // MARK: Reading and writing

    private enum Read<T> {
        case found(T)
        case missing
        case unavailable
    }

    private func readAccounts() -> Read<[BoxAccount]> {
        Self.decode([BoxAccount].self, box.item(Self.accountsItem)) ?? .found([])
    }

    @discardableResult
    private func writeAccounts(_ accounts: [BoxAccount]) -> OSStatus {
        guard let data = Self.encode(accounts) else { return errSecParam }
        return box.setItem(accounts.isEmpty ? nil : data, account: Self.accountsItem)
    }

    /// The server as this profile knows it, else as the box kept it with another account.
    private func server(_ serverID: String, in accounts: [BoxAccount]) -> Server? {
        state?.servers.first { $0.server.id == serverID }?.server ?? accounts.first { $0.server.id == serverID }?.server
    }

    private func saveChoices() {
        if let data = try? JSONEncoder().encode(choices) { defaults.set(data, forKey: Self.choicesKey) }
    }

    /// Nil when the item is there but can't be decoded (written by a newer
    /// version, say): the caller starts afresh rather than failing for good.
    private static func decode<T: Decodable>(_ type: T.Type, _ read: DeviceStorage.ItemRead) -> Read<T>? {
        switch read {
        case .found(let data):
            guard let value = try? JSONDecoder().decode(type, from: data) else {
                log.error("a box item couldn't be read; starting it afresh")
                return nil
            }
            return .found(value)
        case .missing: return .missing
        case .unavailable: return .unavailable
        }
    }

    private static func encode<T: Encodable>(_ value: T) -> Data? { try? JSONEncoder().encode(value) }
}
