import AVFoundation
import Foundation
import Network
import Observation
import WMMModel

/// Each controller is pinned to one sign-in. A replacement waits for the previous
/// controller's stop before tuning, including a start reply that arrives late.
@MainActor
public final class LivePlaybackEngine: LivePlaybackControllerFactory {
    private let repository: any LiveTVRepository
    private let profile: any ProfileProvider
    private let network = LiveNetworkPath()
    private let system: (any PlaybackSystem)?
    private let userAgent: String?
    private var current: RealLivePlaybackController?
    /// - Parameter system: Now Playing, the remote commands and the audio
    ///   session's interruptions. By default the system's on iPhone and iPad;
    ///   none on Apple TV, where AVKit's player shows Now Playing itself.
    /// - Parameter userAgent: the app's, for the media requests
    ///   (`APIPlaybackGateway.userAgent`); nil leaves AVFoundation's.
    public init(repository: any LiveTVRepository, profile: any ProfileProvider = DeviceProfileProvider(), system: (any PlaybackSystem)? = LivePlaybackEngine.defaultSystem(),
                userAgent: String? = nil) {
        self.repository = repository; self.profile = profile; self.system = system; self.userAgent = userAgent
    }

    public static func defaultSystem() -> (any PlaybackSystem)? {
        #if os(iOS)
        AppleSystem()
        #else
        nil
        #endif
    }
    public func make() -> any LivePlaybackController {
        let previous = current
        previous?.release()
        let userAgent = userAgent
        let next = RealLivePlaybackController(repository: repository, media: AVLiveMediaPlayer(userAgent: userAgent), clock: SystemPlaybackClock(),
                                              cellular: { [network] in network.cellular }, profile: { [profile] in profile.current() },
                                              beforeStart: { try await previous?.ensureStopped() }, system: system,
                                              makeMedia: { AVLiveMediaPlayer(userAgent: userAgent) })
        current = next
        return next
    }
}

/// A Live TV heartbeat asked for: what it says is read when it goes out.
private struct LiveBeat {}

@MainActor
private final class LiveNetworkPath {
    // An unclassified route uses the cellular cap until NWPathMonitor answers.
    var cellular = true
    private let monitor = NWPathMonitor()
    init() {
        monitor.pathUpdateHandler = { [weak self] path in
            let cellular = path.usesInterfaceType(.cellular)
            Task { @MainActor in self?.cellular = cellular }
        }
        monitor.start(queue: DispatchQueue(label: "media.watchmy.live-network"))
    }
    deinit { monitor.cancel() }
}

/// A change of channel while another channel's picture is on screen: what
/// going back to that channel needs.
private struct Leaving {
    var request: LivePlayRequest
    var state: LivePlayerState
    var loadedURL: URL?
    var startedProfile: PlaybackProfile?
    var wantsPlay: Bool
    var pausedAt: Int?
    var pauseBudget: Int
    var switches: SwitchGenerations<Int>
    var lastNativePlaying: Bool
}

/// The last of what a channel's player told the server's log, on its way
/// before the channel's session is stopped: over once it is sent, once its
/// time is up, or when somebody leaves meanwhile.
@MainActor
private final class LastBeat {
    static let limitMs = 1_000
    private var over = false
    private var waiting: CheckedContinuation<Void, Never>?
    private var limit: TimerHandle?

    init(clock: any PlaybackClock) {
        limit = clock.after(ms: Self.limitMs) { [weak self] in self?.end() }
    }

    func end() {
        limit?.cancel(); limit = nil
        over = true
        waiting?.resume(); waiting = nil
    }

    func ended() async {
        if !over { await withCheckedContinuation { waiting = $0 } }
    }
}

/// Independent of file playback: all server calls are live-session operations.
@MainActor @Observable
public final class RealLivePlaybackController: LivePlaybackController {
    public private(set) var state = LivePlayerState()
    public private(set) var subtitleLines: [String] = []
    public var player: AVPlayer? { released ? nil : media.player }
    /// What to show, given to each channel's player as it is made; nil
    /// until asked, which leaves the players' subtitles to the system.
    @ObservationIgnored private var subtitleChoice: LiveSubtitleChoice?
    @ObservationIgnored private let repository: any LiveTVRepository
    @ObservationIgnored private let contextID: String?
    @ObservationIgnored private let gateway: Result<any LiveSessionGateway, Error>
    /// The player on screen. A change of channel loads the new one into
    /// another (``incoming``) and puts it here at its first frame, so the
    /// screens follow ``player``.
    private var media: any LiveMediaPlayer
    /// During a change: the new channel, loading silently behind the old picture.
    @ObservationIgnored private var incoming: (any LiveMediaPlayer)?
    /// Makes the player a change loads into; nil loads it in place of the old one.
    @ObservationIgnored private let makeMedia: (@MainActor () -> any LiveMediaPlayer)?
    /// A change of channel while another channel's picture is on screen.
    @ObservationIgnored private var leaving: Leaving?
    /// The session whose picture is on screen.
    @ObservationIgnored private var shown: LiveSession?
    /// During a change in one call: the session on screen, which the server
    /// keeps playing until the player reads the new one.
    @ObservationIgnored private var kept: LiveSession?
    /// Sessions given up (an abandoned start, a change stayed from), stopped by the next pass.
    @ObservationIgnored private var stale: [LiveSession] = []
    /// Stay was asked for before the server said whether it kept the old channel.
    @ObservationIgnored private var staying = false
    /// The session playing is the one wanted (the old channel, gone back
    /// to): a pass only stops what was given up.
    @ObservationIgnored private var settled = false
    @ObservationIgnored private let clock: any PlaybackClock
    @ObservationIgnored private let cellular: @MainActor () -> Bool
    @ObservationIgnored private let profile: @MainActor () -> PlaybackProfile
    @ObservationIgnored private var beforeStart: (@MainActor () async throws -> Void)?
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var desired: LivePlayRequest?
    @ObservationIgnored private var lastRequest: LivePlayRequest?
    @ObservationIgnored private var activeSession: LiveSession?
    /// A Start whose HTTP response was lost may own a tuner even without an ID.
    @ObservationIgnored private var uncertainStart: (request: LivePlayRequest, id: String, profile: PlaybackProfile)?
    /// No player reads or control requests continue after failed cleanup. The
    /// shipped server's 60-second lease, plus a five-second grace, bounds ownership.
    @ObservationIgnored private var uncertainUntil: Int?
    @ObservationIgnored private let tokens: TokenKeeper
    @ObservationIgnored private var worker: Task<Void, Never>?
    /// One heartbeat out at a time, and the newest one asked for meanwhile waiting.
    @ObservationIgnored private var beats: HeartbeatPump<LiveBeat>!
    @ObservationIgnored private let ticker: Ticker
    @ObservationIgnored private var released = false
    @ObservationIgnored private var loaded = false
    @ObservationIgnored private var wantsPlay = true
    @ObservationIgnored private var pausedAt: Int?
    @ObservationIgnored private var pauseBudget = 300_000
    @ObservationIgnored private var lastInput = 0
    @ObservationIgnored private var inputVersion = 0
    @ObservationIgnored private var acknowledgedInput = 0
    @ObservationIgnored private var lastBeat = 0
    @ObservationIgnored private var lastSuccessfulBeat = 0
    @ObservationIgnored private var lastNativePlaying = false
    @ObservationIgnored private var loadedURL: URL?
    @ObservationIgnored private var startedProfile: PlaybackProfile?
    @ObservationIgnored private var pendingOutput: (generation: Int, previousURL: URL)?
    /// Automatic's output switches: those handled, and those to report.
    @ObservationIgnored private var switches = SwitchGenerations<Int>()
    /// A new token is being fetched after the stream refused the last one.
    @ObservationIgnored private var renewingToken = false
    /// Tokens renewed for a refused stream, and when the last was: as many
    /// as the file player's recoveries, counted afresh after a minute of playing.
    @ObservationIgnored private var tokenRenewals = 0
    @ObservationIgnored private var renewedAt = 0
    /// The channel's first picture, from the pick.
    @ObservationIgnored private var first = FirstPicture(askedAt: 0)
    /// What the wanted channel's player tells the server's log, while the server asks.
    @ObservationIgnored private var playerLog: PlayerLog?
    /// A failed channel's last events, which its session waits for before it is stopped.
    @ObservationIgnored private var lastBeatOut: LastBeat?
    /// Now Playing and the remote commands (iPhone and iPad), from the first start until release.
    @ObservationIgnored private let system: (any PlaybackSystem)?
    @ObservationIgnored private var systemSession: (any SystemSession)?
    /// A call paused the channel, which it may resume when it ends.
    @ObservationIgnored private var pausedByInterruption = false

    public init(repository: any LiveTVRepository, media: any LiveMediaPlayer, clock: any PlaybackClock, cellular: @escaping @MainActor () -> Bool = { false },
                profile: @escaping @MainActor () -> PlaybackProfile = { PlaybackProfile(name: "Apple Live TV", containers: ["mpegts"], videoCodecs: ["h264"], audioCodecs: ["aac"], maxHeight: 1080) },
                beforeStart: @escaping @MainActor () async throws -> Void = {}, system: (any PlaybackSystem)? = nil,
                makeMedia: (@MainActor () -> any LiveMediaPlayer)? = nil) {
        self.repository = repository; self.contextID = repository.contextID; self.system = system; self.makeMedia = makeMedia
        self.gateway = Result { try repository.makeSessionGateway() }
        self.media = media; self.clock = clock; self.cellular = cellular; self.profile = profile; self.beforeStart = beforeStart
        tokens = TokenKeeper(clock: clock)
        ticker = Ticker(clock: clock, everyMs: 500)
        beats = HeartbeatPump(owner: self, coalesce: { beat, waiting, _ in waiting = [beat] },
                              deliver: { [weak self] _ in await self?.beat() })
        follow(media)
    }

    public func showSubtitles(_ choice: LiveSubtitleChoice) {
        subtitleChoice = choice
        incoming?.showSubtitles(choice)
        // During a change the old channel keeps what it shows: Stay goes back to it as it was.
        if leaving == nil { media.showSubtitles(choice) }
    }

    /// Hears `player`'s subtitles change, and reads them while it is the
    /// one on screen and no change is under way.
    private func follow(_ player: any LiveMediaPlayer) {
        player.onSubtitles { [weak self, weak player] in
            guard let self, let player, player === self.media, self.leaving == nil else { return }
            self.readSubtitles()
        }
    }

    /// The tracks and lines of the player on screen.
    private func readSubtitles() {
        if state.subtitles != media.subtitles { state.subtitles = media.subtitles }
        if subtitleLines != media.subtitleLines { subtitleLines = media.subtitleLines }
        tellSubtitles()
    }

    public func start(_ request: LivePlayRequest) {
        guard !released, identityMatches else { return }
        // The channel still on screen, picked during a change: stay on it.
        if let leaving, request.channel.id == leaving.request.channel.id { stay(); return }
        begin(request)
    }

    /// - Parameter why: why the channel starts again at another quality, for the server's log.
    private func begin(_ request: LivePlayRequest, why: String? = nil) {
        var request = request
        if request.quality == .auto && repository.capabilities?.automatic != true { request.quality = .p1080 }
        request.quality = request.quality.cappedForCellular(cellular())
        let from = leaving ?? changeSource(to: request)
        tellLast(waits: false)
        first = FirstPicture(askedAt: clock.elapsedMs)
        playerLog = playerLog?.next(first: first)
        // Another quality is another session of the same channel, whose first event this is.
        if let last = lastRequest, last.channel.id == request.channel.id { playerLog?.quality(from: last.quality.title, to: request.quality.title, why: why) }
        generation += 1; desired = request; lastRequest = request; staying = false; settled = false
        loaded = false; wantsPlay = true; pausedAt = nil; pauseBudget = 300_000
        loadedURL = nil; switches = SwitchGenerations(); pendingOutput = nil
        renewingToken = false; tokenRenewals = 0
        noteUserInput()
        dropIncoming()
        if let from {
            // The old picture stays: playing on if the server may keep its
            // session (one call, API level 42), else its last frame.
            if leaving == nil && !changesInOneCall { media.pause() }
            leaving = from
        } else {
            leaving = nil; shown = nil
            media.stop()
        }
        listen()
        state = LivePlayerState(); state.channel = request.channel; state.quality = request.quality
        state.status = .tuning
        state.changingFrom = from?.request.channel
        // The old channel's last line goes with its picture's turn on screen.
        subtitleLines = []
        if from == nil, let subtitleChoice { media.showSubtitles(subtitleChoice) }
        updateNetworkState()
        openSystemSession()
        updateNowPlaying()
        scheduleTick()
        runSwitches()
    }

    public func play() {
        guard !released, leaving == nil else { return }
        noteUserInput()
        guard activeSession != nil, state.status != .stopped, state.status != .error else {
            if let request = lastRequest { start(request) }; return
        }
        if let pausedAt, clock.elapsedMs - pausedAt >= state.bufferSeconds * 1000 || positionHasExpired {
            if media.goLive() { playerLog?.jumped() }
            state.message = "The pause passed the live buffer. Resumed at live TV."
        }
        pausedAt = nil; wantsPlay = true; media.play(); lastNativePlaying = true
        state.status = loaded ? .playing : .tuning
        updateNowPlaying()
        sendHeartbeat(force: true)
    }
    public func pause() {
        guard activeSession != nil, !released, leaving == nil else { return }
        noteUserInput(); wantsPlay = false
        first.waitedForSomebody()
        if pendingOutput != nil { rejectOutput() }
        media.pause(); lastNativePlaying = false
        if pausedAt == nil { pausedAt = clock.elapsedMs; pauseBudget = 300_000 }
        state.status = .paused
        updateNowPlaying()
        sendHeartbeat(force: true)
    }
    public func togglePlayPause() { wantsPlay ? pause() : play() }
    public func goLive() {
        guard leaving == nil else { return }
        guard activeSession != nil, !released else { play(); return }
        noteUserInput()
        if media.goLive() { playerLog?.jumped() }
        media.play(); wantsPlay = true; pausedAt = nil; lastNativePlaying = true
        state.isAtLiveEdge = true; state.status = .playing; state.message = "Returned to live TV."
        sendHeartbeat(force: true)
    }
    public func selectQuality(_ quality: LiveQuality) {
        noteUserInput()
        guard quality != .auto || repository.capabilities?.automatic == true else { return }
        guard var request = lastRequest else { return }
        request.quality = quality.cappedForCellular(cellular())
        guard request.quality != state.quality, !released, identityMatches else { return }
        begin(request, why: PlayerLog.picked)
    }
    public func noteUserInput() {
        lastInput = clock.elapsedMs; inputVersion += 1
        state.askStillWatching = false; state.stillWatchingSeconds = 60
    }
    public func answerStillWatching(keepWatching: Bool) {
        if keepWatching { noteUserInput(); sendHeartbeat(force: true) }
        else { finish(reason: "inactive") }
    }
    public func stop() {
        // Somebody leaves: the tuner goes back at once, and nothing more is told.
        lastBeatOut?.end()
        halt()
    }

    private func halt() {
        // The next channel begins with nobody asking for what this one saw.
        playerLog = nil; listen()
        generation += 1; desired = nil; loaded = false; staying = false; settled = false
        loadedURL = nil; pendingOutput = nil; switches = SwitchGenerations(handled: switches.handled)
        leaving = nil; shown = nil; dropIncoming()
        ticker.stop(); media.stop()
        state.status = .stopped; state.askStillWatching = false; state.changingFrom = nil
        subtitleLines = []
        updateNowPlaying()
        runSwitches()
    }

    public func stay() {
        guard !released, let leaving else { return }
        noteUserInput()
        tellLast(waits: false)
        generation += 1
        dropIncoming()
        if let kept {
            // The old channel never stopped: the new one goes, and that's all.
            if let session = activeSession, session.id != kept.id { stale.append(session) }
            self.kept = nil
            restore(leaving, session: kept)
        } else {
            // Not known yet, or the change ended it: the next pass finds out.
            staying = true; desired = nil
            state = LivePlayerState(); state.channel = leaving.request.channel; state.quality = leaving.request.quality
            state.status = .tuning
        }
        runSwitches()
    }

    public func dismissFailedChange() { state.failedChange = nil }
    public func release() {
        guard !released else { return }
        stop(); released = true
        systemSession?.close(); systemSession = nil
    }
    public func waitUntilStopped() async { await worker?.value }
    func ensureStopped() async throws {
        await worker?.value
        retireExpiredOwnership()
        if activeSession != nil || uncertainStart != nil || kept != nil || !stale.isEmpty {
            // A stop failure leaves ownership uncertain. Do not let another controller
            // acquire a tuner until another explicit Stop succeeds or the lease expires.
            runSwitches()
            await worker?.value
            if activeSession != nil || uncertainStart != nil || kept != nil || !stale.isEmpty { throw APIError(status: nil, message: "Could not release the previous channel. Check the connection and try again, or wait one minute for its lease to expire.") }
        }
    }

    private var identityMatches: Bool { repository.contextID == contextID && contextID != nil }
    private var positionHasExpired: Bool {
        guard let range = media.seekable else { return false }
        // A native live position can run ahead of the most recently published
        // seekable end. Only falling behind the rolling start proves expiry.
        return media.position < range.lowerBound
    }

    private func runSwitches() {
        guard worker == nil else { return }
        worker = Task { [self] in
            var processed = -1
            while processed != generation {
                let version = generation
                processed = version
                do {
                    try await beforeStart?()
                    beforeStart = nil
                    await beats.drained()
                    if let last = lastBeatOut {
                        // Told of its end before its session ends.
                        await last.ended()
                        if lastBeatOut === last { lastBeatOut = nil }
                    }
                    retireExpiredOwnership()
                    let bound = try gateway.get()
                    if let uncertain = uncertainStart {
                        // Reconcile a lost Start using its original idempotency key.
                        // Even a new desired channel cannot bypass this ownership barrier.
                        do {
                            activeSession = try await bound.start(channelID: uncertain.request.channel.id, quality: uncertain.request.quality, requestID: uncertain.id, profile: uncertain.profile)
                            uncertainStart = nil; uncertainUntil = nil
                        } catch {
                            // This attempt may itself have allocated on a previously
                            // disconnected request, so its final failure starts the lease wait.
                            uncertainUntil = clock.elapsedMs + 65_000
                            throw error
                        }
                    }
                    while let session = stale.first {
                        try await stopSession(bound, session)
                        stale.removeFirst()
                    }
                    if settled { continue }
                    if staying {
                        // Stay, asked before the server said whether it kept the old channel.
                        if let session = activeSession, session.id != kept?.id { try await stopSession(bound, session) }
                        activeSession = nil
                        staying = false
                        guard version == generation, let leaving else { continue }
                        if let kept {
                            self.kept = nil
                            restore(leaving, session: kept)
                        } else {
                            // The change ended it: tune it again.
                            self.leaving = nil
                            begin(leaving.request)
                        }
                        continue
                    }
                    // A change while the old picture shows is one start naming the
                    // session left, where the server takes it (API level 42).
                    let oneCall = desired != nil && leaving != nil && bound.changesInOneCall
                    if let session = activeSession, !oneCall || session.state.terminal {
                        // Never allocate a second tuner before the old upstream closes.
                        try await stopSession(bound, session)
                        activeSession = nil
                    }
                    if desired == nil, let kept {
                        // Nothing wanted any more: the channel kept on screen goes too.
                        try await stopSession(bound, kept)
                        self.kept = nil
                    }
                    guard version == generation else { continue }
                    guard let request = desired, !released, identityMatches else { continue }
                    // A channel change keeps a token with time left: they last six hours.
                    // This controller is pinned to one sign-in.
                    let fetched: MediaToken? = tokens.valid ? nil : try await bound.mediaToken()
                    guard version == generation, !released, identityMatches else { continue }
                    let selectedProfile = liveProfile()
                    let replaces = oneCall ? activeSession?.id : nil
                    let session: LiveSession
                    do {
                        session = try await createSession(bound, request: request, requestID: UUID().uuidString, profile: selectedProfile, replaces: replaces)
                    } catch {
                        if replaces != nil {
                            // The session named has ended; whether the one on screen
                            // plays on depends on why the start failed, so ask.
                            activeSession = nil
                            if let shown, let now = try? await bound.status(sessionID: shown.id), now.state == .playing { kept = now } else { kept = nil }
                        }
                        throw error
                    }
                    if replaces != nil {
                        // The session named has ended, unless it is the one the server keeps on screen.
                        activeSession = nil
                        if let id = session.replacing, let shown, id == shown.id { kept = shown } else { keptEnded() }
                    }
                    guard version == generation, !released, identityMatches else {
                        // The reply belongs to the abandoned request. Loop through Stop
                        // even when the screen/account disappeared while Start was running.
                        stale.append(session)
                        if version == generation { generation += 1; desired = nil }
                        continue
                    }
                    activeSession = session
                    if let fetched { tokens.keep(fetched) }
                    startedProfile = selectedProfile
                    lastBeat = clock.elapsedMs; lastSuccessfulBeat = clock.elapsedMs
                    apply(session)
                } catch {
                    if version == generation, !released {
                        let reason = (error as? LiveTVError)?.reason
                        if leaving != nil && desired != nil {
                            changeFailed(reason: reason, error: error.displayMessage)
                        } else {
                            playerLog = nil; listen()
                            desired = nil; state.status = .error; state.error = error.displayMessage
                            // Why, for a screen that words it (Apple TV's problem sheet); a new start clears it.
                            state.stopReason = reason
                            media.stop()
                        }
                    }
                    // A failed stop keeps the session identity for Retry, which must stop
                    // it again before it is allowed to acquire another tuner.
                }
            }
            worker = nil
        }
    }

    /// Stops a session this controller owns. A failure keeps it owned, and
    /// starts the wait for its lease if one hasn't begun.
    private func stopSession(_ bound: any LiveSessionGateway, _ session: LiveSession) async throws {
        do { try await bound.stop(sessionID: session.id) }
        catch {
            // Failed Stops do not renew a lease. Preserve the first
            // deadline so a revoked sign-in cannot block its replacement forever.
            if uncertainUntil == nil { uncertainUntil = clock.elapsedMs + 65_000 }
            throw error
        }
        uncertainUntil = nil
    }

    private var changesInOneCall: Bool { (try? gateway.get())?.changesInOneCall == true }

    /// The channel on screen, when `request` changes away from it: what
    /// going back to it needs.
    private func changeSource(to request: LivePlayRequest) -> Leaving? {
        guard loaded, leaving == nil, let current = lastRequest, let shown, activeSession?.id == shown.id,
              let channel = state.channel, channel.id != request.channel.id,
              [.playing, .paused, .buffering].contains(state.status) else { return nil }
        var kept = state
        kept.failedChange = nil; kept.message = nil; kept.changingFrom = nil
        return Leaving(request: current, state: kept, loadedURL: loadedURL, startedProfile: startedProfile, wantsPlay: wantsPlay,
                       pausedAt: pausedAt, pauseBudget: pauseBudget, switches: switches, lastNativePlaying: lastNativePlaying)
    }

    /// The server ended the session on screen with the change: its last frame stays.
    private func keptEnded() {
        kept = nil
        if leaving != nil && incoming == nil { media.pause() }
    }

    /// Back to the channel still on screen, whose session plays on.
    private func restore(_ leaving: Leaving, session: LiveSession) {
        self.leaving = nil
        dropIncoming()
        // Its picture never went, so there is no first one to tell of.
        first = FirstPicture(onAt: clock.elapsedMs)
        playerLog = playerLog?.next(first: first)
        listen()
        activeSession = session; shown = session; settled = true
        desired = leaving.request; lastRequest = leaving.request
        loaded = true; loadedURL = leaving.loadedURL; startedProfile = leaving.startedProfile
        wantsPlay = leaving.wantsPlay; pausedAt = leaving.pausedAt; pauseBudget = leaving.pauseBudget
        switches = leaving.switches; lastNativePlaying = leaving.lastNativePlaying
        media.setMuted(false)
        if wantsPlay && !media.playing { media.play(); lastNativePlaying = true }
        state = leaving.state
        state.status = wantsPlay ? (media.buffering ? .buffering : .playing) : .paused
        readSubtitles()
        updateNowPlaying()
        scheduleTick()
        sendHeartbeat(force: true)
    }

    /// The new channel didn't play. Where the server kept the old one it
    /// plays on, and the message offers it first; otherwise it ended with
    /// the change, and going back tunes it again. `stopNew` stops the new
    /// session (it answered, then failed); a start that failed has none.
    private func changeFailed(reason: String?, error: String?, stopNew: Bool = false) {
        guard let leaving else { return }
        let failed = state.channel ?? lastRequest?.channel ?? leaving.request.channel
        if stopNew { tellLast(waits: true) }
        playerLog = nil; listen()
        dropIncoming()
        if stopNew, let session = activeSession, session.id != kept?.id {
            stale.append(session); activeSession = nil
        }
        let change = LiveFailedChange(channel: failed, back: leaving.request.channel, reason: reason, error: error, backPlaying: kept != nil)
        if let kept {
            self.kept = nil
            generation += 1
            restore(leaving, session: kept)
        } else {
            self.leaving = nil; shown = nil
            if stopNew { generation += 1 }
            desired = nil; loaded = false; loadedURL = nil
            ticker.stop(); media.stop()
            state.status = .error; state.changingFrom = nil; state.askStillWatching = false
            state.stopReason = reason
            state.error = reason.map(LiveTVError.message) ?? error ?? LiveTVError.message("")
            state.message = state.error
            updateNowPlaying()
        }
        state.failedChange = change
        runSwitches()
    }

    /// The new channel's first frame: its player takes the old one's place.
    private func swapIn(_ next: any LiveMediaPlayer) {
        let old = media
        media = next; incoming = nil
        old.stop()
        next.setMuted(false)
        shown = activeSession
        changed()
        firstPicture()
    }

    /// The picture is the new channel's from here.
    private func changed() {
        leaving = nil; kept = nil
        listen()
        state.changingFrom = nil
        if let subtitleChoice { media.showSubtitles(subtitleChoice) }
        readSubtitles()
    }

    private func dropIncoming() {
        incoming?.listen(nil); incoming?.stop(); incoming = nil
    }

    private func liveProfile() -> PlaybackProfile {
        var result = profile()
        if cellular() {
            result.maxHeight = min(result.maxHeight ?? 720, 720)
            result.maxBitrate = min(result.maxBitrate ?? 4_000_000, 4_000_000)
        }
        return result
    }

    private func createSession(_ bound: any LiveSessionGateway, request: LivePlayRequest, requestID: String, profile: PlaybackProfile, replaces: String? = nil) async throws -> LiveSession {
        func call() async throws -> LiveSession {
            if let replaces { return try await bound.start(channelID: request.channel.id, quality: request.quality, requestID: requestID, profile: profile, replaces: replaces) }
            return try await bound.start(channelID: request.channel.id, quality: request.quality, requestID: requestID, profile: profile)
        }
        do { return try await call() }
        catch {
            // A lost HTTP response may still have allocated the tuner. Reusing the
            // server's idempotency key retrieves that session, including for cleanup
            // after navigation away, without allocating a second tuner.
            guard (error as? APIError)?.status == nil && error is APIError || error is URLError else { throw error }
            uncertainStart = (request, requestID, profile)
            do {
                // The same request again: a change already made answers as before and ends nothing.
                let recovered = try await call()
                uncertainStart = nil; uncertainUntil = nil
                return recovered
            } catch {
                uncertainUntil = clock.elapsedMs + 65_000
                throw error
            }
        }
    }

    private func retireExpiredOwnership() {
        if let deadline = uncertainUntil, clock.elapsedMs >= deadline {
            activeSession = nil; uncertainStart = nil; uncertainUntil = nil
            kept = nil; stale = []
        }
    }

    private func apply(_ session: LiveSession) {
        playerLog?.quality(from: activeSession?.outputTitle, to: session.outputTitle)
        activeSession = session
        if leaving != nil {
            if session.state.terminal || session.state == .stopping {
                changeFailed(reason: session.reason, error: nil, stopNew: true); return
            }
            // The server no longer keeps the old channel (the player read the new one).
            if session.replacing == nil, kept != nil { keptEnded() }
        }
        state.bufferSeconds = session.bufferSeconds
        state.takeover = session.takeover
        state.actualQuality = session.actualQuality
        state.actualOutput = session.actualOutput
        state.switchStatus = session.switchStatus
        if session.state.terminal || session.state == .stopping {
            tellLast(waits: true)
            finish(reason: session.reason ?? "stopped"); return
        }
        guard session.state == .playing else { state.status = .tuning; return }
        if !loaded, let url = session.streamURL, let token = tokens.token {
            loaded = true; loadedURL = url; lastNativePlaying = wantsPlay
            if leaving != nil, let makeMedia, !media.externalPlayback {
                // Behind the old picture, silent, until its first frame (tick).
                let next = makeMedia()
                follow(next)
                if let subtitleChoice { next.showSubtitles(subtitleChoice) }
                next.setMuted(true)
                next.load(url: token.apply(to: url), title: session.channel.title, play: true)
                incoming = next
                listen()
            } else {
                media.load(url: token.apply(to: url), title: session.channel.title, play: wantsPlay)
                shown = session
                if leaving != nil { changed() }
            }
        }
        // Tuning until the new picture's first frame.
        if leaving != nil { state.status = .tuning; return }
        if session.automatic && wantsPlay { prepareOutput(session) }
        if !wantsPlay {
            // The server's remaining allowance can shorten, never extend, this pause.
            pauseBudget = min(pauseBudget, session.pauseRemainingSeconds * 1000 + (pausedAt.map { clock.elapsedMs - $0 } ?? 0))
        }
        state.status = wantsPlay ? (media.buffering ? .buffering : .playing) : .paused
    }

    private func prepareOutput(_ session: LiveSession) {
        guard let directive = session.directive, pendingOutput == nil,
              switches.take(directive.generation, playing: session.outputGeneration) else { return }
        guard let next = directive.url, let previous = loadedURL ?? session.streamURL, let token = tokens.token else {
            switches.fail(directive.generation)
            sendHeartbeat(force: true)
            return
        }
        pendingOutput = (directive.generation, previous)
        loadedURL = next
        media.load(url: token.apply(to: next), title: session.channel.title, play: wantsPlay)
    }

    private func rejectOutput() {
        guard let pending = pendingOutput else { return }
        pendingOutput = nil
        switches.fail(pending.generation)
        loadedURL = pending.previousURL
        state.message = "Keeping the current Live TV quality after a switch failed."
        guard let session = activeSession, let token = tokens.token else { finish(reason: "signal_lost", failure: true); return }
        media.load(url: token.apply(to: pending.previousURL), title: session.channel.title, play: wantsPlay)
        sendHeartbeat(force: true)
    }

    private func scheduleTick() {
        ticker.restart { [weak self] _ in
            // Nothing wanted any more (a failed start, an abandoned one): the beat ends.
            guard let self, !self.released, self.desired != nil else { self?.ticker.stop(); return }
            self.tick()
        }
    }
    private func tick() {
        guard identityMatches else { finish(reason: "access_revoked"); return }
        if leaving != nil {
            changeTick(); return
        }
        if let startedProfile, activeSession != nil, state.status != .tuning, startedProfile != liveProfile(),
           let request = lastRequest {
            start(request); return
        }
        updateNetworkState()
        if pendingOutput != nil {
            if media.failed {
                if let fault = media.failure?.fault { playerLog?.error(fault, .reloaded) }
                rejectOutput()
            }
            else if media.firstFrameRendered, let pending = pendingOutput {
                pendingOutput = nil
                switches.accept(pending.generation)
                state.message = nil
                sendHeartbeat(force: true)
            }
        }
        let idle = clock.elapsedMs - lastInput
        if idle >= 4 * 3_600_000 + 60_000 { finish(reason: "inactive"); return }
        state.askStillWatching = idle >= 4 * 3_600_000
        state.stillWatchingSeconds = max(0, (4 * 3_600_000 + 60_000 - idle + 999) / 1000)
        if loaded, media.ready {
            // AVKit and system controls act on AVPlayer directly (tvOS/PiP/AirPlay).
            if pendingOutput == nil && media.playing != lastNativePlaying {
                if media.playing { play() } else { pause() }
            }
            if let range = media.seekable { state.isAtLiveEdge = range.upperBound - media.position <= 8 }
            if wantsPlay { state.status = media.playing && !media.buffering ? .playing : .buffering }
        }
        if let pausedAt {
            state.pauseRemainingSeconds = max(0, (pauseBudget - (clock.elapsedMs - pausedAt) + 999) / 1000)
            if state.pauseRemainingSeconds == 0 { finish(reason: "pause_expired"); return }
        }
        if loaded, first.at == nil, media.firstFrameRendered { firstPicture() }
        if playerLog != nil { tellPicture(began: false) }
        if tokenRenewals > 0, media.playing, !media.buffering, clock.elapsedMs - renewedAt >= recoveryResetMs { tokenRenewals = 0 }
        updateNowPlaying()
        if media.failed && !renewingToken {
            let renews = media.failure?.refusedToken == true && tokenRenewals < maxRecoveries
            if let fault = media.failure?.fault { playerLog?.error(fault, renews ? .reloaded : .stopped) }
            if renews { renewToken() }
            else { finish(reason: "signal_lost", failure: true); return }
        }
        sendHeartbeat(force: false)
    }
    /// During a change: the new picture replaces the old at its first frame,
    /// and the old player's failure (its session ended) is nobody's concern.
    private func changeTick() {
        updateNetworkState()
        if let next = incoming {
            if next.failed {
                // The server ended the old channel when the player read the new one.
                kept = nil
                if let fault = next.failure?.fault { playerLog?.error(fault, .stopped) }
                changeFailed(reason: "signal_lost", error: nil, stopNew: true); return
            }
            if next.firstFrameRendered {
                swapIn(next)
                state.status = media.buffering ? .buffering : .playing
                updateNowPlaying()
                sendHeartbeat(force: true)
                return
            }
        }
        let idle = clock.elapsedMs - lastInput
        if idle >= 4 * 3_600_000 + 60_000 { finish(reason: "inactive"); return }
        sendHeartbeat(force: false)
    }

    /// The stream refused the media token (a 401 or 403 for a playlist or a
    /// segment): a new token and the same stream again, as the file player
    /// does, rather than "signal lost". The tuner's session is kept.
    private func renewToken() {
        guard let session = activeSession, let url = loadedURL ?? session.streamURL else {
            finish(reason: "signal_lost", failure: true); return
        }
        renewingToken = true; tokenRenewals += 1; renewedAt = clock.elapsedMs
        let version = generation
        Task { [self] in
            defer { if version == generation { renewingToken = false } }
            do {
                let fresh = try await gateway.get().mediaToken()
                guard version == generation, activeSession?.id == session.id, !released else { return }
                tokens.keep(fresh)
                media.load(url: fresh.apply(to: url), title: session.channel.title, play: wantsPlay)
                lastNativePlaying = wantsPlay
                state.message = "Reconnected at live TV."
            } catch {
                guard version == generation, !released else { return }
                finish(reason: "signal_lost", failure: true)
            }
        }
    }

    /// Now Playing, the lock screen's and Control Center's controls, and the
    /// audio session's interruptions, as the file player has them.
    /// Play and pause are the screen's own: a
    /// pause keeps the tuner within its allowance and Play goes back to live
    /// once it passed the buffer. There is nothing to skip or scrub.
    private func openSystemSession() {
        guard systemSession == nil, let system else { return }
        systemSession = system.open(SystemCommands(
            play: { [weak self] in self?.play() },
            pause: { [weak self] in self?.pause() },
            togglePlayPause: { [weak self] in self?.togglePlayPause() },
            seekBy: { _ in },
            seekTo: { _ in },
            interruption: { [weak self] began, resume in self?.interrupted(began: began, shouldResume: resume) },
            // Headphones unplugged: pause rather than play out loud.
            routeLost: { [weak self] in self?.pause() },
            foreground: {},
            seeks: false
        ))
    }

    /// A call pauses the channel, within the pause's allowance; when it ends
    /// the system says whether to carry on, at live if the pause passed the buffer.
    private func interrupted(began: Bool, shouldResume: Bool) {
        if began {
            pausedByInterruption = wantsPlay && activeSession != nil && state.status != .stopped && state.status != .error
            if pausedByInterruption { pause() }
        } else {
            if shouldResume && pausedByInterruption && activeSession != nil && !wantsPlay { play() }
            pausedByInterruption = false
        }
    }

    private func updateNowPlaying() {
        guard let systemSession, let channel = state.channel else { return }
        systemSession.update(NowPlayingInfo(title: channel.title, subtitle: nil, durationMs: 0, positionMs: 0,
                                            playing: state.status == .playing || state.status == .buffering, live: true))
    }

    private func updateNetworkState() {
        state.cellular = cellular()
        state.qualities = (repository.capabilities?.automatic == true ? [.auto] : [])
            + LiveQuality.fixed.filter { !state.cellular || $0 != .p1080 }
    }
    private func sendHeartbeat(force: Bool) {
        // One already out: a forced one waits for it, taking the place of any waiting.
        if force, beats.busy { beats.submit(LiveBeat()); return }
        guard !beats.busy, worker == nil, let session = activeSession, desired != nil, !released else { return }
        // While the channel tunes this asks every second. From API level 28 a
        // status request with `waitMs` answers the moment it plays; that needs
        // the regenerated client (`getLiveTVSession`), so it waits for it.
        let interval = session.state == .starting ? 1_000 : 10_000
        guard force || clock.elapsedMs - lastBeat >= interval else { return }
        beats.submit(LiveBeat())
    }

    /// Sends a heartbeat with what the player measures now, and acts on the reply.
    private func beat() async {
        guard worker == nil, let session = activeSession, desired != nil, !released else { return }
        lastBeat = clock.elapsedMs
        let version = generation, input = inputVersion, paused = !wantsPlay
        let accepted = switches.accepted, failed = switches.failed
        let measures = session.automatic && leaving == nil
        let transfer = measures ? media.transfer : nil
        let told = playerLog?.take()
        var answered = false
        let measurement: LiveMeasurement? = measures ? .init(
            state: paused ? .paused : media.ready && media.playing && !media.buffering ? .playing : .buffering,
            bufferedMs: media.bufferedMs, throughputBps: transfer?.bps, throughputAgeMs: transfer?.ageMs,
            stalls: media.stalls, switchGeneration: accepted, switchFailedGeneration: failed) : nil
        do {
            let bound = try gateway.get()
            let updated = try await bound.heartbeat(sessionID: session.id, paused: paused, interacted: input != acknowledgedInput, measurement: measurement, events: told?.events)
            guard version == generation, activeSession?.id == session.id, !released else { return }
            answered = true
            hear(updated.wantsEvents, told)
            lastSuccessfulBeat = clock.elapsedMs; acknowledgedInput = input
            switches.acknowledge(accepted: accepted)
            switches.acknowledge(failed: failed)
            apply(updated)
            guard desired != nil else { return }
            if !tokens.valid {
                let fresh = try await bound.mediaToken()
                guard version == generation, activeSession?.id == session.id, !released else { return }
                tokens.keep(fresh)
                if leaving == nil, let url = loadedURL ?? updated.streamURL {
                    media.load(url: fresh.apply(to: url), title: updated.channel.title, play: wantsPlay)
                    state.message = "Reconnected at live TV."
                }
            }
        } catch {
            // One for a channel since left is refused as its session is gone, which says nothing of the next one's.
            guard version == generation, !released else { return }
            if !answered { hear(nil, told) }
            if error is SignedOutError || (error as? APIError)?.status == 403 || (error as? LiveTVError)?.reason == "access_revoked" {
                finish(reason: "access_revoked")
            } else if (error as? APIError)?.status == 404 {
                finish(reason: "lease_expired")
            } else if clock.elapsedMs - lastSuccessfulBeat >= 50_000 {
                finish(reason: "lease_expired", failure: true)
            }
        }
    }
    private func finish(reason: String, failure: Bool = false) {
        if failure { tellLast(waits: true) }
        halt()
        state.status = failure ? .error : .stopped
        state.stopReason = reason
        state.message = LiveTVError.message(reason)
        if failure { state.error = state.message }
    }

    // MARK: - The server's log

    /// Whether the server's log wants what the player sees, by its answer to a heartbeat; nil for none.
    private func hear(_ wanted: Bool?, _ told: PlayerLog.Told?) {
        let listened = playerLog != nil
        playerLog = PlayerLog.heard(playerLog, wanted: wanted, told: told) { PlayerLog(clock: clock, first: first) }
        guard (playerLog != nil) != listened else { return }
        listen()
        tellSubtitles()
    }

    /// Listens to the player the log is of, and to no other: during a change
    /// that is the new channel's. To none while nobody asks.
    private func listen() {
        let teller = playerLog == nil ? nil : leaving == nil ? media : incoming
        for player in [media, incoming].compactMap({ $0 }) {
            guard player === teller else { player.listen(nil); continue }
            player.listen(LivePlayerListener(
                changed: { [weak self] in self?.tellPicture(began: true) },
                retried: { [weak self] fault in self?.playerLog?.error(fault, .retried) }))
        }
    }

    /// Tells the log how the picture is. `began`: the player has just
    /// changed, so a wait begins here; one from before the log asked isn't
    /// told. During a change the log is the new channel's, which says nothing
    /// before its first picture, so the old one's can't be taken for it.
    private func tellPicture(began: Bool) {
        guard let playerLog, !media.failed else { return }
        if !wantsPlay || (media.ready && !media.playing) { playerLog.paused() }
        else if media.playing && !media.buffering { playerLog.playing() }
        else if began { playerLog.waiting() }
    }

    /// The subtitles now, once the player shows what it was asked to; nothing
    /// where the system chooses them (``subtitleChoice``).
    private func tellSubtitles() {
        guard let playerLog, let subtitleChoice, state.subtitles.known, state.subtitles.resolve(subtitleChoice) == state.subtitles.shown else { return }
        playerLog.track(.subtitles, now: state.subtitles.shown == nil ? "off" : LiveSubtitles.rows(state.subtitles).first(where: \.chosen)?.label)
    }

    private func firstPicture() {
        first.came(at: clock.elapsedMs)
        playerLog?.started(first)
    }

    /// The session is over, or another follows: what its player told goes
    /// with a heartbeat of its own, as no other will come. `waits`: it
    /// failed, and its session isn't stopped before this is sent
    /// (``LastBeat``). None when nothing is left to tell.
    private func tellLast(waits: Bool) {
        if waits { playerLog?.gaveUp() }
        guard let session = activeSession, let told = playerLog?.take(last: true), !told.events.isEmpty, let bound = try? gateway.get() else { return }
        let paused = !wantsPlay
        let last = waits ? LastBeat(clock: clock) : nil
        if let last { lastBeatOut = last }
        Task {
            _ = try? await bound.heartbeat(sessionID: session.id, paused: paused, interacted: false, measurement: nil, events: told.events)
            last?.end()
        }
    }
}
