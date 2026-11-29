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

    private func settings(on server: Server) -> SettingsModel {
        let servers = TestServers()
        servers.current = SavedServer(server: server, userName: "Sam", signedIn: true, lastUsedAt: .now)
        return SettingsModel(servers: servers, auth: ScriptedAuth(user: sam), preferences: FakePreferencesRepository(),
                             facts: .init(model: "iPhone 16", system: "iOS 27.1", appVersion: "1.8.6", build: ""))
    }

    // MARK: When sign-in offers one

    @Test func offeredOnlyWhereTheServerSaysThisAddressHasPasskeys() {
        #expect(Passkeys.offered(on: server()))
        #expect(!Passkeys.offered(on: server(passkeys: false)), "nobody has one at this address")
        #expect(!Passkeys.offered(on: server(level: ServerFeatures.Level.dialogueAndSubtitles)), "below level 36 the field means nothing")
        #expect(!Passkeys.offered(on: nil))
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

    @Test func usePasswordInsteadGoesBackToTheForm() {
        let model = signIn(on: server())
        model.name = "sam"
        model.usePasskey()
        model.usePassword()
        #expect(!model.usingPasskey)
        #expect(!model.codeSignIn)
        #expect(model.pairing == nil)
        #expect(model.offersPasskey, "and the button is there again")
        #expect(model.name == "sam", "what was typed stays")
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

    @Test func theRowOpensTheServersPageAtAnHTTPSName() {
        let model = settings(on: server())
        #expect(model.passkeysRow == .opens(URL(string: "https://media.example.com/settings/account")!))
        #expect(model.passwordHeading == "Password and passkeys")
        #expect(model.changePasswordLine == "Changing the password signs out every device but this one.")
    }

    @Test func atAnHTTPAddressTheRowSaysWhyAndOpensNothing() {
        let model = settings(on: server(at: Self.byNumber, passkeys: false))
        #expect(model.passkeysRow == .unavailable("Passkeys work when this server is opened at an https:// address by name."))
        #expect(model.passwordHeading == "Password and passkeys", "the row shows, so the heading names it")
    }

    @Test func anOlderServerHasNoRow() {
        let model = settings(on: server(level: 35, passkeys: false))
        #expect(model.passkeysRow == nil)
        #expect(model.passwordHeading == "Password")
        #expect(model.changePasswordLine == "Changing it signs out every device but this one.")
    }

    @Test func theRowDoesNotWaitForSomeoneToHaveOne() {
        // The row is where the first passkey is made, so an address with none yet still opens the page.
        #expect(settings(on: server(passkeys: false)).passkeysRow == .opens(URL(string: "https://media.example.com/settings/account")!))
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
    ])
    func aBrowserUsesPasskeysOnlyAtHTTPSByNameOrLocalhost(_ address: String, _ allowed: Bool) throws {
        #expect(Passkeys.browserAllows(try #require(URL(string: address))) == allowed, "\(address)")
    }
}
