import Foundation
import Synchronization
import Testing
@testable import WMMData
@testable import WMMFeatures
import WMMModel

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct ServerRepositoryTests {
    /// How long one address may take. Long enough for a stubbed answer on a
    /// busy machine: at 400 ms, GitHub's three-core runners timed out answers
    /// that were on their way, with the rest of the tests running beside them.
    static let probeTimeout = Duration.seconds(3)
    let h = Harness(probeTimeout: probeTimeout)
    var servers: any ServerRepository { h.services.servers }
    var host: String { h.server.host }

    @Test func probeAsksTheServerWhoItIs() async throws {
        h.router.on("GET /api/server", .json(Fixtures.serverInfo()))
        let found = try await servers.probe("\(host):27587")
        #expect(found == Server(id: "2321341d1a4a571c275b88b68f88d3c5", name: "Living room server", baseURL: h.router.baseURL, version: "0.9.3", apiLevel: 1))
        #expect(try h.router.last("GET /api/server").value(forHTTPHeaderField: "Authorization") == nil, "probing needs no sign-in")
        #expect(servers.current == nil, "probing does not choose")
    }

    @Test func aServerThatWantsABrowserCheckSaysSoAndIsRememberedThatWay() async throws {
        h.router.on("GET /api/server", .json(Fixtures.serverInfo(turnstile: true)))
        let found = try await servers.probe(host)
        #expect(found.turnstile)
        try await servers.select(found)
        #expect(servers.current?.server.turnstile == true)
    }

    @Test func aServerWithPasskeysAtThisAddressSaysSoAndOneWithoutTheFieldHasNone() async throws {
        h.router.on("GET /api/server", .json(Fixtures.serverInfo(apiLevel: 36, passkeys: true)))
        let found = try await servers.probe(host)
        #expect(found.passkeys)
        try await servers.select(found)
        #expect(servers.current?.server.passkeys == true)

        // A server below level 36 sends no passkeys field.
        h.router.on("GET /api/server", .json(Fixtures.serverInfo(apiLevel: 35)))
        #expect(try await servers.probe(host).passkeys == false)
    }

    /// Servers kept by an app from before passkeys have no passkeys field:
    /// they are read as having none, not thrown away with every saved server.
    @Test func aServerKeptBeforePasskeysStillReads() throws {
        let kept = #"{"id":"srv","name":"Living room","baseURL":"http:\/\/192.168.1.20:27587","version":"0.9.3","apiLevel":35,"setupRequired":false,"turnstile":false}"#
        let server = try JSONDecoder().decode(Server.self, from: Data(kept.utf8))
        #expect(server.name == "Living room")
        #expect(!server.passkeys)

        var withPasskeys = server
        withPasskeys.passkeys = true
        #expect(try JSONDecoder().decode(Server.self, from: JSONEncoder().encode(withPasskeys)) == withPasskeys)
    }

    @Test func probeRefusesAServerThatIsTooOld() async throws {
        h.router.on("GET /api/server", .json(Fixtures.serverInfo(apiLevel: 0)))
        let error = await #expect(throws: ServerTooOldError.self) { try await servers.probe(host) }
        #expect(error?.server.name == "Living room server")
        #expect(error?.displayMessage.contains("0.9.3") == true)
    }

    @Test func selectRefusesAServerThatIsTooOld() async {
        var old = h.testServer
        old.apiLevel = 0
        await #expect(throws: ServerTooOldError(server: old)) { try await servers.select(old) }
        #expect(servers.current == nil)
        #expect(servers.saved.isEmpty)
    }

    @Test func probeSaysWhenNothingAnswersAndWhenSomethingElseDoes() async throws {
        let nowhere = "nowhere-\(UUID().uuidString.lowercased()).local"
        await #expect(throws: ServerUnreachableError(address: nowhere, homeOnly: true)) { try await servers.probe(nowhere) }
        let name = "nowhere-\(UUID().uuidString.lowercased()).example"
        let away = await #expect(throws: ServerUnreachableError(address: name, homeOnly: false)) { try await servers.probe(" \(name) ") }
        #expect(away?.displayMessage == "Couldn't reach \(name). Check the address and that the server is running.")

        h.router.on("GET /api/server", Reply(status: 200, body: Data("<html>router</html>".utf8)))
        let other = await #expect(throws: APIError.self) { try await servers.probe(" \(host) ") }
        #expect(other?.message == "\(host) doesn't look like a WatchMyMedia server.")

        h.router.on("GET /api/server", .problem(404, "not found"))
        let missing = await #expect(throws: APIError.self) { try await servers.probe(host) }
        #expect(missing?.message.contains("doesn't look like a WatchMyMedia server") == true)
    }

    @Test func probeSaysARestartingServerDidntAnswerAndAnUnknownReplyNeedsAnUpdate() async throws {
        // A 502 from the proxy in front of a restarting server.
        h.router.on("GET /api/server", .problem(502, "bad gateway"))
        let restarting = await #expect(throws: APIError.self) { try await servers.probe(host) }
        #expect(restarting?.message == "The server at \(host) didn't answer (error 502). If it's starting up, try again in a moment.")
        #expect(restarting?.message.contains("doesn't look like") == false)

        // JSON from a server this app doesn't know the shape of.
        h.router.on("GET /api/server", .json(#"{"id":"x","name":"Living room server"}"#))
        let outdated = await #expect(throws: APIError.self) { try await servers.probe(host) }
        #expect(outdated?.message == "\(host) sent a reply this app doesn't understand. Update the app or the server.")
    }

    @Test func probeTriesTheNextAddressWhenTheFirstCannotConnect() async throws {
        // http:// typed is tried on the server's port first, then as typed.
        let domain = "probe-\(UUID().uuidString.lowercased()).example"
        StubURLProtocol.register(host: domain) { request in
            guard request.url?.scheme == "http", request.url?.port == nil else { throw URLError(.cannotConnectToHost) }
            return (200, ["Content-Type": "application/json"], Data(Fixtures.serverInfo().utf8))
        }
        defer { StubURLProtocol.unregister(host: domain) }
        let found = try await servers.probe("http://\(domain)")
        #expect(found.baseURL.absoluteString == "http://\(domain)")
    }

    /// The address copied out of a browser reaches the server it is on, and
    /// a name on the internet is never tried without https.
    @Test func aPageOfTheServerCopiedFromABrowserReachesIt() async throws {
        let domain = "probe-\(UUID().uuidString.lowercased()).example"
        let asked = Mutex<[String]>([])
        StubURLProtocol.register(host: domain) { request in
            asked.withLock { $0.append(request.url?.absoluteString ?? "") }
            guard request.url?.path == "/api/server" else { return (404, [:], Data()) }
            return (200, ["Content-Type": "application/json"], Data(Fixtures.serverInfo().utf8))
        }
        #expect(try await servers.probe("https://\(domain)/login").baseURL.absoluteString == "https://\(domain)")
        #expect(try await servers.probe("\(domain)/movies/12?x=1").baseURL.absoluteString == "https://\(domain)")
        StubURLProtocol.unregister(host: domain)
        StubURLProtocol.register(host: domain) { request in
            asked.withLock { $0.append(request.url?.absoluteString ?? "") }
            throw URLError(.cannotConnectToHost)
        }
        defer { StubURLProtocol.unregister(host: domain) }
        await #expect(throws: ServerUnreachableError.self) { try await servers.probe(domain) }
        #expect(asked.withLock { $0 } == Array(repeating: "https://\(domain)/api/server", count: 3))
    }

    /// A path is dropped from what someone types, but a server kept at one
    /// (behind a proxy that serves it there) is still asked where it is.
    @Test func aServerKeptUnderAPathIsAskedWhereItIsKept() async throws {
        let domain = "probe-\(UUID().uuidString.lowercased()).example"
        StubURLProtocol.register(host: domain) { request in
            guard request.url?.path == "/media/api/server" else { return (404, [:], Data()) }
            return (200, ["Content-Type": "application/json"], Data(Fixtures.serverInfo().utf8))
        }
        defer { StubURLProtocol.unregister(host: domain) }
        let base = URL(string: "https://\(domain)/media")!
        await #expect(throws: APIError.self) { try await servers.probe(base.absoluteString) }
        var kept = h.testServer
        kept.baseURL = base
        try await servers.select(kept)
        #expect(try await servers.probe(base.absoluteString).baseURL == base)
    }

    @Test func probeGivesUpOnAnAddressThatHangsAndTriesTheNext() async throws {
        // "http://host" tries the server's port, then port 80; the first never answers.
        let hanging = "http://\(host):27587"
        HangingURLProtocol.hang(hanging)
        defer { HangingURLProtocol.release(hanging) }
        h.router.on("GET /api/server", .json(Fixtures.serverInfo()))
        let start = ContinuousClock.now
        let found = try await servers.probe("http://\(host)")
        #expect(found.baseURL.absoluteString == "http://\(host)")
        #expect(ContinuousClock.now - start >= Self.probeTimeout)
    }

    /// Once discovery has heard that Local
    /// Network access is off, a server on this network that can't be reached
    /// says why; one elsewhere, or with access allowed again, doesn't.
    @Test func aServerOnThisNetworkSaysWhenLocalNetworkIsOff() async throws {
        servers.startDiscovery()
        h.discovery.deny()
        servers.stopDiscovery()
        let nowhere = "nowhere-\(UUID().uuidString.lowercased()).local"
        let probed = await #expect(throws: APIError.self) { try await servers.probe(nowhere) }
        #expect(probed?.message == localNetworkOffMessage)
        let lan = h.services.store.api(baseURL: URL(string: "http://\(nowhere):27587")!)
        await #expect(throws: APIError(status: nil, message: localNetworkOffMessage)) { try await lan.call { try await $0.getHome().ok.body.json } }

        let elsewhere = h.services.store.api(baseURL: URL(string: "https://nowhere-\(UUID().uuidString.lowercased()).example.net")!)
        await #expect(throws: APIError(status: nil, message: "Couldn't reach the server. Check the connection and try again.")) {
            try await elsewhere.call { try await $0.getHome().ok.body.json }
        }

        servers.startDiscovery()
        h.discovery.allow()
        servers.stopDiscovery()
        await #expect(throws: ServerUnreachableError(address: nowhere, homeOnly: true)) { try await servers.probe(nowhere) }
        await #expect(throws: APIError(status: nil, message: "Couldn't reach the server. Check the connection and try again.")) { try await lan.call { try await $0.getHome().ok.body.json } }
    }

    @Test func probeTimesOutWhenNothingAnswersInTime() async throws {
        let hanging = "http://\(host):27587"
        HangingURLProtocol.hang(hanging)
        defer { HangingURLProtocol.release(hanging) }
        await #expect(throws: ServerUnreachableError(address: host, homeOnly: true)) { try await servers.probe(host) }
    }

    /// A Tailscale address answers from anywhere on its tailnet, so when it
    /// doesn't it is told as any other address, not as one for the server's home.
    @Test(arguments: ["100.64.0.1", "100.101.102.103"])
    func aTailscaleAddressThatDoesNotAnswerIsNotAHomeAddress(address: String) async {
        StubURLProtocol.register(host: address) { _ in throw URLError(.cannotConnectToHost) }
        defer { StubURLProtocol.unregister(host: address) }
        let error = await #expect(throws: ServerUnreachableError(address: address, homeOnly: false)) { try await servers.probe(address) }
        #expect(ConnectFailure(key: ServerPickerModel.addressKey, label: address, error: error ?? URLError(.unknown)).notice() == ConnectWords.noAnswer)
    }

    @Test func probeRefusesNonsense() async {
        await #expect(throws: notAServerAddress) { try await servers.probe("my nas") }
    }

    @Test func selectRemembersServersMostRecentFirstAndForgetDropsOne() async throws {
        let a = Server(id: "a", name: "A", baseURL: URL(string: "http://10.0.0.1:27587")!, version: "1", apiLevel: 1)
        let b = Server(id: "b", name: "B", baseURL: URL(string: "http://10.0.0.2:27587")!, version: "1", apiLevel: 1)
        h.clock.now = Date(timeIntervalSince1970: 1_000)
        try await servers.select(a)
        h.clock.now = Date(timeIntervalSince1970: 2_000)
        try await servers.select(b)
        #expect(servers.saved.map(\.server.id) == ["b", "a"])
        #expect(servers.current?.server.id == "b")
        #expect(servers.current?.lastUsedAt == Date(timeIntervalSince1970: 2_000))

        // The same server at a new address moves to the front and keeps its ID.
        h.clock.now = Date(timeIntervalSince1970: 3_000)
        var moved = a
        moved.baseURL = URL(string: "http://10.0.0.9:27587")!
        try await servers.select(moved)
        #expect(servers.saved.map(\.server.id) == ["a", "b"])
        #expect(servers.current?.server.baseURL.absoluteString == "http://10.0.0.9:27587")

        let restarted = h.reopen()
        #expect(restarted.servers.current?.server.id == "a")
        #expect(restarted.servers.saved.map(\.server.id) == ["a", "b"])

        await restarted.servers.forget(serverID: "a")
        #expect(restarted.servers.current == nil)
        #expect(restarted.servers.saved.map(\.server.id) == ["b"])
        #expect(h.reopen().servers.saved.map(\.server.id) == ["b"])
    }

    @Test func choosingAServerAgainRestoresItsSignIn() async throws {
        try await h.signIn()
        let other = Server(id: "other", name: "Other", baseURL: URL(string: "http://10.0.0.2:27587")!, version: "1", apiLevel: 1)
        try await servers.select(other)
        #expect(h.services.auth.user == nil)
        #expect(servers.current?.signedIn == false)
        #expect(servers.saved.first { $0.server.id == "srv-test" }?.signedIn == true)

        try await servers.select(h.testServer)
        #expect(h.services.auth.user == User(id: 2, name: "viewer", isAdmin: false))
        #expect(servers.current?.signedIn == true)
        #expect(servers.current?.userName == "viewer")
        #expect(h.reopen().auth.user?.name == "viewer")
    }

    @Test func aSignInKeptFromBeforeAReinstallComesBackWhenItsServerIsChosen() async throws {
        h.storage.credentials["srv-test"] = StoredCredential(user: User(id: 2, name: "viewer", isAdmin: false), sessionID: "s1", token: "tok-old", baseURL: h.testServer.baseURL)
        let services = h.reopen()
        #expect(services.servers.saved.isEmpty)
        try await services.servers.select(h.testServer)
        #expect(services.auth.user?.name == "viewer")
        #expect(services.servers.current?.userName == "viewer")
        h.router.on("GET /api/auth/sessions", .json(Fixtures.sessions))
        _ = try await services.auth.sessions(all: false)
        #expect(try h.router.last("GET /api/auth/sessions").value(forHTTPHeaderField: "Authorization") == "Bearer tok-old")
    }

    @Test func forgettingTheCurrentServerSignsOutThereToo() async throws {
        try await h.signIn()
        h.router.on("POST /api/auth/logout", .noContent)
        await servers.forget(serverID: h.testServer.id)
        #expect(h.services.auth.user == nil)
        #expect(!servers.saved.contains { $0.server.id == h.testServer.id })
        #expect(h.storage.credentials[h.testServer.id] == nil)
        #expect(await eventually { !h.router.requests("POST /api/auth/logout").isEmpty })
        #expect(try h.router.last("POST /api/auth/logout").value(forHTTPHeaderField: "Authorization") == "Bearer tok-viewer")
    }

    @Test func discoveryPublishesWhatItFindsAndADenial() async throws {
        let found = DiscoveredServer(id: "abc", name: "Living room server", baseURL: URL(string: "http://192.168.1.20:27587")!, version: "0.9.3", apiLevel: 1)
        servers.startDiscovery()
        #expect(h.discovery.running)
        h.discovery.announce([found])
        #expect(servers.discovered == [found])
        #expect(!servers.localNetworkDenied)
        h.discovery.deny()
        #expect(servers.localNetworkDenied)
        servers.stopDiscovery()
        #expect(!h.discovery.running)
    }

    /// Kept on the device, so the next launch looks as the screen opens; a
    /// state kept before there was a flag reads as never having looked.
    @Test func thatSomeoneHasLookedOnThisNetworkIsKeptOnTheDevice() throws {
        #expect(!servers.lookedOnNetwork)
        #expect(!h.discovery.running, "nothing browses by itself")
        servers.rememberLooked()
        #expect(servers.lookedOnNetwork)
        #expect(h.storage.state.lookedOnNetwork == true)
        #expect(!h.discovery.running, "remembering doesn't look")

        let older = try JSONDecoder().decode(StoredState.self, from: Data(#"{"servers":[]}"#.utf8))
        #expect(older.lookedOnNetwork == nil)
        #expect(try JSONDecoder().decode(StoredState.self, from: JSONEncoder().encode(h.storage.state)).lookedOnNetwork == true)
    }

    @Test func discoveryRunsUntilEveryPickerHasStopped() {
        let found = DiscoveredServer(id: "abc", name: "Living room server", baseURL: URL(string: "http://192.168.1.20:27587")!, version: "0.9.3", apiLevel: 1)
        // Add a server's sheet is up; the window is resized and the new layout's starts before the old one's stops.
        servers.startDiscovery()
        h.discovery.announce([found])
        servers.startDiscovery()
        #expect(servers.discovered == [found], "a second start keeps what was found")
        servers.stopDiscovery()
        #expect(h.discovery.running, "the new screen still browses")
        servers.stopDiscovery()
        #expect(!h.discovery.running)
        servers.stopDiscovery()
        servers.startDiscovery()
        #expect(h.discovery.running, "an extra stop does not unbalance the count")
    }

    @Test func discoveredServicesBecomeServerEntries() throws {
        let v4 = try #require(BonjourDiscovery.discoveredServer(
            serviceName: "Living room server", host: "192.168.1.20", ipv6: false, port: 27587,
            txt: ["id": "abc", "version": "0.9.3", "api": "1", "path": "/"]
        ))
        #expect(v4.id == "abc")
        #expect(v4.baseURL.absoluteString == "http://192.168.1.20:27587")
        #expect(v4.version == "0.9.3")
        #expect(v4.apiLevel == 1)

        let v6 = try #require(BonjourDiscovery.discoveredServer(serviceName: "NAS", host: "fd00::5%en0", ipv6: true, port: 8080, txt: ["path": "/wmm/", "api": "x"]))
        #expect(v6.baseURL.absoluteString == "http://[fd00::5]:8080/wmm")
        #expect(v6.id == "NAS", "no id: the service name")
        #expect(v6.apiLevel == 0)
    }

    // MARK: - The LAN address, for AirPlay

    /// Counts the requests a stub host gets.
    final class Hits: Sendable {
        let count = Mutex(0)
    }

    private func answers(_ host: String, id: String, hits: Hits = Hits()) {
        StubURLProtocol.register(host: host) { request in
            hits.count.withLock { $0 += 1 }
            guard request.url?.path == "/api/server" else { throw URLError(.badURL) }
            let info = #"{"id":"\#(id)","name":"Living room server","version":"0.9.3","apiLevel":2,"setupRequired":false,"turnstile":false}"#
            return (200, ["Content-Type": "application/json"], Data(info.utf8))
        }
    }

    /// The test server, reached over Tailscale.
    private func selectOnTheTailnet() async throws {
        var remote = h.testServer
        remote.baseURL = URL(string: "https://studio.tail1234.ts.net")!
        try await servers.select(remote)
    }

    private func found(_ id: String, _ address: String) -> DiscoveredServer {
        DiscoveredServer(id: id, name: "Living room server", baseURL: URL(string: address)!, version: "0.9.3", apiLevel: 2)
    }

    @Test func aDiscoveredPublicIDDoesNotAuthorizeForwardingTokensToTheLAN() async throws {
        try await selectOnTheTailnet()
        servers.startDiscovery()
        h.discovery.announce([found(h.testServer.id, "http://10.77.1.3:27587")])
        #expect(await servers.localAddress() == nil)
        servers.stopDiscovery()
    }

    @Test func theServerInUseIsAskedAgainAfterAnUpgrade() async throws {
        var before = h.testServer
        before.id = "2321341d1a4a571c275b88b68f88d3c5"
        before.apiLevel = 2
        try await servers.select(before)
        h.router.on("GET /api/server", .json(Fixtures.serverInfo(apiLevel: 3)))
        await servers.refreshCurrent()
        let now = try #require(servers.current?.server)
        #expect(now.apiLevel == 3)
        #expect(now.version == "0.9.3")
        #expect(now.baseURL == before.baseURL)
        #expect(servers.saved.count == 1)
        #expect(h.reopen().servers.current?.server.apiLevel == 3)
    }

    /// Signed out, the phone still learns that this address has passkeys
    /// now: the root refreshes the server in use at launch, on coming back to
    /// the app and whenever the sign-in changes (a sign-out shows sign-in),
    /// signed in or not, and GET /api/server needs no sign-in.
    @Test func aSignedOutRefreshLearnsThatThisAddressHasPasskeysNow() async throws {
        var before = h.testServer
        before.id = "2321341d1a4a571c275b88b68f88d3c5"
        before.apiLevel = 36
        try await servers.select(before)
        #expect(h.services.auth.user == nil)
        #expect(servers.current?.server.passkeys == false)
        h.router.on("GET /api/server", .json(Fixtures.serverInfo(apiLevel: 36, passkeys: true)))
        h.clock.now = h.clock.now.addingTimeInterval(60)
        await servers.refreshCurrent()
        #expect(servers.current?.server.passkeys == true)
        #expect(try h.router.last("GET /api/server").value(forHTTPHeaderField: "Authorization") == nil)
    }

    @Test func aRefreshLeavesTheServerAsItWasWhenAnotherAnswersOrNoneDoes() async throws {
        try await servers.select(h.testServer)
        // Another server at the address.
        h.router.on("GET /api/server", .json(Fixtures.serverInfo(apiLevel: 3)))
        await servers.refreshCurrent()
        #expect(servers.current?.server == h.testServer)
        // Nothing there.
        h.router.on("GET /api/server", .problem(503, "Down for maintenance"))
        await servers.refreshCurrent()
        #expect(servers.current?.server == h.testServer)
    }

    @Test func aServerInUseOnTheLANIsItsOwnLANAddress() async throws {
        var home = h.testServer
        home.baseURL = URL(string: "http://10.77.3.2:27587")!
        try await servers.select(home)
        #expect(await servers.localAddress() == home.baseURL)
        #expect(!h.discovery.running, "no need to browse")
    }
}
