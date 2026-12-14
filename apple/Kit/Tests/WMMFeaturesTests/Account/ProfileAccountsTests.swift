import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// Apple TV profiles: the accounts a profile chooses from, grouped by
/// server; an account with limits chosen at once and one without approved
/// by code; a server that doesn't answer; the note after a switch; the words.
@MainActor
@Suite struct ProfileAccountsTests {
    init() { FakeLatency.duration = .zero }

    /// A profile's first open: the box's accounts, none of them this profile's.
    @MainActor
    private struct FirstOpen {
        let servers = FakeServerRepository(signedIn: false, chosen: false)
        let auth: FakeAuthRepository
        let profiles: FakeProfilesRepository
        let model: ProfileAccountsModel

        init(cabinDown: Bool = false) {
            auth = FakeAuthRepository(servers: servers, client: .fakeAppleTV)
            profiles = FakeProfilesRepository(servers: servers)
            profiles.cabinDown = cabinDown
            profiles.pairingApproval = .zero
            model = ProfileAccountsModel(profiles: profiles, servers: servers, auth: auth)
        }

        func row(_ name: String, on server: Server) throws -> ProfileAccountsModel.Row {
            try #require(model.groups.first { $0.server.id == server.id }?.rows.first { $0.name == name })
        }
    }

    @Test func theAccountsAreGroupedByServerWithWhatEachIs() async {
        let s = FirstOpen()
        await s.model.check()
        #expect(s.model.groups.map(\.title) == ["Living room server · 192.168.1.20:27587", "Cabin server · 192.0.2.31:27587"])
        #expect(s.model.groups.first?.rows.map(\.name) == ["Sam", "Robin", "Juniper"])
        #expect(s.model.groups.first?.rows.map(\.line) == ["Admin", "Member", "Limits on what plays"])
        #expect(s.model.groups.first?.rows.map(\.initial) == ["S", "R", "J"])
        #expect(s.model.groups.allSatisfy { !$0.down })
        #expect(s.model.current == nil)
        #expect(s.model.hasAccounts)
    }

    @Test func anAccountOnAServerThatDoesntAnswerWaitsForIt() async throws {
        let s = FirstOpen(cabinDown: true)
        await s.model.check()
        let cabin = try #require(s.model.groups.last)
        #expect(cabin.down)
        let sam = try s.row("Sam", on: FakeServers.cabin)
        #expect(!sam.canChoose)
        #expect(sam.line == "Can be chosen when Cabin server answers again")
        #expect(sam.accessibilityLabel == "Sam on Cabin server. Cabin server isn’t answering; it can be chosen when it answers again.")
        #expect(await s.model.choose(sam) == false)
        #expect(s.auth.user == nil)
    }

    @Test func anAccountWithLimitsIsChosenAtOnce() async throws {
        let s = FirstOpen()
        let juniper = try s.row("Juniper", on: FakeServers.livingRoom)
        #expect(!juniper.account.needsApproval)
        #expect(await s.model.choose(juniper))
        #expect(s.model.approval == nil)
        #expect(s.auth.user?.name == "Juniper")
        #expect(s.servers.current?.server.id == FakeServers.livingRoom.id)
    }

    @Test func anAccountWithoutLimitsIsApprovedByCodeFirst() async throws {
        let s = FirstOpen()
        for name in ["Sam", "Robin"] {
            let row = try s.row(name, on: FakeServers.livingRoom)
            #expect(row.account.needsApproval, "\(name): an admin, or a member the app knows of no limit for")
            #expect(await s.model.choose(row) == false)
            let approval = try #require(s.model.approval)
            #expect(approval.approving?.id == row.id)
            #expect(approval.codeSignIn, "the code first")
            #expect(approval.name == name, "the password form has the account's name")
            #expect(approval.server?.id == FakeServers.livingRoom.id)
            #expect(s.auth.user == nil, "nothing changes until it is approved")
            s.model.endApproval()
            #expect(s.model.approval == nil)
        }
    }

    @Test func theCodesApprovalMakesTheAccountThisProfiles() async throws {
        let s = FirstOpen()
        let sam = try s.row("Sam", on: FakeServers.cabin)
        await s.model.choose(sam)
        let approval = try #require(s.model.approval)
        await approval.pair()
        #expect(s.auth.user?.name == "Sam")
        #expect(s.servers.current?.server.id == FakeServers.cabin.id)
    }

    @Test func thePasswordFormSignsInOnTheAccountsServer() async throws {
        let s = FirstOpen()
        await s.model.choose(try s.row("Robin", on: FakeServers.livingRoom))
        let approval = try #require(s.model.approval)
        approval.usePassword()
        approval.password = "password"
        await approval.signIn()
        #expect(approval.error == nil)
        #expect(s.auth.user?.name == "Robin")
    }

    @Test func settingsMarksThisProfilesAccountAndChoosingItAgainChangesNothing() async throws {
        let s = FirstOpen()
        try await s.profiles.use(DeviceAccount(server: FakeServers.livingRoom, user: FakeProfilesRepository.sam))
        let model = ProfileAccountsModel(profiles: s.profiles, servers: s.servers, auth: s.auth)
        let current = try #require(model.current)
        #expect(current.user.name == "Sam")
        #expect(model.groups.first?.rows.map(\.isThisProfiles) == [true, false, false])
        let sam = try #require(model.groups.first?.rows.first)
        #expect(await model.choose(sam), "no code for the account it has")
        #expect(model.approval == nil)
    }

    @Test func theHelpSaysWhatChoosingDoes() async throws {
        let s = FirstOpen()
        try await s.profiles.use(DeviceAccount(server: FakeServers.livingRoom, user: FakeProfilesRepository.sam))
        let model = ProfileAccountsModel(profiles: s.profiles, servers: s.servers, auth: s.auth)
        let rows = try #require(model.groups.first?.rows)
        #expect(model.help(for: rows[0], current: model.current) == ["An admin of Living room server.", "This profile opens as Sam."])
        #expect(model.help(for: rows[1], current: model.current) == [
            "A member of Living room server.",
            "Robin approves this once from a phone, with a code: choosing Robin shows it.",
            "Sam stays signed in on this Apple TV for the profiles that use Sam.",
        ])
        #expect(model.help(for: rows[2], current: model.current) == [
            "On Living room server, with limits on what plays.",
            "Choosing Juniper changes this profile’s account at once.",
            "Sam stays signed in on this Apple TV for the profiles that use Sam.",
        ])
        #expect(ProfileWords.accountHint(rows[1].account, current: model.current) == "Select shows the code · Menu keeps Sam")
        #expect(ProfileWords.accountHint(rows[2].account, current: model.current) == "Select chooses · Menu keeps Sam")
    }

    @Test func needsApprovalUnlessTheAccountHasALimit() {
        let server = FakeServers.livingRoom
        #expect(DeviceAccount(server: server, user: User(id: 1, name: "A", isAdmin: true)).needsApproval)
        #expect(DeviceAccount(server: server, user: User(id: 1, name: "A", isAdmin: true, maxQuality: "1080p")).needsApproval, "an admin's limits are their own to lift")
        #expect(DeviceAccount(server: server, user: User(id: 2, name: "B", isAdmin: false)).needsApproval)
        #expect(!DeviceAccount(server: server, user: User(id: 2, name: "B", isAdmin: false, maxQuality: "720p")).needsApproval)
    }

    // MARK: The note

    @Test func theLaunchGreetsTheAccountOnlyAfterASwitchAndOnce() {
        let robin = FakeProfilesRepository.robin, server = FakeServers.livingRoom
        let same = ProfileWelcome()
        same.launched(.same, user: robin, server: server)
        #expect(same.note == nil)

        let switched = ProfileWelcome()
        switched.launched(.switched, user: robin, server: server)
        #expect(switched.note == ProfileWelcome.Note(title: "Watching as Robin", line: "Living room server · this profile’s account", initial: "R"))
        switched.note = nil
        switched.launched(.switched, user: robin, server: server)
        #expect(switched.note == nil, "once a launch")

        let firstOpen = ProfileWelcome()
        firstOpen.launched(.switched, user: nil, server: nil)
        #expect(firstOpen.note == nil, "nobody to greet before the profile chooses")
    }

    @Test func aChangeOfAccountIsGreetedOnlyWhenTheProfileChoseIt() {
        let welcome = ProfileWelcome()
        welcome.accountChanged(to: FakeProfilesRepository.sam, on: FakeServers.cabin)
        #expect(welcome.note == nil, "a server switch has its own note")
        welcome.expectsChoice = true
        welcome.accountChanged(to: FakeProfilesRepository.sam, on: FakeServers.cabin)
        #expect(welcome.note?.title == "Watching as Sam")
        #expect(welcome.note?.line == "Cabin server · this profile’s account")
        #expect(!welcome.expectsChoice)
    }

    // MARK: Words

    @Test func theWords() {
        let sam = DeviceAccount(server: FakeServers.livingRoom, user: FakeProfilesRepository.sam)
        #expect(ProfileWords.approvesOnce("Sam") == "Sam approves this once")
        #expect(ProfileWords.approveBody(sam) == "Sam’s account has no limits on Living room server, so choosing it on a new profile needs Sam’s phone.")
        #expect(ProfileWords.stepTwo("Sam") == "2. Sign in there as Sam, and check it shows this code")
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        #expect(ProfileWords.goodFor(expiresAt: now.addingTimeInterval(530), name: "Sam", now: now) == "Good for 9 more minutes. This profile opens as Sam by itself.")
        #expect(ProfileWords.goodFor(expiresAt: now.addingTimeInterval(20), name: "Sam", now: now) == "Good for 1 more minute. This profile opens as Sam by itself.")
        #expect(ProfileWords.accountValue(sam) == "Sam · Living room server")
        #expect(ProfileWords.signOutLine("Sam") == "Profiles that use Sam’s account choose one again")
        #expect(ProfileWords.profilesLine(3) == "3 profiles use WatchMyMedia")
        #expect(ProfileWords.profilesLine(1) == nil)
        #expect(ProfileWords.downTitle("Living room server") == "Living room server isn’t answering")
        #expect(ProfileWords.downBody(name: "Robin", server: "Living room server")
            == "Robin’s account is on Living room server. It may be off or restarting; Home comes back by itself when it answers.")
    }
}
