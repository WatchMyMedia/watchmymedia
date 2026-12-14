import Foundation
import Observation
import WMMModel

/// What covers the video on Apple TV besides the system's transport bar and
/// info panel, most important first: the can't-play state, an admin's stop
/// message, Still watching, the Next Episode card.
public enum TVPlayerOverlay: Hashable, Sendable {
    /// Can't play this, with Try again and Back. The video is gone.
    case failed(String)
    /// The admin's message, with Back. The video is gone.
    case stopped(String)
    /// Are you still watching? The video stays behind it but takes no presses.
    case stillWatching
    /// The Next Episode card in the corner, while the transport bar is hidden.
    case upNext(UpNextPrompt)
}

/// A button the system shows: Skip Intro and the other skips over the video
/// (`contextualActions`), and Next Episode in the transport bar
/// (`transportBarCustomMenuItems`).
public struct TVPlayerAction: Hashable, Sendable, Identifiable {
    public enum Kind: String, Hashable, Sendable { case skip, nextEpisode, goToNow }

    public var kind: Kind
    /// "Skip Intro", "Skip Intro in 2" while auto-delay counts down, "Next Episode".
    public var title: String

    public init(kind: Kind, title: String) {
        self.kind = kind
        self.title = title
    }

    public var id: Kind { kind }

    /// The Skip button as an action: in auto-delay mode the seconds until it skips by itself.
    public static func skip(_ prompt: SkipPrompt) -> TVPlayerAction {
        guard let progress = prompt.autoProgress else { return TVPlayerAction(kind: .skip, title: prompt.label) }
        let left = max(Int((Double(skipAutoDelayMs) * (1 - progress) / 1000).rounded(.up)), 1)
        return TVPlayerAction(kind: .skip, title: "\(prompt.label) in \(left)")
    }

    public static let nextEpisode = TVPlayerAction(kind: .nextEpisode, title: "Next Episode")

    /// The picture the system draws on the button: Next Episode's and Go
    /// live's, as Live TV's actions have theirs; Skip is the system's own words.
    public var symbol: Symbol? {
        switch kind {
        case .nextEpisode: .nextEpisode
        case .goToNow: .goLive
        case .skip: nil
        }
    }
}

/// The Apple TV player screen's state around a ``PlaybackController``. The
/// screen is the system's `AVPlayerViewController`: its
/// transport bar seeks and scrubs, its info panel holds the Audio & subtitles
/// and Quality tabs, Skip is its contextual action and Next Episode a button
/// of its transport bar, and the prompts are overlays. This decides which of
/// those show, passes on what the viewer does, and gives Menu its order: the
/// system closes its info panel first; then Menu is Stop on Still watching,
/// puts the Next Episode card away (Watch credits), and otherwise leaves, as
/// android/tv/.../PlayerKeys.kt does. Android hides its controls before
/// leaving; tvOS 27's AVKit passes Menu on while its transport bar is up and
/// has no call to hide the bar, so here Menu leaves with the bar up, as AVKit
/// itself does.
///
/// Still watching is answered only by its buttons: Menu there is Stop, and
/// Play/Pause does nothing, so a stray press never decides it.
///
/// While the transport bar shows, the system's title view says when the
/// play would end, after the episode ("S03 E07 · The Long Dark · Ends at
/// 9:41 PM"): ``refreshEndsAt()`` keeps it to the minute, paused or not.
///
/// The info panel leaves the video playing, as the system's own Info tab
/// does: tvOS gives no dependable sign of the panel opening and closing
/// across its versions, so it cannot pause and resume as the phone's picker does.
///
/// The system's controls see the remote, not the app, so the presses it can
/// see stand for the rest: the transport bar coming up, a seek on it, a pick
/// in the info panel, and the app's own buttons each count as input for
/// Still watching.
@MainActor
@Observable
public final class TVPlayerModel {
    /// The play from start to finish, as the phone's player has it too.
    @ObservationIgnored private let session: PlayerSession
    public var controller: any PlaybackController { session.controller }
    /// What plays now: the request the screen opened with, or the next episode once it started in place.
    public var request: PlayRequest { session.request }
    /// The system's transport bar is up.
    public private(set) var transportBarVisible = false
    /// The questions about the moment are over the picture, or an answer is
    /// open: the app's views have the remote, not the system's controls.
    public private(set) var questionsUp = false
    /// Asking paused the picture, so Play/Pause over the questions is Resume.
    @ObservationIgnored private var questionPaused = false
    /// When the admin's stop message appeared, and where the video was then, for its small print.
    public private(set) var stoppedAt: Date?
    public private(set) var stoppedAtMs: Int?
    @ObservationIgnored private let now: @MainActor () -> Date
    @ObservationIgnored private let clock: LiveClock

    public init(controller: any PlaybackController, request: PlayRequest, onExit: @escaping @MainActor () -> Void,
                now: @escaping @MainActor () -> Date = { .now }, clock: LiveClock = .device) {
        session = PlayerSession(controller: controller, request: request, onExit: onExit)
        self.now = now
        self.clock = clock
    }

    public var state: PlayerState { controller.state }

    // MARK: - Lifecycle

    /// Starts playing and listening to the controller.
    public func start() {
        session.start(stateChanged: { [weak self] in self?.stateChanged() })
    }

    /// The screen went away: reports "stopped" and lets go of the player. Safe to call twice.
    public func dispose() {
        session.dispose()
    }

    /// The viewer leaves (Back on the stopped and can't-play states, Stop, Menu).
    public func close() {
        controller.noteUserInput()
        session.finish()
    }

    /// Try again after the can't-play state: the same play, from the start of it.
    public func retry() {
        controller.noteUserInput()
        session.restart()
    }

    /// The quality the can't-play state offers instead: the step below the one tried.
    public var lowerQuality: StreamQuality? { tvLowerQuality(state) }

    /// Play at 1080p (or lower) after the can't-play state: that quality,
    /// kept for this device as any choice of quality is, and the same play again.
    public func playAtLowerQuality() {
        guard let quality = lowerQuality else { return }
        controller.noteUserInput()
        controller.selectQuality(quality)
        session.restart()
    }

    /// The app went to the background (the TV button): the video pauses and the server hears "closed".
    public func enteredBackground() {
        session.closeInBackground()
    }

    /// The app is in front again; the video stays paused until the viewer plays.
    public func becameActive() {
        session.reopen()
    }

    // MARK: - What shows

    public var overlay: TVPlayerOverlay? {
        let s = state
        if let error = s.error { return .failed(error) }
        if let message = s.stopMessage { return .stopped(message) }
        if s.askStillWatching { return .stillWatching }
        // The card waits while the system's controls are up; the Next Episode action stands in for it.
        // It waits too while the questions are up, which have the remote.
        if let upNext = s.upNext, !transportBarVisible, !questionsUp { return .upNext(upNext) }
        return nil
    }

    /// The video is on screen: not once the play failed or was stopped.
    public var showsVideo: Bool {
        switch overlay {
        case .failed?, .stopped?: false
        default: true
        }
    }

    /// The video and its system controls take the remote: not while a prompt asks something.
    public var videoTakesInput: Bool {
        switch overlay {
        case nil: !questionsUp
        case .upNext?: true
        default: false
        }
    }

    /// The questions, or an answer, are drawn: up, and no prompt has come over them.
    public var showsQuestions: Bool { questionsUp && overlay == nil }

    /// The system's transport bar and info panel are kept away while the
    /// questions or an answer show: nothing of AVKit's sits under them.
    public var systemControlsHidden: Bool { showsQuestions }

    /// The system's contextual actions: the Skip button while a segment
    /// plays. tvOS shows them while the transport bar is hidden, with focus,
    /// so Select skips.
    public var contextualActions: [TVPlayerAction] {
        guard overlay == nil, !questionsUp, let skip = state.skip else { return [] }
        return [.skip(skip)]
    }

    /// The transport bar's own buttons: Next Episode, for an episode with one
    /// after it. Not a contextual action, which would take Select from play
    /// and pause for as long as it showed.
    public var transportBarActions: [TVPlayerAction] {
        guard videoTakesInput else { return [] }
        // A recording still being made: Go live, as Live TV names it.
        if state.showsGoToNow { return [.init(kind: .goToNow, title: "Go live")] }
        return state.nextEpisode != nil ? [.nextEpisode] : []
    }

    // MARK: - The system's controls

    /// The transport bar came up or went away. Coming up means a press on the remote.
    ///
    /// While the system's controls are kept away the bar doesn't show,
    /// whatever AVKit says: it hears the Up that brings the questions and
    /// reports its bar coming up, and hiding its controls then takes the bar
    /// away without a report, so the next Up after the questions folded went
    /// to the bar (tvOS 27.2 simulator).
    public func transportBarChanged(visible: Bool) {
        if visible {
            controller.noteUserInput()
            refreshEndsAt()
        }
        transportBarVisible = visible && !systemControlsHidden
    }

    /// When the play would end, from where it is now: "Ends at 9:41 PM". Nil
    /// before the length is known, for a recording still being made, and
    /// once the play has failed or been stopped.
    public var endsAt: String? {
        let s = state
        guard s.durationMs > 0, s.growing == nil, showsVideo else { return nil }
        return endsAtLine(remainingMs: max(s.durationMs - s.positionMs, 0), now: now(), clock: clock)
    }

    /// Tells the system's title view when the play would end. The screen
    /// calls it every few seconds while the transport bar shows; the
    /// controller passes a line on only when it changes.
    public func refreshEndsAt() {
        controller.describeEnd(endsAt)
    }

    /// The viewer scrubbed or skipped on the transport bar, which moves the player to `playerMs` itself.
    public func userSeeked(toPlayerMs playerMs: Int) {
        controller.noteSeek(playerMs: playerMs)
    }

    // MARK: - Buttons and the remote

    public func perform(_ kind: TVPlayerAction.Kind) {
        switch kind {
        case .skip:
            controller.noteUserInput()
            controller.skip()
        case .nextEpisode:
            playNext()
        case .goToNow:
            controller.seek(toMs: max(state.durationMs - 3000, 0))
        }
    }

    public func playNext() {
        controller.noteUserInput()
        controller.playNext()
    }

    /// An episode chosen in the info panel's Episodes tab plays in place of this one.
    public func play(_ request: PlayRequest) {
        controller.noteUserInput()
        session.play(request)
    }

    public func watchCredits() {
        controller.noteUserInput()
        controller.watchCredits()
    }

    public func answerStillWatching(keepWatching: Bool) {
        controller.noteUserInput()
        controller.answerStillWatching(keepWatching: keepWatching)
    }

    /// Play/Pause while a prompt has focus (the system's controls take it
    /// otherwise). It never answers Still watching: only a button does.
    public func playPause() {
        // The picture was paused for a question still up, or its answer: Play/Pause is Resume.
        if showsQuestions, questionPaused { return resumeFromQuestion() }
        switch overlay {
        case .stillWatching?, .failed?, .stopped?: break
        default:
            controller.noteUserInput()
            controller.togglePlayPause()
        }
    }

    /// Menu, once the system has closed its info panel: stops waiting for
    /// an answer and plays on, since a slow model can take most of a minute
    /// and the person shouldn't have to sit through it; closes an answer,
    /// leaving the picture paused under the questions (as Back does on the
    /// other TVs); puts the questions away, leaving the picture as it is;
    /// Stop on Still watching; puts the Next Episode card away; or leaves.
    public func back(questions: SceneQuestionsModel? = nil) {
        if showsQuestions {
            if let questions, let shown = questions.shown {
                questions.close()
                if shown.waits { return resumeFromQuestion() }
                controller.noteUserInput()
                return
            }
            return hideQuestions()
        }
        switch overlay {
        case .stillWatching?: answerStillWatching(keepWatching: false)
        case .upNext?: watchCredits()
        default: close()
        }
    }

    // MARK: - The info panel

    /// Picking applies at once; the panel stays open until the viewer closes it.
    public func pickAudio(_ index: Int) {
        controller.noteUserInput()
        controller.selectAudio(index)
    }

    public func pickSubtitle(_ id: String?) {
        controller.noteUserInput()
        controller.selectSubtitle(id)
    }

    /// Saved as this device's default too.
    public func pickQuality(_ quality: StreamQuality) {
        controller.noteUserInput()
        controller.selectQuality(quality)
    }

    /// Downloads an online result and turns it on.
    public func download(_ resultID: String) {
        controller.noteUserInput()
        controller.downloadSubtitle(resultID)
    }

    /// Boost dialogue or Reduce loud sounds: saved, then the play reloads
    /// from where it is; the panel stays, the row busy until it settles.
    public func setSound(_ setting: SoundSetting, to level: SoundLevel) {
        controller.noteUserInput()
        controller.setSound(setting, to: level)
    }

    /// Left (Earlier) or Right (Later) on the timing row, one step a press:
    /// the cues under the panel move at once.
    public func moveTiming(later: Bool) {
        controller.noteUserInput()
        controller.moveSubtitleTiming(byMs: later ? SubtitleTimingState.stepMs : -SubtitleTimingState.stepMs)
    }

    public func resetTiming() {
        controller.noteUserInput()
        controller.resetSubtitleTiming()
    }

    public func saveTimingForEveryone() {
        controller.noteUserInput()
        controller.saveSubtitleTimingForEveryone()
    }

    // MARK: - Private

    /// Notes when the admin's stop message came, and where the video was.
    private func stateChanged() {
        let s = state
        if s.stopMessage != nil, stoppedAt == nil {
            stoppedAt = .now
            stoppedAtMs = s.positionMs
        }
        if s.stopMessage == nil {
            stoppedAt = nil
            stoppedAtMs = nil
        }
    }
}

// MARK: - Questions about the moment

extension TVPlayerModel {
    /// A movie's trailer file is asked about on Apple TV, as any film's file
    /// is. The iPhone's player asks nothing about one
    /// (``PlayerChromeModel/asksAboutTrailers``); each app decides here.
    public static let asksAboutTrailers = true

    /// The play can be asked about: a file of the server in use with a
    /// length, not a recording (Live TV's, or one still being made) or a
    /// play on another server. Where it can't, nothing of the questions
    /// shows and Up is the system's.
    public var asksAboutScenes: Bool {
        request.recordingID == nil && request.serverID == nil && (Self.asksAboutTrailers || !request.isTrailer)
            && !state.isOffline && state.durationMs > 0 && state.growing == nil
    }

    /// Up while watching shows the questions: only with nothing of the
    /// system's up (its transport bar or info panel, which take Up
    /// themselves) and no prompt.
    public var upShowsQuestions: Bool {
        asksAboutScenes && !questionsUp && !transportBarVisible && overlay == nil && showsVideo
    }

    /// Shows the questions over the picture, which plays on until one is asked.
    public func showQuestions() {
        guard asksAboutScenes, overlay == nil else { return }
        controller.noteUserInput()
        questionsUp = true
        // A bar the same Up began to bring goes with the system's controls.
        transportBarVisible = false
    }

    /// Down or Menu: the questions go and the picture stays as it is; one
    /// paused for a question stays paused, with Play to carry on.
    public func hideQuestions() {
        controller.noteUserInput()
        questionPaused = false
        questionsUp = false
    }

    /// The question about this moment: the file, where the picture is, and
    /// the subtitles showing.
    public func sceneAsk(_ question: SceneQuestion, text: String? = nil) -> SceneAsk {
        let s = state
        let subtitle = s.subtitles.first { $0.id == s.selectedSubtitle }
        return SceneAsk(fileID: request.fileID, question: question, text: text, positionMs: s.positionMs, subtitleLanguage: subtitle?.language)
    }

    /// A question is asked: the picture pauses while it is answered.
    public func pauseForQuestion() {
        controller.noteUserInput()
        questionsUp = true
        let status = state.status
        guard status == .playing || status == .buffering || status == .loading else { return }
        questionPaused = true
        controller.pause()
    }

    /// Resume, or Play/Pause on an answer: the questions go and the picture plays on.
    public func resumeFromQuestion() {
        controller.noteUserInput()
        questionPaused = false
        questionsUp = false
        controller.play()
    }
}
