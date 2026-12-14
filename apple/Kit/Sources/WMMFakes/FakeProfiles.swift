import Foundation
import Observation
import WMMModel

/// An Apple TV's profiles on the fakes (`-fakesProfiles`): Sam, Robin and
/// Juniper signed in on Living room server, and Sam on Cabin server, as
/// other profiles of the box left them. Robin is a member the app knows of
/// no limit for, Juniper one limited to 1080p. Choosing one with limits
/// switches at once; Sam and Robin show their code, approved after a few
/// seconds as sign-in's is.
@MainActor
@Observable
public final class FakeProfilesRepository: ProfilesRepository {
    public static let sam = User(id: 1, name: "Sam", isAdmin: true)
    public static let robin = User(id: 3, name: "Robin", isAdmin: false)
    public static let juniper = User(id: 4, name: "Juniper", isAdmin: false, maxQuality: "1080p")

    private let servers: FakeServerRepository
    /// Cabin server doesn't answer (`-fakesProfilesCabinDown`).
    public var cabinDown = false
    /// How long a code waits before it is approved.
    public var pairingApproval: Duration = .seconds(8)
    public var arrival: ProfileArrival
    public let profileCount = 3
    private var box: [(server: Server, user: User)]

    public init(servers: FakeServerRepository, switched: Bool = false) {
        self.servers = servers
        arrival = switched ? .switched : .same
        box = [
            (FakeServers.livingRoom, Self.sam), (FakeServers.livingRoom, Self.robin), (FakeServers.livingRoom, Self.juniper),
            (FakeServers.cabin, Self.sam),
        ]
    }

    public func accounts() -> [DeviceAccount] {
        box.map { kept in
            DeviceAccount(server: servers.saved.first { $0.server.id == kept.server.id }?.server ?? kept.server, user: kept.user,
                          isThisProfiles: servers.account(on: kept.server.id)?.id == kept.user.id)
        }
    }

    public func use(_ account: DeviceAccount) async throws {
        await FakeLatency.wait()
        servers.choose(account.user, on: account.server)
    }

    public func pair(for account: DeviceAccount) -> AsyncStream<PairingState> {
        AsyncStream { continuation in
            let task = Task { @MainActor in
                continuation.yield(.starting)
                await FakeLatency.wait()
                let link = account.server.baseURL.appendingPathComponent("link").appending(queryItems: [URLQueryItem(name: "code", value: "4K79QD")])
                continuation.yield(.waiting(PairingCode(code: "4K79QD", expiresAt: .now.addingTimeInterval(540), linkURL: link, pollInterval: .seconds(2))))
                try? await Task.sleep(for: pairingApproval)
                guard !Task.isCancelled else { return continuation.finish() }
                servers.choose(account.user, on: account.server)
                continuation.yield(.approved(account.user))
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    public func signIn(for account: DeviceAccount, name: String, password: String) async throws -> User {
        await FakeLatency.wait()
        guard password == "password" else { throw APIError(status: 401, message: "Wrong name or password.") }
        servers.choose(account.user, on: account.server)
        return account.user
    }

    public func answers(_ server: Server) async -> Bool {
        await FakeLatency.wait()
        return !(cabinDown && server.id == FakeServers.cabin.id) && server.id != FakeServers.den.id
    }
}
