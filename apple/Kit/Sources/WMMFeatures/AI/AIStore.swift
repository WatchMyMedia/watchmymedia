import Foundation
import Observation
import WMMModel

/// What the signed-in person has of the AI features, shared by every screen
/// of one app: an entry point (Ask in search, Recap, the player's
/// questions, Settings › AI) shows only when ``has(_:)`` says so, and is
/// absent otherwise, never greyed.
///
/// - Read at launch, on every return to the app and sign-in, on the
///   server's ai.changed and when the event stream comes back.
/// - A refusal that says the feature isn't there any more
///   (``APIError/aiUnavailable``) reads it again (``checkUnavailable(_:)``),
///   so the entry point goes.
/// - Below API level 44, with AI off, or for nobody signed in, it is
///   ``AIStatus/off`` and nothing shows.
@MainActor @Observable
public final class AIStore {
    /// The status for the person signed in now; off until read, and after a sign-in until read again.
    /// Both stored values are read every time: a view that first drew while
    /// the status was off has to hear when it is read.
    public var status: AIStatus {
        let held = held, context = context
        return context == repository.contextID && repository.available ? held : .off
    }

    private var held: AIStatus = .off
    private var context: String?
    @ObservationIgnored public let repository: any AIRepository
    @ObservationIgnored private let flight = SingleFlight<Void>()
    /// Events heard, so a refresh after one asks again rather than joining an older request.
    @ObservationIgnored private var heard = 0

    public init(repository: any AIRepository) {
        self.repository = repository
    }

    /// The person has `feature`: its entry point shows.
    public func has(_ feature: AIFeature) -> Bool { status.has(feature) }

    /// Settings › AI is drawn: AI is on for the server (any state but off).
    public var showsSettings: Bool { status.state != .off }

    /// "Anthropic", for "Sends these words to Anthropic"; nil when no key is in use.
    public var providerName: String? { status.key?.providerName }

    /// Reads the status, keeping what was read before for the same person if it fails.
    public func refresh() async {
        await flight.run(stamp: "\(repository.contextID ?? "")#\(heard)") { [weak self] in await self?.load() }
    }

    private func load() async {
        let identity = repository.contextID
        guard repository.available else {
            held = .off
            context = identity
            return
        }
        do {
            let read = try await repository.status()
            guard identity == repository.contextID else { return }
            held = read
            context = identity
        } catch {
            // Someone else signed in: nothing of the last person's stands.
            if context != identity {
                held = .off
                context = identity
            }
        }
    }

    /// The server refused because the feature isn't there for this person
    /// any more: the status is read again, so its entry point goes. True
    /// when that was the refusal.
    @discardableResult
    public func checkUnavailable(_ error: any Error) async -> Bool {
        guard (error as? APIError)?.aiUnavailable == true else { return false }
        heard += 1
        await refresh()
        return true
    }

    /// Follows the server's ai.changed and the event stream's return, until cancelled.
    public func listen() async {
        for await change in repository.changes() {
            switch change {
            case .status, .all:
                heard += 1
                await refresh()
            case .recap, .tonight:
                break
            }
        }
    }
}
