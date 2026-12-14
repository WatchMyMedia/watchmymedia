import Foundation
import Observation
import WMMModel

/// Live TV's subtitles in a player, by ``LiveSubtitles``' rules: on or off
/// until the person leaves Live TV (the ``LivePlayerModel`` it belongs to
/// lives that long), the best each channel has while on, the Subtitles
/// list, and the banner's line after a change of channel. Nobody is asked
/// when a channel has another kind or none.
@MainActor @Observable
public final class LiveSubtitlesModel {
    /// How long the banner's line stays after a change of channel.
    public static let noteSeconds = 6

    /// The player handles subtitles. Off, nothing is asked of the
    /// controller, and the system's player keeps its own (Apple TV, until
    /// it has a Subtitles tab).
    public let handled: Bool
    /// Subtitles are on: each channel shows the best it has, until the
    /// person picks one kind on it.
    public private(set) var on: Bool
    /// The Subtitles menu is open: the controls stay, or it would lose its button.
    public var menuOpen = false { didSet { if menuOpen != oldValue { changed?() } } }
    /// After a change of channel, while on: the banner's line, when what
    /// shows changed in kind, for ``noteSeconds``.
    public private(set) var note: LiveSubtitleNote?

    /// The controls follow ``menuOpen``.
    @ObservationIgnored var changed: (@MainActor () -> Void)?
    @ObservationIgnored private let controller: any LivePlaybackController
    @ObservationIgnored private let sleep: @MainActor (Duration) async throws -> Void
    /// A change of channel's line is due, or up.
    @ObservationIgnored private var noteDue = false
    /// What showed on the channel left.
    @ObservationIgnored private var left: LiveSubtitleShown?
    @ObservationIgnored private var noteTask: Task<Void, Never>?

    /// `on`: how subtitles start (``LiveSubtitles/startOn(_:closedCaptioning:)``);
    /// nil when the player doesn't handle them.
    init(controller: any LivePlaybackController, on: Bool?, sleep: @escaping @MainActor (Duration) async throws -> Void) {
        self.controller = controller
        self.handled = on != nil
        self.on = on ?? false
        self.sleep = sleep
    }

    /// The channel's tracks and which shows.
    public var tracks: LiveSubtitleTracks { controller.state.subtitles }
    /// The Subtitles list: Off, the captions and English (Generated) the channel has.
    public var rows: [LiveSubtitles.Row] { LiveSubtitles.rows(tracks) }
    /// The lines under the list.
    public var footnote: [String] { number.map { LiveSubtitles.footnote(tracks, number: $0) } ?? [] }
    /// What shows, in the list's words, for the button's VoiceOver value.
    public var value: String { LiveSubtitles.value(tracks) }
    /// Something shows: the button is filled in.
    public var showing: Bool { tracks.shown != nil }
    /// The lines to draw over the picture now.
    public var lines: [String] { controller.state.changingFrom == nil ? controller.subtitleLines : [] }
    /// What VoiceOver hears for ``lines``.
    public var linesLabel: String { LiveSubtitles.cueLabel(lines, shown: tracks.shown) }
    /// While on, over the picture, where the channel has nothing to show and
    /// the banner's line isn't saying so.
    public var nothingHere: String? {
        guard on, note == nil, tracks.known, tracks.shown == nil, !tracks.offersGenerated, tracks.captions.isEmpty, let number else { return nil }
        return LiveSubtitles.nothingHere(number: number)
    }
    private var number: String? { controller.state.channel?.number }

    /// Off, or one kind picked in the list: on stays on for the channels after.
    public func choose(_ choice: LiveSubtitleChoice) {
        guard handled else { return }
        on = choice != .off
        controller.showSubtitles(choice)
        clearNote()
    }

    /// The first channel: what it shows as it starts.
    func starting() {
        guard handled else { return }
        controller.showSubtitles(on ? .best : .off)
    }

    /// A change of channel, made by `start`: the next channel shows the
    /// best it has, and the banner says so once its tracks are known.
    func changingChannel(_ start: () -> Void) {
        guard handled else { start(); return }
        left = tracks.shown
        clearNote()
        start()
        controller.showSubtitles(on ? .best : .off)
        noteDue = on
    }

    /// The controller's state changed: after a change of channel, the
    /// banner's line once the channel's tracks are known, and again as they
    /// change while it is up (the generated subtitles can come a moment
    /// after the rest).
    func stateChanged() {
        guard noteDue, controller.state.changingFrom == nil, tracks.known, let number else { return }
        let next = LiveSubtitles.changeNote(before: left, after: tracks, number: number)
        guard next != note || noteTask == nil else { return }
        note = next
        if noteTask == nil {
            let sleep = sleep
            noteTask = Task { [weak self] in
                do { try await sleep(.seconds(Self.noteSeconds)) } catch { return }
                guard let self, !Task.isCancelled else { return }
                self.noteTask = nil
                self.clearNote()
            }
        }
        changed?()
    }

    func dispose() {
        noteTask?.cancel(); noteTask = nil
    }

    private func clearNote() {
        noteTask?.cancel(); noteTask = nil
        noteDue = false
        if note != nil { note = nil; changed?() }
    }
}
