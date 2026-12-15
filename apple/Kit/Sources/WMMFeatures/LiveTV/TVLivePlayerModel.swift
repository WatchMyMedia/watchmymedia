import Foundation
import Observation
import WMMModel

public enum TVLivePlayerOverlay: Hashable, Sendable {
    case failed(String)
    case stopped(String)
    case stillWatching
}

/// Live-only AVKit actions: no seek, file progress or next episode.
/// Record is the transport bar's button, to the left of the system's (as a
/// contextual action it took Select from the bar); Last channel, Go to
/// channel and Guide lead the Channels tab. Nothing steps to the next channel.
public struct TVLivePlayerAction: Hashable, Sendable, Identifiable {
    public enum Kind: String, Hashable, Sendable { case record, stopRecording, lastChannel, goToChannel, guide, goLive, stop }
    public let kind: Kind
    public let title: String
    /// Under the title while the button has focus: where it goes ("7.1 LKSD-HD · Valley Bake-Off").
    public let subtitle: String?
    /// The channel it tunes, for VoiceOver ("7.1 LKSD-HD").
    public let channel: String?
    public var id: Kind { kind }
    public init(kind: Kind, title: String, subtitle: String? = nil, channel: String? = nil) {
        self.kind = kind; self.title = title; self.subtitle = subtitle; self.channel = channel
    }
    /// "Channel up, 4.3 Coast Shop".
    public var accessibilityLabel: String {
        let name = switch kind {
        case .record: "Record this programme"
        case .stopRecording: "Stop recording this programme"
        case .lastChannel: "Last channel"
        case .goToChannel: "Go to channel"
        case .guide: "Guide"
        case .goLive: "Go live"
        case .stop: "Stop live TV"
        }
        return [name, channel].compactMap { $0 }.joined(separator: ", ")
    }
    public var systemImage: String { symbol.name }

    /// The picture, the same as the idea has everywhere else.
    public var symbol: Symbol {
        switch kind {
        case .record: .recording
        case .stopRecording, .stop: .stop
        case .lastChannel: .lastChannel
        case .goToChannel: .goToChannel
        case .guide: .guide
        case .goLive: .goLive
        }
    }

    /// "7.1 LKSD-HD", as the buttons name a channel.
    public static func label(_ channel: LiveChannel) -> String { "\(channel.number) \(channel.name)" }
}

/// tvOS policy around the shared live lifecycle. AVKit gets the first Back to
/// close its info panel; a Back forwarded to this model closes one layer at a
/// time (Go to channel, Still watching, the guide over the picture, a change
/// still tuning, which stays on the old channel) before a later Back leaves.
/// Opening Channels, the guide or Quality keeps video playing.
@MainActor @Observable
public final class TVLivePlayerModel {
    public let live: LivePlayerModel
    public var controller: any LivePlaybackController { live.controller }
    public var state: LivePlayerState { live.state }
    public var channels: [LiveChannel] { live.channels }
    public var listings: Bool { live.listings }
    public var listedChannel: LiveChannel? { live.listedChannel }
    public var onExit: (@MainActor () -> Void)? {
        get { live.onExit }
        set { live.onExit = newValue }
    }
    public private(set) var transportBarVisible = false
    /// Go to channel's keypad, while it is open.
    public private(set) var goTo: GoToChannelModel?
    /// Channels asked for by a channel or Page key: the panel opens with
    /// focus on this channel. Taken by the view.
    public var channelsAsked: TVChannelsAsk?
    /// The guide over the picture, opened from Channels' Guide tile.
    public var guideOpen: Bool {
        get { live.guideOpen }
        set { live.guideOpen = newValue }
    }
    /// Recordings, for the bar's Record; nil where the screen records nothing.
    public let recordings: LiveRecordingsStore?
    /// Record found the tuners booked: the choice of which one gives way.
    public var clash: LiveRecordingClash?
    /// Subtitle size for the Subtitles tab; nil where the screen offers none.
    public let subtitleSize: LiveSubtitleSizeModel?
    /// The info panel's tabs on screen, by name: the subtitle lines sit above them.
    public private(set) var panelsShown: Set<String> = []
    @ObservationIgnored private var disposed = false
    @ObservationIgnored private var pictureInPicturePossible = false
    /// It made ``live`` and stops it when it goes; a model kept for Live TV
    /// (``LiveWatch``) outlives the full picture.
    @ObservationIgnored private let ownsLive: Bool
    @ObservationIgnored private var asks = 0

    public init(request: LivePlayRequest, repository: any LiveTVRepository, controller: any LivePlaybackController,
                recordings: LiveRecordingsStore? = nil, lastChannels: LastChannelStore = .inMemory(), subtitlesOn: Bool? = nil,
                subtitleSize: LiveSubtitleSizeModel? = nil, onExit: (@MainActor () -> Void)? = nil) {
        live = LivePlayerModel(request: request, repository: repository, controller: controller, lastChannels: lastChannels,
                               subtitlesOn: subtitlesOn, onExit: onExit)
        self.recordings = recordings
        self.subtitleSize = subtitleSize
        ownsLive = true
    }

    /// The full picture of a channel Live TV keeps (``LiveWatch``): leaving
    /// it asks `live`'s ``LivePlayerModel/onLeave``, which decides whether it stops.
    public init(live: LivePlayerModel, recordings: LiveRecordingsStore? = nil, subtitleSize: LiveSubtitleSizeModel? = nil) {
        self.live = live
        self.recordings = recordings
        self.subtitleSize = subtitleSize
        ownsLive = false
    }

    public var overlay: TVLivePlayerOverlay? {
        if state.status == .error { return .failed(state.error ?? "This channel couldn't be played. Try again or choose another channel.") }
        if state.status == .stopped { return .stopped(state.message ?? "The tuner has been released.") }
        if state.askStillWatching { return .stillWatching }
        return nil
    }
    public var showsVideo: Bool {
        switch overlay {
        case .failed?, .stopped?: false
        default: true
        }
    }
    public var videoTakesInput: Bool { !disposed && overlay == nil }
    /// Go live, while behind the live edge or paused: a contextual action, so Select takes it.
    public var contextualActions: [TVLivePlayerAction] {
        guard videoTakesInput, !state.isAtLiveEdge || state.status == .paused else { return [] }
        return [.init(kind: .goLive, title: "Go live")]
    }
    /// More than one channel can be watched: the channel buttons and keys do something.
    public var changesChannel: Bool { channels.filter(\.available).count > 1 }
    /// The warning before a recording takes this tuner, when this person may stop it.
    /// The banner never takes focus: Don't record it is reached by a swipe down, in Channels.
    public var cancellableTakeover: LiveRecordingTakeover? {
        guard videoTakesInput, let takeover = state.takeover, takeover.canCancel else { return nil }
        return takeover
    }
    /// The transport bar's button: Record (or Stop recording) for the
    /// programme on now. Last channel, Go to channel and Guide are in Channels.
    public var transportBarActions: [TVLivePlayerAction] {
        transportBarActions(now: .now)
    }

    public func transportBarActions(now: Date) -> [TVLivePlayerAction] {
        guard videoTakesInput else { return [] }
        var actions: [TVLivePlayerAction] = []
        if let offer = recordable(now: now) {
            actions.append(offer.stop == nil
                ? .init(kind: .record, title: "Record", subtitle: offer.programme.title)
                : .init(kind: .stopRecording, title: liveStopRecording, subtitle: offer.programme.title))
        }
        return actions
    }

    /// Channels' tiles, in a column left of the channels: Last channel once
    /// there is one that can be watched, Go to channel, and with listings
    /// the Guide, over the picture, the channel still playing.
    public func channelsPanelActions(now: Date = .now) -> [TVLivePlayerAction] {
        guard videoTakesInput else { return [] }
        var actions: [TVLivePlayerAction] = []
        if let last = live.lastChannel, last.available, last.id != state.channel?.id {
            let name = TVLivePlayerAction.label(last)
            actions.append(.init(kind: .lastChannel, title: "Last channel", subtitle: name, channel: name))
        }
        if changesChannel {
            actions.append(.init(kind: .goToChannel, title: "Go to channel", subtitle: "By its number"))
        }
        if listings {
            let playing = state.channel.map { "\($0.number) keeps playing" }
            actions.append(.init(kind: .guide, title: "Guide", subtitle: playing))
        }
        return actions
    }

    /// Where Channels opens: Last channel when there is one, else the
    /// channel watched. A channel or Page key's ask comes first.
    public func channelsInitialFocus(now: Date = .now) -> String? {
        if let asked = channelsAsked { return asked.channelID }
        if channelsPanelActions(now: now).contains(where: { $0.kind == .lastChannel }) { return TVLivePlayerAction.Kind.lastChannel.rawValue }
        return state.channel?.id
    }

    /// The programme on now that the bar's Record would record, and the
    /// recording of it this person may stop once one is under way. Nil
    /// without listings, where the server records nothing for this person,
    /// or while someone else's recording has it.
    private func recordable(now: Date) -> (programme: LiveProgramme, stop: LiveRecordingMark?)? {
        guard let recordings, recordings.available, let channel = listedChannel, let programme = channel.programme(at: now) else { return nil }
        let actions = LiveProgrammeActions(programme: programme, channel: channel, now: now, recordingAvailable: true,
                                           mark: recordings.mark(for: programme), reminded: false, canRemind: false)
        switch actions.recording {
        case .record?: return (programme, nil)
        case .marked?: return actions.cancel.map { (programme, $0) }
        case nil: return nil
        }
    }


    public func start() { guard !disposed else { return }; live.start() }
    /// The full picture goes; the channel stops only with the model that made it.
    public func dispose() {
        guard !disposed else { return }
        disposed = true; closeGoToChannel()
        if ownsLive { live.dispose() }
    }
    /// Leaves the full picture: where the channel was kept for Live TV, its
    /// owner says whether it stops (``LivePlayerModel/close()``).
    public func close() { guard !disposed else { return }; disposed = true; closeGoToChannel(); live.close() }
    public func retry() { guard !disposed else { return }; controller.noteUserInput(); live.retry() }
    /// Changes to `channel`, picked in Channels, the guide or Go to channel:
    /// the guide closes to the full picture.
    public func switchChannel(_ channel: LiveChannel) {
        guard !disposed else { return }
        channelsAsked = nil
        live.switchChannel(channel)
    }
    /// The channel watched before this one (not the one before it in the list): the Last channel button.
    public var lastChannel: LiveChannel? { live.lastChannel }
    public func switchToLastChannel() { guard videoTakesInput else { return }; channelsAsked = nil; live.switchToLastChannel() }

    // MARK: - The remote's channel keys

    /// Page Up or Channel up: Channels, on the channel after the one playing. Nothing tunes.
    public func pageUp() { page(1) }
    /// Page Down or Channel down: Channels, on the channel before.
    public func pageDown() { page(-1) }

    private func page(_ delta: Int) {
        guard videoTakesInput, goTo == nil, !guideOpen, let target = live.channel(steppedBy: delta) else { return }
        controller.noteUserInput()
        asks += 1
        channelsAsked = TVChannelsAsk(channelID: target.id, count: asks)
    }

    /// Channels' Guide tile: the guide over the picture.
    public func openGuide() {
        guard videoTakesInput, listings else { return }
        controller.noteUserInput()
        channelsAsked = nil
        live.guideOpen = true
    }

    /// The guide over the picture closes to it; the channel never stopped.
    public func closeGuide() {
        controller.noteUserInput()
        live.guideOpen = false
    }

    /// A programme picked in the guide over the picture: the one on now on
    /// another channel changes to it; the one being watched goes back to the
    /// picture. Either way the picture is full screen again.
    public func watchFromGuide(_ channel: LiveChannel) {
        guard !disposed else { return }
        live.guideOpen = false
        live.switchChannel(channel)
    }

    /// The 123 key or the Go to channel button: the keypad.
    public func openGoToChannel() {
        guard videoTakesInput, goTo == nil, changesChannel else { return }
        controller.noteUserInput()
        goTo = GoToChannelModel(
            channels: { [weak self] in self?.channels ?? [] },
            tune: { [weak self] channel in
                self?.closeGoToChannel()
                self?.switchChannel(channel)
            }
        )
    }

    /// Back on the keypad, or a match tuned: it closes and nothing more tunes.
    public func closeGoToChannel() {
        goTo?.cancel()
        goTo = nil
    }

    public func enteredBackground() {
        live.enteredBackground(externalPlayback: controller.player?.isExternalPlaybackActive ?? false, pictureInPictureMayStart: pictureInPicturePossible)
    }
    public func pictureInPicturePossibleChanged(_ possible: Bool) { pictureInPicturePossible = possible }
    public func pictureInPictureChanged(active: Bool, appActive: Bool) {
        guard !disposed else { return }
        live.pictureInPictureChanged(active: active, appActive: appActive)
    }
    public func becameActive() { live.becameActive() }

    public func transportBarChanged(visible: Bool) {
        guard !disposed else { return }
        // Programmatic AVKit visibility updates must not dismiss an unanswered prompt.
        if visible && !transportBarVisible && overlay == nil { controller.noteUserInput() }
        transportBarVisible = visible
    }
    public func perform(_ kind: TVLivePlayerAction.Kind) {
        guard !disposed else { return }
        if kind == .stop { close(); return }
        guard videoTakesInput else { return }
        switch kind {
        case .record, .stopRecording: record()
        case .lastChannel: switchToLastChannel()
        case .goToChannel: openGoToChannel()
        case .guide: openGuide()
        case .goLive: controller.goLive()
        case .stop: break
        }
    }
    /// The bar's Record: the rest of the programme on now, just this
    /// episode, with a clash's choice of which gives way left in ``clash``;
    /// or Stop recording, for this person's recording of it.
    private func record() {
        guard let recordings, let offer = recordable(now: .now) else { return }
        controller.noteUserInput()
        Task { @MainActor [weak self] in
            if let stop = offer.stop {
                await recordings.cancel(stop, programmeID: offer.programme.id)
            } else if let result = await recordings.record(offer.programme, options: .init()), let found = LiveRecordingClash(result) {
                self?.clash = found
            }
        }
    }

    // MARK: - Subtitles

    /// The channel's subtitles, which stay on or off until Live TV is left.
    public var subtitles: LiveSubtitlesModel { live.subtitles }
    /// The panel has a Subtitles tab: the app draws them (``LiveSubtitlesModel/handled``).
    public var offersSubtitles: Bool { live.subtitles.handled }

    /// A row of the Subtitles tab: the tick moves and the panel stays.
    public func chooseSubtitles(_ choice: LiveSubtitleChoice) {
        guard videoTakesInput, offersSubtitles else { return }
        controller.noteUserInput()
        live.subtitles.choose(choice)
    }

    /// A size in the Subtitles tab, saved for the person.
    public func chooseSubtitleSize(_ size: SubtitleSize) {
        guard videoTakesInput, let subtitleSize else { return }
        controller.noteUserInput()
        Task { await subtitleSize.choose(size) }
    }

    /// One of the info panel's tabs came on screen or went.
    public func panelShown(_ name: String, _ shown: Bool) {
        if shown { panelsShown.insert(name) } else { panelsShown.remove(name) }
    }

    /// Something of the info panel is on screen.
    public var panelOpen: Bool { !panelsShown.isEmpty }

    public func pickQuality(_ quality: LiveQuality) {
        guard videoTakesInput, state.qualities.contains(quality) else { return }
        controller.noteUserInput(); controller.selectQuality(quality)
    }
    public func answerStillWatching(keepWatching: Bool) {
        guard !disposed else { return }
        if keepWatching { controller.answerStillWatching(keepWatching: true) }
        else { close() }
    }
    public func playPause() {
        // AVKit handles native controls first; this is a command that bubbled
        // to the app or reached one of its own prompts, as for file playback.
        guard !disposed else { return }
        if overlay == .stillWatching { answerStillWatching(keepWatching: true) }
        else if videoTakesInput { controller.noteUserInput(); controller.togglePlayPause() }
    }
    /// Menu that reached the app (AVKit closes its own panel first): it
    /// closes Go to channel, answers Still watching, closes the guide over
    /// the picture, stays on the old channel while a change tunes, then puts
    /// away a reminder banner, which never takes focus so Menu is the
    /// remote's way to it, then leaves. Returns ``TVLiveBack/closeBanner``
    /// when the view should hide `bannerShowing`'s banner.
    @discardableResult
    public func back(bannerShowing: Bool = false) -> TVLiveBack {
        guard !disposed else { return .handled }
        if goTo != nil { closeGoToChannel(); return .handled }
        if overlay == .stillWatching { answerStillWatching(keepWatching: true); return .handled }
        if guideOpen { closeGuide(); return .handled }
        if state.changingFrom != nil { live.stay(); return .handled }
        if bannerShowing && overlay == nil { return .closeBanner }
        close()
        return .handled
    }
}

/// Channels asked for by a channel or Page key, on `channelID`; `count`
/// tells one press from the next.
public struct TVChannelsAsk: Hashable, Sendable {
    public var channelID: String
    public var count: Int
}

/// What Menu in the Live TV player leaves to the view.
public enum TVLiveBack: Hashable, Sendable {
    /// Hide the reminder banner; the channel keeps playing.
    case closeBanner
    /// The model answered the prompt or closed the player.
    case handled
}
