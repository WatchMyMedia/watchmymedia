import Foundation
import Observation
import WMMAPI
import WMMModel

/// Signing in on the server in use, by password or by code, and the
/// account's sessions (android/core/data/.../RealAuthRepository.kt).
@MainActor
@Observable
final class RealAuthRepository: AuthRepository {
    var user: User? { store.user }
    var deviceName: String { store.deviceName }

    @ObservationIgnored private let store: LocalStore
    @ObservationIgnored private let minimumPoll: Duration
    @ObservationIgnored private let now: @Sendable () -> Date

    private static let maximumPoll: Duration = .seconds(10)

    /// - Parameter minimumPoll: the shortest wait between pairing polls, whatever the server asks.
    init(store: LocalStore, minimumPoll: Duration = .milliseconds(250), now: @escaping @Sendable () -> Date) {
        self.store = store
        self.minimumPoll = minimumPoll
        self.now = now
    }

    func setDeviceName(_ name: String) async {
        guard let clean = ClientIdentity.cleanName(name) else { return }
        store.update { $0.deviceName = clean }
    }

    func signIn(name: String, password: String) async throws -> User {
        guard let server = store.current?.server else { throw APIError(status: nil, message: "Choose a server first.") }
        return try await signIn(name: name, password: password, on: server, choosing: false)
    }

    /// A password sign-in on `server`. `choosing` (an account approved on an
    /// Apple TV profile) makes the account this profile's and `server` the
    /// one in use, though it may not be either yet.
    func signIn(name: String, password: String, on server: Server, choosing: Bool) async throws -> User {
        let revision = store.revision
        let body = Components.Schemas.CredentialsInputBody(client: store.client.api, name: name.trimmingCharacters(in: .whitespacesAndNewlines), password: password)
        let reply: Components.Schemas.SignIn
        do {
            reply = try await store.api(baseURL: server.baseURL).call { try await $0.login(body: .json(body)).ok.body.json }
        } catch let error as APIError where error.status == 403 {
            // Sign-in protection on the server (Turnstile or reCAPTCHA): only the web page can show the check, so the app signs in with a code.
            throw APIError(status: 403, message: "This server asks for a browser check before password sign-in. Sign in with a code instead.")
        }
        guard let token = reply.token else { throw APIError(status: nil, message: "The server did not send a sign-in token. Update the server.") }
        let user = User(id: Int(reply.id), name: reply.name, isAdmin: reply.isAdmin, maxQuality: reply.maxQuality)
        guard keep(server: server, user: user, sessionID: reply.sessionId, token: token, revision: revision, choosing: choosing) else { throw CancellationError() }
        return user
    }

    func pair() -> AsyncStream<PairingState> {
        pair(on: nil, choosing: false)
    }

    /// A pairing on `server` (the one in use when nil); `choosing` as for ``signIn(name:password:on:choosing:)``.
    func pair(on server: Server?, choosing: Bool) -> AsyncStream<PairingState> {
        AsyncStream { continuation in
            let task = Task { @MainActor [weak self] in
                guard let self else { return continuation.finish() }
                await self.runPairing(on: server, choosing: choosing) { continuation.yield($0) }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    /// Starts a pairing and polls it until it is approved, expires or fails; stops when cancelled.
    private func runPairing(on chosen: Server?, choosing: Bool, _ emit: (PairingState) -> Void) async {
        emit(.starting)
        guard let server = chosen ?? store.current?.server else { return emit(.failed("Choose a server first.")) }
        let revision = store.revision
        let api = store.api(baseURL: server.baseURL)
        let start: Components.Schemas.PairingStart
        do {
            let body = Components.Schemas.StartPairingInputBody(client: store.client.api)
            start = try await api.call { try await $0.startPairing(body: .json(body)).ok.body.json }
        } catch is CancellationError {
            return
        } catch {
            return emit(.failed(error.displayMessage))
        }
        let interval = min(max(Duration.milliseconds(start.intervalMs), minimumPoll), Self.maximumPoll)
        let link = Self.pairingLink(baseURL: server.baseURL, linkPath: start.linkPath, code: start.code)
        emit(.waiting(PairingCode(code: start.code, expiresAt: start.expiresAt, linkURL: link, pollInterval: interval)))
        let claim = Components.Schemas.ClaimPairingInputBody(secret: start.secret)
        while true {
            do {
                try await Task.sleep(for: interval)
            } catch {
                return
            }
            if now() >= start.expiresAt { return emit(.expired) }
            let reply: Components.Schemas.PairingClaim
            do {
                // Not cancelled with the pairing: the server hands an approved
                // code's sign-in out once, in this reply, so a reply on its way
                // is always read, and one the pairing no longer wants is ended
                // below rather than left on the server.
                let claimed = Task { try await api.call { try await $0.claimPairing(body: .json(claim)).ok.body.json } }
                reply = try await claimed.value
            } catch is CancellationError {
                return
            } catch let error as APIError {
                switch error.status {
                case 404?:
                    // Expired, or the token was already handed out: start again.
                    return emit(.expired)
                case nil, (500...)?:
                    // A dropped connection or a busy server: keep polling while the code lasts.
                    continue
                default:
                    return emit(.failed(error.message))
                }
            } catch {
                return emit(.failed(error.displayMessage))
            }
            guard !Task.isCancelled else {
                // Approved as the code was given up (another way in, another
                // server): its sign-in is ended quietly, as keep() ends one it
                // can't keep, rather than left signed in with nobody holding it.
                if reply.status == .approved, let token = reply.token {
                    let store = store
                    Task { await store.signOutQuietly(serverID: server.id, baseURL: server.baseURL, token: token) }
                }
                return
            }
            guard reply.status == .approved else { continue }
            guard let token = reply.token, let account = reply.user else {
                return emit(.failed("The server approved the code but sent no sign-in. Update the server."))
            }
            let user = account.model
            guard keep(server: server, user: user, sessionID: reply.sessionId, token: token, revision: revision, choosing: choosing) else { return }
            return emit(.approved(user))
        }
    }

    /// Before the session ends, while the server still takes it, what
    /// ``LocalStore/beforeSignOut(_:)`` holds runs (offline downloads report
    /// themselves removed).
    ///
    /// First the server is asked which server it is, with no sign-in, once
    /// for all a sign-out sends. When nothing answers at its kept address,
    /// or another server does, nothing is sent: no report and no sign-out,
    /// and nothing is kept to try again later. This device is signed out at
    /// once all the same; the session stays on the server until it runs
    /// out or is ended from that server's list of devices.
    func signOut() async {
        guard let server = store.current?.server, let credential = store.currentCredential else { return }
        let itself = await store.answersAsItself(server.id)
        if itself { await store.runSignOutHooks(serverID: server.id) }
        guard store.credentials[server.id]?.token == credential.token else { return }
        store.setCredential(nil, serverID: server.id)
        // Still the server in use, signed out of: asked above, its sign-out goes without asking again.
        if itself { await store.signOutQuietly(serverID: server.id, baseURL: server.baseURL, token: credential.token) }
    }

    func sessions(all: Bool) async throws -> [DeviceSession] {
        try await store.call { try await $0.listSessions(query: .init(all: all ? true : nil)).ok.body.json }.items.compactMap(\.deviceSession)
    }

    func revoke(sessionID: String) async throws {
        _ = try await store.call { try await $0.revokeSession(path: .init(id: sessionID)).noContent }
        // Revoking this device's own session signs it out.
        if let server = store.current?.server, let credential = store.currentCredential, credential.sessionID == sessionID {
            store.setCredential(nil, serverID: server.id)
        }
    }

    func lookUpPairing(code: String) async throws -> PendingDevice {
        let code = try Self.normaliseCode(code)
        return try await store.call { try await $0.getPairing(path: .init(code: code)).ok.body.json }.pendingDevice
    }

    func approvePairing(code: String) async throws -> PendingDevice {
        let code = try Self.normaliseCode(code)
        return try await store.call { try await $0.approvePairing(path: .init(code: code)).ok.body.json }.pendingDevice
    }

    /// PUT /api/auth/password. Its 401 means the current password is wrong,
    /// not a lost sign-in (``ServerAPI/credentialOperations``); the server
    /// keeps this device's session and ends the account's others.
    func changePassword(current: String, new: String) async throws {
        let body = Components.Schemas.ChangePasswordInputBody(current: current, new: new)
        _ = try await store.call { try await $0.changePassword(body: .json(body)).noContent }
    }

    /// Server settings' state from GET /api/auth/status, which also says
    /// who is signed in; nil offline or when the reply has no user.
    func adminAccess() async -> AdminAccess? {
        await accountStatus()?.admin
    }

    /// GET /api/auth/status: Server settings' state, and whether passkeys
    /// are on (`passkeysOn`, left out while they are off and by servers from
    /// before passkeys).
    func accountStatus() async -> AccountStatus? {
        guard store.currentCredential != nil,
              let status = try? await store.call({ try await $0.getAuthStatus().ok.body.json }),
              let user = status.user else { return nil }
        let admin = AdminAccess(isAdmin: user.isAdmin, adminAllowed: status.adminAllowed,
                                onAdminNetwork: status.onAdminNetwork, adminLimit: status.adminLimit?.rawValue)
        return AccountStatus(admin: admin, passkeysOn: status.passkeysOn == true)
    }

    /// Refreshes the signed-in user from GET /api/auth/me (a renamed account, a
    /// change of admin rights). A revoked session signs out through the 401;
    /// being offline changes nothing.
    func refreshUser() async {
        guard let server = store.current?.server, let credential = store.currentCredential else { return }
        guard let me = try? await store.call({ try await $0.getMe().ok.body.json }) else { return }
        guard store.credentials[server.id]?.token == credential.token else { return }
        // A sign-in belongs to one account. On an Apple TV with profiles it is
        // kept by its account, so a reply naming another would move it over
        // that account's, which other profiles may use.
        guard Int(me.id) == credential.user.id else { return }
        var updated = credential
        updated.user = me.model
        if updated != credential { store.setCredential(updated, serverID: server.id) }
    }

    /// Keeps a new sign-in; the session it replaces is ended on the server.
    /// On an Apple TV with profiles that is only the same account's: another
    /// account signed in on this server before stays on the box for the
    /// profiles that use it. `choosing` makes it this profile's account and
    /// `server` the one in use (approving an account on a profile).
    private func keep(server: Server, user: User, sessionID: String?, token: String, revision: Int, choosing: Bool = false) -> Bool {
        let saved = store.state.servers.first(where: { $0.server.id == server.id })
        guard store.revision == revision, choosing ? saved.map({ ServerAPI.sameEndpoint($0.server.baseURL, server.baseURL) }) != false
                : saved.map({ ServerAPI.sameEndpoint($0.server.baseURL, server.baseURL) }) == true else {
            let store = store
            Task { await store.signOutQuietly(serverID: server.id, baseURL: server.baseURL, token: token) }
            return false
        }
        let replaced: StoredCredential? = if let profiles = store.profiles {
            profiles.boxCredential(serverID: server.id, userID: user.id)
        } else {
            store.credentials[server.id]
        }
        let credential = StoredCredential(user: user, sessionID: sessionID, token: token, baseURL: server.baseURL)
        if choosing {
            store.choose(credential, on: saved?.server ?? server, now: now())
        } else {
            store.setCredential(credential, serverID: server.id)
        }
        if let replaced, replaced.token != token {
            let store = store
            Task { await store.signOutQuietly(serverID: server.id, baseURL: server.baseURL, token: replaced.token) }
        }
        return true
    }

    /// The approval page for a code: the server's `linkPath` taken relative
    /// to its address (under its path, if it has one), as long as that stays
    /// on the same host; otherwise the server's own link page with `code`.
    /// Joined as text, a linkPath such as "@evil.example/" made
    /// "https://media.example.com@evil.example/", which opened another host
    /// in the in-app Safari and in the QR code (android/.../RealAuthRepository.kt's pairingLink).
    static func pairingLink(baseURL: URL, linkPath: String, code: String) -> URL {
        let text = baseURL.absoluteString
        let folder = URL(string: text.hasSuffix("/") ? text : text + "/") ?? baseURL
        if let given = URL(string: String(linkPath.drop { $0 == "/" }), relativeTo: folder)?.absoluteURL,
           given.scheme?.lowercased() == folder.scheme?.lowercased(), given.host()?.lowercased() == folder.host()?.lowercased(),
           given.port == folder.port, given.user == nil, given.password == nil {
            return given
        }
        return folder.appending(path: "link").appending(queryItems: [URLQueryItem(name: "code", value: code)])
    }

    /// "abc-234" → "ABC234"; the server is as forgiving, this keeps the path tidy.
    static func normaliseCode(_ code: String) throws -> String {
        let clean = code.filter { $0.isASCII && ($0.isLetter || $0.isNumber) }.uppercased()
        guard clean.count == 6 else { throw APIError(status: nil, message: "A code has six letters and digits, like KX7P4M.") }
        return clean
    }
}
