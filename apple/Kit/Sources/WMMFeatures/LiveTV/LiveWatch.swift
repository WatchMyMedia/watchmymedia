import Foundation
import Observation
import WMMModel

/// The channel being watched, kept for as long as the person is in Live TV
/// rather than for as long as the full picture is up, so the full picture and
/// the guide draw the same player. Opening the guide doesn't stop the channel,
/// and leaving the full picture for the Live TV guide keeps it playing there.
///
/// It follows the ``Navigator``: ``Navigator/playLive(_:)`` starts a channel,
/// or changes to it when one is on. What stops it:
/// - leaving the full picture opened from anywhere but the Live TV tab, or on
///   iPhone, where the guide is part of the player (``keepsPlayingInGuide``);
/// - playing anything else;
/// - leaving Live TV: another tab, at once on iPad and once it has stayed
///   chosen for ``awayDelay`` on Apple TV, where focus sliding along the tab
///   bar chooses each tab it passes;
/// - a channel that has stopped by itself when the full picture closes;
/// - closing the full picture of a server without listings, whose Live TV
///   is a channel list with no guide to draw the picture in.
@MainActor @Observable
public final class LiveWatch {
    /// Where the full picture was opened from.
    public enum Origin: Hashable, Sendable {
        /// The Live TV tab: leaving the full picture goes back to its guide, still playing.
        case liveTV
        /// Home, Search, a reminder: leaving goes back there, and the channel stops.
        case elsewhere
    }

    /// The channel's model, while one is on; nil when nothing is.
    public private(set) var model: LivePlayerModel?
    /// Where the full picture last opened from.
    public private(set) var origin: Origin = .elsewhere
    /// The full picture is up.
    public private(set) var fullScreen = false

    /// Leaving the full picture opened from the Live TV tab keeps the channel
    /// playing in its guide (iPad and Apple TV). False on iPhone, where it
    /// stops. A window that changes size (an iPad's, the iPhone Duo folding)
    /// sets it again: its guide has the picture only while it is wide.
    public var keepsPlayingInGuide: Bool
    /// How long another tab stays chosen before the channel stops.
    @ObservationIgnored public let awayDelay: Duration
    /// Something else plays the channel asked for (a Cast device): nothing
    /// starts here until the full picture asks for it (``startHere(_:)``).
    @ObservationIgnored public var playsElsewhere: @MainActor () -> Bool = { false }
    @ObservationIgnored private let navigator: Navigator
    @ObservationIgnored private let make: @MainActor (LivePlayRequest) -> LivePlayerModel?
    @ObservationIgnored private let sleep: @MainActor (Duration) async throws -> Void
    @ObservationIgnored private var asks = 0
    @ObservationIgnored private var away: Task<Void, Never>?

    /// `make` builds the model for a channel (nil where Live TV can't play
    /// here); `sleep` waits, and tests pass their own.
    public init(navigator: Navigator, keepsPlayingInGuide: Bool, awayDelay: Duration = .zero,
                sleep: (@MainActor (Duration) async throws -> Void)? = nil,
                make: @escaping @MainActor (LivePlayRequest) -> LivePlayerModel?) {
        self.navigator = navigator; self.keepsPlayingInGuide = keepsPlayingInGuide; self.awayDelay = awayDelay
        self.make = make
        self.sleep = sleep ?? { try await Task.sleep(for: $0) }
        asks = navigator.liveAsks
        observe()
    }

    /// For the app's services: a model per channel, with Last channel kept
    /// on the device for the server and person. With `lastChannelOnDevice`
    /// false (the fakes, so each UI test starts with none) it lasts the launch.
    /// `closedCaptioning`: the device's Closed Captions + SDH, which turns
    /// Live TV's subtitles on as the person's Starting subtitles On does
    /// (``LiveSubtitles/startOn(_:closedCaptioning:)``); nil where the
    /// player leaves subtitles to the system. Both apps give it.
    public convenience init(services: AppServices, navigator: Navigator, keepsPlayingInGuide: Bool, awayDelay: Duration = .zero,
                            lastChannelOnDevice: Bool = true, closedCaptioning: (@MainActor () -> Bool)? = nil) {
        let memory = lastChannelOnDevice ? nil : LastChannelStore.inMemory()
        self.init(navigator: navigator, keepsPlayingInGuide: keepsPlayingInGuide, awayDelay: awayDelay) { [weak services] request in
            guard let services, let factory = services.livePlayback else { return nil }
            let subtitlesOn = closedCaptioning.map { LiveSubtitles.startOn(services.preferences.playback.subtitles, closedCaptioning: $0()) }
            return LivePlayerModel(request: request, repository: services.liveTV, controller: factory.make(),
                                   lastChannels: memory ?? LastChannelStore(services: services), subtitlesOn: subtitlesOn)
        }
    }

    /// The channel playing, small, beside the guide: while one is on and
    /// the full picture is down.
    public var inGuide: LivePlayerModel? {
        guard !fullScreen, let model, !model.isDisposed else { return nil }
        return model
    }

    /// The full picture of a channel that another device was to play (Watch
    /// on this device): it starts here after all.
    public func startHere(_ request: LivePlayRequest) {
        guard fullScreen, model.map({ $0.isDisposed }) ?? true else { return }
        start(request)
    }

    /// Stops the channel, as leaving Live TV does.
    public func stop() {
        away?.cancel(); away = nil
        model?.dispose()
        model = nil
    }

    /// The Live TV tab's guide, from the full picture: the channel keeps
    /// playing there, wherever the full picture was opened from.
    public func showGuide() {
        guard keepsPlayingInGuide, let model, !model.isDisposed else { return }
        origin = .liveTV
        if navigator.tab != .liveTV { navigator.select(.liveTV) }
        navigator.closePlayer()
    }

    /// The full picture, from the small one: the channel keeps playing.
    public func openFullScreen() {
        guard let channel = model?.state.channel ?? nil, let model, !model.isDisposed else { return }
        navigator.playLive(LivePlayRequest(channel: channel, quality: model.state.quality))
    }

    private func observe() {
        withObservationTracking {
            _ = navigator.liveAsks
            _ = navigator.livePlaying
            _ = navigator.playing
            _ = navigator.tab
        } onChange: { [weak self] in
            Task { @MainActor [weak self] in
                guard let self else { return }
                self.sync()
                self.observe()
            }
        }
    }

    /// Follows what the navigator says is on screen.
    func sync() {
        let nav = navigator
        if let request = nav.livePlaying, nav.liveAsks != asks || !fullScreen {
            asks = nav.liveAsks
            if !fullScreen {
                fullScreen = true
                origin = nav.tab == .liveTV ? .liveTV : .elsewhere
            }
            watch(request)
        } else if nav.livePlaying == nil, fullScreen {
            fullScreen = false
            let stopped = model.map { $0.isDisposed || $0.state.status == .stopped || $0.state.status == .error } ?? true
            let guide = model?.listings == true
            if nav.playing != nil || !keepsPlayingInGuide || origin != .liveTV || stopped || !guide || nav.tab != .liveTV { stop() }
        }
        if nav.playing != nil, model != nil { stop() }
        if model != nil, !fullScreen, nav.tab != .liveTV { leaving() } else { away?.cancel(); away = nil }
    }

    /// Starts `request`'s channel, or changes to it when one is on.
    private func watch(_ request: LivePlayRequest) {
        away?.cancel(); away = nil
        if let model, !model.isDisposed {
            model.switchChannel(request.channel)
            return
        }
        guard !playsElsewhere() else { model = nil; return }
        start(request)
    }

    private func start(_ request: LivePlayRequest) {
        guard let next = make(request) else { model = nil; return }
        next.onLeave = { [weak self] in self?.navigator.closePlayer() }
        model = next
        next.start()
    }

    /// Another tab: the channel stops, once it has stayed chosen for ``awayDelay``.
    private func leaving() {
        guard away == nil else { return }
        guard awayDelay > .zero else { stop(); return }
        let sleep = sleep, delay = awayDelay
        away = Task { [weak self] in
            do { try await sleep(delay) } catch { return }
            guard let self, !Task.isCancelled else { return }
            self.away = nil
            if !self.fullScreen, self.navigator.tab != .liveTV { self.stop() }
        }
    }
}
