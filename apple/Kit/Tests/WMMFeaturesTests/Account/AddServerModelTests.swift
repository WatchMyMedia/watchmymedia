import Foundation
import Observation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

@MainActor
@Suite struct AddServerModelTests {
    @Test func theAppsFakesRestoreTheOriginalAccountWhenSignInIsCancelled() async throws {
        FakeLatency.duration = .zero
        let services = AppServices.fake(client: .fakePad)
        let model = try #require(AddServerModel(servers: services.servers, auth: services.auth))
        model.picker.address = FakeServers.officeMini.baseURL.absoluteString
        await model.connectToAddress()
        #expect(model.phase == .signingIn)
        #expect(services.auth.user == nil)
        model.signIn?.name = "Robin"
        model.signIn?.password = "unfinished"
        await model.cancel()
        #expect(model.outcome == .cancelled)
        #expect(services.servers.current?.server == FakeServers.livingRoom)
        #expect(services.auth.user?.name == "Sam")
        #expect(services.servers.saved.first { $0.id == FakeServers.officeMini.id }?.signedIn == false)
    }

    @Test func theAppsFakesSignInAndSwitchBetweenRememberedAccounts() async throws {
        FakeLatency.duration = .zero
        let services = AppServices.fake(client: .fakePad)
        let model = try #require(AddServerModel(servers: services.servers, auth: services.auth))
        model.picker.address = FakeServers.officeMini.baseURL.absoluteString
        await model.connectToAddress()
        let form = try #require(model.signIn)
        form.name = "Robin"
        form.password = "password"
        await form.signIn()
        model.accountChanged()
        #expect(model.outcome == .added)
        #expect(services.auth.user?.name == "Robin")

        // Living room server is registered: its address isn't added again, and nothing changes.
        let returning = try #require(AddServerModel(servers: services.servers, auth: services.auth))
        returning.picker.address = FakeServers.livingRoom.baseURL.absoluteString
        await returning.connectToAddress()
        #expect(returning.outcome == nil)
        #expect(returning.phase == .picking)
        #expect(returning.chooseProblem == SettingsNotice(
            title: "Living room server is already added",
            body: "Choose it in Servers to switch to it. You’re still on Office Mac mini."))
        #expect(services.auth.user?.name == "Robin")
        #expect(services.servers.current?.server.id == FakeServers.officeMini.id)
        #expect(services.servers.saved.first { $0.id == FakeServers.livingRoom.id }?.signedIn == true)
    }

    @Test func startsOnlyForASignedInAccount() {
        let account = SwitchAccount()
        account.users = [:]
        #expect(AddServerModel(servers: account, auth: account) == nil)
    }

    /// A sign-in kept from before a reinstall, for a server this install has
    /// never listed: choosing the server signs in at once.
    @Test func aKeptSignInFinishesWithoutAForm() async throws {
        let account = SwitchAccount()
        account.entries[FakeServers.officeMini.id] = nil
        account.probeAnswer = FakeServers.officeMini
        account.users[FakeServers.officeMini.baseURL] = viewer
        let model = try #require(AddServerModel(servers: account, auth: account))
        model.picker.address = FakeServers.officeMini.baseURL.absoluteString
        await model.connectToAddress()
        #expect(model.outcome == .added)
        #expect(model.skippedSignIn)
        #expect(model.signIn == nil)
        #expect(account.user == viewer)
        #expect(account.users[FakeServers.livingRoom.baseURL] == sam)
        #expect(model.finished(device: "iPhone", signedIn: 2)?.title == "Office Mac mini is added")
    }

    @Test func anAddressThatReachesARegisteredServerIsNotAddedAgain() async throws {
        let account = SwitchAccount()
        account.users[FakeServers.officeMini.baseURL] = viewer
        let model = try #require(AddServerModel(servers: account, auth: account))
        model.picker.address = FakeServers.officeMini.baseURL.absoluteString
        await model.connectToAddress()
        #expect(model.phase == .picking)
        #expect(account.selected.isEmpty, "nothing is chosen")
        #expect(model.chooseProblem?.title == "Office Mac mini is already added")
        #expect(account.user == sam)
    }

    @Test func newServerWaitsForPasswordAndKeepsTheOriginalSignIn() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        #expect(model.phase == .signingIn)
        #expect(model.outcome == nil)
        #expect(account.user == nil)
        let form = try #require(model.signIn)
        form.name = "Robin"
        form.password = "password"
        await form.signIn()
        model.accountChanged()
        #expect(model.outcome == .added)
        #expect(account.user == viewer)
        #expect(account.users[FakeServers.livingRoom.baseURL] == sam)
    }

    @Test func protectedServerKeepsPairingInTheSwitch() async throws {
        let (account, model) = try fixture()
        model.picker.address = FakeServers.remoteHome.baseURL.absoluteString
        await model.connectToAddress()
        #expect(model.signIn?.codeSignIn == true)
        #expect(model.outcome == nil)
        account.users[FakeServers.remoteHome.baseURL] = viewer
        model.accountChanged()
        #expect(model.outcome == .added)
    }

    @Test func cancellingTheListDoesNotReselectOrSignOut() async throws {
        let (account, model) = try fixture()
        await model.cancel()
        #expect(model.outcome == .cancelled)
        #expect(account.selected.isEmpty)
        #expect(account.user == sam)
    }

    @Test func cancellingSignInRestoresTheOriginalAccountOffline() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        account.probeError = URLError(.notConnectedToInternet)
        await model.cancel()
        #expect(model.outcome == .cancelled)
        #expect(account.current?.server == FakeServers.livingRoom)
        #expect(account.user == sam)
        #expect(account.probed.count == 1)
    }

    @Test func backRestoresTheAccountAndOffersAnotherChoice() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        model.signIn?.password = "unfinished"
        await model.backToPicker()
        #expect(model.phase == .picking)
        #expect(model.signIn == nil)
        #expect(account.user == sam)
        model.picker.address = FakeServers.remoteHome.baseURL.absoluteString
        await model.connectToAddress()
        #expect(model.signIn?.codeSignIn == true)
        #expect(model.signIn?.password.isEmpty == true)
    }

    @Test func failedSelectionKeepsThePickerAndCanRetry() async throws {
        let (account, model) = try fixture()
        account.selectError = APIError(status: nil, message: "Selection failed.")
        await model.connectToAddress()
        #expect(model.phase == .picking)
        #expect(model.picker.failure?.kind == .other("Selection failed."))
        #expect(account.user == sam)
        account.selectError = nil
        await model.connectToAddress()
        #expect(model.phase == .signingIn)
    }

    @Test func cancellationWaitsForAnInFlightProbe() async throws {
        let (account, model) = try fixture()
        account.holdProbe = true
        let connect = Task { await model.connectToAddress() }
        #expect(await eventually { account.probeGate != nil })
        await model.cancel()
        #expect(model.phase == .connecting)
        account.releaseProbe()
        await connect.value
        await model.cancel()
        #expect(model.outcome == .cancelled)
        #expect(account.user == sam)
    }

    @Test func signOutDuringAProbePreventsItsLateSelection() async throws {
        let (account, model) = try fixture()
        account.holdProbe = true
        let connect = Task { await model.connectToAddress() }
        #expect(await eventually { account.probeGate != nil })
        await account.signOut()
        model.accountChanged()
        account.releaseProbe()
        await connect.value
        #expect(model.outcome == .accountChanged)
        #expect(account.selected.isEmpty)
        #expect(account.user == nil)
    }

    /// The screens say the account changed as soon as the server is chosen,
    /// which can be before connecting to it has returned.
    @Test func theServerBeingAddedComingIntoUseInterruptsNothing() async throws {
        let (account, model) = try fixture()
        account.onSelect = { [weak model] in model?.accountChanged() }
        await model.connectToAddress()
        #expect(model.outcome == nil)
        #expect(model.phase == .signingIn)
        #expect(model.signingInTo?.id == FakeServers.officeMini.id)

        // Another server coming into use meanwhile does interrupt it.
        let (other, interrupted) = try fixture()
        other.onSelect = { [weak interrupted] in
            other.currentID = FakeServers.remoteHome.id
            interrupted?.accountChanged()
        }
        await interrupted.connectToAddress()
        #expect(interrupted.outcome == .accountChanged)
    }

    @Test func externalAccountChangeDoesNotRestoreOverTheNewContext() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        try await account.select(FakeServers.remoteHome)
        model.accountChanged()
        await model.cancel()
        #expect(model.outcome == .accountChanged)
        #expect(account.current?.server == FakeServers.remoteHome)
    }

    @Test func returningToTheSameAccountDoesNotReviveAnInterruptedProbe() async throws {
        let (account, model) = try fixture()
        account.holdProbe = true
        let connect = Task { await model.connectToAddress() }
        #expect(await eventually { account.probeGate != nil })
        await account.signOut()
        model.accountChanged()
        account.users[FakeServers.livingRoom.baseURL] = sam
        model.accountChanged()
        account.releaseProbe()
        await connect.value
        #expect(model.outcome == .accountChanged)
        #expect(account.selected.isEmpty)
        #expect(account.user == sam)
    }

    @Test func anOriginalServerForgottenMeanwhileIsNotRecreated() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        await account.forget(serverID: FakeServers.livingRoom.id)
        await model.cancel()
        #expect(model.outcome == .accountChanged)
        #expect(!account.saved.contains { $0.id == FakeServers.livingRoom.id })
        #expect(account.current?.server == FakeServers.officeMini)
    }

    @Test func cancellationNeverMovesCredentialsToAChangedOrigin() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        var replacement = FakeServers.livingRoom
        replacement.baseURL = URL(string: "https://another.example.net")!
        account.entries[replacement.id] = replacement
        await model.cancel()
        #expect(model.outcome == .accountChanged)
        #expect(account.selected == [FakeServers.officeMini])
        #expect(account.users[replacement.baseURL] == nil)
    }

    @Test func cancellationDoesNotResurrectARevokedAccount() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        account.users[FakeServers.livingRoom.baseURL] = nil
        await model.cancel()
        #expect(model.outcome == .accountChanged)
        #expect(account.current?.server == FakeServers.livingRoom)
        #expect(account.user == nil)
    }

    @Test func failedRestorationShowsTheErrorAndAllowsRetry() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        account.selectError = APIError(status: nil, message: "Try again.")
        await model.cancel()
        #expect(model.phase == .signingIn)
        #expect(model.error?.contains("Try again.") == true)
        #expect(account.user == nil)
        account.selectError = nil
        await model.cancel()
        #expect(model.outcome == .cancelled)
        #expect(account.user == sam)
    }

    // MARK: Registered servers

    @Test func serversAlreadyRegisteredLeaveThePickerAndAreNamedUnderIt() async throws {
        FakeLatency.duration = .zero
        let servers = FakeServerRepository(several: true)
        let auth = FakeAuthRepository(servers: servers)
        let model = try #require(AddServerModel(servers: servers, auth: auth))
        model.picker.lookOnNetwork()
        // Living room server announces itself, and so does the Office Mac mini; only the second is offered.
        #expect(servers.discovered.map(\.name) == ["Living room server", "Office Mac mini"])
        #expect(model.picker.found.map(\.name) == ["Office Mac mini"])
        #expect(model.picker.look == .found)
        #expect(model.picker.remembered.isEmpty, "Cabin server and Den server are registered")
        #expect(model.alreadyAdded == "Already added: Living room server, Cabin server, Den server.")

        // A server chosen once and never signed in to is still offered.
        try await servers.select(FakeServers.remoteHome)
        try await servers.select(FakeServers.livingRoom)
        let again = try #require(AddServerModel(servers: servers, auth: auth))
        #expect(again.picker.remembered.map(\.name) == ["home.watchmy.media"])
    }

    @Test func addingAServerEndsOnItWithEveryOtherStillSignedIn() async throws {
        FakeLatency.duration = .zero
        let servers = FakeServerRepository(several: true)
        let auth = FakeAuthRepository(servers: servers)
        let model = try #require(AddServerModel(servers: servers, auth: auth))
        model.picker.lookOnNetwork()
        await model.choose(try #require(model.picker.found.first))
        #expect(model.phase == .signingIn)
        let form = try #require(model.signIn)
        form.name = "Sam"
        form.password = "password"
        await form.signIn()
        model.accountChanged()
        #expect(model.outcome == .added)
        #expect(model.addedServer?.id == FakeServers.officeMini.id)
        #expect(servers.current?.server.id == FakeServers.officeMini.id, "the new server is the one in use")
        let signedIn = servers.registered.filter(\.signedIn)
        #expect(signedIn.map(\.server.name) == ["Office Mac mini", "Living room server", "Cabin server", "Den server"])
        let words = try #require(model.finished(device: "iPhone", signedIn: signedIn.count))
        #expect(words.title == "Office Mac mini is added")
        #expect(words.whatChanged == ["This iPhone is signed in to 4 servers. Search looks in all of them."])
    }

    @Test func aFailureAtAnyStepLeavesTheAppOnTheServerItWasOn() async throws {
        FakeLatency.duration = .zero
        let servers = FakeServerRepository(several: true)
        let auth = FakeAuthRepository(servers: servers)
        let model = try #require(AddServerModel(servers: servers, auth: auth))
        // Den server's address doesn't answer.
        model.picker.address = FakeServers.den.baseURL.absoluteString
        await model.connectToAddress()
        #expect(model.phase == .picking)
        #expect(model.chooseProblem?.body.hasSuffix("You’re still on Living room server.") == true)
        #expect(servers.current?.server.id == FakeServers.livingRoom.id)
        #expect(auth.user?.name == "Sam")
    }

    /// A registered server whose sign-in ended, chosen in Servers: the same steps, starting on Sign in.
    @Test func signingInAgainToARegisteredServerStartsOnSignIn() async throws {
        FakeLatency.duration = .zero
        let servers = FakeServerRepository()
        let auth = FakeAuthRepository(servers: servers)
        let model = try #require(AddServerModel(servers: servers, auth: auth))
        #expect(!model.picker.remembered.contains { $0.id == FakeServers.remoteHome.id }, "registered, so not offered as new")
        await model.signIn(to: FakeServers.remoteHome.id)
        #expect(model.phase == .signingIn)
        #expect(model.signingInAgain)
        #expect(model.signInTitle == "Sign in to home.watchmy.media")
        #expect(model.signIn?.codeSignIn == true, "it takes no passwords from apps")
        await model.cancel()
        #expect(model.outcome == .cancelled)
        #expect(servers.current?.server.id == FakeServers.livingRoom.id)
        #expect(auth.user?.name == "Sam")
    }

    // MARK: From a link

    private let toOffice = ConnectLink(address: "http://office-mini.local:27587", name: "Robin")!
    private let toHome = ConnectLink(address: FakeServers.remoteHome.baseURL.absoluteString)!

    @Test func aLinkConnectsAndOpensSignInWithItsName() async throws {
        let (account, model) = try fixture()
        model.picker.address = ""
        #expect(await model.connect(to: toOffice))
        #expect(account.probed == ["office-mini.local:27587"])
        #expect(model.phase == .signingIn)
        #expect(model.signIn?.name == "Robin")
        #expect(model.signIn?.password == "")
        await model.cancel()
        #expect(account.user == sam, "as cancelling any other")
    }

    @Test func aLinkWithNoNameLeavesItEmpty() async throws {
        let (_, model) = try fixture()
        await model.connect(to: ConnectLink(address: toOffice.address)!)
        #expect(model.phase == .signingIn)
        #expect(model.signIn?.name == "")
    }

    @Test func aLinkThatDoesNotAnswerLeavesItsAddressToPutRight() async throws {
        let (account, model) = try fixture()
        account.probeError = ServerUnreachableError(address: toOffice.address, homeOnly: true)
        #expect(await model.connect(to: toOffice))
        #expect(model.phase == .picking)
        #expect(model.picker.address == toOffice.address)
        #expect(model.chooseProblem?.body.hasSuffix("You’re still on Living room server.") == true)
        #expect(account.user == sam)
    }

    @Test func aLinkToAServerAddedAlreadyIsRefusedAsItsAddressIs() async throws {
        let account = SwitchAccount()
        account.users[FakeServers.officeMini.baseURL] = viewer
        let model = try #require(AddServerModel(servers: account, auth: account))
        await model.connect(to: toOffice)
        #expect(model.chooseProblem?.title == "Office Mac mini is already added")
        #expect(account.selected.isEmpty)
    }

    /// Add a server is off with the list full, but a link still leads to it.
    @Test func aLinkWithTheListFullSaysToRemoveOne() async throws {
        let account = SwitchAccount()
        for n in 2...maximumRegisteredServers {
            let server = Server(id: "srv-\(n)", name: "Server \(n)", baseURL: URL(string: "https://server\(n).example.net")!, version: "1.0.0", apiLevel: 9)
            account.entries[server.id] = server
            account.users[server.baseURL] = viewer
        }
        #expect(account.registered.count == maximumRegisteredServers)
        let model = try #require(AddServerModel(servers: account, auth: account, device: "iPhone"))
        await model.connect(to: toOffice)
        #expect(model.phase == .picking)
        #expect(model.chooseProblem == SettingsNotice(title: "This iPhone keeps up to 12 servers",
                                                      body: "Remove one in Settings › Server, then add this one. You’re still on Living room server."))
        #expect(model.picker.failure?.worthRetyping == false)
        #expect(account.selected.isEmpty)
        // One of those already added is still said to be that.
        await model.connect(to: ConnectLink(address: "server3.example.net")!)
        #expect(model.chooseProblem?.title == "Server 3 is already added")
    }

    @Test func aLinkTakesThePlaceOfAnAddressBeingTried() async throws {
        let (account, model) = try fixture()
        account.holdProbe = true
        let first = Task { await model.connectToAddress() }
        #expect(await eventually { account.probeGate != nil })
        account.holdProbe = false
        #expect(await model.connect(to: toHome))
        await first.value
        #expect(model.phase == .signingIn)
        #expect(model.signingInTo?.id == FakeServers.remoteHome.id)
        #expect(account.selected == [FakeServers.remoteHome], "the first was given up")
        #expect(model.picker.failure == nil)
    }

    @Test func aLinkTakesThePlaceOfASignInUnderWay() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        model.signIn?.name = "Robin"
        model.signIn?.password = "unfinished"
        #expect(await model.connect(to: toHome))
        #expect(model.phase == .signingIn)
        #expect(model.signingInTo?.id == FakeServers.remoteHome.id)
        #expect(model.signIn?.password == "")
        await model.cancel()
        #expect(account.current?.server == FakeServers.livingRoom)
        #expect(account.user == sam)
    }

    @Test func aLinkIsLeftToNewStepsOnceTheseHaveFinished() async throws {
        let (account, model) = try fixture()
        await model.connectToAddress()
        account.users[FakeServers.officeMini.baseURL] = viewer
        model.accountChanged()
        #expect(model.outcome == .added)
        #expect(await !model.connect(to: toHome))
        #expect(model.outcome == .added)
        #expect(model.addedServer?.id == FakeServers.officeMini.id)
        #expect(account.probed.count == 1)
    }

    private func fixture() throws -> (SwitchAccount, AddServerModel) {
        let account = SwitchAccount()
        let model = try #require(AddServerModel(servers: account, auth: account))
        model.picker.address = FakeServers.officeMini.baseURL.absoluteString
        return (account, model)
    }
}

/// Unlike a loose auth stub, the current user follows the selected endpoint,
/// as LocalStore does. No credentials are manufactured by selecting a server.
@MainActor
@Observable
final class SwitchAccount: ServerRepository, AuthRepository {
    var entries = Dictionary(uniqueKeysWithValues: [FakeServers.livingRoom, FakeServers.officeMini, FakeServers.remoteHome].map { ($0.id, $0) })
    var users: [URL: User] = [FakeServers.livingRoom.baseURL: sam]
    var currentID = FakeServers.livingRoom.id
    var selected: [Server] = []
    var probed: [String] = []
    var selectError: (any Error)?
    /// Runs once a server has been chosen, before ``select(_:)`` returns.
    var onSelect: (() -> Void)?
    var probeError: (any Error)?
    /// What answers at every address, when set: another server than the one remembered there.
    var probeAnswer: Server?
    var holdProbe = false
    var probeGate: CheckedContinuation<Void, Never>?
    var discovered: [DiscoveredServer] = []
    var localNetworkDenied = false
    var deviceName = "Sam’s iPad"

    var user: User? { entries[currentID].flatMap { users[$0.baseURL] } }
    var saved: [SavedServer] { entries.values.map(savedServer) }
    var current: SavedServer? { entries[currentID].map(savedServer) }
    private func savedServer(_ server: Server) -> SavedServer {
        SavedServer(server: server, userName: users[server.baseURL]?.name, signedIn: users[server.baseURL] != nil, lastUsedAt: .now)
    }

    var lookedOnNetwork = false
    func rememberLooked() { lookedOnNetwork = true }
    func startDiscovery() {}
    func stopDiscovery() {}
    func refreshCurrent() async {}
    func localAddress() async -> URL? { nil }
    func probe(_ address: String) async throws -> Server {
        probed.append(address)
        if holdProbe {
            // Held until released, or until the caller gives up on it, as a request is.
            await withTaskCancellationHandler {
                await withCheckedContinuation { probeGate = $0 }
            } onCancel: {
                Task { @MainActor in self.releaseProbe() }
            }
            try Task.checkCancellation()
        }
        if let probeError { throw probeError }
        if let probeAnswer { return probeAnswer }
        // An address may be typed without its scheme.
        return try #require(entries.values.first { $0.baseURL.absoluteString == address || $0.baseURL.absoluteString.hasSuffix("//\(address)") })
    }
    func releaseProbe() { probeGate?.resume(); probeGate = nil }
    func select(_ server: Server) async throws {
        if let selectError { throw selectError }
        selected.append(server)
        entries[server.id] = server
        currentID = server.id
        onSelect?()
    }
    func forget(serverID: String) async {
        if let server = entries.removeValue(forKey: serverID) { users[server.baseURL] = nil }
    }
    func signIn(name: String, password: String) async throws -> User {
        let server = try #require(entries[currentID])
        users[server.baseURL] = viewer
        return viewer
    }
    func signOut() async {
        if let server = entries[currentID] { users[server.baseURL] = nil }
    }
    func pair() -> AsyncStream<PairingState> { AsyncStream { $0.finish() } }
    func setDeviceName(_ name: String) async { deviceName = name }
    func sessions(all: Bool) async throws -> [DeviceSession] { [] }
    func revoke(sessionID: String) async throws {}
    func lookUpPairing(code: String) async throws -> PendingDevice { throw CancellationError() }
    func approvePairing(code: String) async throws -> PendingDevice { throw CancellationError() }
}
