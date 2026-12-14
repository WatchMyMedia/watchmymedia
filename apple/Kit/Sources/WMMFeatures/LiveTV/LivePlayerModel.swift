import Foundation
import Observation
import WMMModel

/// The Live TV player's state around a ``LivePlaybackController``: picking
/// channels, Last channel, a change and one that fails, leaving, the
/// background and Picture in Picture, and whether the controls show. They
/// hide by themselves as the film player's do (``ControlsAutoHide``, 3 s
/// after the last input), while the channel plays or buffers, with Channels,
/// the guide and the Quality menu closed and nothing over the video.
///
/// Nothing steps to the next channel: a channel changes only when the person
/// picks one (a list, the guide, Last channel, Go to channel). The keys that
/// stepped open Channels on the channel before or after instead.
@MainActor @Observable
public final class LivePlayerModel {
    public let controller: any LivePlaybackController
    public var onExit: (@MainActor () -> Void)?
    public var state: LivePlayerState { controller.state }
    /// Whether the controls show, and when they hide by themselves.
    public let controls: ControlsAutoHide
    /// The channel list beside the video (landscape) is open: the controls stay.
    public var channelsOpen = false { didSet { if channelsOpen != oldValue { if !channelsOpen { channelsFocus = nil }; controls.refresh() } } }
    /// The channel the list opens on, when a key asked for the one before
    /// or after; nil opens it on Last channel, else the channel watched.
    public private(set) var channelsFocus: String?
    /// The guide over the picture (an iPhone on its side, Apple TV): the controls stay.
    public var guideOpen = false { didSet { if guideOpen != oldValue { controls.refresh() } } }
    /// Upright on iPhone: what shows under the pinned picture.
    public var lowerPanel: LiveLowerPanel = .channels
    /// The Quality menu is open: the controls stay, or the menu would lose its button.
    public var qualityMenuOpen = false { didSet { if qualityMenuOpen != oldValue { controls.refresh() } } }
    /// The broadcast's captions and the generated subtitles: on until the
    /// person leaves Live TV, which is this model's life.
    public let subtitles: LiveSubtitlesModel
    public private(set) var pictureInPictureActive = false

    /// Whether the controls may hide by themselves: while the channel plays
    /// or buffers, with nothing open over it.
    public static func autoHides(status: LivePlayerStatus, stillWatching: Bool, channelsOpen: Bool, menuOpen: Bool, pictureInPicture: Bool, guideOpen: Bool = false) -> Bool {
        (status == .playing || status == .buffering) && !stillWatching && !channelsOpen && !menuOpen && !pictureInPicture && !guideOpen
    }

    public var showsControls: Bool { controls.visible && !pictureInPictureActive }
    public var channels: [LiveChannel] { repository.channels }
    /// Programme listings show in the banner and the channel lists.
    public var listings: Bool { repository.capabilities?.listings == true }
    /// The playing channel as the channel list has it, with its logo, now and next.
    public var listedChannel: LiveChannel? {
        guard listings, let id = state.channel?.id else { return nil }
        return channels.first { $0.id == id }
    }
    public func followSchedule() async { await LiveSchedule.follow(repository) }
    @ObservationIgnored private let repository: any LiveTVRepository
    @ObservationIgnored private let lastChannels: LastChannelStore
    @ObservationIgnored private var request: LivePlayRequest
    @ObservationIgnored private var started = false
    @ObservationIgnored private var disposed = false
    @ObservationIgnored private var pipPending = false
    @ObservationIgnored private var backgroundTask: Task<Void, Never>?
    @ObservationIgnored private let sleep: @MainActor (Duration) async throws -> Void
    @ObservationIgnored private var lastStatus: LivePlayerStatus?
    @ObservationIgnored private var lastStillWatching = false

    /// `now` is a monotonic clock in ms and `sleep` waits; tests pass their own.
    /// `lastChannels` keeps Last channel on the device. `subtitlesOn`: how
    /// subtitles start (``LiveSubtitles/startOn(_:closedCaptioning:)``); nil
    /// leaves them to the system's player.
    public init(
        request: LivePlayRequest, repository: any LiveTVRepository, controller: any LivePlaybackController,
        lastChannels: LastChannelStore = .inMemory(),
        subtitlesOn: Bool? = nil,
        onExit: (@MainActor () -> Void)? = nil,
        now: @escaping @MainActor () -> Int = { Int(ProcessInfo.processInfo.systemUptime * 1000) },
        sleep: (@MainActor (Duration) async throws -> Void)? = nil
    ) {
        self.request = request; self.repository = repository; self.controller = controller; self.onExit = onExit
        self.lastChannels = lastChannels
        let sleep = sleep ?? { try await Task.sleep(for: $0) }
        self.sleep = sleep
        controls = ControlsAutoHide(now: now, sleep: sleep)
        subtitles = LiveSubtitlesModel(controller: controller, on: subtitlesOn, sleep: sleep)
        controls.allows = { [weak self] in
            guard let self else { return false }
            let s = self.controller.state
            return Self.autoHides(status: s.status, stillWatching: s.askStillWatching, channelsOpen: self.channelsOpen,
                                  menuOpen: self.qualityMenuOpen || self.subtitles.menuOpen,
                                  pictureInPicture: self.pictureInPictureActive, guideOpen: self.guideOpen)
        }
        // The Subtitles menu keeps the controls up while open.
        subtitles.changed = { [weak self] in self?.controls.refresh() }
    }
    public func start() {
        guard !started, !disposed else { return }
        started = true
        subtitles.starting()
        controller.start(request)
        lastChannels.watched(request.channel)
        controls.noteInput()
        observeState()
    }

    /// A touch on the video: shows hidden controls, hides shown ones.
    public func tap() {
        controller.noteUserInput()
        controls.toggle()
    }

    /// Any other input (a button, a key): resets Still watching and the hide.
    public func input() {
        controller.noteUserInput()
        controls.noteInput()
    }

    public func showControls() { controls.show() }

    public func togglePlayPause() { input(); controller.togglePlayPause() }
    public func goLive() { input(); controller.goLive() }
    public func selectQuality(_ quality: LiveQuality) { input(); controller.selectQuality(quality) }
    public func answerStillWatching(keepWatching: Bool) { input(); controller.answerStillWatching(keepWatching: keepWatching) }
    public func toggleChannels() { input(); guideOpen = false; channelsOpen.toggle() }
    public func toggleGuide() { input(); channelsOpen = false; guideOpen.toggle() }

    /// Opens Channels, on the channel `delta` from the one playing (1 the
    /// one after, −1 the one before) when a key asked for it.
    public func openChannels(near delta: Int? = nil) {
        input()
        guideOpen = false
        channelsOpen = true
        channelsFocus = delta.flatMap { channel(steppedBy: $0)?.id }
    }

    /// A key on a hardware keyboard: space plays or pauses (or answers Still
    /// watching), up and down open Channels on the channel before or after
    /// (they never tune), Escape closes what is open, stays on the old
    /// channel during a change, or leaves. Live TV has no seeking, so left
    /// and right do nothing. False for a key it doesn't take now.
    @discardableResult
    public func handle(_ key: PlayerKey) -> Bool {
        let s = state
        let stopped = s.status == .stopped || s.status == .error
        switch key {
        case .escape:
            if channelsOpen { input(); channelsOpen = false }
            else if guideOpen { input(); guideOpen = false }
            else if s.changingFrom != nil { stay() }
            else { close() }
        case .space where s.askStillWatching:
            answerStillWatching(keepWatching: true)
        case .space where !stopped && s.changingFrom == nil:
            togglePlayPause()
            showControls()
        // The list runs in channel order, the lowest at the top: up is the one before.
        case .up where !stopped:
            openChannels(near: -1)
            showControls()
        case .down where !stopped:
            openChannels(near: 1)
            showControls()
        default:
            return false
        }
        return true
    }

    /// Follows the controller's state: the status and Still watching decide whether the controls may hide.
    private func observeState() {
        guard !disposed else { return }
        withObservationTracking {
            _ = controller.state
        } onChange: { [weak self] in
            Task { @MainActor [weak self] in
                guard let self else { return }
                self.stateChanged()
                self.observeState()
            }
        }
        stateChanged()
    }

    private func stateChanged() {
        subtitles.stateChanged()
        let s = controller.state
        guard s.status != lastStatus || s.askStillWatching != lastStillWatching else { return }
        let stopped = s.status == .stopped || s.status == .error
        // A stop, an error or Still watching brings the controls back for when it is answered.
        if (stopped && lastStatus != nil && lastStatus != .stopped && lastStatus != .error) || (s.askStillWatching && !lastStillWatching) { controls.show() }
        lastStatus = s.status
        lastStillWatching = s.askStillWatching
        controls.refresh()
    }
    /// Changes to `channel`, picked in a list, the guide or Go to channel,
    /// and closes the list. The channel playing (or still on screen during
    /// a change) is only closed to.
    public func switchChannel(_ channel: LiveChannel) {
        guard !disposed, channel.available else { return }
        input()
        channelsOpen = false; guideOpen = false
        if state.failedChange != nil { controller.dismissFailedChange() }
        let s = state
        let playing = s.status != .stopped && s.status != .error && s.channel?.id == channel.id
        guard !playing else { return }
        if s.changingFrom?.id == channel.id { stay(); return }
        request = LivePlayRequest(channel: channel, quality: s.quality)
        lastChannels.watched(channel)
        let request = request
        subtitles.changingChannel { controller.start(request) }
    }
    /// The channel watched before this one, kept on the device: first in
    /// Channels and a remote's Last key. Nil when there is none.
    public var lastChannel: LiveChannel? {
        lastChannels.last(playing: state.channel?.id ?? request.channel.id, in: channels)
    }
    /// Back to ``lastChannel``, as the channel list has it now; pressed
    /// again, back to the one before. Nothing when there is none or it
    /// can't be watched now.
    public func switchToLastChannel() {
        guard let last = lastChannel else { return }
        switchChannel(last)
    }
    /// The channel `delta` from the one playing (1 after, −1 before, in
    /// list order, wrapping) for Channels to open on (``LiveChannelStep``); nil when none.
    public func channel(steppedBy delta: Int) -> LiveChannel? {
        LiveChannelStep.neighbour(of: state.channel?.id ?? request.channel.id, in: channels, by: delta)
    }
    /// During a change: stays on the channel still on screen.
    public func stay() {
        guard !disposed, let from = state.changingFrom else { return }
        input()
        // The channel not changed to is Last channel now.
        if let target = state.channel { lastChannels.watched(target) }
        request = LivePlayRequest(channel: from, quality: state.quality)
        controller.stay()
    }
    /// A change that didn't play (``LivePlayerState/failedChange``): its
    /// message offers the channel before first, then Channels, then trying again.
    public var failedChange: LiveFailedChange? { state.failedChange }
    /// Back to the channel before: where it played on that only closes the message.
    public func backFromFailedChange() {
        guard let failed = state.failedChange else { return }
        input()
        if failed.backPlaying {
            request = LivePlayRequest(channel: failed.back, quality: state.quality)
            lastChannels.watched(failed.channel)
            controller.dismissFailedChange()
        } else {
            switchChannel(channels.first { $0.id == failed.back.id } ?? failed.back)
        }
    }
    /// Channels, from a failed change's message.
    public func channelsFromFailedChange() {
        controller.dismissFailedChange()
        openChannels()
    }
    /// The failed channel again.
    public func tryFailedChangeAgain() {
        guard let failed = state.failedChange else { return }
        switchChannel(channels.first { $0.id == failed.channel.id } ?? failed.channel)
    }
    public func retry() { guard !disposed else { return }; controller.start(LivePlayRequest(channel: request.channel, quality: state.quality)) }
    /// Set by what keeps the model past the full picture (``LiveWatch``):
    /// leaving the full picture asks it, and it decides whether the channel stops.
    public var onLeave: (@MainActor () -> Void)?
    /// Leaves the full picture: where nothing keeps the channel, it stops.
    public func close() {
        guard !disposed else { return }
        if let onLeave { onLeave(); return }
        dispose(); onExit?()
    }
    /// Stopped for good: the channel's tuner is given back.
    public var isDisposed: Bool { disposed }
    public func dispose() {
        guard !disposed else { return }
        disposed = true; backgroundTask?.cancel(); backgroundTask = nil
        controls.cancel()
        subtitles.dispose()
        controller.release()
    }
    /// The app went to the background. AirPlay and Picture in Picture keep
    /// the tuner; when Picture in Picture may still start by itself it gets
    /// the film player's moment (``PlayerChromeModel/pictureInPictureGraceMs``).
    /// Otherwise the session stops and its tuner is released.
    public func enteredBackground(externalPlayback: Bool, pictureInPictureMayStart: Bool) {
        guard !disposed, !externalPlayback, !pictureInPictureActive else { return }
        pipPending = pictureInPictureMayStart
        backgroundTask?.cancel()
        if pictureInPictureMayStart {
            let sleep = sleep
            backgroundTask = Task { [weak self] in
                do { try await sleep(.milliseconds(PlayerChromeModel.pictureInPictureGraceMs)) } catch { return }
                guard !Task.isCancelled, let self, !self.pictureInPictureActive else { return }
                self.pipPending = false; self.controller.stop()
            }
        } else { controller.stop() }
    }
    public func becameActive() {
        backgroundTask?.cancel(); backgroundTask = nil; pipPending = false
        // Returning never silently allocates a tuner; the stopped screen offers Play.
        controls.show()
    }
    public func pictureInPictureChanged(active: Bool, appActive: Bool) {
        guard !disposed else { return }
        pictureInPictureActive = active; pipPending = false
        backgroundTask?.cancel(); backgroundTask = nil
        if active {
            channelsOpen = false
            controls.hide()
        } else if appActive {
            controls.show()
        } else {
            controller.stop()
        }
        controls.refresh()
    }
}

/// Upright on iPhone, under the pinned picture: Channels or the guide.
public enum LiveLowerPanel: String, Hashable, Sendable, CaseIterable {
    case channels, guide
    public var title: String {
        switch self {
        case .channels: "Channels"
        case .guide: "Guide"
        }
    }
}
