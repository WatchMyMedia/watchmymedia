import Foundation
import Observation
import WMMModel

/// How long a wait on a model has run, for the line beside the waiting
/// lines: once it has run ``AIWords/slowAfter`` it says the model is still
/// working (``AIWords/waiting(_:slow:)``). A slow model takes most of a
/// minute, and a screen that stays the same that long reads as stuck.
///
/// The model that waits owns it, not the screen, so a redraw, a rotation or
/// a fold in the middle of a wait keeps how long it has run.
@MainActor @Observable
public final class AIWaiting {
    /// The wait has run long: its line says the model is still working.
    public private(set) var slow = false

    @ObservationIgnored private var waitingFor: AnyHashable?
    @ObservationIgnored private var timer: Task<Void, Never>?
    @ObservationIgnored private let sleep: @MainActor (Duration) async throws -> Void

    public init(sleep: @escaping @MainActor (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.sleep = sleep
    }

    isolated deinit {
        timer?.cancel()
    }

    /// Waiting for `key` now, or for nothing (nil). The same key again
    /// carries on with the wait it is in; another starts a new one.
    func follow(_ key: AnyHashable?) {
        guard key != waitingFor else { return }
        timer?.cancel()
        timer = nil
        waitingFor = key
        if slow { slow = false }
        guard key != nil else { return }
        timer = Task { [weak self, sleep] in
            do { try await sleep(AIWords.slowAfter) } catch { return }
            guard !Task.isCancelled else { return }
            self?.slow = true
        }
    }
}
