import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

@MainActor
@Suite struct ServerPickerModelTests {
    init() { FakeLatency.duration = .zero }

    // MARK: Lists

    @Test func listsServersFoundHereAndThoseUsedBefore() {
        let servers = FakeServerRepository()
        let model = ServerPickerModel(servers: servers)
        model.lookOnNetwork()

        #expect(model.found.map(\.name) == ["Living room server", "Office Mac mini"])
        #expect(model.found.map(\.detail) == ["Signed in as Sam", "Not signed in"])
        #expect(model.remembered.map(\.name) == ["home.watchmy.media", "Old NAS"], "one found here isn't listed twice")
        #expect(model.remembered.map(\.detail) == ["Sam · last used 3 days ago", "Too old for this app"])
        #expect(model.remembered[0].kind == .remembered)
        #expect(!model.remembered[0].tooOld)
        for row in model.found + model.remembered {
            #expect(!row.detail.contains(":27587") && !row.detail.contains("v0."), "no address or version: \(row.detail)")
        }
    }

    @Test func aServerUsedBeforeWhereNobodySignedInSaysSo() {
        let servers = TestServers()
        servers.saved = [SavedServer(server: FakeServers.officeMini, userName: nil, signedIn: false, lastUsedAt: .now)]
        #expect(ServerPickerModel(servers: servers).remembered.map(\.detail) == ["Not signed in"])
    }

    @Test func aRememberedServerTooOldSaysSoAndIsRefused() async throws {
        let servers = FakeServerRepository(signedIn: false, chosen: false)
        let model = ServerPickerModel(servers: servers)
        let old = try #require(model.remembered.first { $0.name == "Old NAS" })
        #expect(old.tooOld)
        #expect(await !model.choose(old))
        #expect(model.failure?.notice() == SettingsNotice(
            title: "That server is too old for this app",
            body: "It is on v0.6.0, and this app needs server 0.1.0 or newer. Update that server, then try again."))
        #expect(servers.current == nil)
    }

    @Test func aServerTooOldIsMarkedInTheList() {
        let servers = TestServers()
        servers.discovered = [DiscoveredServer(id: "old", name: "Attic NAS", baseURL: URL(string: "http://192.168.1.9:27587")!, version: "0.0.9", apiLevel: 0)]
        let model = ServerPickerModel(servers: servers)
        #expect(model.found[0].tooOld)
        #expect(model.found[0].detail == "Too old for this app")
    }

    @Test func forgettingARememberedServerRemovesIt() async {
        let servers = FakeServerRepository()
        let model = ServerPickerModel(servers: servers)
        model.lookOnNetwork()
        await model.forget(model.remembered[0])
        #expect(model.remembered.map(\.name) == ["Old NAS"])
        #expect(!servers.saved.contains { $0.server.id == FakeServers.remoteHome.id })
    }

    // MARK: Looking on this network

    /// The system asks for local network access at the first browse: opening
    /// the screen must never be what makes it ask.
    @Test func nothingIsLookedForUntilThePersonAsks() {
        let servers = TestServers()
        let model = ServerPickerModel(servers: servers)
        let screen = UUID()
        model.appeared(screen: screen)
        #expect(servers.starts == 0)
        #expect(!servers.lookedOnNetwork)
        model.disappeared(screen: screen)
        #expect(servers.stops == 0)

        model.appeared(screen: screen)
        model.lookOnNetwork()
        #expect(servers.starts == 1)
        #expect(servers.lookedOnNetwork, "remembered on this device")
        model.lookOnNetwork()
        #expect(servers.starts == 1, "one browse at a time")
        model.disappeared(screen: screen)
        #expect(servers.stops == 1)
        #expect(!model.discovering)
    }

    @Test func aDeviceThatHasLookedBeforeLooksAsTheScreenOpens() {
        let servers = TestServers()
        servers.lookedOnNetwork = true
        let model = ServerPickerModel(servers: servers)
        let screen = UUID()
        model.appeared(screen: screen)
        #expect(servers.starts == 1)
        // The app went to the background and came back.
        model.disappeared(screen: screen)
        #expect(servers.stops == 1)
        model.appeared(screen: screen)
        #expect(servers.starts == 2)
    }

    @Test func resizingARetainedPickerKeepsLookingUntilBothViewsLeave() {
        let servers = TestServers()
        servers.lookedOnNetwork = true
        let model = ServerPickerModel(servers: servers)
        let wide = UUID(), compact = UUID()
        model.appeared(screen: wide)
        model.appeared(screen: compact)
        model.disappeared(screen: wide)
        #expect(model.discovering)
        #expect(servers.starts == 1)
        #expect(servers.stops == 0)
        model.disappeared(screen: compact)
        #expect(!model.discovering)
        #expect(servers.stops == 1)
    }

    @Test func lookingSaysThereIsNothingHereAfterAWhileAndAServerStillAppears() async {
        let servers = TestServers()
        let time = ManualTime()
        let model = ServerPickerModel(servers: servers, sleep: time.sleep)
        model.lookOnNetwork()
        #expect(model.look == .looking)
        await time.advance(byMs: 8_000)
        #expect(await eventually { model.look == .none })
        #expect(model.discovering, "it keeps looking")

        model.lookAgain()
        #expect(model.look == .looking)
        #expect(servers.starts == 2)
        await time.advance(byMs: 8_000)
        #expect(await eventually { model.look == .none })

        servers.discovered = [DiscoveredServer(id: "srv", name: "Den", baseURL: URL(string: "http://192.168.1.30:27587")!, version: "0.9.3", apiLevel: 2)]
        #expect(model.look == .found)
    }

    /// The system's question covers the app, and nothing is found until it is answered.
    @Test func comingBackToTheAppStartsTheWaitAgain() async {
        let servers = TestServers()
        let time = ManualTime()
        let model = ServerPickerModel(servers: servers, sleep: time.sleep)
        model.lookOnNetwork()
        await time.advance(byMs: 8_000)
        #expect(await eventually { model.look == .none })
        model.waitForServers()
        #expect(model.look == .looking)
    }

    @Test func noToLocalNetworkAccessIsSaidOnThisNetwork() {
        let servers = TestServers()
        servers.localNetworkDenied = true
        let model = ServerPickerModel(servers: servers)
        #expect(model.localNetworkDenied)
        #expect(model.look == .off)
    }

    // MARK: Connecting

    @Test func choosingAFoundServerProbesThenSelectsIt() async {
        let servers = FakeServerRepository(signedIn: false, chosen: false)
        let model = ServerPickerModel(servers: servers)
        model.lookOnNetwork()

        #expect(await model.choose(model.found[1]))
        #expect(servers.current?.server.id == FakeServers.officeMini.id)
        #expect(model.connecting == nil)
        #expect(model.failure == nil)
    }

    @Test func aTypedAddressConnectsAndClearsTheField() async {
        let servers = FakeServerRepository(signedIn: false, chosen: false)
        let model = ServerPickerModel(servers: servers)
        model.address = "home.watchmy.media"
        #expect(await model.connectToAddress())
        #expect(servers.current?.server.id == FakeServers.remoteHome.id)
        #expect(model.address == "")
        #expect(model.failure == nil)
    }

    @Test func connectWithNothingTypedAsksForTheAddress() async {
        let servers = TestServers()
        let model = ServerPickerModel(servers: servers)
        model.address = "   "
        #expect(await !model.connectToAddress())
        #expect(model.failure?.kind == .nothingTyped)
        #expect(model.failure?.notice(after: "You’re still on Den server.") == SettingsNotice(title: "Enter the address first.", body: ""))
        #expect(servers.probed.isEmpty)
    }

    @Test func aNameThatDoesNotAnswerKeepsWhatWasTypedAndTypingClearsTheFailure() async throws {
        let model = ServerPickerModel(servers: FakeServerRepository(chosen: false))
        model.address = FakeServerRepository.silentName
        #expect(await !model.connectToAddress())
        #expect(model.address == FakeServerRepository.silentName)
        let failure = try #require(model.failure)
        #expect(failure.kind == .noAnswer)
        #expect(failure.worthRetyping)
        #expect(failure.notice() == SettingsNotice(
            title: "No answer from that address",
            body: "Check the spelling with the person who runs the server. It may also be switched off."))
        model.address = "tv.example.ne"
        #expect(model.failure == nil)
    }

    @Test func aHomeAddressThatDoesNotAnswerSaysItOnlyWorksAtHome() async throws {
        let servers = FakeServerRepository(chosen: false)
        let model = ServerPickerModel(servers: servers)
        model.address = FakeServerRepository.silentHomeAddress
        #expect(await !model.connectToAddress())
        #expect(model.address == FakeServerRepository.silentHomeAddress)
        let failure = try #require(model.failure)
        #expect(failure.kind == .homeOnly)
        #expect(!failure.worthRetyping, "another address is needed, not another spelling")
        #expect(failure.notice() == SettingsNotice(
            title: "That address only works at the server’s home",
            body: "Numbers like 192.168 are for people on the same Wi-Fi as the server. Ask the person who runs it for the address that works from anywhere."))

        // With local network access off, that is why, and what to change.
        servers.localNetworkDenied = true
        #expect(await !model.connectToAddress())
        #expect(model.failure?.kind == .localNetworkOff)
        let notice = try #require(model.failure?.notice())
        #expect("\(notice.title). \(notice.body)" == localNetworkOffMessage)
    }

    @Test func whatCannotBeAnAddressSaysSo() async {
        let model = ServerPickerModel(servers: FakeServerRepository(chosen: false))
        model.address = "not an address"
        #expect(await !model.connectToAddress())
        #expect(model.failure?.kind == .notAnAddress)
        #expect(model.failure?.notice() == SettingsNotice(title: "That doesn’t look like a server address", body: "Try one like 192.168.1.20 or nas.local."))
    }

    @Test func aServerTooOldIsRefusedWithItsVersion() async {
        let servers = TestServers()
        let old = Server(id: "old", name: "Attic NAS", baseURL: URL(string: "http://192.168.1.9:27587")!, version: "0.0.9", apiLevel: 0)
        servers.probeResult = .success(old)
        let model = ServerPickerModel(servers: servers)
        model.address = "192.168.1.9"
        #expect(await !model.connectToAddress())
        #expect(model.failure?.kind == .tooOld(version: "0.0.9"))
        #expect(servers.selected.isEmpty)
        #expect(servers.current == nil)
    }

    @Test func anUnreachableListedServerSaysWhich() async {
        let servers = TestServers()
        servers.discovered = [DiscoveredServer(id: "srv-office", name: "Office Mac mini", baseURL: URL(string: "http://office-mini.local:27587")!, version: "0.9.1", apiLevel: 2)]
        servers.probeResult = .failure(ServerUnreachableError(address: "http://office-mini.local:27587", homeOnly: true))
        let model = ServerPickerModel(servers: servers)
        #expect(await !model.choose(model.found[0]))
        #expect(servers.probed == ["http://office-mini.local:27587"])
        #expect(model.failure?.key == "srv-office")
        #expect(model.failure?.notice() == SettingsNotice(
            title: "Couldn’t reach Office Mac mini", body: "Check the address, and that the server is running and on this network."))
        model.address = "tv.example.net"
        #expect(model.failure != nil, "typing doesn't clear what is said of a listed server")
        model.dismissFailure()
        #expect(model.failure == nil)
    }

    /// A failure is said with the server picked, and under the address for
    /// what was typed and for a server that is in no list, as when signing in
    /// to a registered one again fails.
    @Test func aFailureIsSaidWhereItBelongs() async throws {
        let servers = TestServers()
        servers.discovered = [DiscoveredServer(id: "srv-den", name: "Den server", baseURL: URL(string: "http://192.168.1.31:27587")!, version: "0.9.3", apiLevel: 9)]
        servers.probeResult = .failure(URLError(.cannotConnectToHost))
        let model = ServerPickerModel(servers: servers)
        let den = try #require(model.found.first)
        #expect(await !model.choose(den))
        #expect(model.failure(of: den)?.label == "Den server")
        #expect(model.addressFailure == nil)

        let unlisted = ServerPickerModel.Row(id: "srv-cabin", kind: .remembered, name: "Cabin server", address: "http://192.168.1.32:27587", detail: "", tooOld: false)
        #expect(await !model.choose(unlisted))
        #expect(model.addressFailure?.label == "Cabin server")
        #expect(model.failure(of: den) == nil)

        model.address = "tv.example.org"
        #expect(model.failure == nil, "typing clears what is said under the address")
        #expect(await !model.connectToAddress())
        #expect(model.addressFailure?.label == "tv.example.org")
    }

    @Test func whatSomethingElseAnsweringSaidIsShownAsItIs() async {
        let servers = TestServers()
        let model = ServerPickerModel(servers: servers)
        for words in ["This address needs https.", "tv.example.net doesn't look like a WatchMyMedia server."] {
            servers.probeResult = .failure(APIError(status: nil, message: words))
            model.address = "tv.example.net"
            #expect(await !model.connectToAddress())
            #expect(model.failure?.notice() == SettingsNotice(title: "Couldn’t connect to tv.example.net", body: words))
        }
    }

    @Test func cancelStopsTryingKeepsWhatWasTypedAndSaysNothing() async {
        let account = SwitchAccount()
        account.holdProbe = true
        let model = ServerPickerModel(servers: account)
        model.address = FakeServers.officeMini.baseURL.absoluteString
        let connecting = Task { await model.connectToAddress() }
        #expect(await eventually { account.probeGate != nil })
        #expect(model.connectingToAddress)
        model.cancelConnecting()
        #expect(await !connecting.value)
        #expect(!model.connectingToAddress)
        #expect(model.failure == nil)
        #expect(model.address == FakeServers.officeMini.baseURL.absoluteString)
        #expect(account.selected.isEmpty)

        // And Connect works again after it.
        account.holdProbe = false
        #expect(await model.connectToAddress())
        #expect(account.selected.map(\.id) == [FakeServers.officeMini.id])
    }

    // MARK: From a link

    @Test func aLinkConnectsAsItsAddressTypedWouldAndSaysWhichServerItReached() async throws {
        let account = SwitchAccount()
        account.users = [:]
        let model = ServerPickerModel(servers: account)
        model.address = "half an addr"
        var reached: [String] = []
        account.onSelect = { #expect(reached == [FakeServers.officeMini.id], "heard before the server comes into use") }
        #expect(await model.connect(to: ConnectLink(address: "http://office-mini.local:27587")!) { reached.append($0.id) })
        #expect(account.current?.server == FakeServers.officeMini)
        #expect(model.address == "")
        #expect(model.failure == nil)
    }

    @Test func aLinkThatFailsStaysInTheFieldWithTheSameWords() async {
        let servers = FakeServerRepository(signedIn: false, chosen: false)
        let model = ServerPickerModel(servers: servers)
        var reached = false
        #expect(await !model.connect(to: ConnectLink(address: "https://\(FakeServerRepository.silentName)")!) { _ in reached = true })
        #expect(!reached)
        #expect(model.address == FakeServerRepository.silentName)
        #expect(model.addressFailure?.kind == .noAnswer)
        #expect(servers.current == nil)
        // Connect tries the same one again.
        #expect(await !model.connectToAddress())
        #expect(servers.probes == 2)
    }

    @Test func aLinkTakesThePlaceOfAnAddressBeingTried() async {
        let account = SwitchAccount()
        account.holdProbe = true
        let model = ServerPickerModel(servers: account)
        model.address = "home.watchmy.media"
        let first = Task { await model.connectToAddress() }
        #expect(await eventually { account.probeGate != nil })
        account.holdProbe = false
        #expect(await model.connect(to: ConnectLink(address: "office-mini.local:27587")!))
        #expect(await !first.value)
        #expect(account.selected == [FakeServers.officeMini])
        #expect(model.connecting == nil)
        #expect(model.failure == nil)
    }

    @Test func plainHTTPToAHostNameGetsTheHTTPSNote() {
        #expect(needsHTTPSNudge("http://home.example.net"))
        #expect(needsHTTPSNudge("HTTP://home.example.net:8080/watch"))
        #expect(!needsHTTPSNudge("http://192.168.1.20:27587"))
        #expect(!needsHTTPSNudge("http://nas.local"))
        #expect(!needsHTTPSNudge("https://home.example.net"))
        #expect(!needsHTTPSNudge("home.example.net"))
        let model = ServerPickerModel(servers: TestServers())
        model.address = "http://media.example.org"
        #expect(model.showsHTTPSNudge)
    }
}
