import Foundation
import Testing
@testable import WMMFeatures
import WMMFakes
import WMMModel

/// Passkeys on iPhone and iPad: when sign-in offers one, the code it shows
/// (approved on the server's own page), the way back to the password, and
/// the Passkeys row in Account & devices.
@MainActor
@Suite struct PasskeysTests {
    init() { FakeLatency.duration = .zero }

    private static let named = URL(string: "https://media.example.com")!
    private static let byNumber = URL(string: "http://192.168.1.20:27587")!

    private func server(level: Int = ServerFeatures.Level.passkeys, at address: URL = named, passkeys: Bool = true, turnstile: Bool = false, setup: Bool = false) -> Server {
        Server(id: "srv", name: "Living room server", baseURL: address, version: "2.4.0", apiLevel: level, setupRequired: setup, turnstile: turnstile, passkeys: passkeys)
    }

    private func signIn(on server: Server, pairsByDefault: Bool = false, auth: ScriptedAuth = ScriptedAuth()) -> SignInModel {
        let servers = TestServers()
        servers.current = SavedServer(server: server, userName: nil, signedIn: false, lastUsedAt: .now)
        return SignInModel(servers: servers, auth: auth, pairsByDefault: pairsByDefault)
    }

    /// Account & devices on `server`, once it has said whether it has passkeys on.
    private func settings(on server: Server, passkeysOn: Bool = true) async -> SettingsModel {
        let servers = TestServers()
        servers.current = SavedServer(server: server, userName: "Sam", signedIn: true, lastUsedAt: .now)
        let auth = ScriptedAuth(user: sam)
        auth.status = AccountStatus(admin: .home, passkeysOn: passkeysOn)
        let model = SettingsModel(servers: servers, auth: auth, preferences: FakePreferencesRepository(),
                                  facts: .init(model: "iPhone 16", system: "iOS 27.1", appVersion: "1.8.6", build: ""))
        await model.loadAccountStatus()
        return model
    }

    // MARK: When sign-in offers one

    @Test func offeredOnlyWhereTheServerSaysThisAddressHasPasskeys() {
        #expect(Passkeys.offered(on: server()))
        #expect(!Passkeys.offered(on: server(passkeys: false)), "nobody has one at this address")
        #expect(!Passkeys.offered(on: server(level: ServerFeatures.Level.dialogueAndSubtitles)), "below level 36 the field means nothing")
        #expect(!Passkeys.offered(on: nil))
    }

    /// The review of 2026-11-29: the server's answer goes by the host alone,
    /// so a passkey made at https://media.example.com was offered at
    /// http://media.example.com, where the page that opens can't use it.
    @Test func notOfferedWhereABrowserCantUseOneWhateverTheServerSays() throws {
        #expect(!Passkeys.offered(on: server(at: try #require(URL(string: "http://media.example.com")))))
        #expect(!Passkeys.offered(on: server(at: try #require(URL(string: "http://media.example.com:27587")))))
        #expect(!Passkeys.offered(on: server(at: Self.byNumber)))
        #expect(!signIn(on: server(at: try #require(URL(string: "http://media.example.com")))).offersPasskey)
        #expect(Passkeys.offered(on: server(at: try #require(URL(string: "https://media.example.com:8443")))))
    }

    @Test func theFormOffersAPasskeyUnderSignInWhereThereAreSome() {
        #expect(signIn(on: server()).offersPasskey)
        #expect(!signIn(on: server(passkeys: false)).offersPasskey)
        #expect(!signIn(on: server(level: 35)).offersPasskey, "an older server shows nothing new")
        #expect(!signIn(on: server(), pairsByDefault: true).offersPasskey, "Apple TV keeps its code")
        #expect(!signIn(on: server(setup: true)).offersPasskey, "no accounts yet: the setup card")
        #expect(!signIn(on: server(turnstile: true)).offersPasskey, "sign-in protection already shows the server's page")
    }

    @Test func aPasskeyStartsACodeTheServersPageApproves() {
        let model = signIn(on: server())
        model.name = "sam"
        let run = model.pairingRun
        model.usePasskey()
        #expect(model.usingPasskey)
        #expect(model.codeSignIn)
        #expect(model.pairsOnServerPage, "the server's page, in the in-app Safari, not a signed-in device")
        #expect(model.pairingRun == run + 1, "a fresh code")
        #expect(!model.canSubmit)
        #expect(model.offersPasswordInstead)
        #expect(model.serverPageLine(family: "iPhone")
            == "Sign in on the page that opens, with a passkey or your password. Check that it shows this code, then approve. This iPhone signs in by itself.")
    }

    @Test func usePasswordInsteadGoesBackToTheForm() async {
        let auth = ScriptedAuth()
        auth.pairingScripts = [.init(states: [.starting, .waiting(pairingCode("K7M4PQ"))], hangs: true)]
        let model = signIn(on: server(), auth: auth)
        model.followPairing()
        model.name = "sam"
        model.usePasskey()
        #expect(await eventually { model.waitingCode != nil })
        model.openServerPage()
        #expect(model.serverPage != nil)

        model.usePassword()
        #expect(!model.usingPasskey)
        #expect(!model.codeSignIn)
        #expect(model.pairing == nil)
        #expect(model.serverPage == nil, "the page for the code closes")
        #expect(await eventually { auth.pairingsEnded == 1 }, "and the code given up stops being polled")
        #expect(auth.pairingsStarted == 1)
        #expect(model.offersPasskey, "and the button is there again")
        #expect(model.name == "sam", "what was typed stays")
    }

    /// The review of 2026-11-29: resizing the iPad window or folding an
    /// iPhone Duo swaps the sign-in screens, and the pairing each ran in its
    /// own task ended with it: the page closed and the code was replaced.
    @Test func theCodeAndItsPageOutliveTheScreensThatShowThem() async {
        let auth = ScriptedAuth()
        auth.pairingScripts = [.init(states: [.starting, .waiting(pairingCode("K7M4PQ"))], hangs: true)]
        let model = signIn(on: server(), auth: auth)
        model.followPairing()
        model.usePasskey()
        #expect(await eventually { model.waitingCode?.code == "K7M4PQ" })
        model.openServerPage()

        // The iPad's screen goes and the iPhone's comes, and asks again.
        model.followPairing()
        #expect(auth.pairingsStarted == 1, "the same pairing")
        #expect(auth.pairingsEnded == 0)
        #expect(model.waitingCode?.code == "K7M4PQ")
        #expect(model.serverPage == URL(string: "https://home.watchmy.media/link?code=K7M4PQ&from=app"))

        model.newCode()
        #expect(model.serverPage == nil, "a new code closes the old one's page")
        #expect(await eventually { auth.pairingsStarted == 2 && auth.pairingsEnded == 1 })
    }

    /// The phone's own page asks the server's page to sign the browser out
    /// again once it approves this device; Apple TV's link, which another
    /// device opens, doesn't.
    @Test func onlyThePhonesOwnPageAsksToBeSignedOutAfterApproving() async throws {
        let auth = ScriptedAuth()
        auth.pairingScripts = [.init(states: [.starting, .waiting(pairingCode("K7M4PQ"))], hangs: true)]
        let model = signIn(on: server(), auth: auth)
        model.followPairing()
        model.usePasskey()
        #expect(await eventually { model.waitingCode != nil })
        model.openServerPage()
        let page = try #require(model.serverPage.flatMap { URLComponents(url: $0, resolvingAgainstBaseURL: false) })
        #expect(page.queryItems == [URLQueryItem(name: "code", value: "K7M4PQ"), URLQueryItem(name: "from", value: "app")])
        #expect(model.waitingCode?.linkURL == URL(string: "https://home.watchmy.media/link?code=K7M4PQ"), "the code's own link, as Apple TV shows it")
    }

    @Test func approvedThereThePageClosesAndThePhoneIsSignedIn() async {
        let (release, approve) = AsyncStream.makeStream(of: Void.self)
        let servers = FakeServerRepository(signedIn: false)
        servers.offerPasskeys()
        let auth = FakeAuthRepository(signedIn: false, servers: servers, pairingDelay: { for await _ in release { return } })
        let form = SignInForm()
        let model = form.model(servers: servers, auth: auth)
        model.followPairing()
        model.usePasskey()
        #expect(await eventually { model.waitingCode != nil })
        model.openServerPage()
        #expect(form.current?.serverPage != nil, "the root shows the kept form's page")

        approve.finish()
        #expect(await eventually { model.pairing == .approved(User(id: 1, name: "Sam", isAdmin: true)) })
        #expect(model.serverPage == nil)
        #expect(auth.user?.name == "Sam")
    }

    @Test func aFormForgottenStopsItsPairingAndClosesItsPage() async {
        let auth = ScriptedAuth()
        auth.pairingScripts = [.init(states: [.starting, .waiting(pairingCode("K7M4PQ"))], hangs: true)]
        let servers = TestServers()
        servers.current = SavedServer(server: server(), userName: nil, signedIn: false, lastUsedAt: .now)
        let form = SignInForm()
        let model = form.model(servers: servers, auth: auth)
        model.followPairing()
        model.usePasskey()
        #expect(await eventually { model.waitingCode != nil })
        model.openServerPage()

        // Another server chosen: its form is a new one.
        servers.current = SavedServer(server: Server(id: "srv-2", name: "Cabin", baseURL: Self.named, version: "2.4.0", apiLevel: 36), userName: nil,
                                      signedIn: false, lastUsedAt: .now)
        #expect(form.model(servers: servers, auth: auth) !== model)
        #expect(model.serverPage == nil)
        #expect(await eventually { auth.pairingsEnded == 1 })
        #expect(form.current?.serverPage == nil)
    }

    @Test func noPasskeyWhereNoneIsOffered() {
        let model = signIn(on: server(passkeys: false))
        let run = model.pairingRun
        model.usePasskey()
        #expect(!model.usingPasskey)
        #expect(!model.codeSignIn)
        #expect(model.pairingRun == run)
    }

    @Test func aProtectedServerSaysAPasskeyWorksOnItsPageOnlyWhereThereAreSome() {
        let protected = signIn(on: server(turnstile: true))
        #expect(protected.pairsOnServerPage)
        #expect(!protected.offersPasswordInstead, "it takes no passwords from apps")
        #expect(protected.serverPageLine(family: "iPad")
            == "This server checks sign-ins with a test only its web page can show. Sign in on the page that opens, with a passkey or your password, check that it shows this code, and approve. This iPad then signs in by itself.")
        #expect(signIn(on: server(level: 35, passkeys: false, turnstile: true)).serverPageLine(family: "iPhone")
            == "This server checks sign-ins with a test only its web page can show. Sign in on the page that opens, check that it shows this code, and approve. This iPhone then signs in by itself.")
    }

    @Test func aCodeFromASignedInDeviceIsNotTheServersPage() {
        let model = signIn(on: server())
        model.usePairingCode()
        #expect(model.codeSignIn)
        #expect(!model.pairsOnServerPage)
        #expect(!model.offersPasswordInstead)
        model.usePasskey()
        #expect(model.pairsOnServerPage)
        #expect(!model.usingCode, "one code at a time")
    }

    @Test func thePasskeysCodeSignsInOnceApprovedThere() async {
        let servers = FakeServerRepository(signedIn: false)
        servers.offerPasskeys()
        let auth = FakeAuthRepository(signedIn: false, servers: servers)
        auth.pairingApproval = .zero
        let model = SignInModel(servers: servers, auth: auth)
        #expect(model.server?.baseURL == FakeServerRepository.passkeyAddress)
        #expect(model.offersPasskey)
        model.usePasskey()
        await model.pair()
        #expect(model.pairing == .approved(User(id: 1, name: "Sam", isAdmin: true)))
        #expect(auth.user?.name == "Sam")
    }

    @Test func theButtonSaysWhereItGoes() {
        #expect(PasskeyWords.signIn == "Sign in with a passkey")
        #expect(PasskeyWords.signInLine(family: "iPad") == "Opens this server’s sign-in page, where your passkey works. Approve this iPad there.")
        #expect(PasskeyWords.serverPageTitle == "Sign in on the server’s page")
        #expect(PasskeyWords.openServerPage == "Open the sign-in page")
        #expect(PasskeyWords.rowHint == "Opens the server’s page in Safari")
        #expect(ClientInfo.fakePad.family == "iPad")
        #expect(ClientInfo.fakePhone.family == "iPhone")
    }

    // MARK: Add a server

    @Test func addAServersSignInOffersItAndLeavesTheWayBackToTheCard() async throws {
        let services = AppServices.fake(client: .fakePad)
        let fakes = try #require(services.servers as? FakeServerRepository)
        let media = server(at: URL(string: "https://media2.example.com")!)
        fakes.remember(SavedServer(server: media, userName: nil, signedIn: false, lastUsedAt: .now))
        let model = try #require(AddServerModel(servers: services.servers, auth: services.auth))
        model.picker.address = media.baseURL.absoluteString
        await model.connectToAddress()
        let form = try #require(model.signIn)
        #expect(form.server?.id == media.id)
        #expect(form.offersPasskey)
        #expect(model.otherWayTitle == AddServerModel.useCodeTitle)

        form.usePasskey()
        #expect(form.pairsOnServerPage)
        #expect(model.otherWayTitle == nil, "the server page's card has its own Use a password instead")
        form.usePassword()
        #expect(model.otherWayTitle == AddServerModel.useCodeTitle)
    }

    // MARK: Account & devices

    @Test func theRowOpensTheServersPageAtAnHTTPSName() async {
        let model = await settings(on: server())
        #expect(model.passkeysRow == .opens(URL(string: "https://media.example.com/settings/account")!))
        #expect(model.passwordHeading == "Password and passkeys")
        #expect(model.changePasswordLine == "Changing the password signs out every device but this one.")
    }

    @Test(arguments: [
        ("https://media.example.com/wmm", "https://media.example.com/wmm/settings/account"),
        ("https://media.example.com/wmm/", "https://media.example.com/wmm/settings/account"),
    ])
    func behindAPathTheRowOpensThePageUnderIt(_ address: String, _ page: String) async throws {
        let model = await settings(on: server(at: try #require(URL(string: address))))
        #expect(model.passkeysRow == .opens(try #require(URL(string: page))))
    }

    @Test func atAnHTTPAddressTheRowSaysWhyAndOpensNothing() async {
        let model = await settings(on: server(at: Self.byNumber, passkeys: false))
        #expect(model.passkeysRow == .unavailable("Passkeys work when this server is opened at an https:// address by name."))
        #expect(model.passwordHeading == "Password and passkeys", "the row shows, so the heading names it")
    }

    @Test func anOlderServerHasNoRow() async {
        let model = await settings(on: server(level: 35, passkeys: false))
        #expect(model.passkeysRow == nil)
        #expect(model.passwordHeading == "Password")
        #expect(model.changePasswordLine == "Changing it signs out every device but this one.")
    }

    @Test func theRowDoesNotWaitForSomeoneToHaveOne() async {
        // The row is where the first passkey is made, so an address with none yet still opens the page.
        #expect(await settings(on: server(passkeys: false)).passkeysRow == .opens(URL(string: "https://media.example.com/settings/account")!))
    }

    /// The review of 2026-11-29: the row showed on a server whose admin had
    /// turned passkeys off, and opened a page that offers none.
    @Test func noRowWhileTheServerHasPasskeysOffOrHasntSaid() async {
        let off = await settings(on: server(), passkeysOn: false)
        #expect(off.passkeysRow == nil)
        #expect(off.passwordHeading == "Password")
        #expect(await settings(on: server(at: Self.byNumber), passkeysOn: false).passkeysRow == nil, "nor why it can't be used here")

        let servers = TestServers()
        servers.current = SavedServer(server: server(), userName: "Sam", signedIn: true, lastUsedAt: .now)
        let unasked = SettingsModel(servers: servers, auth: ScriptedAuth(user: sam), preferences: FakePreferencesRepository(),
                                    facts: .init(model: "iPhone 16", system: "iOS 27.1", appVersion: "1.8.6", build: ""))
        #expect(unasked.passkeysRow == nil, "not until the server has said")
        await unasked.loadAccountStatus()
        #expect(unasked.passkeysRow == nil, "nor when it couldn't be asked")
    }

    @Test(arguments: [
        ("https://media.example.com", true),
        ("https://media.example.com:8443", true),
        ("https://home.ts.net", true),
        ("http://localhost:27587", true),
        ("http://media.localhost", true),
        ("http://media.example.com", false),
        ("http://192.168.1.20:27587", false),
        ("https://192.168.1.20", false),
        ("https://[fd00::1]:8443", false),
        // Other forms a browser reads as an IPv4 address (the review of 2026-11-29).
        ("https://2130706433", false),
        ("https://127.1", false),
        ("https://192.168.1.20.", false),
        ("https://0x7f.0.0.1", false),
        ("https://017.0.0.1", false),
        ("https://3232235796:8443", false),
        // A name with its final dot is still a name.
        ("https://media.example.com.", true),
        ("http://localhost.:27587", true),
        ("https://2026.example.com", true),
    ])
    func aBrowserUsesPasskeysOnlyAtHTTPSByNameOrLocalhost(_ address: String, _ allowed: Bool) throws {
        #expect(Passkeys.browserAllows(try #require(URL(string: address))) == allowed, "\(address)")
    }
}
