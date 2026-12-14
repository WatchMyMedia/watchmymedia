import Foundation
import WMMModel

/// The accounts an Apple TV keeps for its profiles, over ``ProfileStorage``.
@MainActor
final class RealProfilesRepository: ProfilesRepository {
    private let store: LocalStore
    private let keeping: any ProfileKeeping
    private let auth: RealAuthRepository
    private let now: @Sendable () -> Date

    init(store: LocalStore, keeping: any ProfileKeeping, auth: RealAuthRepository, now: @escaping @Sendable () -> Date) {
        self.store = store
        self.keeping = keeping
        self.auth = auth
        self.now = now
    }

    var arrival: ProfileArrival { keeping.arrival }
    var profileCount: Int { keeping.profileCount }

    func accounts() -> [DeviceAccount] {
        let used = Dictionary(store.state.servers.map { ($0.server.id, $0.lastUsedAt) }, uniquingKeysWith: max)
        let accounts = keeping.boxAccounts().map { kept in
            DeviceAccount(server: kept.server, user: kept.credential.user,
                          isThisProfiles: store.credentials[kept.server.id]?.user.id == kept.credential.user.id)
        }
        return accounts.sorted { a, b in
            if a.server.id != b.server.id {
                let (usedA, usedB) = (used[a.server.id] ?? .distantPast, used[b.server.id] ?? .distantPast)
                if usedA != usedB { return usedA > usedB }
                return a.server.name.localizedStandardCompare(b.server.name) == .orderedAscending
            }
            if a.isThisProfiles != b.isThisProfiles { return a.isThisProfiles }
            return a.user.name.localizedStandardCompare(b.user.name) == .orderedAscending
        }
    }

    func use(_ account: DeviceAccount) async throws {
        let server = try await confirmed(account.server)
        if server.tooOld { throw ServerTooOldError(server: server) }
        guard let credential = keeping.boxCredential(serverID: account.server.id, userID: account.user.id) else {
            throw APIError(status: nil, message: ProfileErrors.gone(account.user.name))
        }
        store.choose(credential, on: server, now: now())
    }

    func pair(for account: DeviceAccount) -> AsyncStream<PairingState> {
        AsyncStream { continuation in
            let task = Task { @MainActor [weak self] in
                guard let self else { return continuation.finish() }
                continuation.yield(.starting)
                do {
                    let server = try await self.confirmed(account.server)
                    for await state in self.auth.pair(on: server, choosing: true) { continuation.yield(state) }
                } catch {
                    continuation.yield(.failed(error.displayMessage))
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    func signIn(for account: DeviceAccount, name: String, password: String) async throws -> User {
        let server = try await confirmed(account.server)
        return try await auth.signIn(name: name, password: password, on: server, choosing: true)
    }

    /// The server as it says of itself at the address the box kept for it,
    /// asked with no sign-in first unless it is the one in use: a kept
    /// address is only where the server was last seen, and neither a
    /// password nor a sign-in goes to whatever answers there now
    /// (apple/AGENTS.md, Several servers).
    private func confirmed(_ server: Server) async throws -> Server {
        if let current = store.current?.server, current.id == server.id { return current }
        return try await store.ask(serverID: server.id, baseURL: server.baseURL)
    }

    func answers(_ server: Server) async -> Bool {
        (try? await store.ask(serverID: server.id, baseURL: server.baseURL)) != nil
    }
}

/// What can go wrong choosing an account, in words.
enum ProfileErrors {
    static func gone(_ name: String) -> String {
        "\(name) isn’t signed in on this Apple TV any more. Choose another account, or sign in."
    }
}
