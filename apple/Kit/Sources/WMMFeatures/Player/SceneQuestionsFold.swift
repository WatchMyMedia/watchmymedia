import Foundation
import Observation

/// Whether the questions about the moment are out beside their sparkle or
/// folded into it, on iPhone and iPad. One icon stands where the row of
/// questions was, so the top of the player holds less, and the questions
/// open by themselves, so none takes more touches than the row did:
///
/// - The tap on the picture that shows the controls pulls them out
///   (``PlayerChromeModel/tap(x:width:)``).
/// - They fold ``foldDelayMs`` after the last touch on them, at a touch on
///   any other control (``PlayerChromeModel`` folds them on every other
///   input), when the controls hide, and when a question is asked. Asking
///   leaves them folded: Resume brings the controls back, not the questions.
/// - Folded, the sparkle is a menu of the same questions, which a finger can
///   press, slide down and lift to ask in one touch.
/// - While something holds them out they stay: the field with the keyboard,
///   the pointer resting on them (iPad), the row scrolling. Once the last
///   hold lets go they stay out for ``foldDelayMs`` more. Folding lets go of
///   every hold, so a question asked with the pointer still on the row
///   leaves them folded.
/// - With VoiceOver they are always out (``voiceOver``): there is nothing to
///   find blindly in a row that comes and goes.
///
/// ``typing`` is the field for a question of one's own, beside the sparkle
/// in place of the questions, opened by Ask something else… in the row or
/// in the menu.
@MainActor
@Observable
public final class SceneQuestionsFold {
    /// They fold this long after the last touch on them: the controls' own delay.
    public static let foldDelayMs = ControlsAutoHide.hideDelayMs

    /// Pulled out (by a tap, or by a hold that has let go) and not folded since.
    public private(set) var pulled = false
    /// The field for a question of one's own is open beside the sparkle.
    public private(set) var typing = false
    /// What holds them out ("typing", "pointer", "scrolling").
    public private(set) var holds: Set<String> = []
    /// VoiceOver is running: they stay out.
    public var voiceOver = false

    @ObservationIgnored private let now: @MainActor () -> Int
    @ObservationIgnored private let sleep: @MainActor (Duration) async throws -> Void
    @ObservationIgnored private var lastTouchMs = 0
    @ObservationIgnored private var foldTask: Task<Void, Never>?

    public init(now: @escaping @MainActor () -> Int, sleep: @escaping @MainActor (Duration) async throws -> Void) {
        self.now = now
        self.sleep = sleep
    }

    /// The questions show beside the sparkle (while the controls do).
    public var isOut: Bool { pulled || voiceOver || !holds.isEmpty }

    /// When they fold by themselves (monotonic ms), or nil while they stay.
    public var foldAtMs: Int? { pulled && holds.isEmpty ? lastTouchMs + Self.foldDelayMs : nil }

    /// Brings them out: the tap that shows the controls.
    public func pullOut() {
        pulled = true
        lastTouchMs = now()
        schedule()
    }

    /// A touch on the questions themselves: they stay out another ``foldDelayMs``.
    public func touched() {
        guard pulled else { return }
        lastTouchMs = now()
        schedule()
    }

    /// Folds them into the sparkle: lets go of every hold and closes the field.
    public func fold() {
        foldTask?.cancel()
        foldTask = nil
        if pulled { pulled = false }
        if typing { typing = false }
        if !holds.isEmpty { holds = [] }
    }

    /// Holds them out for `reason`, or lets go. Letting go of the last hold
    /// leaves them out for ``foldDelayMs`` more. A hold already let go by
    /// ``fold()`` is ignored.
    public func hold(_ reason: String, _ on: Bool) {
        guard holds.contains(reason) != on else { return }
        if on {
            holds.insert(reason)
        } else {
            holds.remove(reason)
            if holds.isEmpty {
                pulled = true
                lastTouchMs = now()
            }
        }
        schedule()
    }

    /// Ask something else…: the field opens beside the sparkle, from the row
    /// or from the menu (which brings the questions out to show it).
    public func startTyping() {
        pulled = true
        lastTouchMs = now()
        typing = true
        schedule()
    }

    /// The field closed without a question (it lost the keyboard empty).
    /// Asking folds everything instead, through ``fold()``.
    public func stopTyping() {
        guard typing else { return }
        typing = false
        touched()
    }

    /// The screen went away.
    public func cancel() {
        foldTask?.cancel()
        foldTask = nil
    }

    private func schedule() {
        foldTask?.cancel()
        foldTask = nil
        guard let at = foldAtMs else { return }
        let wait = at - now()
        let sleep = sleep
        foldTask = Task { [weak self] in
            if wait > 0 {
                do { try await sleep(.milliseconds(wait)) } catch { return }
            }
            guard let self, !Task.isCancelled, self.foldAtMs == at else { return }
            self.fold()
        }
    }
}
