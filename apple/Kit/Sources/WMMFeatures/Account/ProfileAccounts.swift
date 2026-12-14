import Foundation
import Observation
import WMMModel

/// The accounts on this Apple TV for a profile to choose from: at a
/// profile's first open, and in Settings › Account & devices › Account on
/// this profile. Grouped by server, each server asked whether it answers;
/// an account on one that doesn't can be chosen once it does. An account
/// with limits is chosen at once; one without (an admin, or anyone the app
/// knows of no limit for, ``DeviceAccount/needsApproval``) is approved
/// first from that person's phone, with the sign-in code (``approval``).
@MainActor
@Observable
public final class ProfileAccountsModel {
    public struct Row: Identifiable, Hashable, Sendable {
        public let account: DeviceAccount
        public let initial: String
        public let name: String
        public let line: String
        /// False while its server doesn't answer.
        public let canChoose: Bool
        public let accessibilityLabel: String
        public var id: String { account.id }
        public var isThisProfiles: Bool { account.isThisProfiles }
    }

    public struct Group: Identifiable, Hashable, Sendable {
        public let server: Server
        /// "Living room server · home.example.net".
        public let title: String
        public let down: Bool
        public let rows: [Row]
        public var id: String { server.id }
    }

    private let profiles: any ProfilesRepository
    private let servers: any ServerRepository
    private let auth: any AuthRepository

    public private(set) var accounts: [DeviceAccount] = []
    /// Whether each server answers as itself, by ID; missing while it is asked.
    public private(set) var answers: [String: Bool] = [:]
    /// The account being chosen at once, while it is.
    public private(set) var choosing: String?
    /// Why the last choice failed.
    public private(set) var error: String?
    /// The code for an account without limits, while it is up.
    public private(set) var approval: SignInModel?

    public init(profiles: any ProfilesRepository, servers: any ServerRepository, auth: any AuthRepository) {
        self.profiles = profiles
        self.servers = servers
        self.auth = auth
        accounts = profiles.accounts()
    }

    public var groups: [Group] {
        var order: [String] = []
        var byServer: [String: [DeviceAccount]] = [:]
        for account in accounts {
            if byServer[account.server.id] == nil { order.append(account.server.id) }
            byServer[account.server.id, default: []].append(account)
        }
        return order.compactMap { id in
            guard let accounts = byServer[id], let server = accounts.first?.server else { return nil }
            let down = answers[id] == false
            return Group(server: server, title: ProfileWords.groupTitle(server), down: down,
                         rows: accounts.map { row($0, down: down) })
        }
    }

    /// Whether there is any account on this Apple TV to choose.
    public var hasAccounts: Bool { !accounts.isEmpty }

    private func row(_ account: DeviceAccount, down: Bool) -> Row {
        Row(account: account, initial: TVServersWords.initial(account.user.name), name: account.user.name,
            line: down ? ProfileWords.whenAnswers(account.server.name) : ProfileWords.line(account),
            canChoose: !down, accessibilityLabel: ProfileWords.accessibilityLabel(account, down: down))
    }

    /// Reads the accounts again, and asks each server whether it answers, all at once.
    public func check() async {
        accounts = profiles.accounts()
        let servers = Dictionary(accounts.map { ($0.server.id, $0.server) }, uniquingKeysWith: { a, _ in a })
        // Asked side by side.
        let profiles = profiles
        let asked = servers.map { id, server in (id, Task { await profiles.answers(server) }) }
        for (id, question) in asked { answers[id] = await question.value }
    }

    /// Chooses `row`'s account for this profile: at once when it has limits
    /// (or is already this profile's), and otherwise opens its code. True
    /// when the account changed here, so the screens go to Home.
    @discardableResult
    public func choose(_ row: Row) async -> Bool {
        guard row.canChoose, choosing == nil else { return false }
        error = nil
        if row.account.needsApproval && !row.isThisProfiles {
            approval = SignInModel(approving: row.account, profiles: profiles, servers: servers, auth: auth)
            return false
        }
        choosing = row.id
        defer { choosing = nil }
        do {
            try await profiles.use(row.account)
            return true
        } catch {
            self.error = error.displayMessage
            accounts = profiles.accounts()
            return false
        }
    }

    /// Choose another account, or Menu, from the code: nothing is chosen.
    public func endApproval() {
        approval?.stopPairing()
        approval = nil
    }

    /// The help beside the focused account in Settings.
    public func help(for row: Row, current: DeviceAccount?) -> [String] {
        ProfileWords.help(for: row.account, down: !row.canChoose, current: current)
    }

    /// This profile's account, when it has one.
    public var current: DeviceAccount? { accounts.first { $0.isThisProfiles } }
}

/// "Watching as Robin" at the top right when the app opens on a profile
/// another profile used last, and after a profile chooses an account: it
/// takes no focus and goes after four seconds.
@MainActor
@Observable
public final class ProfileWelcome {
    public struct Note: Equatable, Sendable {
        public let title: String
        public let line: String
        public let initial: String
    }

    public var note: Note?
    /// The account choice is up (a first open, Settings' Account on this
    /// profile): the next change of account is that choice, and is greeted.
    public var expectsChoice = false
    /// Whether the launch's greeting has been given (or wasn't due).
    private var greetedLaunch = false

    public init() {}

    public static let duration: Duration = .seconds(4)

    public func greet(_ user: User, on server: Server) {
        note = Note(title: ProfileWords.watchingAs(user.name), line: ProfileWords.thisProfilesAccount(server.name),
                    initial: TVServersWords.initial(user.name))
    }

    /// At launch: greets the account when another profile used the app last.
    /// Once a launch, however often the root asks.
    public func launched(_ arrival: ProfileArrival?, user: User?, server: Server?) {
        guard !greetedLaunch else { return }
        greetedLaunch = true
        if arrival == .switched, let user, let server { greet(user, on: server) }
    }

    /// The account in use changed: greeted when it was this profile's choice.
    public func accountChanged(to user: User?, on server: Server?) {
        guard expectsChoice, let user, let server else { return }
        expectsChoice = false
        greet(user, on: server)
    }
}

/// The words of Apple TV's profiles.
public enum ProfileWords {
    public static let kicker = "New on this profile"
    public static let firstOpenTitle = "Choose your account"
    public static let firstOpenBody = "WatchMyMedia opens as this account whenever this profile is using the Apple TV, with its own Continue watching and limits."
    public static let firstOpenNote = "An account without limits is approved once from that person’s phone. You choose once; Settings › Account & devices changes it."
    public static let listLabel = "Accounts on this Apple TV"
    public static let notAnswering = "isn’t answering"
    public static let signInAnother = "Sign in with another account"
    public static let addServer = "Add a server"
    public static let admin = "Admin"
    public static let member = "Member"
    public static let limited = "Limits on what plays"
    public static let thisProfile = "This profile"
    public static let accountRow = "Account on this profile"
    public static let accountRowLine = "WatchMyMedia opens as it on this profile"
    public static let choosePageLede = "Choose who this profile watches as. Only this profile changes."
    public static let rowHint = "Select shows the accounts · Menu goes back to the list"
    public static let newCode = TVSignInWords.newCode
    public static let usePassword = TVSignInWords.usePassword
    public static let chooseAnother = "Choose another account"
    public static let choosingChanges = "Choosing another changes this profile’s account, in Settings › Account & devices."
    public static let changesOnlyThis = "Changing it changes only this profile. The other profiles keep theirs."

    /// "Living room server · home.example.net".
    public static func groupTitle(_ server: Server) -> String { "\(server.name) · \(server.displayAddress)" }

    /// An account's line: "Admin", "Member" or "Limits on what plays".
    public static func line(_ account: DeviceAccount) -> String {
        if account.user.isAdmin { return admin }
        return account.needsApproval ? member : limited
    }

    /// For an account on a server that isn't answering.
    public static func whenAnswers(_ server: String) -> String { "Can be chosen when \(server) answers again" }

    public static func accessibilityLabel(_ account: DeviceAccount, down: Bool) -> String {
        let name = account.user.name, server = account.server.name
        if down { return "\(name) on \(server). \(server) isn’t answering; it can be chosen when it answers again." }
        if account.user.isAdmin { return "\(name), admin on \(server). Approved from \(name)’s phone." }
        if account.needsApproval { return "\(name), member on \(server). Approved from \(name)’s phone." }
        return "\(name), on \(server), with limits on what plays. Chosen at once."
    }

    /// The code's sheet: "Sam approves this once".
    public static func approvesOnce(_ name: String) -> String { "\(name) approves this once" }

    /// "Sam’s account has no limits on Living room server, so choosing it on a new profile needs Sam’s phone."
    public static func approveBody(_ account: DeviceAccount) -> String {
        let name = account.user.name
        return "\(name)’s account has no limits on \(account.server.name), so choosing it on a new profile needs \(name)’s phone."
    }

    /// "2. Sign in there as Sam, and check it shows this code".
    public static func stepTwo(_ name: String) -> String { "2. Sign in there as \(name), and check it shows this code" }

    /// "Good for 9 more minutes. This profile opens as Sam by itself."
    public static func goodFor(expiresAt: Date, name: String, now: Date = .now) -> String {
        let minutes = max(Int((expiresAt.timeIntervalSince(now) / 60).rounded(.up)), 1)
        return "Good for \(minutes) more \(minutes == 1 ? "minute" : "minutes"). This profile opens as \(name) by itself."
    }

    /// "Watching as Robin".
    public static func watchingAs(_ name: String) -> String { "Watching as \(name)" }

    /// "Living room server · this profile’s account".
    public static func thisProfilesAccount(_ server: String) -> String { "\(server) · this profile’s account" }

    /// The row's value: "Sam · Living room server".
    public static func accountValue(_ account: DeviceAccount) -> String { "\(account.user.name) · \(account.server.name)" }

    /// The help beside Account on this profile: "This profile of the Apple TV opens WatchMyMedia as Sam, with Sam’s Continue watching and limits."
    public static func rowHelp(_ name: String) -> [String] {
        ["This profile of the Apple TV opens WatchMyMedia as \(name), with \(name)’s Continue watching and limits.", changesOnlyThis]
    }

    /// The help beside an account in Settings' list.
    public static func help(for account: DeviceAccount, down: Bool, current: DeviceAccount?) -> [String] {
        let name = account.user.name, server = account.server.name
        let who = account.user.isAdmin ? "An admin of \(server)." : account.needsApproval ? "A member of \(server)." : "On \(server), with limits on what plays."
        if account.isThisProfiles { return [who, "This profile opens as \(name)."] }
        if down { return [who, "\(server) isn’t answering. \(name) can be chosen when it answers again."] }
        var lines = [who]
        lines.append(account.needsApproval
            ? "\(name) approves this once from a phone, with a code: choosing \(name) shows it."
            : "Choosing \(name) changes this profile’s account at once.")
        if let current, current.id != account.id {
            lines.append("\(current.user.name) stays signed in on this Apple TV for the profiles that use \(current.user.name).")
        }
        return lines
    }

    /// The hint under an account in Settings' list: "Select shows the code · Menu keeps Sam".
    public static func accountHint(_ account: DeviceAccount, current: DeviceAccount?) -> String {
        let select = account.needsApproval && !account.isThisProfiles ? "Select shows the code" : "Select chooses"
        return current.map { "\(select) · Menu keeps \($0.user.name)" } ?? select
    }

    /// Under Sign out of this Apple TV, with profiles: "Profiles that use Sam’s account choose one again".
    public static func signOutLine(_ name: String) -> String { "Profiles that use \(name)’s account choose one again" }

    /// After This Apple TV's facts: "3 profiles use WatchMyMedia"; nothing for one.
    public static func profilesLine(_ count: Int) -> String? { count > 1 ? "\(count) profiles use WatchMyMedia" : nil }

    /// Home when the account's server doesn't answer, on a profile.
    public static func downTitle(_ server: String) -> String { "\(server) isn’t answering" }

    public static func downBody(name: String, server: String) -> String {
        "\(name)’s account is on \(server). It may be off or restarting; Home comes back by itself when it answers."
    }
}
