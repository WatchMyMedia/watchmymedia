import AVFoundation
import Foundation
import Observation
import os
import WMMModel

private let log = Logger(subsystem: "media.watchmy.client", category: "Playback")

/// The player behaviour around a ``MediaPlayer``, as
/// android/core/playback/.../RealPlaybackController.kt does it: asks the
/// server how to play, maps player time to file time, reports heartbeats,
/// runs Skip, Next Episode and Still watching, draws the selected text
/// subtitle's cues, keeps Now Playing current with the play's picture, and
/// moves the stream to the server's LAN address when AirPlay needs one.
/// At Automatic quality the server picks the step and may change it through a
/// heartbeat's reply; the heartbeats carry what the player measures.
/// ``PlaybackLookups`` names a file the request left
/// untitled, fills in the next episode's runtime and loads the picture.
///
/// Everything runs on the main actor, so there is no locking. Heartbeats and
/// session stops go out in order through one queue, which outlives
/// ``release()``, so the last "stopped" report is sent even as the screen goes.
/// Timers run on the injected ``PlaybackClock``.
///
/// ``PlaybackEngine`` builds these with the real pieces; tests pass fakes.
@MainActor
@Observable
public final class RealPlaybackController: PlaybackController {
    public internal(set) var state = PlayerState()
    public let events: AsyncStream<PlayerEvent>
    public private(set) var player: AVPlayer?

    @ObservationIgnored let continuation: AsyncStream<PlayerEvent>.Continuation
    @ObservationIgnored let gateway: any PlaybackGateway
    @ObservationIgnored let preferences: any PreferencesRepository
    @ObservationIgnored let client: @MainActor () -> ClientInfo
    @ObservationIgnored let profile: any ProfileProvider
    @ObservationIgnored let makePlayer: @MainActor () -> any MediaPlayer
    @ObservationIgnored let stillWatching: StillWatching
    @ObservationIgnored let system: (any PlaybackSystem)?
    @ObservationIgnored let lookups: any PlaybackLookups
    @ObservationIgnored let servers: (any ServerRepository)?
    @ObservationIgnored let clock: any PlaybackClock
    /// Whether the person watching is an admin, who may save a subtitle timing for everyone.
    @ObservationIgnored let viewerIsAdmin: @MainActor () -> Bool
    /// The highest quality the person may play on this server; nil for any.
    @ObservationIgnored let qualityCap: @MainActor () -> StreamQuality?

    @ObservationIgnored var media: (any MediaPlayer)?
    @ObservationIgnored var session: (any SystemSession)?
    @ObservationIgnored var viewing: Viewing?
    /// After the subtitle in the system's title view: Apple TV's "Ends at 9:41 PM" (``describeEnd(_:)``).
    @ObservationIgnored var endLine: String?
    /// The viewer's pick; ``asked`` is what this server is asked for.
    @ObservationIgnored var quality: StreamQuality
    @ObservationIgnored let tokens: TokenKeeper
    @ObservationIgnored var backgrounded = false
    @ObservationIgnored var preferencesLoaded = false
    @ObservationIgnored var preferencesReady = false
    @ObservationIgnored var released = false
    @ObservationIgnored var pausedByInterruption = false

    @ObservationIgnored let ticker: Ticker
    @ObservationIgnored var loadTask: Task<Void, Never>?

    /// Heartbeats, stops and session ends, in order, one out at a time.
    @ObservationIgnored var reports: HeartbeatPump<Outgoing>!
    @ObservationIgnored var endHold: (@MainActor () -> Void)?
    @ObservationIgnored var inFlight: [Int: Task<Void, Never>] = [:]
    @ObservationIgnored var taskCount = 0

    /// Subtitle tracks' cues by URL (without the token), and the fetches out or failed.
    @ObservationIgnored var cueTracks: [URL: CueTrack] = [:]
    @ObservationIgnored var cueFetches: Set<URL> = []

    /// Now Playing's picture: the one chosen for the play, and its bytes once loaded.
    @ObservationIgnored var artworkImage: ArtworkImage?
    @ObservationIgnored var artwork: NowPlayingArtwork?

    /// AirPlay: whether the video is on another screen, the server's LAN
    /// address once found for it, and whether the stream loaded comes from there.
    @ObservationIgnored var external = false
    @ObservationIgnored var lookingForLocal = false
    @ObservationIgnored var localRoute: LocalRoute?
    @ObservationIgnored var playingLocally = false

    /// - Parameters:
    ///   - client: this device as the server sees it, read at every request (the name is editable).
    ///   - makePlayer: the player, made at the first ``start(_:)``.
    ///   - stillWatching: one for the app: the counters live for the app session.
    ///   - system: Now Playing, remote commands and the audio session; nil for none.
    ///   - servers: finds the server's LAN address when AirPlay starts, and
    ///     says whether it can do Automatic quality; nil never looks, and
    ///     plays a saved Automatic as Original.
    ///   - viewerIsAdmin: whether the person is an admin, read when the player shows Save for everyone.
    ///   - qualityCap: the highest quality the person may play on this server
    ///     (``StreamQuality/cap(of:apiLevel:)``), read at each request: the
    ///     menu offers nothing above it, and a saved quality above it asks for it.
    public init(
        gateway: any PlaybackGateway,
        preferences: any PreferencesRepository,
        client: @escaping @MainActor () -> ClientInfo,
        profile: any ProfileProvider,
        makePlayer: @escaping @MainActor () -> any MediaPlayer,
        stillWatching: StillWatching,
        system: (any PlaybackSystem)? = nil,
        lookups: any PlaybackLookups = NoLookups(),
        servers: (any ServerRepository)? = nil,
        clock: any PlaybackClock,
        viewerIsAdmin: @escaping @MainActor () -> Bool = { false },
        qualityCap: @escaping @MainActor () -> StreamQuality? = { nil }
    ) {
        self.viewerIsAdmin = viewerIsAdmin
        self.qualityCap = qualityCap
        self.gateway = gateway.bound()
        self.preferences = preferences
        self.client = client
        self.profile = profile
        self.makePlayer = makePlayer
        self.stillWatching = stillWatching
        self.system = system
        self.lookups = lookups
        self.servers = servers
        self.clock = clock
        tokens = TokenKeeper(clock: clock)
        ticker = Ticker(clock: clock, everyMs: tickMs)
        quality = preferences.quality
        (events, continuation) = AsyncStream.makeStream(of: PlayerEvent.self)
        reports = HeartbeatPump(
            owner: self,
            coalesce: { message, waiting, behind in Self.enqueue(message, into: &waiting, behindDelivery: behind) },
            spawn: { [weak self] work in self?.launch(work) ?? Task { await work() } },
            deliver: { [weak self] message in await self?.deliver(message) }
        )
        reports.onIdle = { [weak self] in
            self?.endHold?()
            self?.endHold = nil
        }
    }

    // MARK: - Commands

    public func start(_ request: PlayRequest) {
        guard !released else { return }
        endViewing(.stopped)
        quality = request.qualityOverride ?? preferences.quality
        stillWatching.notePlay()
        stillWatching.noteInput()
        begin(request)
    }

    public func play() {
        stillWatching.noteInput()
        backgrounded = false
        guard let v = active() else { return }
        if v.error != nil && !v.loading {
            // Play after an error tries again from where it stopped.
            v.error = nil
            reload(v, at: position(v))
            return
        }
        media?.play()
    }

    public func pause() {
        stillWatching.noteInput()
        guard active() != nil else { return }
        media?.pause()
    }

    public func togglePlayPause() {
        if wantsPlay, media?.phase != .ended { pause() } else { play() }
    }

    /// Playing, or about to: not one that stopped on an error, which Play tries again.
    private var wantsPlay: Bool { media?.playWhenReady == true && state.status != .error }

    public func seek(toMs positionMs: Int) {
        stillWatching.noteInput()
        guard let v = active(), let d = v.decision else { return }
        let target = min(max(positionMs, 0), duration(v, d))
        noteSeek(v, d, to: target)
        seekWithin(v, target)
    }

    public func seek(byMs deltaMs: Int) { seek(toMs: state.positionMs + deltaMs) }

    public func noteSeek(playerMs: Int) {
        stillWatching.noteInput()
        guard let v = active(), let d = v.decision else { return }
        // While a new stream is fetched the transport bar still seeks the one
        // showing, on its clock: the new one starts where the viewer went.
        // Unless the old one plays on, it would start at the place asked for
        // first; one that plays on carries its position over by itself.
        let target = min(max(v.streamClock.filePosition(playerMs), 0), duration(v, d))
        noteSeek(v, d, to: target)
        if v.loading && v.pendingPositionMs != nil { v.pendingPositionMs = target }
        refresh(0)
    }

    /// The viewer's seek to `target`: back before the credits offers the Next
    /// Episode card again, and a segment it lands in is never skipped by itself.
    func noteSeek(_ v: Viewing, _ d: PlaybackDecision, to target: Int) {
        v.measure.excuse(at: clock.elapsedMs)
        v.playerLog?.jumped(from: state.positionMs, to: target)
        if d.upNextMs > 0 && target < d.upNextMs { v.creditsDismissed = false }
        for s in d.segments where target >= s.startMs && target < s.end(or: duration(v, d)) { v.seekedInto.insert(s) }
    }

    public func skip() {
        stillWatching.noteInput()
        guard let v = active(), let segment = state.skip?.segment else { return }
        skipSegment(v, segment)
    }

    public func playNext() {
        stillWatching.noteInput()
        guard let v = active() else { return }
        // The controls' button before the card leaves this episode where it was; from the card it is done.
        goNext(v, finished: v.watched || state.upNext != nil || media?.phase == .ended)
    }

    public func watchCredits() {
        stillWatching.noteInput()
        guard let v = active() else { return }
        v.creditsDismissed = true
        v.countdownMs = nil
        refresh(0)
    }

    public func answerStillWatching(keepWatching: Bool) {
        guard let v = active(), v.askStill else { return }
        v.askStill = false
        if keepWatching {
            stillWatching.noteInput()
            goNext(v, finished: true)
        } else {
            exit(v)
        }
    }

    public func selectAudio(_ index: Int) {
        stillWatching.noteInput()
        guard let v = active(), let d = v.decision, index != v.selectedAudio,
              let ordinal = d.audio.firstIndex(where: { $0.index == index })
        else { return }
        v.selectedAudio = index
        v.audioManuallyChosen = true
        // Direct play switches the file's own track when this device plays it; otherwise the server sends it.
        if d.protocol == .file && !v.loading && media?.selectAudio(ordinal: ordinal, of: d.audio.count) == true {
            refresh(0)
            return
        }
        reload(v, at: position(v))
    }

    /// A pick in the player becomes this device's default, and ends
    /// Automatic for the play, or starts it.
    public func selectQuality(_ quality: StreamQuality) {
        stillWatching.noteInput()
        let before = asked
        guard quality != before else { return }
        self.quality = quality
        preferences.setQuality(quality)
        state.quality = asked
        guard let v = active(), v.decision != nil else { return }
        v.qualityNote = nil
        v.playerLog?.quality(from: before.shortLabel, to: asked.shortLabel, why: PlayerLog.picked)
        reload(v, at: position(v))
    }

    public func noteUserInput() {
        stillWatching.noteInput()
    }

    public func describeEnd(_ line: String?) {
        guard line != endLine else { return }
        endLine = line
        guard let v = active() else { return }
        media?.retitle(v.request.title, subtitle: shownSubtitle(v.request))
    }

    /// The subtitle the system's title view shows: the request's, then ``endLine``.
    func shownSubtitle(_ request: PlayRequest) -> String? {
        let parts = [request.subtitle, endLine].compactMap { $0 }.filter { !$0.isEmpty }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    public func stop() {
        endViewing(.stopped)
    }

    /// The app went to the background (the screen calls this from the scene
    /// phase, but not in Picture in Picture or over AirPlay, where playing goes
    /// on): pauses, reports "closed", and sends nothing more until the app is
    /// back or the viewer plays again; the OS is asked for time to send it.
    public func close() {
        guard !backgrounded else { return }
        backgrounded = true
        guard let v = active(), v.decision != nil else { return }
        media?.pause()
        report(v, .closed, position(v), 0)
        if endHold == nil, reports.busy, let system { endHold = system.holdForDelivery() }
    }

    public func release() {
        guard !released else { return }
        endViewing(.stopped)
        released = true
        viewing = nil
        stopTicker()
        loadTask?.cancel()
        session?.close()
        session = nil
        player = nil
        media?.setListener(nil)
        media?.release()
        media = nil
        continuation.finish()
        // The queue drains (the last report goes out) on its own task.
    }

    // MARK: - Viewing lifecycle

    /// One file being watched: from ``start(_:)`` (or the next episode starting) until it stops.
    @MainActor
    final class Viewing {
        struct PendingSwitch {
            var previous: PlaybackDecision
            var atMs: Int
            var generation: Int64
        }
        var request: PlayRequest
        var decision: PlaybackDecision?
        /// The decision's next episode, with what the lookups added.
        var next: UpNext?
        var streamClock = StreamClock.zero
        var playID: String?
        var selectedAudio: Int?
        /// The viewer (or a handover) chose the audio: no preference moves it.
        var audioManuallyChosen = false
        /// This file's audio options didn't line up with the decision's
        /// tracks: ask without `selectsAudioTrack`, and the server remuxes.
        var audioUnselectable = false
        /// An offline play chose its audio from the loaded preferences.
        var offlineAudioChosen = false
        /// Video codecs this device failed to decode when sent as they are:
        /// left out of the profile for the rest of the play, so the server
        /// converts the video. Asked once a play.
        var refusedVideoCodecs = Set<String>()
        /// The decoder failure that asked again; its message stands if that fails too.
        var codecFailure: PlayerFailure?
        var selectedSubtitle: String?
        /// The subtitles this device writes from the speech are on
        /// (``GeneratedSubtitles``): `selectedSubtitle` is nil meanwhile,
        /// so the server is asked for none.
        var generatedOn = false
        /// The language the player last named them in, for their row while a new stream loads.
        var generatedLanguage: String?
        var subtitleManuallyChosen = false
        var subtitleRevision = 0
        var attemptedAutomaticSubtitle = false
        var automaticSubtitleInFlight = false
        /// Subtitles found online, once the search has answered.
        var online: OnlineSubtitles?
        var searchedOnline = false
        /// A decision is being fetched.
        var loading = false
        /// While loading, or stopped because the player stuck: the file
        /// position it will start at (the scrubber shows it meanwhile).
        var pendingPositionMs: Int?
        var everReady = false
        /// The load playing has been ready at least once: buffering from here on is a stall, not its start.
        var loadReady = false
        /// How long the player has waited with plenty in hand and not moved
        /// from `stuckAtMs` (player time): since it went to buffering,
        /// through any moments it called itself ready without moving.
        var stuckForMs = 0
        var stuckAtMs = 0
        /// Steps taken to get a stuck player going (``unstick(_:_:)``) since it last played on for a while.
        var unsticks = 0
        var unstuckAt = 0
        var seekedInto = Set<Segment>()
        var creditsDismissed = false
        var askStill = false
        var countdownMs: Int?
        var fillSegment: Segment?
        var fillMs = 0
        /// Reached watchedAtMs, or the server said so.
        var watched = false
        /// Moved on (next episode, or a skip to the end): reports give the end as the position.
        var finished = false
        var stopped = false
        var exited = false
        var adminStopped = false
        /// What plays after a message waited for whoever read it.
        var error: String? { didSet { if error != nil { first.waitedForSomebody() } } }
        var lastReported: PlayState?
        /// When the decision came, on the monotonic clock: a growing recording grows from there.
        var decidedAtMs = 0
        /// A growing recording's length once its stream ended (an event playlist with its end tag).
        var grownMs: Int?
        var lastBeatAt = 0
        /// A seek has landed since the last report: the next tick sends one.
        var seekLanded = false
        var recoveries = 0
        var recoveredAt = 0
        /// The latest decision's start and stalls.
        var measure: StreamMeasure
        /// The play's first picture, from pressing Play.
        var first: FirstPicture
        /// What the player tells the server's log, while the server asks.
        var playerLog: PlayerLog?
        /// What Automatic last said over the video, and until when.
        var qualityNote: String?
        var qualityNoteUntil = 0
        /// Said once that the lowest step stalls too.
        var floorNoted = false
        /// Automatic's switches: those handled, and those to report.
        var switches = SwitchGenerations<Int64>()
        /// The newest switch acted on (``switches``' own).
        var handledGeneration: Int64 {
            get { switches.handled }
            set { switches.handled = newValue }
        }
        var pendingSwitch: PendingSwitch?
        /// A switch whose new stream hasn't shown a frame yet.
        var awaitingFrameGeneration: Int64?
        var stepMessage: String?
        /// A sound setting saved and being applied: its row is busy until the
        /// play reloaded with it (`soundReloading`) is ready again.
        var soundBusy: SoundSetting?
        /// The level it is changing to, shown from the press.
        var soundBusyLevel: SoundLevel?
        var soundReloading = false
        /// The sound setting whose change failed, and the line that says so.
        var soundFailed: SoundSetting?
        var soundFailure: String?
        /// Each subtitle track's timing in this play, by track ID, once shown or moved.
        var timings: [String: TrackTiming] = [:]
        /// A track's timing waiting to be saved, a second after its last change.
        var timingSaves: [String: TimerHandle] = [:]

        init(request: PlayRequest, at now: Int) {
            self.request = request
            measure = StreamMeasure(requestedAt: now)
            first = FirstPicture(askedAt: now)
        }
    }

    func active() -> Viewing? {
        guard let v = viewing, !v.stopped, !v.adminStopped else { return nil }
        return v
    }

    func begin(_ request: PlayRequest) {
        // Another play ends at another time: the screen says when once it knows.
        endLine = nil
        let v = Viewing(request: request, at: clock.elapsedMs)
        // A play handed over from another device keeps its tracks.
        v.selectedAudio = request.audioIndex
        v.audioManuallyChosen = request.audioIndex != nil
        v.selectedSubtitle = request.subtitleID
        v.subtitleManuallyChosen = request.subtitleID != nil || request.subtitleMode == .off
        viewing = v
        ensurePlayer()
        if !preferencesLoaded {
            preferencesLoaded = true
            launch { [self] in
                _ = await attempt("load preferences") { try await preferences.refresh() }
                preferencesReady = true
                // First-frame playback never waits for preferences, but a
                // delayed load must still get its one automatic attempt.
                refresh(0)
            }
        }
        // Every play gets a fresh media token.
        tokens.clear()
        cueTracks = [:]
        cueFetches = []
        var s = PlayerState()
        s.title = request.title
        s.subtitle = request.subtitle
        s.backdropPath = request.backdropPath
        s.stillPath = request.stillPath
        s.posterPath = request.posterPath
        s.positionMs = request.startMs ?? 0
        s.quality = asked
        s.qualities = StreamQuality.offered(apiLevel: apiLevel, cap: qualityCap())
        state = s
        showArtwork(for: request)
        startTicker()
        v.loading = true
        loadTask?.cancel()
        PerformanceSignposts.shared.playStarted()
        loadTask = launch { [weak self] in
            guard let self else { return }
            // A bare play link: name the file while the server decides, and
            // start without waiting for the name.
            async let named = request.title.isEmpty ? attempt("name the file") { try await self.lookups.name(request) } ?? nil : nil
            do {
                var d = try await decide(v, startMs: request.startMs, playID: nil)
                if overtaken(v, d) { return }
                PerformanceSignposts.shared.playDecided()
                var start = request.startMs ?? 0
                // No explicit start: pick up where the server resumes, 5 s
                // before where the viewer left off. A VOD playlist (or the
                // file) just starts there. An event session from a newer
                // server starts there already; one an older
                // server started at 0 is restarted there, as the web does.
                if request.startMs == nil && d.resumeMs > resumeMinMs {
                    start = d.resumeMs
                    if StreamClock.of(d).event && !d.startsAt(start) {
                        let first = d
                        do {
                            d = try await decide(v, startMs: start, playID: d.playID)
                        } catch {
                            endUnused(first, of: v)
                            throw error
                        }
                        if overtaken(v, d) {
                            endUnused(first, of: v)
                            return
                        }
                        endReplacedSession(first, d)
                    }
                }
                apply(v, d, requestedStartMs: start)
            } catch is CancellationError {
                return
            } catch {
                fail(v, error)
                return
            }
            if let named = await named { rename(v, named) }
        }
    }

    func rename(_ v: Viewing, _ named: PlayRequest) {
        guard viewing === v else { return }
        v.request.title = named.title
        v.request.subtitle = named.subtitle
        v.request.backdropPath = v.request.backdropPath ?? named.backdropPath
        v.request.stillPath = v.request.stillPath ?? named.stillPath
        v.request.posterPath = v.request.posterPath ?? named.posterPath
        state.title = v.request.title
        state.subtitle = v.request.subtitle
        state.backdropPath = v.request.backdropPath
        state.stillPath = v.request.stillPath
        state.posterPath = v.request.posterPath
        media?.retitle(v.request.title, subtitle: shownSubtitle(v.request))
        media?.describe(details(v.request))
        showArtwork(for: v.request)
        refresh(0)
    }

    /// Re-requests the decision for the same play at `atMs`: track and quality changes, event seeks, a new token, recoveries.
    func reload(_ v: Viewing, at atMs: Int, newToken: Bool = false, why: String? = nil) {
        reload(v, at: atMs, subtitleID: v.selectedSubtitle, burnIn: burnsIn(v, v.selectedSubtitle), newToken: newToken, why: why)
    }

    /// The stream playing goes on until the new one loads, which matters most
    /// when Automatic steps down while it still plays, and the new one starts
    /// where it got to. A seek elsewhere, or a stream that stopped, starts at `atMs`.
    ///
    /// - Parameter why: why the new stream is at another step, for the server's log.
    func reload(_ v: Viewing, at atMs: Int, subtitleID: String?, burnIn: Bool, newToken: Bool = false, qualitySwitch: ProgressReply? = nil, why: String? = nil) {
        let here = v.pendingPositionMs == nil && playsOn(v) && atMs == position(v)
        if qualitySwitch == nil {
            if let pending = v.pendingSwitch, v.awaitingFrameGeneration != nil {
                restorePrevious(v, pending, showFailureNote: false)
            } else if let previous = v.pendingSwitch?.previous, let current = v.decision {
                endReplacedSession(previous, current)
            }
            v.pendingSwitch = nil
            v.awaitingFrameGeneration = nil
            v.switches.forgetAccepted()
        }
        v.loading = true
        v.pendingPositionMs = here ? nil : atMs
        v.measure = StreamMeasure(requestedAt: clock.elapsedMs)
        if newToken { tokens.clear() }
        loadTask?.cancel()
        loadTask = launch { [weak self] in
            guard let self else { return }
            do {
                let d = try await decide(v, startMs: atMs, playID: v.playID, subtitleID: subtitleID, burnIn: burnIn, switchGeneration: qualitySwitch?.switchGeneration)
                if overtaken(v, d, switchGeneration: qualitySwitch?.switchGeneration) { return }
                // Playing or paused as the viewer has it now: the picker pauses while open
                // and resumes on closing, which is usually while the decision is out.
                apply(v, d, requestedStartMs: atMs, playWhenReady: media?.playWhenReady ?? true, qualitySwitch: qualitySwitch, why: why)
            } catch is CancellationError {
                // Overtaken before the server answered: the switch it was for didn't happen.
                if let generation = qualitySwitch?.switchGeneration, viewing === v, !v.stopped { v.switches.fail(generation) }
            } catch {
                if let generation = qualitySwitch?.switchGeneration, viewing === v, v.decision != nil {
                    if let pending = v.pendingSwitch, pending.generation == generation {
                        restorePrevious(v, pending, why: PlayerLog.failedStream)
                    } else {
                        v.loading = false
                        v.pendingPositionMs = nil
                        v.switches.fail(generation)
                        v.stepMessage = nil
                        showNote(v, "Still playing at \(v.decision?.autoStep?.shortLabel ?? "Original"). Quality will retry later.")
                        refresh(0)
                    }
                } else { fail(v, error) }
            }
        }
        refresh(0)
    }

    func decide(_ v: Viewing, startMs: Int?, playID: String?) async throws -> PlaybackDecision {
        try await decide(v, startMs: startMs, playID: playID, subtitleID: v.selectedSubtitle, burnIn: burnsIn(v, v.selectedSubtitle))
    }

    func decide(_ v: Viewing, startMs: Int?, playID: String?, subtitleID: String?, burnIn: Bool, switchGeneration: Int64? = nil) async throws -> PlaybackDecision {
        // Automatic sends the device's own profile: the server applies the step's caps.
        var device = profile.current().capped(by: asked)
        if v.audioUnselectable { device.selectsAudioTrack = nil }
        device.videoCodecs.removeAll(where: v.refusedVideoCodecs.contains)
        let request = DecisionRequest(
            fileID: v.request.fileID,
            profile: device,
            client: client(),
            startMs: startMs,
            audioIndex: v.selectedAudio,
            subtitleID: subtitleID,
            subtitleMode: v.subtitleManuallyChosen && subtitleID == nil ? .off : .auto,
            burnIn: burnIn,
            quality: asked,
            playID: playID,
            vod: v.request.recordingID == nil,
            recordingID: v.request.recordingID,
            autoRecovery: asked == .auto && ServerFeatures(apiLevel: apiLevel).autoRecovery && v.request.recordingID == nil,
            switchGeneration: switchGeneration
        )
        // The token is asked for at the same time as the decision, not after
        // it; a valid one is kept, and one the
        // decision brings is taken instead.
        let beside = !tokens.valid && gateway.needsTokenBeside(request)
        let gateway = gateway
        async let fetched: MediaToken? = beside ? gateway.mediaToken() : nil
        let decision = try await gateway.decide(request)
        // A download plays from the device and needs no media token.
        if decision.url.isFileURL {
            tokens.clear()
            return decision
        }
        do {
            if let carried = decision.mediaToken {
                tokens.keep(carried)
            } else if let fresh = try await fetched {
                tokens.keep(fresh)
            } else if !tokens.valid {
                tokens.keep(try await gateway.mediaToken())
            }
        } catch {
            endUnused(decision, of: v)
            throw error
        }
        return decision
    }

    /// A decision that came back after its load was cancelled (a newer
    /// request, Close, the next episode) is not played: its server session
    /// ends, as Live TV's does, and the quality switch it was for is reported
    /// failed.
    func overtaken(_ v: Viewing, _ d: PlaybackDecision, switchGeneration: Int64? = nil) -> Bool {
        guard Task.isCancelled else { return false }
        endUnused(d, of: v)
        if let switchGeneration, viewing === v, !v.stopped { v.switches.fail(switchGeneration) }
        return true
    }

    func apply(_ v: Viewing, _ d: PlaybackDecision, requestedStartMs: Int, playWhenReady: Bool = true, qualitySwitch: ProgressReply? = nil, why: String? = nil) {
        guard viewing === v, !v.stopped, !v.adminStopped else { return }
        let previous = v.decision
        let seekedWhileLoading = v.pendingPositionMs.map { $0 != requestedStartMs } ?? false
        // Where the stream that played on while this was fetched got to.
        let carried = previous != nil && v.pendingPositionMs == nil ? position(v) : nil
        v.decidedAtMs = clock.elapsedMs
        v.grownMs = nil
        let start = min(max(v.pendingPositionMs ?? carried ?? requestedStartMs, 0), duration(v, d))
        let streamClock = StreamClock.of(d)
        v.decision = d
        v.streamClock = streamClock
        v.playID = d.playID
        if d.next?.fileID != v.next?.fileID {
            v.next = d.next
            if let next = d.next { describeNext(v, next) }
        }
        if let audio = d.selectedAudio { v.selectedAudio = audio }
        if d.url.isFileURL && preferencesReady { chooseOfflineAudio(v, d) }
        if !v.subtitleManuallyChosen, let selected = d.selectedSubtitleID,
           d.subtitles.contains(where: { $0.option.id == selected }) {
            v.selectedSubtitle = selected
        }
        if let burned = d.burnInSubtitleID { v.selectedSubtitle = burned }
        if let previous {
            if let generation = qualitySwitch?.switchGeneration {
                v.pendingSwitch = Viewing.PendingSwitch(previous: previous, atMs: start, generation: generation)
                v.awaitingFrameGeneration = generation
            } else { endReplacedSession(previous, d) }
        }
        if asked == .auto { v.playerLog?.quality(from: previous?.autoStep?.shortLabel, to: d.autoStep?.shortLabel, why: why) }
        // A seek while an event session was being fetched went somewhere else: fetch one there.
        if streamClock.event && seekedWhileLoading && abs(start - d.startMs) > eventStartToleranceMs {
            if let pending = v.pendingSwitch {
                restorePrevious(v, pending)
                return
            }
            reload(v, at: start)
            return
        }
        v.loading = false
        v.pendingPositionMs = nil
        v.error = nil
        v.loadReady = false
        v.stuckForMs = 0
        // The token goes on the server's own address, which the LAN one then replaces.
        let tokened = tokens.apply(to: d.url)
        let local = localRoute?.apply(to: tokened)
        playingLocally = local != nil
        media?.load(PlayerSource(
            url: local ?? tokened,
            mimeType: d.mimeType,
            hls: d.protocol == .hls,
            live: streamClock.event,
            startPositionMs: streamClock.playerPosition(start),
            playWhenReady: playWhenReady,
            title: v.request.title,
            subtitle: shownSubtitle(v.request),
            audio: audioStart(d, v.selectedAudio),
            details: details(v.request),
            generatedSubtitles: v.generatedOn,
            chapters: chapterMarkers(d.chapters, durationMs: duration(v, d), clock: streamClock)
        ))
        refresh(0)
    }

    /// Fills in the next episode's runtime and season finale flag when they come.
    func describeNext(_ v: Viewing, _ next: UpNext) {
        launch { [self] in
            guard let described = await attempt("look up the next episode", { try await lookups.describe(next) }),
                  viewing === v, v.next?.fileID == next.fileID
            else { return }
            v.next = described
            refresh(0)
        }
    }

    func fail(_ v: Viewing, _ error: any Error) {
        guard viewing === v else { return }
        PerformanceSignposts.shared.playEnded(.failed)
        log.warning("Playback request failed: \(error.localizedDescription, privacy: .public)")
        v.loading = false
        let message = error.displayMessage
        v.playerLog?.gaveUp()
        // Asked again without a codec this device couldn't decode, and that failed too: the decoder's message stands.
        v.error = v.codecFailure.map(errorMessage) ?? (message.isEmpty ? "Could not start playback." : message)
        refresh(0)
    }

    /// Ends the viewing: reports `state` and stops the server's session.
    func endViewing(_ playState: PlayState) {
        guard let v = viewing, !v.stopped else { return }
        PerformanceSignposts.shared.playEnded()
        flushTimingSaves(v)
        loadTask?.cancel()
        v.loading = false
        if let d = v.decision {
            report(v, playState, position(v), 0)
            if let id = d.sessionID { send(.endSession(id)) }
            if let previous = v.pendingSwitch?.previous { endReplacedSession(previous, d) }
        }
        v.stopped = true
        stopTicker()
        if v.playerLog != nil { media?.onRetries(nil) }
        media?.stop()
    }

    /// Leaves the player.
    func exit(_ v: Viewing) {
        guard !v.exited else { return }
        v.exited = true
        endViewing(.stopped)
        continuation.yield(.exit)
    }

    /// Starts the next episode in place; `finished` reports this one as watched to its end.
    func goNext(_ v: Viewing, finished: Bool) {
        guard v.decision != nil, let next = v.next else { return }
        if finished {
            v.finished = true
            v.watched = true
        }
        endViewing(.stopped)
        continuation.yield(.startedNext(fileID: next.fileID))
        begin(PlayRequest(
            fileID: next.fileID,
            title: next.showTitle,
            subtitle: episodeCodeAndTitle(season: next.season, episode: next.episode, title: next.title),
            backdropPath: v.request.backdropPath,
            stillPath: next.stillPath,
            posterPath: v.request.posterPath,
            // The show's own details carry over; the description is the last episode's, so it doesn't.
            year: v.request.year, contentRating: v.request.contentRating, genres: v.request.genres
        ))
    }

    func autoAdvance(_ v: Viewing) {
        if stillWatching.shouldAsk() {
            v.askStill = true
            v.countdownMs = nil
            refresh(0)
            return
        }
        stillWatching.noteAutoAdvance()
        goNext(v, finished: true)
    }

    func skipSegment(_ v: Viewing, _ segment: Segment) {
        guard let d = v.decision else { return }
        let end = segment.end(or: duration(v, d))
        if end < duration(v, d) - endSlackMs {
            v.playerLog?.jumped(from: state.positionMs, to: end)
            seekWithin(v, end)
            return
        }
        // Skipping to the end finishes the item: watched, and leave.
        v.finished = true
        v.watched = true
        exit(v)
    }

    func seekWithin(_ v: Viewing, _ target: Int) {
        guard let p = media else { return }
        v.seekLanded = true
        if v.loading || v.pendingPositionMs != nil {
            // Loading, or stopped stuck: the load (Play's, then) starts there.
            v.pendingPositionMs = target
        } else if v.streamClock.canSeekLocally(target, bufferedPlayerMs: p.bufferedPositionMs) {
            v.measure.excuse(at: clock.elapsedMs)
            p.seek(toMs: v.streamClock.playerPosition(target))
        } else {
            // Outside an event session's buffer: a new session there, same play.
            reload(v, at: target)
            return
        }
        refresh(0)
    }

    func adminStop(_ v: Viewing, _ message: String) {
        guard !v.adminStopped, !v.stopped else { return }
        v.adminStopped = true
        loadTask?.cancel()
        v.loading = false
        media?.stop()
        stopTicker()
        // The stream may have failed first (its session was ended with the
        // play): the stop is what happened, so its words replace the error.
        v.error = nil
        var s = state
        s.status = .paused
        s.error = nil
        s.stopMessage = message
        s.skip = nil
        s.upNext = nil
        s.askStillWatching = false
        s.cues = []
        publish(s)
    }

    func onPlayerError(_ failure: PlayerFailure) {
        guard let v = active(), v.decision != nil, !v.loading else { return }
        log.warning("Player error: \(failure.detail, privacy: .public)")
        if let pending = v.pendingSwitch {
            v.playerLog?.error(failure.fault, .reloaded)
            restorePrevious(v, pending, why: PlayerLog.failedStream)
            return
        }
        if let generation = v.awaitingFrameGeneration {
            v.switches.fail(generation)
            v.awaitingFrameGeneration = nil
            v.stepMessage = nil
        }
        // Off AirPlay the address in use plays again: the LAN one may be gone (the phone left home).
        if playingLocally && !external { localRoute = nil }
        if let codec = refusedCodec(v, failure) {
            // The video sent as it is didn't decode: once a play, ask again
            // without its codec, so the server converts it.
            log.warning("Asking again without \(codec, privacy: .public)")
            v.refusedVideoCodecs.insert(codec)
            v.codecFailure = failure
            v.playerLog?.error(failure.fault, .reloaded)
            reload(v, at: position(v))
            return
        }
        if failure.recoverable && v.recoveries < maxRecoveries {
            v.recoveries += 1
            v.recoveredAt = clock.elapsedMs
            v.playerLog?.error(failure.fault, .reloaded)
            reload(v, at: position(v), newToken: failure.httpStatus == 401 || failure.httpStatus == 403)
            return
        }
        v.playerLog?.error(failure.fault, .stopped)
        v.error = errorMessage(failure)
        refresh(0)
    }

    /// The codec to leave out after `failure`: a decoder or unreadable-source
    /// failure of a stream that copied the video, the first time in the play.
    /// Not for a download, which plays the file it has.
    func refusedCodec(_ v: Viewing, _ failure: PlayerFailure) -> String? {
        guard failure.kind == .decoder || failure.kind == .source, v.refusedVideoCodecs.isEmpty,
              let d = v.decision, !d.url.isFileURL, let codec = d.copiedVideoCodec else { return nil }
        return codec
    }

    /// Whether the player has waited for ``stuckMs`` with at least
    /// ``stuckBufferMs`` in hand and its position not moving: waiting on
    /// nothing it is fetching, so it won't get going by itself, and no error
    /// comes to retry on. A load that hasn't been ready yet is starting, and a
    /// slow decoder still moves. Over AirPlay the other screen fetches the
    /// stream, so what this device has in hand says nothing.
    ///
    /// A stuck player need not sit buffering. The Android app's player, its
    /// sound run out (2026-12-10), went between buffering and ready about
    /// four times a second, and the ticks that found it ready started the
    /// count again, so it never got going. The wait starts buffering and goes
    /// on through moments of ready in which the position stays within
    /// ``stuckMoveMs`` of where it stopped. A player that is ready without
    /// ever buffering (playback held for a moment) is not counted.
    func stuck(_ v: Viewing, _ p: any MediaPlayer, _ status: PlayerStatus, _ dtMs: Int) -> Bool {
        let pos = p.positionMs
        let buffering = status == .buffering && p.phase == .buffering
        let flickering = status == .playing && v.stuckForMs > 0
        let waiting = (buffering || flickering) && !v.loading && v.loadReady && p.playWhenReady && !p.externalPlaybackActive &&
            p.bufferedPositionMs - pos >= stuckBufferMs
        guard waiting, abs(pos - v.stuckAtMs) < stuckMoveMs else {
            v.stuckForMs = 0
            v.stuckAtMs = pos
            return false
        }
        v.stuckForMs += dtMs
        return v.stuckForMs >= stuckMs
    }

    /// Gets a stuck player going: a seek where it is, then a new load there,
    /// then an error that Play retries.
    func unstick(_ v: Viewing, _ p: any MediaPlayer) {
        v.stuckForMs = 0
        v.unsticks += 1
        v.unstuckAt = clock.elapsedMs
        switch v.unsticks {
        case 1:
            log.warning("The player has buffered \(p.bufferedPositionMs - p.positionMs, privacy: .public) ms ahead and not moved for \(stuckMs, privacy: .public) ms; seeking where it is")
            p.seek(toMs: p.positionMs)
            refresh(0)
        case 2:
            log.warning("The player is stuck again; loading the stream again")
            reload(v, at: position(v))
        default:
            log.warning("The player is still stuck after a new load; giving up")
            // Stopped, so it can't start by itself behind the message. A
            // stopped player forgets where it was: Play's new load starts here.
            v.pendingPositionMs = position(v)
            v.playerLog?.gaveUp()
            p.stop()
            v.error = stuckMessage
            refresh(0)
        }
    }

    // MARK: - The tick

    func startTicker() {
        // The ticker sets the next tick first: this one may end the viewing, which cancels it.
        ticker.start { [weak self] dt in self?.refresh(dt) }
    }

    func stopTicker() {
        ticker.stop()
    }

    /// Brings ``state`` up to date and acts on it: heartbeats, the prompts and
    /// their timers (advanced by `dtMs`), the end of the file, the token.
    func refresh(_ dtMs: Int) {
        guard let v = viewing, !v.stopped, !v.adminStopped else { return }
        followRoute()
        guard let d = v.decision, let p = media else {
            var s = state
            s.status = v.error != nil ? .error : .loading
            s.error = v.error
            publish(s)
            return
        }
        let now = clock.elapsedMs
        if d.url.isFileURL { chooseOfflineTracks(v, d, p) }
        let pos = position(v)
        // While a reload is out the old stream may play on: the viewer sees it, the server hears "buffering".
        let carrying = v.loading && playsOn(v) && v.pendingPositionMs == nil
        let buffered = v.loading && !carrying ? 0 : max(v.streamClock.filePosition(p.bufferedPositionMs) - pos, 0)
        let phase = p.phase
        if !v.loading && phase == .ready {
            v.everReady = true
            v.loadReady = true
            v.codecFailure = nil
        }
        if v.everReady && !v.searchedOnline { searchOnline(v) }
        if v.everReady && !v.attemptedAutomaticSubtitle { downloadAutomaticSubtitle(v) }
        let waiting: PlayerStatus = v.everReady ? .buffering : .loading
        let status: PlayerStatus =
            if v.error != nil { .error }
            else if (v.loading && !carrying) || phase == .idle { waiting }
            else if phase == .ended { .ended }
            else if !p.playWhenReady { .paused }
            else if phase == .buffering { waiting }
            else { .playing }
        if status == .paused && v.first.at == nil { v.first.waitedForSomebody() }
        let stalled = !v.loading && v.measure.observe(status, ready: phase == .ready, at: now)
        if stalled && asked == .auto && d.autoStep == .lowest && !v.floorNoted {
            v.floorNoted = true
            showNote(v, "Your connection is too slow to play this smoothly.")
        }
        let ended = status == .ended
        // The end of a growing recording's event playlist is its end, even when it
        // stopped early: Recording and Go to now go, and the length is where it ended.
        if ended, d.growing != nil, v.grownMs == nil { v.grownMs = pos }
        if status == .playing && v.recoveries > 0 && now - v.recoveredAt >= recoveryResetMs { v.recoveries = 0 }
        // A moment of ready inside a stuck wait is not playing on.
        if status == .playing && v.stuckForMs == 0 && v.unsticks > 0 && now - v.unstuckAt >= recoveryResetMs { v.unsticks = 0 }
        let stuck = self.stuck(v, p, status, dtMs)

        var forceBeat = false
        if !v.watched && d.watchedAtMs > 0 && pos >= d.watchedAtMs {
            v.watched = true
            forceBeat = true
        }

        // Next Episode: from upNextMs, or at the end even after Watch credits.
        let prefs = preferences.playback
        let next = v.next
        let nextOffered = next != nil && d.upNextMs > 0
        let showNext = showsUpNext(offered: nextOffered, askingStillWatching: v.askStill, status: status, positionMs: pos, upNextMs: d.upNextMs, creditsDismissed: v.creditsDismissed)
        v.countdownMs = upNextCountdown(v.countdownMs, showing: showNext, autoplay: prefs.autoplayNext, status: status, dtMs: dtMs)

        // Skip: the playing segment and what the viewer's setting does with it.
        let segment = v.loading || ended || status == .error || showNext ? nil : activeSegment(d, positionMs: pos, nextOffered: nextOffered)
        let action = segment.map { skipAction($0, durationMs: duration(v, d), mode: prefs.skipMode($0.kind), seekedInto: v.seekedInto.contains($0)) } ?? .none
        if action == .autoDelay && segment == v.fillSegment {
            if status == .playing { v.fillMs += dtMs }
        } else {
            v.fillSegment = action == .autoDelay ? segment : nil
            v.fillMs = 0
        }
        let skip: SkipPrompt? = switch (action, segment) {
        case let (.button, s?): SkipPrompt(segment: s, label: s.kind.skipLabel)
        case let (.autoDelay, s?): SkipPrompt(segment: s, label: s.kind.skipLabel, autoProgress: min(max(Double(v.fillMs) / Double(autoDelayMs), 0), 1))
        default: nil
        }

        var s = state
        s.status = status
        s.isOffline = d.url.isFileURL
        s.positionMs = pos
        s.durationMs = duration(v, d)
        s.growing = stillGrowing(v, d)
        s.bufferedMs = buffered
        s.segments = d.segments
        s.chapters = d.chapters
        s.skip = skip
        s.nextEpisode = next
        s.upNext = showNext ? next.map { UpNextPrompt(next: $0, countdownMs: v.countdownMs) } : nil
        s.askStillWatching = v.askStill
        s.audio = d.audio
        s.selectedAudio = v.selectedAudio
        s.subtitles = (generatedRow(v, d, p).map { [$0] } ?? []) + d.subtitles.map(\.option)
        s.selectedSubtitle = v.generatedOn ? GeneratedSubtitles.id : v.selectedSubtitle
        settleSound(v, ready: !v.loading && v.loadReady)
        s.sound = playerSound(v, d)
        s.timing = timingState(v, d)
        s.subtitleSize = features.dialogueAndSubtitles ? prefs.subtitles.drawnSize : .normal
        s.cues = cues(v, d, p)
        s.online = v.online
        s.quality = asked
        s.qualities = StreamQuality.offered(apiLevel: apiLevel, cap: qualityCap())
        s.autoStep = asked == .auto ? d.autoStep : nil
        s.qualityNote = now < v.qualityNoteUntil ? v.qualityNote : nil
        s.mode = d.mode
        s.video = d.video
        s.trickplay = d.trickplay
        s.reasons = d.reasons
        s.stopMessage = nil
        s.error = v.error
        if let log = v.playerLog { tell(log, s, wantsPlay: p.playWhenReady) }
        publish(s)
        session?.update(NowPlayingInfo(title: s.title, subtitle: s.subtitle, durationMs: duration(v, d), positionMs: pos, playing: status == .playing, artwork: artwork))

        heartbeat(v, v.loading ? waiting : status, pos, buffered, force: forceBeat)

        // Actions last: each may start a new load or a new viewing.
        if stuck {
            unstick(v, p)
        } else if ended && !nextOffered {
            v.finished = true
            v.watched = true
            exit(v)
        } else if action == .autoNow, let segment {
            skipSegment(v, segment)
        } else if action == .autoDelay, v.fillMs >= autoDelayMs, let segment {
            skipSegment(v, segment)
        } else if v.countdownMs == 0 {
            autoAdvance(v)
        } else if !v.loading && tokens.due && status != .ended && status != .error {
            // The play outlived its media token: a new one, and a new session here.
            reload(v, at: pos)
        }
    }

    func publish(_ s: PlayerState) {
        if s != state { state = s }
    }

    // MARK: - Now Playing's picture

    /// Loads the play's picture when it is not the one shown: the next
    /// episode's still replaces the last one, and a restart keeps it.
    func showArtwork(for request: PlayRequest) {
        let image = nowPlayingImage(request)
        guard image != artworkImage else { return }
        artworkImage = image
        artwork = nil
        guard let image else { return }
        launch { [self] in
            guard let data = await attempt("load the Now Playing artwork", { try await lookups.artwork(image) }) ?? nil,
                  artworkImage == image
            else { return }
            artwork = NowPlayingArtwork(id: image.id, data: data)
            if let v = active() { media?.describe(details(v.request)) }
            refresh(0)
        }
    }

    /// What the Apple TV player's Info panel shows beside the title: what the
    /// request carries, and the picture Now Playing loaded for it.
    func details(_ request: PlayRequest) -> ItemDetails {
        ItemDetails(overview: request.overview, year: request.year, contentRating: request.contentRating, genres: request.genres, artwork: artwork)
    }

    // MARK: - Automatic's step changes

    /// Automatic's negotiated step change: the same play again here, still
    /// at Automatic. The saved default quality stays as it is.
    func changeStep(_ v: Viewing, to step: StreamQuality, reply: ProgressReply) {
        guard asked == .auto, let d = v.decision, !v.loading, v.error == nil,
              v.pendingSwitch == nil, v.awaitingFrameGeneration == nil,
              d.autoStep != step else { return }
        if let generation = reply.switchGeneration {
            guard generation > v.handledGeneration, ServerFeatures(apiLevel: apiLevel).autoRecovery else { return }
            v.handledGeneration = generation
            if let message = reply.lowerMessage { v.stepMessage = message }
            else if step == .original { v.stepMessage = "Connection recovered; playing the original file." }
            else if (StreamQuality.allCases.firstIndex(of: step) ?? 0) > (StreamQuality.allCases.firstIndex(of: d.autoStep ?? .original) ?? 0) { v.stepMessage = "Lowered to \(step.shortLabel) for your connection." }
            else { v.stepMessage = "Raised to \(step.shortLabel) for your connection." }
            reload(v, at: position(v), subtitleID: v.selectedSubtitle, burnIn: burnsIn(v, v.selectedSubtitle), qualitySwitch: reply, why: v.stepMessage)
        } else {
            let message = reply.lowerMessage ?? "Lowered to \(step.shortLabel) for your connection."
            showNote(v, message)
            reload(v, at: position(v), why: message)
        }
    }

    // MARK: - Helpers

    func ensurePlayer() {
        guard media == nil else { return }
        let p = makePlayer()
        media = p
        p.setListener(MediaPlayerListener(
            // Posted, so a callback inside a player call never re-enters the machine.
            changed: { [weak self] in self?.launch { self?.refresh(0) } },
            failed: { [weak self] failure in self?.launch { self?.onPlayerError(failure) } },
            time: { [weak self] in self?.updateCues() },
            firstFrame: { [weak self] in
                PerformanceSignposts.shared.playShowedFirstFrame()
                self?.launch { self?.showedFrame() }
            },
            audioUnmatched: { [weak self] in self?.launch { self?.audioUnmatched() } }
        ))
        player = p.avPlayer
        session = system?.open(SystemCommands(
            play: { [weak self] in self?.play() },
            pause: { [weak self] in self?.pause() },
            togglePlayPause: { [weak self] in self?.togglePlayPause() },
            seekBy: { [weak self] in self?.seek(byMs: $0) },
            seekTo: { [weak self] in self?.seek(toMs: $0) },
            interruption: { [weak self] began, resume in self?.interrupted(began: began, shouldResume: resume) },
            routeLost: { [weak self] in self?.media?.pause() },
            foreground: { [weak self] in self?.foreground() }
        ))
    }

    /// The stream loaded shows: the play's first picture, or the proof that a change of step played.
    func showedFrame() {
        guard let v = active(), v.decision != nil else { return }
        if v.first.at == nil {
            v.first.came(at: clock.elapsedMs)
            v.playerLog?.started(v.first)
        }
        guard let generation = v.awaitingFrameGeneration else { return }
        v.awaitingFrameGeneration = nil
        v.switches.accept(generation)
        refresh(0)
    }

    /// A call pauses; when it ends the system says whether to carry on.
    func interrupted(began: Bool, shouldResume: Bool) {
        if began {
            pausedByInterruption = wantsPlay
            media?.pause()
        } else {
            if shouldResume && pausedByInterruption { media?.play() }
            pausedByInterruption = false
        }
    }

    func foreground() {
        guard backgrounded else { return }
        backgrounded = false
        refresh(0)
    }

    /// The server's API level, for what it may be asked; nil when not known.
    var apiLevel: Int? { servers?.current?.server.apiLevel }

    /// The quality to ask for: the viewer's, with Automatic as Original on a server that cannot pick the step.
    /// A growing recording's length: what the server had recorded when it decided,
    /// plus the time since on this device's monotonic clock (never the device's
    /// date against the server's), up to the planned end. Once it stops growing, fixed.
    func duration(_ v: Viewing, _ d: PlaybackDecision) -> Int {
        guard let growing = d.growing else { return d.durationMs }
        if let fixed = v.grownMs { return fixed }
        return min(d.durationMs + max(clock.elapsedMs - v.decidedAtMs, 0), growingEnd(d, growing))
    }

    /// The planned length, which a recording can't grow past.
    func growingEnd(_ d: PlaybackDecision, _ growing: GrowingRecording) -> Int { max(growing.plannedDurationMs, d.durationMs) }

    /// Still recording: not past its planned end, and the stream hasn't ended.
    func stillGrowing(_ v: Viewing, _ d: PlaybackDecision) -> GrowingRecording? {
        guard let growing = d.growing, v.grownMs == nil, duration(v, d) < growingEnd(d, growing) else { return nil }
        return growing
    }

    /// What the next request asks for: nothing above the person's highest quality.
    var asked: StreamQuality { quality.playable(apiLevel: apiLevel).within(qualityCap()) }

    /// The play has a stream that is playing or about to, which a reload leaves going.
    func playsOn(_ v: Viewing) -> Bool {
        guard v.decision != nil, let phase = media?.phase else { return false }
        return phase == .ready || phase == .buffering
    }

    /// The file position now: where a load will start, else the player's time mapped to the file.
    func position(_ v: Viewing) -> Int {
        guard let d = v.decision else { return v.pendingPositionMs ?? v.request.startMs ?? 0 }
        let raw = v.pendingPositionMs ?? media.map { v.streamClock.filePosition($0.positionMs) } ?? 0
        return min(max(raw, 0), duration(v, d))
    }

    func attempt<T>(_ what: String, _ body: () async throws -> T) async -> T? {
        do {
            return try await body()
        } catch is CancellationError {
            return nil
        } catch {
            log.warning("Could not \(what, privacy: .public): \(error.localizedDescription, privacy: .public)")
            return nil
        }
    }

    /// Starts work on the main actor and keeps track of it until it ends, so tests can wait for quiet.
    @discardableResult
    func launch(_ work: @escaping @MainActor () async -> Void) -> Task<Void, Never> {
        taskCount += 1
        let id = taskCount
        let task = Task { @MainActor [weak self] in
            await work()
            self?.inFlight[id] = nil
        }
        inFlight[id] = task
        return task
    }

    /// Waits until nothing this controller started is still running (tests drive it with virtual time).
    func settle() async {
        while let task = inFlight.values.first {
            await task.value
        }
    }
}
