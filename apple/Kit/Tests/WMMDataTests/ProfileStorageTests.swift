import Foundation
import Testing
@testable import WMMData
import WMMModel

/// Apple TV profiles, with a fake profile switch: tvOS keeps each profile's
/// Keychain and UserDefaults apart and shares one Keychain across the box,
/// so each profile here has a Keychain and a defaults suite of its own and
/// all share the box's. A switch is a launch on another profile's storage.
/// What a real Apple TV does with them (which profile an existing install's
/// items go to, whether the App Group is shared) is not tested here.
@MainActor
@Suite(.timeLimit(.minutes(1)))
struct ProfileStorageTests {
    let h = Harness()
    /// The Keychain every profile shares.
    let boxKeychain = FakeKeychain()
    let box: DeviceStorage
    let living = Profile()
    let kitchen = Profile()
    let viewer = User(id: 2, name: "viewer", isAdmin: false)

    init() {
        box = DeviceStorage(defaults: UserDefaults(suiteName: "wmm-box-\(UUID().uuidString)")!, keychain: boxKeychain)
    }

    /// A profile of the Apple TV: its own Keychain and UserDefaults.
    @MainActor
    final class Profile {
        let keychain = FakeKeychain()
        let defaults = UserDefaults(suiteName: "wmm-profile-\(UUID().uuidString)")!
        var own: DeviceStorage { DeviceStorage(defaults: defaults, keychain: keychain) }
    }

    /// The app launched on `profile`.
    private func launch(_ profile: Profile) -> (storage: ProfileStorage, services: DataServices) {
        let storage = ProfileStorage(box: box, own: profile.own, defaults: profile.defaults)
        return (storage, h.services(on: storage))
    }

    private func signIn(_ services: DataServices, reply: String = Fixtures.signIn) async throws {
        try await services.servers.select(h.testServer)
        h.router.on("POST /api/auth/login", .json(reply))
        _ = try await services.auth.signIn(name: "viewer", password: "fixture-viewer-1")
    }

    @Test func aProfileSeesTheAccountsSignedInOnTheBoxAndOpensAsTheOneItChooses() async throws {
        let first = launch(living)
        #expect(first.storage.arrival == .same)
        #expect(first.storage.profileCount == 1)
        try await signIn(first.services)

        let second = launch(kitchen)
        #expect(second.storage.arrival == .switched)
        #expect(second.storage.profileCount == 2)
        #expect(second.services.auth.user == nil, "a new profile has no account until it chooses")
        #expect(second.services.servers.current == nil)
        let profiles = try #require(second.services.profiles)
        let accounts = profiles.accounts()
        #expect(accounts.map(\.user) == [viewer])
        #expect(accounts.first?.server.id == "srv-test")
        #expect(accounts.first?.isThisProfiles == false)

        try await profiles.use(try #require(accounts.first))
        #expect(second.services.auth.user == viewer)
        #expect(second.services.servers.current?.server.id == "srv-test")
        #expect(profiles.accounts().first?.isThisProfiles == true)
        #expect(h.router.requests("POST /api/auth/logout").isEmpty, "choosing an account signs nobody out")

        // The token is the one signed in on the first profile.
        h.router.on("GET /api/auth/sessions", .json(Fixtures.sessions))
        _ = try await second.services.auth.sessions(all: false)
        #expect(try h.router.last("GET /api/auth/sessions").value(forHTTPHeaderField: "Authorization") == "Bearer tok-viewer")

        // Each opens as its own after a switch back, and a launch on the same profile is no switch.
        let again = launch(kitchen)
        #expect(again.storage.arrival == .same)
        #expect(again.services.auth.user == viewer)
        let back = launch(living)
        #expect(back.storage.arrival == .switched)
        #expect(back.storage.profileCount == 2)
        #expect(back.services.auth.user == viewer)
    }

    @Test func anAccountsServerIsAskedWhichItIsBeforeAnythingGoesToItsKeptAddress() async throws {
        try await signIn(launch(living).services)
        let logins = h.router.requests("POST /api/auth/login").count
        let second = launch(kitchen)
        let profiles = try #require(second.services.profiles)
        let viewers = try #require(profiles.accounts().first)

        // Another machine now answers at the address the box kept.
        h.router.always("GET /api/server", .json(#"{"id":"srv-elsewhere","name":"Someone else","version":"1.0.0","apiLevel":1,"setupRequired":false,"turnstile":false}"#))
        await #expect(throws: APIError.self) { try await profiles.use(viewers) }
        await #expect(throws: APIError.self) { _ = try await profiles.signIn(for: viewers, name: "viewer", password: "fixture-viewer-1") }
        var states: [PairingState] = []
        for await state in profiles.pair(for: viewers) { states.append(state) }
        #expect(states.last == .failed("Another server answered at the address kept for Test server."), "named as the box kept it")

        #expect(second.services.auth.user == nil)
        #expect(second.services.servers.current == nil)
        #expect(h.router.requests("POST /api/auth/login").count == logins, "no password went there")
        #expect(h.router.requests("POST /api/auth/pair").isEmpty)
        #expect(h.router.requests("GET /api/auth/sessions").isEmpty)
    }

    @Test func signingAnAccountOutOfTheBoxMakesEveryProfileThatUsedItChooseAgain() async throws {
        try await signIn(launch(living).services)
        let second = launch(kitchen)
        let profiles = try #require(second.services.profiles)
        try await profiles.use(try #require(profiles.accounts().first))

        h.router.on("POST /api/auth/logout", .noContent)
        await second.services.auth.signOut()
        #expect(second.services.auth.user == nil)
        #expect(await eventually { h.router.requests("POST /api/auth/logout").count == 1 })

        let first = launch(living)
        #expect(first.services.auth.user == nil, "the account went from the box")
        #expect(first.services.profiles?.accounts().isEmpty == true)
        #expect(first.storage.chosenUser(serverID: "srv-test") == nil)
    }

    @Test func anotherAccountOnTheSameServerKeepsTheOneBeforeForTheProfilesThatUseIt() async throws {
        try await signIn(launch(living).services)
        let second = launch(kitchen)
        let profiles = try #require(second.services.profiles)
        let viewers = try #require(profiles.accounts().first)

        // Approved by code from the other person's phone.
        h.clock.now = Date(timeIntervalSince1970: 1_793_294_000) // before the code's expiry
        h.router.on("POST /api/auth/pair", .json(Fixtures.pairStart))
        h.router.on("POST /api/auth/pair/claim",
                    .json(#"{"status":"approved","user":{"id":3,"name":"robin","isAdmin":true},"sessionId":"5c1f","token":"tok-robin","expiresAt":"2027-10-29T17:10:21Z"}"#))
        var states: [PairingState] = []
        for await state in profiles.pair(for: viewers) { states.append(state) }
        #expect(states.last == .approved(User(id: 3, name: "robin", isAdmin: true)))
        #expect(second.services.auth.user?.name == "robin")

        let both = profiles.accounts()
        #expect(both.map(\.user.name) == ["robin", "viewer"], "this profile's first")
        #expect(both.map(\.isThisProfiles) == [true, false])
        #expect(h.router.requests("POST /api/auth/logout").isEmpty, "viewer is still the first profile's")

        let first = launch(living)
        #expect(first.services.auth.user == viewer)
        #expect(first.services.profiles?.accounts().map(\.isThisProfiles) == [true, false])
    }

    @Test func signingInAgainAsTheSameAccountReplacesItsSignInForEveryProfile() async throws {
        try await signIn(launch(living).services)
        let second = launch(kitchen)
        let profiles = try #require(second.services.profiles)
        let viewers = try #require(profiles.accounts().first)

        h.router.always("POST /api/auth/logout", .noContent)
        h.router.on("POST /api/auth/login", .json(#"{"id":2,"name":"viewer","isAdmin":false,"sessionId":"77aa","token":"tok-again","expiresAt":"2027-10-29T17:09:01Z"}"#))
        _ = try await profiles.signIn(for: viewers, name: "viewer", password: "fixture-viewer-1")
        #expect(profiles.accounts().count == 1)
        // The sign-in it replaced is signed out, quietly.
        #expect(await eventually { h.router.requests("POST /api/auth/logout").count == 1 })
        #expect(try h.router.last("POST /api/auth/logout").value(forHTTPHeaderField: "Authorization") == "Bearer tok-viewer")

        let first = launch(living)
        #expect(first.storage.boxCredential(serverID: "srv-test", userID: 2)?.token == "tok-again")
        #expect(first.services.auth.user == viewer)
    }

    @Test func aSignInKeptBeforeProfilesMovesToTheBoxAsThatProfilesAccount() async throws {
        // Kept by the app before profiles, in the Keychain and UserDefaults of whoever used it then.
        let before = MemoryStorage()
        let old = h.services(on: before)
        try await signIn(old)
        let credential = try #require(before.credentials["srv-test"])
        living.own.saveState(before.state)
        living.own.setCredential(credential, serverID: "srv-test")
        living.keychain.items["device-id"] = .init(data: Data("0123abcd".utf8), accessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly as String)

        let first = launch(living)
        #expect(first.services.auth.user == viewer)
        #expect(first.storage.chosenUser(serverID: "srv-test") == 2)
        #expect(first.storage.boxAccounts().map(\.credential) == [credential])
        #expect(living.keychain.items["server:srv-test"] == nil, "moved, not copied")
        #expect(first.storage.deviceID() == "0123abcd")
        #expect(living.keychain.items["device-id"] == nil)

        // Another profile finds the account, and the same device ID.
        let second = launch(kitchen)
        #expect(second.services.profiles?.accounts().map(\.user) == [viewer])
        #expect(second.storage.deviceID() == "0123abcd")
    }

    @Test func theDeviceNameIsTheBoxsAndEveryProfileSeesIt() async throws {
        let first = launch(living)
        var state = first.storage.loadState()
        state.deviceName = "Den Apple TV"
        first.storage.saveState(state)

        let second = launch(kitchen)
        #expect(second.storage.loadState().deviceName == "Den Apple TV")
    }

    @Test func aBoxItemThatCantBeReadStartsAfresh() async throws {
        box.setItem(Data("not json".utf8), account: "accounts")
        box.setItem(Data("not json".utf8), account: "profiles")
        let first = launch(living)
        #expect(first.storage.boxAccounts().isEmpty)
        #expect(first.storage.profileCount == 1)
        try await signIn(first.services)
        #expect(first.storage.boxAccounts().map(\.credential.user) == [viewer])
    }

    @Test func theKeychainLockedSinceARestartKeepsTheSignInsAndReadsThemLater() async throws {
        try await signIn(launch(living).services)
        boxKeychain.readStatus = errSecInteractionNotAllowed
        let locked = launch(living)
        #expect(locked.services.auth.user == nil)
        #expect(locked.storage.chosenUser(serverID: "srv-test") == 2, "a lock is not a sign-out")
        boxKeychain.readStatus = errSecSuccess
        #expect(launch(living).services.auth.user == viewer)
    }
}
