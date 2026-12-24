import AVFoundation
import Foundation
import Observation
import Testing
@testable import WMMPlayback
import WMMModel

@MainActor @Observable
private final class LiveRepositorySpy: LiveTVRepository {
    var contextID: String? = "account-A"
    var capabilities: LiveTVCapabilities? = .init(enabled: true, allowed: true, playback: true)
    var channels = [LiveChannel(id: "one", number: "2.1", name: "Cedar One"), LiveChannel(id: "two", number: "5.1", name: "Northline"), LiveChannel(id: "three", number: "5.2", name: "Northline Extra")]
    let gateway: LiveGatewaySpy
    init(gateway: LiveGatewaySpy) { self.gateway = gateway }
    func refresh() async throws {}
    func makeSessionGateway() throws -> any LiveSessionGateway { gateway }
    func guide(start: Date, hours: Int) async throws -> LiveGuide { throw LiveTVError(reason: "unavailable") }
}

@MainActor
private final class LiveGatewaySpy: LiveSessionGateway {
    var calls: [String] = []
    var sessions: [String: LiveSession] = [:]
    var starts: [(String, LiveQuality)] = []
    var requestIDs: [String] = []
    var loseFirstStartResponse = false
    var lostResponsesRemaining = 0
    var stopFailure: Error?
    var beats: [(paused: Bool, interacted: Bool)] = []
    var profiles: [PlaybackProfile?] = []
    var measurements: [LiveMeasurement?] = []
    /// What each heartbeat told the server's log, with the channel it was for: "one".
    var events: [(channel: String, told: [PlayerLogEvent]?)] = []
    /// The server's log asks for events, in the answers to heartbeats.
    var wants = false
    /// The same in the answer to a start, which never says.
    var startWants = false
    var tokenFailure: Error?
    var nextReply: LiveSession?
    var holdStart = false
    var heldStart: CheckedContinuation<Void, Never>?
    var holdStop = false
    var heldStop: CheckedContinuation<Void, Never>?
    var failure: Error?
    var heartbeatFailure: Error?
    var holdHeartbeat = false
    private var heldHeartbeats: [CheckedContinuation<Void, Never>] = []
    /// Holds only the heartbeats that tell something.
    var holdTold = false
    /// Answers the heartbeats held, and holds no more.
    func answerHeartbeats() {
        holdHeartbeat = false
        holdTold = false
        for held in heldHeartbeats { held.resume() }
        heldHeartbeats = []
    }
    var terminalReason: String?
    var nextState: LiveSessionState = .playing
    var tokenExpiry = TestClock.wallStart.addingTimeInterval(24 * 3600)
    var tokens = 0
    /// A server at API level 42: a change is one start naming the session left.
    nonisolated(unsafe) var oneCall = false
    /// With one call, a tuner and a conversion are free: the old session plays on.
    var keepsOld = true
    nonisolated var changesInOneCall: Bool { oneCall }
    func start(channelID: String, quality: LiveQuality, requestID: String, profile: PlaybackProfile?, replaces: String?) async throws -> LiveSession {
        guard let replaces else { return try await start(channelID: channelID, quality: quality, requestID: requestID, profile: profile) }
        let named = sessions[replaces]
        calls.append("change:\(named?.channel.id ?? "gone")")
        // Of the session named and the one it replaces, the one on screen is kept if it plays.
        var keep: String?
        if let old = named?.replacing, sessions[old]?.state == .playing { keep = old }
        else if named?.state == .playing { keep = replaces }
        if !keepsOld { keep = nil }
        for id in [replaces, named?.replacing].compactMap({ $0 }) where id != keep { sessions.removeValue(forKey: id) }
        var session = try await start(channelID: channelID, quality: quality, requestID: requestID, profile: profile)
        session.replacing = keep
        sessions[requestID] = session
        return session
    }
    func start(channelID: String, quality: LiveQuality, requestID: String) async throws -> LiveSession {
        starts.append((channelID, quality)); requestIDs.append(requestID); calls.append("start:\(channelID)")
        if let existing = sessions[requestID] {
            if lostResponsesRemaining > 0 { lostResponsesRemaining -= 1; throw APIError(status: nil, message: "Response lost") }
            return existing
        }
        if holdStart { await withCheckedContinuation { heldStart = $0 } }
        if let failure { throw failure }
        let session = LiveSession(id: requestID, channel: .init(id: channelID, number: "2.1", name: "Cedar One"), state: nextState, quality: quality, streamURL: URL(string: "http://localhost:28281/api/live-tv/sessions/\(requestID)/hls/live.m3u8"), wantsEvents: startWants)
        sessions[requestID] = session
        if loseFirstStartResponse { loseFirstStartResponse = false; throw APIError(status: nil, message: "Response lost") }
        if lostResponsesRemaining > 0 { lostResponsesRemaining -= 1; throw APIError(status: nil, message: "Response lost") }
        return session
    }
    func start(channelID: String, quality: LiveQuality, requestID: String, profile: PlaybackProfile?) async throws -> LiveSession {
        profiles.append(profile)
        var session = try await start(channelID: channelID, quality: quality, requestID: requestID)
        if quality == .auto { session.automatic = true; session.actualQuality = .p1080; sessions[requestID] = session }
        return session
    }
    func status(sessionID: String) async throws -> LiveSession { sessions[sessionID]! }
    func heartbeat(sessionID: String, paused: Bool, interacted: Bool) async throws -> LiveSession {
        beats.append((paused, interacted))
        if holdHeartbeat { await withCheckedContinuation { heldHeartbeats.append($0) } }
        if let heartbeatFailure { throw heartbeatFailure }
        guard var session = sessions[sessionID] else { throw APIError(status: 404, message: "Not found.") }
        session.paused = paused
        session.wantsEvents = wants
        session.state = nextState
        if let terminalReason { session.state = .stopped; session.reason = terminalReason }
        return session
    }
    func heartbeat(sessionID: String, paused: Bool, interacted: Bool, measurement: LiveMeasurement?, events: [PlayerLogEvent]?) async throws -> LiveSession {
        measurements.append(measurement)
        self.events.append((sessions[sessionID]?.channel.id ?? "gone", events))
        if events?.isEmpty == false {
            calls.append("events:\(sessions[sessionID]?.channel.id ?? "gone")")
            if holdTold { await withCheckedContinuation { heldHeartbeats.append($0) } }
        }
        let current = try await heartbeat(sessionID: sessionID, paused: paused, interacted: interacted)
        if var nextReply { self.nextReply = nil; nextReply.wantsEvents = wants; sessions[sessionID] = nextReply; return nextReply }
        return current
    }
    func stop(sessionID: String) async throws {
        calls.append("stop:\(sessions[sessionID]?.channel.id ?? "unknown")")
        if holdStop { await withCheckedContinuation { heldStop = $0 } }
        if let stopFailure { throw stopFailure }
        sessions.removeValue(forKey: sessionID)
    }
    func mediaToken() async throws -> MediaToken { tokens += 1; if let tokenFailure { throw tokenFailure }; return .init(token: "token-\(tokens)", expiresAt: tokenExpiry) }
}

@MainActor
private final class LiveMediaSpy: LiveMediaPlayer {
    var player: AVPlayer? { nil }
    var playing = false
    var ready = true
    var failed = false
    var failure: PlayerFailure?
    var position: Double = 58
    var seekable: ClosedRange<Double>? = 0...60
    var loads: [URL] = []
    var firstFrameRendered = false
    var bufferedMs: Int? = 4_000
    var transfer: MediaTransfer? = .init(bps: 4_000_000, ageMs: 300)
    var stalls = 1
    var goLives = 0
    var stops = 0
    /// The picture is on an AirPlay screen, which plays one player only.
    var externalPlayback = false
    var muted = false
    func load(url: URL, title: String, play: Bool) { loads.append(url); playing = play; firstFrameRendered = false; failed = false; failure = nil }
    func play() { playing = true }
    func pause() { playing = false }
    func goLive() -> Bool {
        goLives += 1
        let edge = (seekable?.upperBound ?? 60) - 2
        guard position < edge else { return false }
        position = edge
        return true
    }
    /// Who hears how it plays, for the server's log, and how often somebody began to.
    var listener: LivePlayerListener?
    var listened = 0
    func listen(_ listener: LivePlayerListener?) { self.listener = listener; if listener != nil { listened += 1 } }
    /// It waits for more, though its item is ready.
    var stalled = false { didSet { listener?.changed() } }
    var buffering: Bool { !ready || stalled }
    func stop() { playing = false; stops += 1 }
    func setMuted(_ muted: Bool) { self.muted = muted }
    var subtitles = LiveSubtitleTracks()
    var subtitleLines: [String] = []
    /// What it was asked to show, in order.
    var subtitleChoices: [LiveSubtitleChoice] = []
    private var subtitlesChanged: (@MainActor () -> Void)?
    func showSubtitles(_ choice: LiveSubtitleChoice) { subtitleChoices.append(choice) }
    func onSubtitles(_ changed: @escaping @MainActor () -> Void) { subtitlesChanged = changed }
    /// Its item's tracks were read, or a cue came.
    func offer(_ tracks: LiveSubtitleTracks, lines: [String]) { subtitles = tracks; subtitleLines = lines; subtitlesChanged?() }
}

/// Jumping monotonic time exercises deadlines without thousands of real task yields.
@MainActor
private final class LiveClock: PlaybackClock {
    var elapsedMs = 0
    var now: Date { TestClock.wallStart.addingTimeInterval(Double(elapsedMs) / 1000) }
    private var count = 0
    private var timers: [Int: (Int, @MainActor () -> Void)] = [:]
    func after(ms: Int, _ action: @escaping @MainActor () -> Void) -> TimerHandle {
        count += 1; let id = count
        timers[id] = (elapsedMs + ms, action)
        return TimerHandle { [weak self] in self?.timers[id] = nil }
    }
    func advance(by ms: Int, settle: () async -> Void) async {
        elapsedMs += ms
        let due = timers.filter { $0.value.0 <= elapsedMs }
        for (id, value) in due { timers[id] = nil; value.1() }
        await settle()
    }
}

@MainActor
private final class MutableLivePath { var cellular = false }
@MainActor private final class MutableLiveProfile {
    var current = PlaybackProfile(name: "Test TV", containers: ["mpegts"], videoCodecs: ["h264"], audioCodecs: ["aac"], maxHeight: 1080)
}

@MainActor
private final class LiveRig {
    let gateway = LiveGatewaySpy()
    let media = LiveMediaSpy()
    let clock = LiveClock()
    let repository: LiveRepositorySpy
    let controller: RealLivePlaybackController
    /// The players a change loaded the new channel into, in order.
    let made = MadeMedia()
    @MainActor final class MadeMedia { var players: [LiveMediaSpy] = [] }
    /// `changes`: a change loads the new channel into another player, as the app's does.
    init(cellular: @escaping @MainActor () -> Bool = { false }, profile: @escaping @MainActor () -> PlaybackProfile = { PlaybackProfile(name: "Apple Live TV", containers: ["mpegts"], videoCodecs: ["h264"], audioCodecs: ["aac"], maxHeight: 1080) },
         system: (any PlaybackSystem)? = nil, changes: Bool = false) {
        repository = LiveRepositorySpy(gateway: gateway)
        let made = made
        let make: @MainActor () -> any LiveMediaPlayer = {
            let next = LiveMediaSpy()
            made.players.append(next)
            return next
        }
        controller = RealLivePlaybackController(repository: repository, media: media, clock: clock, cellular: cellular, profile: profile, system: system,
                                                makeMedia: changes ? make : nil)
    }
    func start(_ index: Int = 0) async { controller.start(.init(channel: repository.channels[index])); await settle() }
    func settle() async { for _ in 0..<25 { await Task.yield() } }
    /// Waits for `condition`, a few milliseconds at a time, for a step that
    /// takes more turns of the main actor than `settle()` gives when the
    /// runner is busy. The controller's clock doesn't move meanwhile.
    func settle(until condition: () -> Bool, timeout: Duration = .seconds(5)) async {
        let deadline = ContinuousClock.now.advanced(by: timeout)
        while !condition(), ContinuousClock.now < deadline { try? await Task.sleep(for: .milliseconds(2)) }
    }
    func advance(_ ms: Int) async { await clock.advance(by: ms) { await self.settle() } }
    func finish() async { controller.release(); await controller.waitUntilStopped() }
}

@Suite @MainActor
struct LivePlaybackTests {
    @Test func automaticRequiresCapabilityAndSendsBoundedProfile() async {
        let rig = LiveRig()
        rig.controller.start(.init(channel: rig.repository.channels[0], quality: .auto))
        await rig.settle()
        #expect(rig.gateway.starts.first?.1 == .p1080)
        await rig.finish()

        let enabled = LiveRig()
        enabled.repository.capabilities?.automatic = true
        enabled.controller.start(.init(channel: enabled.repository.channels[0], quality: .auto))
        await enabled.settle()
        #expect(enabled.gateway.starts.first?.1 == .auto)
        #expect(enabled.gateway.profiles.first.flatMap { $0 }?.maxHeight == 1080)
        #expect(enabled.controller.state.qualityLabel == "Auto · 1080p")
        #expect(enabled.controller.state.qualities.first == .auto)
        await enabled.finish()
    }
    @Test func automaticSwitchAcknowledgesFirstFrameWithinOneTunerSession() async {
        let rig = LiveRig(); rig.repository.capabilities?.automatic = true
        rig.controller.start(.init(channel: rig.repository.channels[0], quality: .auto)); await rig.settle()
        let id = rig.gateway.requestIDs[0]
        var proposal = rig.gateway.sessions[id]!
        proposal.directive = .init(generation: 1, url: URL(string: "http://localhost:28281/api/live-tv/sessions/\(id)/hls/g1.m3u8"), reason: "bandwidth")
        proposal.switchStatus = "preparing"
        rig.gateway.nextReply = proposal
        await rig.advance(10_000)
        #expect(rig.media.loads.count == 2)
        #expect(rig.gateway.starts.count == 1)
        #expect(rig.gateway.measurements.last.flatMap { $0 }?.bufferedMs == 4_000)
        #expect(rig.gateway.measurements.last.flatMap { $0 }?.throughputBps == 4_000_000)
        await rig.advance(500)
        #expect(rig.gateway.measurements.last.flatMap { $0 }?.switchGeneration == nil)
        rig.media.firstFrameRendered = true
        await rig.advance(500)
        #expect(rig.gateway.measurements.last.flatMap { $0 }?.switchGeneration == 1)
        #expect(rig.gateway.starts.count == 1)
        #expect(rig.controller.state.switchMessage != nil)
        await rig.finish()
    }
    @Test func failedAutomaticSwitchRestoresPreviousOutputAndReportsFailure() async {
        let rig = LiveRig(); rig.repository.capabilities?.automatic = true
        rig.controller.start(.init(channel: rig.repository.channels[0], quality: .auto)); await rig.settle()
        let id = rig.gateway.requestIDs[0]
        var proposal = rig.gateway.sessions[id]!
        proposal.directive = .init(generation: 1, url: URL(string: "http://localhost:28281/api/live-tv/sessions/\(id)/hls/g1.m3u8"), reason: "bandwidth")
        rig.gateway.nextReply = proposal
        await rig.advance(10_000)
        rig.media.failed = true
        await rig.advance(500)
        #expect(rig.media.loads.count == 3)
        #expect(rig.media.loads.last?.path == rig.media.loads.first?.path)
        #expect(rig.gateway.measurements.contains { $0?.switchFailedGeneration == 1 })
        #expect(rig.gateway.starts.count == 1)
        await rig.finish()
    }
    @Test func pausingDuringPreparedSwitchKeepsPreviousOutputAndPauseLease() async {
        let rig = LiveRig(); rig.repository.capabilities?.automatic = true
        rig.controller.start(.init(channel: rig.repository.channels[0], quality: .auto)); await rig.settle()
        let id = rig.gateway.requestIDs[0]
        var proposal = rig.gateway.sessions[id]!
        proposal.directive = .init(generation: 1, url: URL(string: "http://localhost:28281/api/live-tv/sessions/\(id)/hls/g1.m3u8"), reason: "bandwidth")
        rig.gateway.nextReply = proposal
        await rig.advance(10_000)
        rig.controller.pause(); await rig.settle()
        #expect(rig.controller.state.status == .paused)
        #expect(rig.media.loads.last?.path == rig.media.loads.first?.path)
        #expect(rig.gateway.measurements.contains { $0?.switchFailedGeneration == 1 })
        #expect(rig.gateway.beats.last?.paused == true)
        rig.controller.goLive(); await rig.settle()
        #expect(rig.controller.state.status == .playing)
        #expect(rig.gateway.starts.count == 1)
        await rig.finish()
    }
    @Test func liveProfileChangesRetuneAfterReleasingTheOldTuner() async {
        let device = MutableLiveProfile()
        let rig = LiveRig(profile: { device.current }); rig.repository.capabilities?.automatic = true
        rig.controller.start(.init(channel: rig.repository.channels[0], quality: .auto)); await rig.settle()
        device.current.hdrTypes = ["hdr10"]
        await rig.advance(500)
        #expect(rig.gateway.calls == ["start:one", "stop:one", "start:one"])
        #expect(rig.gateway.profiles.last.flatMap { $0 }?.hdrTypes == ["hdr10"])
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
    }
    @Test func mobileDataTransitionCapsAutomaticProfileAndWifiRestoresIt() async {
        let path = MutableLivePath()
        let rig = LiveRig(cellular: { path.cellular }); rig.repository.capabilities?.automatic = true
        rig.controller.start(.init(channel: rig.repository.channels[0], quality: .auto)); await rig.settle()
        path.cellular = true; await rig.advance(500)
        #expect(rig.gateway.starts.count == 2)
        #expect(rig.gateway.profiles.last.flatMap { $0 }?.maxHeight == 720)
        #expect(rig.gateway.profiles.last.flatMap { $0 }?.maxBitrate == 4_000_000)
        #expect(rig.controller.state.quality == .auto)
        path.cellular = false; await rig.advance(500)
        #expect(rig.gateway.starts.count == 3)
        #expect(rig.gateway.profiles.last.flatMap { $0 }?.maxHeight == 1080)
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
    }
    @Test func trueLiveLoadDoesNotSeekBackToZero() async {
        let rig = LiveRig(); await rig.start()
        #expect(rig.media.loads.count == 1)
        #expect(rig.media.goLives == 0)
        #expect(rig.media.loads.first?.query?.contains("access_token=token-1") == true)
        #expect(rig.controller.state.status == .playing)
        await rig.finish()
    }
    @Test func stopsOldSessionBeforeLatestRapidChannelChange() async {
        let rig = LiveRig(); await rig.start()
        rig.gateway.holdStop = true
        rig.controller.start(.init(channel: rig.repository.channels[1]))
        await rig.settle()
        rig.controller.start(.init(channel: rig.repository.channels[2]))
        await rig.settle()
        #expect(rig.gateway.starts.count == 1)
        rig.gateway.holdStop = false; rig.gateway.heldStop?.resume(); rig.gateway.heldStop = nil
        await rig.settle()
        #expect(rig.gateway.calls == ["start:one", "stop:one", "start:three"])
        #expect(rig.gateway.sessions.count == 1)
        #expect(rig.controller.state.channel?.id == "three")
        await rig.finish()
    }
    @Test func lateStartIsStoppedAfterNavigationAway() async {
        let rig = LiveRig(); rig.gateway.holdStart = true
        await rig.start(); rig.controller.release()
        rig.gateway.holdStart = false; rig.gateway.heldStart?.resume(); rig.gateway.heldStart = nil
        await rig.controller.waitUntilStopped()
        #expect(rig.gateway.calls == ["start:one", "stop:one"])
        #expect(rig.media.loads.isEmpty)
        #expect(rig.gateway.sessions.isEmpty)
    }
    @Test func accountReplacementCannotLoadLateReplyOrReuseGateway() async throws {
        let rig = LiveRig(); rig.gateway.holdStart = true
        await rig.start()
        await rig.settle(until: { rig.gateway.heldStart != nil })
        let heldStart = try #require(rig.gateway.heldStart)
        rig.repository.contextID = "account-B"
        rig.gateway.holdStart = false; heldStart.resume(); rig.gateway.heldStart = nil
        await rig.controller.waitUntilStopped()
        #expect(rig.gateway.calls == ["start:one", "stop:one"])
        #expect(rig.media.loads.isEmpty)
        await rig.start(1)
        #expect(rig.gateway.starts.count == 1)
        await rig.finish()
    }
    @Test func serverReplacementStopsPlayingSessionWithoutViewCallback() async {
        let rig = LiveRig(); await rig.start(); rig.repository.contextID = "server-B"
        await rig.advance(500)
        #expect(rig.gateway.sessions.isEmpty)
        #expect(rig.controller.state.status == .stopped)
        #expect(rig.controller.state.message == LiveTVError.message("access_revoked"))
        await rig.finish()
    }
    @Test func pauseExpiresAndRetryUsesNewSession() async {
        let rig = LiveRig(); await rig.start(); rig.controller.pause(); await rig.settle()
        await rig.advance(300_000)
        #expect(rig.controller.state.status == .stopped)
        #expect(rig.gateway.sessions.isEmpty)
        #expect(rig.controller.state.message == LiveTVError.message("pause_expired"))
        rig.controller.play(); await rig.settle()
        #expect(rig.gateway.starts.count == 2)
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
    }
    @Test func pauseWithinBufferResumesAndExpiredPositionGoesLive() async {
        let rig = LiveRig(); await rig.start(); rig.controller.pause()
        await rig.advance(10_000); rig.controller.play()
        #expect(rig.media.goLives == 0)
        rig.controller.pause(); await rig.advance(61_000); rig.controller.play()
        #expect(rig.media.goLives == 1)
        #expect(rig.controller.state.message?.contains("Resumed at live TV") == true)
        await rig.finish()
    }
    @Test func nativeTransportPauseIsHeartbeatedAndExpires() async {
        let rig = LiveRig(); await rig.start(); rig.media.pause()
        await rig.advance(500)
        #expect(rig.controller.state.status == .paused)
        #expect(rig.gateway.beats.last?.paused == true)
        await rig.advance(300_000)
        #expect(rig.gateway.sessions.isEmpty)
        await rig.finish()
    }
    @Test func briefNativePauseAheadOfSeekableEndResumesWithoutRewind() async {
        let rig = LiveRig(); await rig.start()
        rig.media.position = 62; rig.media.seekable = 0...60
        rig.media.pause(); await rig.advance(500)
        #expect(rig.controller.state.status == .paused)
        rig.media.play(); await rig.advance(500)
        #expect(rig.controller.state.status == .playing)
        #expect(rig.gateway.beats.last?.paused == false)
        #expect(rig.media.goLives == 0)
        #expect(rig.controller.state.message == nil)
        await rig.finish()
    }
    @Test func pauseBehindRollingSeekableStartRecoversBeforeAllowanceExpires() async {
        let rig = LiveRig(); await rig.start()
        rig.media.position = 30; rig.controller.pause(); await rig.advance(1_000)
        rig.media.seekable = 35...95
        rig.controller.play()
        #expect(rig.media.goLives == 1)
        #expect(rig.media.position == 93)
        #expect(rig.controller.state.message?.contains("Resumed at live TV") == true)
        await rig.finish()
    }
    @Test func nativeGoLiveDoesNotSeekBehindAnAlreadyLivePosition() {
        #expect(AVLiveMediaPlayer.forwardLiveEdgeTarget(position: 18.146, seekable: 0...16.005) == nil)
        #expect(AVLiveMediaPlayer.forwardLiveEdgeTarget(position: 58, seekable: 0...60) == nil)
    }
    @Test func nativeGoLiveSeeksForwardFromAnExpiredOrBehindPosition() {
        #expect(AVLiveMediaPlayer.forwardLiveEdgeTarget(position: 30, seekable: 35...95) == 93)
        #expect(AVLiveMediaPlayer.forwardLiveEdgeTarget(position: 50, seekable: 35...95) == 93)
    }
    @Test func heartbeatProgressDoesNotResetStillWatching() async {
        let rig = LiveRig(); await rig.start()
        await rig.advance(10_000); await rig.advance(10_000)
        await rig.advance(4 * 3_600_000 - 20_000)
        #expect(rig.controller.state.askStillWatching)
        #expect(rig.controller.state.stillWatchingSeconds == 60)
        #expect(rig.gateway.beats.dropFirst().allSatisfy { !$0.interacted })
        await rig.advance(60_000)
        #expect(rig.gateway.sessions.isEmpty)
        #expect(rig.controller.state.message == LiveTVError.message("inactive"))
        await rig.finish()
    }
    @Test func answerStillWatchingRenewsInputAndKeepsTuner() async {
        let rig = LiveRig(); await rig.start()
        await rig.advance(4 * 3_600_000)
        rig.controller.answerStillWatching(keepWatching: true); await rig.settle()
        #expect(!rig.controller.state.askStillWatching)
        #expect(rig.gateway.beats.last?.interacted == true)
        await rig.advance(60_000)
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
    }
    @Test func unclassifiedOrCellularPathStartsCapped() async {
        let rig = LiveRig(cellular: { true }); await rig.start()
        #expect(rig.gateway.starts.map(\.1) == [.p720])
        #expect(rig.controller.state.quality == .p720)
        #expect(!rig.controller.state.qualities.contains(.p1080))
        await rig.finish()
    }
    @Test func qualityIsFixedAndCellularCapAlsoAppliesOnNetworkChange() async {
        let path = MutableLivePath()
        let rig = LiveRig(cellular: { path.cellular }); await rig.start()
        path.cellular = true; await rig.advance(500)
        #expect(rig.gateway.starts.map(\.1) == [.p1080, .p720])
        #expect(rig.controller.state.qualities == [.p720, .p480, .p360])
        rig.controller.selectQuality(.p1080); await rig.settle()
        #expect(rig.gateway.starts.count == 2)
        #expect(rig.controller.state.quality == .p720)
        await rig.finish()
    }
    @Test func adminStopAndRevocationStopMediaAndRelease() async {
        for reason in ["stopped_by_admin", "access_revoked", "no_signal", "source_offline"] {
            let rig = LiveRig(); await rig.start(); rig.gateway.terminalReason = reason
            await rig.advance(10_000)
            #expect(rig.controller.state.status == .stopped)
            #expect(rig.controller.state.message == LiveTVError.message(reason))
            #expect(rig.gateway.sessions.isEmpty)
            await rig.finish()
        }
    }
    @Test func onlyARecordingTakingTheTunerOffersItFromTheStart() async {
        let takeover = LiveRecordingTakeover(recordingID: "r1", title: "Inspector Vane", at: TestClock.wallStart.addingTimeInterval(120), canCancel: true)
        for reason in ["recording", "no_signal"] {
            let rig = LiveRig(); await rig.start()
            for id in rig.gateway.sessions.keys { rig.gateway.sessions[id]?.takeover = takeover }
            rig.gateway.terminalReason = reason
            await rig.advance(10_000)
            #expect(rig.controller.state.status == .stopped)
            #expect(rig.controller.state.stopReason == reason)
            if reason == "recording" {
                #expect(rig.controller.state.stoppedForRecording == takeover)
                #expect(rig.controller.state.stoppedTitle == "Stopped for a recording")
                #expect(rig.controller.state.stoppedMessage == "Inspector Vane is recording and needed this tuner.")
            } else {
                #expect(rig.controller.state.stoppedForRecording == nil, "A pending warning is no takeover")
                #expect(rig.controller.state.stoppedTitle == "Live TV stopped")
            }
            await rig.finish()
        }
    }
    @Test func startupWaitsForPlayableSessionAndUnknownStateFailsClosed() async {
        let rig = LiveRig(); rig.gateway.nextState = .starting; await rig.start()
        #expect(rig.media.loads.isEmpty)
        rig.gateway.nextState = .playing; await rig.advance(1_000)
        #expect(rig.media.loads.count == 1)
        rig.gateway.nextState = .unknown; await rig.advance(10_000)
        #expect(rig.controller.state.status == .stopped)
        #expect(rig.gateway.sessions.isEmpty)
        await rig.finish()
    }
    @Test func lostConnectionStopsBeforeLeaseExpires() async {
        let rig = LiveRig(); await rig.start()
        rig.gateway.heartbeatFailure = APIError(status: nil, message: "Connection lost")
        await rig.advance(50_000)
        #expect(rig.controller.state.status == .error)
        #expect(rig.gateway.sessions.isEmpty)
        await rig.finish()
    }
    @Test func resumeDuringPausedHeartbeatImmediatelySendsNewestControlState() async {
        let rig = LiveRig(); await rig.start()
        rig.gateway.holdHeartbeat = true
        rig.controller.pause(); await rig.settle()
        rig.controller.play(); await rig.settle()
        #expect(rig.gateway.beats.count == 1)
        rig.gateway.answerHeartbeats()
        await rig.settle()
        #expect(rig.gateway.beats.map(\.paused) == [true, false])
        #expect(rig.gateway.beats.last?.interacted == true)
        await rig.finish()
    }
    @Test func failedStopCannotAcquireAnotherTuner() async {
        let rig = LiveRig(); await rig.start()
        rig.gateway.stopFailure = APIError(status: nil, message: "Connection lost")
        await rig.start(1)
        #expect(rig.gateway.starts.count == 1)
        #expect(rig.controller.state.status == .error)
        #expect(rig.gateway.sessions.count == 1)
        rig.gateway.stopFailure = nil
        rig.controller.play(); await rig.settle()
        #expect(rig.gateway.calls == ["start:one", "stop:one", "stop:one", "start:two"])
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
    }
    @Test func twoLostStartResponsesMustReconcileBeforeAnotherChannel() async {
        let rig = LiveRig(); rig.gateway.lostResponsesRemaining = 2
        await rig.start()
        #expect(rig.controller.state.status == .error)
        #expect(rig.gateway.sessions.count == 1)
        #expect(rig.media.loads.isEmpty)
        await rig.start(1)
        #expect(rig.gateway.starts.map(\.0) == ["one", "one", "one", "two"])
        #expect(Set(rig.gateway.requestIDs.prefix(3)).count == 1)
        #expect(rig.gateway.calls == ["start:one", "start:one", "start:one", "stop:one", "start:two"])
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
    }
    @Test func navigationAwayReconcilesTwoLostResponsesAndStopsTuner() async {
        let rig = LiveRig(); rig.gateway.lostResponsesRemaining = 2
        await rig.start(); await rig.finish()
        #expect(Set(rig.gateway.requestIDs).count == 1)
        #expect(rig.gateway.calls.last == "stop:one")
        #expect(rig.gateway.sessions.isEmpty)
        #expect(rig.media.loads.isEmpty)
    }
    @Test func revokedOriginalSignInCannotPermanentlyBlockReplacementAfterLease() async {
        let old = LiveRig(); await old.start()
        old.gateway.stopFailure = APIError(status: 401, message: "Signed out")
        await old.finish()
        let replacementGateway = LiveGatewaySpy()
        let replacementRepository = LiveRepositorySpy(gateway: replacementGateway)
        replacementRepository.contextID = "account-B"
        let replacement = RealLivePlaybackController(repository: replacementRepository, media: LiveMediaSpy(), clock: old.clock, beforeStart: { try await old.controller.ensureStopped() })
        replacement.start(.init(channel: replacementRepository.channels[1]))
        await old.settle(until: { replacement.state.status == .error })
        #expect(replacementGateway.starts.isEmpty)
        #expect(replacement.state.status == .error)
        await old.advance(65_000)
        replacement.play(); await old.settle(until: { !replacementGateway.starts.isEmpty })
        #expect(replacementGateway.starts.map(\.0) == ["two"])
        #expect(old.gateway.starts.count == 1)
        replacement.release(); await replacement.waitUntilStopped()
    }
    @Test func lostStartResponseUsesSameIdempotencyKey() async {
        let rig = LiveRig(); rig.gateway.loseFirstStartResponse = true
        await rig.start()
        #expect(rig.gateway.starts.count == 2)
        #expect(Set(rig.gateway.requestIDs).count == 1)
        #expect(rig.gateway.sessions.count == 1)
        #expect(rig.media.loads.count == 1)
        await rig.finish()
        #expect(rig.gateway.sessions.isEmpty)
    }
    @Test func typedRevocationStopsImmediately() async {
        let rig = LiveRig(); await rig.start()
        rig.gateway.heartbeatFailure = LiveTVError(reason: "access_revoked")
        await rig.advance(10_000)
        #expect(rig.controller.state.status == .stopped)
        #expect(rig.controller.state.message == LiveTVError.message("access_revoked"))
        #expect(rig.gateway.sessions.isEmpty)
        await rig.finish()
    }
    @Test func channelChangesKeepAValidToken() async {
        // Tokens last six hours; a change of channel needs no new one.
        let rig = LiveRig(); await rig.start()
        rig.controller.start(.init(channel: rig.repository.channels[1])); await rig.settle()
        rig.controller.start(.init(channel: rig.repository.channels[2])); await rig.settle()
        #expect(rig.gateway.starts.count == 3)
        #expect(rig.gateway.tokens == 1)
        #expect(rig.media.loads.last?.query()?.contains("access_token=token-1") == true)
        await rig.finish()

        // One within the heartbeat's minute of running out is renewed. A token
        // that says it has 30 s left is trusted for the floor first, as the
        // file player trusts it: the clocks may disagree (Rules.swift).
        let late = LiveRig(); late.gateway.tokenExpiry = TestClock.wallStart.addingTimeInterval(30)
        await late.start()
        late.controller.start(.init(channel: late.repository.channels[1])); await late.settle()
        #expect(late.gateway.tokens == 1)
        // The clock moves to the floor's minute, no tick between: the change itself renews it.
        late.clock.elapsedMs += tokenMinLifetimeMs - tokenMarginMs
        late.controller.start(.init(channel: late.repository.channels[2])); await late.settle()
        #expect(late.gateway.tokens == 2)
        #expect(late.media.loads.last?.query()?.contains("access_token=token-2") == true)
        await late.finish()
    }

    @Test func stallsAreCountedAsTheyHappenOncePerWait() {
        // The stall notification and the player starting to wait both say so.
        var c = LiveStallCounter()
        c.waiting()
        #expect(c.count == 0, "waiting before it ever played is the start, not a stall")
        c.playing()
        c.waiting()
        c.waiting()
        #expect(c.count == 1, "the notification and the wait are one stall")
        c.playing()
        c.waiting()
        #expect(c.count == 2)
        c.playing()
        c.excuse()
        c.waiting()
        #expect(c.count == 2, "the wait after a pause or a seek is the viewer's")
        c.playing()
        c.waiting()
        #expect(c.count == 3)
    }

    @Test func aRefusedTokenIsRenewedOnTheSameTunerNotReportedAsSignalLost() async {
        // The file player's new token on a 401 or 403, for Live TV.
        let rig = LiveRig(); await rig.start()
        rig.media.failed = true
        rig.media.failure = PlayerFailure(kind: .http, detail: "HTTP 403", httpStatus: 403)
        await rig.advance(500)
        #expect(rig.gateway.tokens == 2)
        #expect(rig.media.loads.count == 2)
        #expect(rig.media.loads.last?.path == rig.media.loads.first?.path)
        #expect(rig.media.loads.last?.query()?.contains("access_token=token-2") == true)
        #expect(rig.gateway.starts.count == 1)
        #expect(rig.controller.state.status != .error)
        #expect(rig.controller.state.message == "Reconnected at live TV.")

        // Refused again at once, past the recoveries: the signal is lost, as before.
        for _ in 0..<maxRecoveries {
            rig.media.failed = true
            rig.media.failure = PlayerFailure(kind: .http, detail: "HTTP 401", httpStatus: 401)
            await rig.advance(500)
        }
        #expect(rig.gateway.tokens == 1 + maxRecoveries)
        #expect(rig.controller.state.status == .error)
        #expect(rig.controller.state.stopReason == "signal_lost")
        await rig.finish()
    }

    @Test func nowPlayingAndTheLockScreenFollowTheChannel() async throws {
        // Live TV on the lock screen and in Control Center, as films are.
        let system = FakeSystem()
        let rig = LiveRig(system: system)
        await rig.start()
        rig.media.playing = true
        await rig.advance(500)
        #expect(system.opened == 1)
        let commands = try #require(system.commands)
        #expect(!commands.seeks, "nothing to skip or scrub on a live channel")
        let title = rig.repository.channels[0].title
        #expect(system.nowPlaying.last == NowPlayingInfo(title: title, subtitle: nil, durationMs: 0, positionMs: 0, playing: true, live: true))

        commands.pause()
        #expect(rig.controller.state.status == .paused)
        #expect(system.nowPlaying.last?.playing == false)
        commands.play()
        #expect(rig.controller.state.status == .playing)

        // A call pauses the channel; when it ends, the system says whether to carry on.
        commands.interruption(true, false)
        #expect(rig.controller.state.status == .paused)
        commands.interruption(false, true)
        #expect(rig.controller.state.status == .playing)
        // Headphones unplugged: paused, and a call ending doesn't start it.
        commands.routeLost()
        commands.interruption(false, true)
        #expect(rig.controller.state.status == .paused)
        #expect(rig.gateway.starts.count == 1, "the tuner is the same throughout")

        // Another channel keeps the one session; leaving the player closes it.
        rig.controller.start(.init(channel: rig.repository.channels[1])); await rig.settle()
        #expect(system.opened == 1)
        await rig.finish()
        #expect(system.closed == 1)
        #expect(system.nowPlaying.last?.playing == false)
    }

    @Test func aFailureThatIsntTheTokensStillLosesTheSignal() async {
        let rig = LiveRig(); await rig.start()
        rig.media.failed = true
        rig.media.failure = PlayerFailure(kind: .http, detail: "HTTP 404", httpStatus: 404)
        await rig.advance(500)
        #expect(rig.gateway.tokens == 1)
        #expect(rig.controller.state.status == .error)
        #expect(rig.controller.state.stopReason == "signal_lost")
        await rig.finish()
    }

    @Test func mediaTokenRenewsWithoutNewTuner() async {
        let rig = LiveRig(); rig.gateway.tokenExpiry = TestClock.wallStart.addingTimeInterval(65)
        await rig.start(); await rig.advance(10_000)
        // The token's 65 s are under the floor: the clocks may disagree, so it is trusted for the floor.
        #expect(rig.gateway.tokens == 1)
        await rig.advance(tokenMinLifetimeMs - tokenMarginMs - 10_000)
        #expect(rig.gateway.tokens == 2)
        #expect(rig.media.loads.count == 2)
        #expect(rig.gateway.starts.count == 1)
        await rig.finish()
    }
}

/// A change of channel while another channel's picture is on screen: the old
/// picture stays until the new one's first frame, Stay keeps the old channel,
/// and a change that fails offers it back. From API level 42 a change is one
/// start naming the session left, and the old channel plays on where the
/// server keeps it (`replacing`).
@Suite @MainActor
struct LiveChannelChangeTests {
    /// Channel one playing, its picture on screen, and the next session tuning for a while.
    private func playing(oneCall: Bool, keepsOld: Bool = true) async -> LiveRig {
        let rig = LiveRig(changes: true)
        rig.gateway.oneCall = oneCall
        rig.gateway.keepsOld = keepsOld
        await rig.start(0)
        #expect(rig.controller.state.status == .playing)
        #expect(rig.media.playing)
        rig.gateway.nextState = .starting
        rig.media.stops = 0
        return rig
    }

    // MARK: Subtitles (the iPhone's Live TV)

    private static let captions = LiveSubtitleTracks(known: true, captions: [LiveCaptionTrack(id: "cc1")], generated: true, audioLanguage: "en", shown: .captions("cc1"))
    private static let generated = LiveSubtitleTracks(known: true, generated: true, audioLanguage: "en", shown: .generated)

    @Test func untilAskedThePlayersSubtitlesStayTheSystems() async {
        // Apple TV's player asks for none: its captions are the system's to draw.
        let rig = await playing(oneCall: true)
        await rig.start(1)
        rig.gateway.nextState = .playing
        await rig.advance(1_000)
        #expect(rig.made.players.count == 1)
        rig.made.players.first?.firstFrameRendered = true
        await rig.advance(500)
        #expect(rig.media.subtitleChoices.isEmpty)
        #expect(rig.made.players.first?.subtitleChoices.isEmpty == true)
        await rig.finish()
    }

    @Test func theTracksAndLinesAreThePlayerOnScreens() async {
        let rig = LiveRig()
        rig.controller.showSubtitles(.best)
        await rig.start(0)
        #expect(rig.media.subtitleChoices.last == .best)
        rig.media.offer(Self.captions, lines: ["[KETTLE WHISTLES]"])
        #expect(rig.controller.state.subtitles == Self.captions)
        #expect(rig.controller.subtitleLines == ["[KETTLE WHISTLES]"])
        rig.controller.showSubtitles(.off)
        #expect(rig.media.subtitleChoices.last == .off)
        await rig.finish()
        #expect(rig.controller.subtitleLines.isEmpty)
    }

    @Test func aChangeGivesTheNextPlayerTheChoiceAndShowsItsSubtitlesWithItsPicture() async {
        let rig = await playing(oneCall: true)
        rig.controller.showSubtitles(.best)
        rig.media.offer(Self.captions, lines: ["Five minutes left."])
        await rig.start(1)
        // The old channel's last line goes as the change starts.
        #expect(rig.controller.subtitleLines.isEmpty)
        rig.gateway.nextState = .playing
        await rig.advance(1_000)
        let next = rig.made.players.first
        #expect(next?.subtitleChoices == [.best])
        // Behind the old picture, the new one's subtitles aren't shown yet.
        next?.offer(Self.generated, lines: ["Third down."])
        #expect(rig.controller.subtitleLines.isEmpty)
        #expect(rig.controller.state.subtitles.shown == nil)
        // Turned off meanwhile: the next player hears it; the old one keeps what it shows for Stay.
        rig.controller.showSubtitles(.off)
        #expect(next?.subtitleChoices.last == .off)
        #expect(rig.media.subtitleChoices == [.best])
        rig.controller.showSubtitles(.best)
        next?.firstFrameRendered = true
        await rig.advance(500)
        #expect(rig.controller.state.changingFrom == nil)
        #expect(rig.controller.state.subtitles == Self.generated)
        #expect(rig.controller.subtitleLines == ["Third down."])
        await rig.finish()
    }

    @Test func stayGoesBackToTheOldChannelsSubtitles() async {
        let rig = await playing(oneCall: true)
        rig.controller.showSubtitles(.best)
        rig.media.offer(Self.captions, lines: ["Five minutes left."])
        await rig.start(1)
        rig.gateway.nextState = .playing
        await rig.advance(1_000)
        #expect(rig.made.players.count == 1)
        rig.made.players.first?.offer(Self.generated, lines: ["Third down."])
        rig.controller.stay(); await rig.settle()
        #expect(rig.controller.state.subtitles == Self.captions)
        #expect(rig.controller.subtitleLines == ["Five minutes left."])
        await rig.finish()
    }

    @Test func belowLevel42AChangeStopsThenStartsAndHoldsTheLastFrame() async {
        let rig = await playing(oneCall: false)
        await rig.start(1)
        #expect(rig.gateway.calls == ["start:one", "stop:one", "start:two"], "today's two calls")
        let state = rig.controller.state
        #expect(state.status == .tuning)
        #expect(state.channel?.id == "two", "the new channel's banner at once")
        #expect(state.changingFrom?.id == "one")
        #expect(state.stillShowing == "Still showing 2.1 Cedar One")
        #expect(!rig.media.playing, "its session ended: the last frame stays")
        #expect(rig.media.stops == 0, "never cleared to black")
        await rig.finish()
    }

    @Test func theNewPictureLoadsSilentlyBehindTheOldAndTakesItsPlaceAtItsFirstFrame() async {
        let rig = await playing(oneCall: false)
        await rig.start(1)
        rig.gateway.nextState = .playing
        await rig.advance(1_000)
        let next = try? #require(rig.made.players.first)
        #expect(next?.loads.count == 1)
        #expect(next?.muted == true)
        #expect(rig.media.loads.count == 1, "the old player keeps its picture")
        #expect(rig.controller.state.status == .tuning, "Tuning until the new picture shows")
        #expect(rig.controller.state.changingFrom?.id == "one")
        next?.firstFrameRendered = true
        await rig.advance(500)
        #expect(rig.controller.state.changingFrom == nil)
        #expect(rig.controller.state.status == .playing)
        #expect(next?.muted == false)
        #expect(rig.media.stops == 1, "the old player goes once the new one shows")
        await rig.finish()
    }

    @Test func fromLevel42AChangeIsOneCallAndTheOldPictureKeepsPlaying() async {
        let rig = await playing(oneCall: true)
        await rig.start(1)
        #expect(rig.gateway.calls == ["start:one", "change:one", "start:two"], "no stop first")
        #expect(rig.media.playing, "the server kept it: it keeps moving")
        #expect(rig.controller.state.changingFrom?.id == "one")
        #expect(rig.gateway.sessions.count == 2)
        rig.gateway.nextState = .playing
        await rig.advance(1_000)
        rig.made.players.first?.firstFrameRendered = true
        await rig.advance(500)
        #expect(rig.controller.state.status == .playing)
        #expect(rig.controller.state.changingFrom == nil)
        #expect(!rig.gateway.calls.contains("stop:one"), "the server ends it once the new one is read")
        await rig.finish()
    }

    @Test func whenTheServerCantKeepTheOldOneItsLastFrameStays() async {
        let rig = await playing(oneCall: true, keepsOld: false)
        await rig.start(1)
        #expect(rig.gateway.calls == ["start:one", "change:one", "start:two"])
        #expect(!rig.media.playing)
        #expect(rig.media.stops == 0)
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
    }

    @Test func stayDuringAnOverlapStopsTheNewSessionAndKeepsTheOldPlaying() async {
        let rig = await playing(oneCall: true)
        await rig.start(1)
        rig.controller.stay(); await rig.settle()
        #expect(rig.gateway.calls.last == "stop:two")
        #expect(!rig.gateway.calls.contains("stop:one"))
        let state = rig.controller.state
        #expect(state.channel?.id == "one")
        #expect(state.status == .playing)
        #expect(state.changingFrom == nil)
        #expect(rig.media.playing)
        #expect(rig.gateway.starts.count == 2, "instant: nothing tuned again")
        let beats = rig.gateway.beats.count
        await rig.advance(10_000)
        #expect(rig.gateway.beats.count > beats, "the old session is heartbeated again")
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
        #expect(rig.gateway.calls.last == "stop:one")
    }

    @Test func pickingTheChannelStillOnScreenIsStay() async {
        let rig = await playing(oneCall: true)
        await rig.start(1)
        await rig.start(0)
        #expect(rig.controller.state.channel?.id == "one")
        #expect(rig.controller.state.changingFrom == nil)
        #expect(rig.gateway.starts.count == 2)
        await rig.finish()
    }

    @Test func stayBelowLevel42TunesTheOldChannelAgain() async {
        let rig = await playing(oneCall: false)
        await rig.start(1)
        rig.controller.stay(); await rig.settle()
        #expect(rig.gateway.calls == ["start:one", "stop:one", "start:two", "stop:two", "start:one"])
        #expect(rig.controller.state.channel?.id == "one")
        await rig.finish()
    }

    @Test func aSecondPickWhileTuningReplacesTheChangeAndKeepsTheOldPicture() async {
        let rig = await playing(oneCall: true)
        await rig.start(1)
        await rig.start(2)
        #expect(rig.gateway.calls == ["start:one", "change:one", "start:two", "change:two", "start:three"])
        #expect(rig.controller.state.changingFrom?.id == "one", "still showing the first")
        #expect(rig.media.playing)
        #expect(rig.gateway.sessions.count == 2, "never more than two")
        rig.controller.stay(); await rig.settle()
        #expect(rig.controller.state.channel?.id == "one")
        #expect(rig.gateway.sessions.count == 1)
        await rig.finish()
    }

    @Test func aChangeThatFailsDuringAnOverlapOffersTheOldChannelStillPlaying() async {
        let rig = await playing(oneCall: true)
        await rig.start(1)
        let id = rig.gateway.requestIDs.last!
        rig.gateway.sessions[id]?.state = .failed
        rig.gateway.sessions[id]?.reason = "no_signal"
        rig.gateway.nextState = .failed
        rig.gateway.terminalReason = "no_signal"
        await rig.advance(1_000)
        rig.gateway.terminalReason = nil; rig.gateway.nextState = .playing
        let state = rig.controller.state
        #expect(state.status == .playing)
        #expect(state.channel?.id == "one")
        let failed = state.failedChange
        #expect(failed?.channel.id == "two")
        #expect(failed?.back.id == "one")
        #expect(failed?.backPlaying == true)
        #expect(failed?.title == "No signal on 5.1")
        #expect(failed?.backTitle == "Back to 2.1 Cedar One")
        #expect(failed?.tryAgainTitle == "Try 5.1 again")
        #expect(rig.media.playing)
        rig.controller.dismissFailedChange()
        #expect(rig.controller.state.failedChange == nil)
        await rig.finish()
    }

    @Test func aChangeThatFailsWithoutAnOverlapOffersBackAsATune() async {
        let rig = await playing(oneCall: false)
        rig.gateway.failure = LiveTVError(reason: "no_signal")
        await rig.start(1)
        let state = rig.controller.state
        #expect(state.status == .error)
        #expect(state.stopReason == "no_signal")
        #expect(state.failedChange?.back.id == "one")
        #expect(state.failedChange?.backPlaying == false)
        #expect(state.failedChange?.message == "The tuner couldn’t pick up this channel.")
        rig.gateway.failure = nil
        rig.controller.start(.init(channel: rig.repository.channels[0])); await rig.settle()
        #expect(rig.controller.state.failedChange == nil)
        #expect(rig.gateway.calls.suffix(1) == ["start:one"])
        await rig.finish()
    }

    @Test func aFailedOneCallStartAsksWhetherTheOldChannelPlaysOn() async {
        let rig = await playing(oneCall: true)
        rig.gateway.failure = LiveTVError(reason: "tuners_busy")
        await rig.start(1)
        #expect(rig.controller.state.status == .playing, "the server kept it: it plays on")
        #expect(rig.controller.state.failedChange?.backPlaying == true)
        #expect(rig.controller.state.failedChange?.title == "No tuner is free")
        await rig.finish()
    }

    @Test func leavingDuringAnOverlapStopsBothSessions() async {
        let rig = await playing(oneCall: true)
        await rig.start(1)
        await rig.finish()
        #expect(rig.gateway.calls.contains("stop:two"))
        #expect(rig.gateway.calls.contains("stop:one"))
        #expect(rig.gateway.sessions.isEmpty)
    }

    @Test func theOldPlayersFailureDuringAChangeIsNobodysConcern() async {
        let rig = await playing(oneCall: false)
        await rig.start(1)
        rig.media.failed = true
        await rig.advance(1_000)
        #expect(rig.controller.state.status == .tuning)
        #expect(rig.controller.state.failedChange == nil)
        await rig.finish()
    }
}

/// What a channel's player tells the server's log (``PlayerLog``), with its heartbeats.
@Suite @MainActor
struct LivePlayerLogTests {
    private let fault = PlayerFault(code: "CoreMediaErrorDomain -12938", message: "HTTP 404: File Not Found")

    /// Channel one playing for 30 s, its server asking since the first heartbeat unless told otherwise.
    private func watching(asks: Bool = true, changes: Bool = false, oneCall: Bool = true) async -> LiveRig {
        let rig = LiveRig(changes: changes)
        rig.gateway.wants = asks
        rig.gateway.oneCall = oneCall
        await rig.start()
        rig.media.firstFrameRendered = true
        for _ in 0..<3 { await rig.advance(10_000) }
        rig.gateway.events = []; rig.gateway.measurements = []; rig.gateway.calls = []
        return rig
    }

    /// Everything told to the server's log for `channel`, without the lists that were empty.
    private func told(_ rig: LiveRig, _ channel: String = "one") -> [PlayerLogEvent] {
        rig.gateway.events.filter { $0.channel == channel }.flatMap { $0.told ?? [] }
    }

    /// The picture stands still for `ms`.
    private func wait(_ rig: LiveRig, _ ms: Int) async {
        rig.media.stalled = true
        rig.clock.elapsedMs += ms
        rig.media.stalled = false
    }

    @Test func whileNobodyAsksNothingIsSentAndNobodyListens() async {
        let rig = await watching(asks: false)
        rig.controller.goLive(); await rig.settle()
        await wait(rig, 3_000)
        await rig.advance(10_000)
        rig.media.failed = true
        rig.media.failure = PlayerFailure(kind: .other, detail: "gone", fault: fault)
        await rig.advance(500)
        #expect(rig.controller.state.status == .error)
        #expect(!rig.gateway.events.isEmpty)
        #expect(rig.gateway.events.allSatisfy { $0.told == nil })
        #expect(rig.media.listened == 0)
        await rig.finish()
    }

    @Test func atAFixedQualityTheyGoWithoutAMeasurement() async {
        let rig = LiveRig(); rig.gateway.wants = true
        await rig.start()
        rig.clock.elapsedMs += 1_500
        rig.media.firstFrameRendered = true
        await rig.advance(500)
        await rig.advance(8_000)
        #expect(rig.controller.state.quality == .p1080)
        // The first heartbeat can't know; its answer asks, and the next tells how it began.
        #expect(rig.gateway.events.map(\.told) == [nil])
        await rig.advance(2_000)
        await rig.advance(8_000)
        #expect(rig.gateway.events.map(\.told) == [nil, [PlayerLogEvent(.started, agoMs: 18_000, tookMs: 2_000)]])
        await rig.advance(10_000)
        #expect(rig.gateway.events.last?.told == [])
        #expect(rig.gateway.measurements.allSatisfy { $0 == nil })
        await rig.finish()
    }

    @Test func aWaitAndGoingBackToLiveAreTold() async {
        let rig = await watching()
        await wait(rig, 1_200)
        rig.media.position = 20
        rig.controller.goLive(); await rig.settle()
        // Already there: it goes nowhere.
        rig.clock.elapsedMs += 5_000
        rig.controller.goLive(); await rig.settle()
        await rig.advance(10_000)
        let events = told(rig)
        #expect(events.map(\.kind) == [.waited, .jumped])
        #expect(events.first?.tookMs == 1_200)
        // A channel has no places.
        #expect(events.allSatisfy { $0.positionMs == nil && $0.toMs == nil })
        await rig.finish()
    }

    @Test func aPauseIsNoWait() async {
        let rig = await watching()
        rig.media.stalled = true
        rig.clock.elapsedMs += 2_000
        rig.controller.pause()
        rig.media.stalled = false
        rig.clock.elapsedMs += 60_000
        rig.controller.play()
        await rig.advance(500)
        await rig.advance(10_000)
        #expect(told(rig).map(\.tookMs) == [2_000])
        await rig.finish()
    }

    /// The system paused the player (a call, a lost route); the engine finds out with its next tick.
    @Test func aPauseOfTheSystemsIsNoWaitEither() async {
        let rig = await watching()
        rig.media.playing = false
        rig.media.listener?.changed()
        await rig.advance(500)
        #expect(rig.controller.state.status == .paused)
        await rig.advance(10_000)
        #expect(rig.gateway.events.last?.told == [])
        #expect(told(rig).isEmpty)
        await rig.finish()
    }

    @Test func playAfterAPauseThatPassedTheBufferIsAJumpToLive() async {
        let rig = await watching()
        rig.controller.pause(); await rig.settle()
        rig.clock.elapsedMs += rig.controller.state.bufferSeconds * 1000
        rig.media.position = 20
        rig.controller.play(); await rig.settle()
        await rig.advance(500); await rig.advance(10_000)
        #expect(told(rig).map(\.kind) == [.jumped])
        await rig.finish()
    }

    @Test func aChannelPausedBeforeItsFirstPictureIsntTimed() async {
        let rig = LiveRig(); rig.gateway.wants = true
        await rig.start()
        rig.controller.pause(); await rig.settle()
        await rig.advance(20_000)
        rig.controller.play(); await rig.settle()
        rig.media.firstFrameRendered = true
        await rig.advance(500); await rig.advance(10_000); await rig.advance(10_000)
        #expect(rig.gateway.events.last?.told == [])
        #expect(told(rig).filter { $0.kind == .started }.isEmpty)
        await rig.finish()
    }

    @Test func aWaitTheAskFindsUnderWayIsntTold() async {
        let rig = await watching(asks: false)
        rig.media.stalled = true
        rig.gateway.wants = true
        await rig.advance(10_000)
        await rig.advance(2_000); await rig.advance(2_000)
        rig.media.stalled = false
        await rig.advance(6_000); await rig.advance(10_000)
        #expect(rig.gateway.events.last?.told == [])
        #expect(told(rig).isEmpty)
        await rig.finish()
    }

    @Test func onlyAHeartbeatsAnswerAsksOrStopsAsking() async {
        let rig = LiveRig(); rig.gateway.startWants = true
        await rig.start()
        #expect(rig.media.listened == 0)
        await rig.advance(10_000); await rig.advance(10_000)
        #expect(rig.gateway.events.allSatisfy { $0.told == nil })
        // Asked by a heartbeat: the next channel's start says nothing of it, and the ask goes on.
        rig.gateway.startWants = false; rig.gateway.wants = true
        await rig.advance(10_000)
        rig.gateway.events = []
        await rig.start(1); await rig.advance(10_000)
        #expect(rig.gateway.events.last.map { $0.channel == "two" && $0.told != nil } == true)
        await rig.finish()
    }

    @Test func whenAnAnswerNoLongerAsksItStopsAndNobodyListens() async {
        let rig = await watching()
        #expect(rig.media.listener != nil)
        rig.gateway.wants = false
        await rig.advance(10_000)
        #expect(rig.gateway.events.last?.told == [])
        #expect(rig.media.listener == nil)
        await rig.advance(10_000)
        #expect(rig.gateway.events.last.map { $0.told == nil } == true)
        await rig.finish()
    }

    @Test func aFailedHeartbeatsEventsGoLaterAndTheNextGoesWithout() async {
        let rig = await watching()
        await wait(rig, 1_200)
        rig.gateway.heartbeatFailure = APIError(status: 422, message: "Unprocessable")
        await rig.advance(10_000)
        rig.gateway.heartbeatFailure = nil
        await rig.advance(10_000); await rig.advance(10_000)
        let events = rig.gateway.events.map(\.told)
        #expect(events.map { $0?.map(\.kind) } == [[.waited], nil, [.waited]])
        #expect(events.last??.first?.agoMs == 30_000)
        await rig.finish()
    }

    @Test func aTokenThatFailsAfterTheAnswerIsNoFailedHeartbeat() async {
        let rig = LiveRig(); rig.gateway.wants = true
        rig.gateway.tokenExpiry = TestClock.wallStart
        await rig.start()
        rig.gateway.tokenFailure = APIError(status: 500, message: "Try again.")
        await rig.advance(tokenMinLifetimeMs)
        #expect(rig.gateway.tokens == 2)
        rig.gateway.events = []
        await rig.advance(10_000)
        #expect(rig.gateway.events.first.map { $0.told != nil } == true)
        await rig.finish()
    }

    // MARK: Another channel

    /// The session left is gone, so a heartbeat to it is refused: that is no
    /// refusal of events, and an error in the next channel's first seconds is still told.
    @Test func aHeartbeatToTheChannelLeftThatFailsLeavesTheNextOnesAsk() async {
        for underWay in [false, true] {
            let rig = await watching(oneCall: false)
            rig.gateway.heartbeatFailure = APIError(status: 404, message: "Not found.")
            if underWay {
                rig.gateway.holdHeartbeat = true
                await rig.advance(10_000)
                await rig.start(1)
                rig.gateway.answerHeartbeats()
                await rig.settle()
            } else {
                // The heartbeat the change itself sends, with what was left to tell.
                await wait(rig, 1_200)
                await rig.start(1)
                #expect(rig.gateway.calls.contains("events:one"))
            }
            rig.gateway.heartbeatFailure = nil
            #expect(!rig.gateway.events.contains { $0.channel == "two" })
            await fail(rig)
            #expect(rig.gateway.events.filter { $0.channel == "two" }.count == 1)
            #expect(told(rig, "two").map(\.kind) == [.error])
            #expect(told(rig, "two").map(\.recovered) == [false])
            await rig.finish()
        }
    }

    /// The new channel loads into the player on screen, as that is the one the other screen shows.
    @Test func aChannelChangedOverAirPlayIsListenedTo() async {
        let rig = await watching(changes: true)
        rig.media.externalPlayback = true
        await rig.start(1)
        #expect(rig.made.players.isEmpty)
        rig.media.firstFrameRendered = true
        await rig.advance(500)
        await wait(rig, 5_000)
        rig.media.listener?.retried(fault)
        await rig.advance(10_000)
        #expect(told(rig, "two").map(\.kind) == [.started, .waited, .error])
        await rig.finish()
        #expect(rig.media.listener == nil)
    }

    @Test func aChangeOfChannelNeverWaitsForWhatIsTold() async {
        let rig = await watching(oneCall: false)
        await wait(rig, 1_200)
        rig.gateway.holdTold = true
        await rig.start(1)
        #expect(rig.gateway.calls == ["events:one", "stop:one", "start:two"])
        rig.gateway.answerHeartbeats()
        await rig.finish()
    }

    @Test func anotherChannelAtAnotherQualityIsNoChangeOfQuality() async {
        let rig = await watching()
        rig.controller.start(.init(channel: rig.repository.channels[1], quality: .p480)); await rig.settle()
        await rig.advance(10_000); await rig.advance(10_000)
        #expect(rig.controller.state.quality == .p480)
        #expect(!rig.gateway.events.flatMap { $0.told ?? [] }.contains { $0.kind == .quality })
        await rig.finish()
    }

    @Test func stayingTellsWhatTheNewChannelSaw() async {
        let rig = await watching(changes: true)
        await rig.start(1); await rig.advance(1_000)
        rig.made.players.first?.listener?.retried(fault)
        rig.controller.stay(); await rig.settle()
        #expect(told(rig, "two").map(\.code) == [fault.code])
        #expect(told(rig).isEmpty)
        await rig.finish()
    }

    @Test func aStartThatFailsDropsTheAsk() async {
        let rig = await watching()
        rig.gateway.failure = LiveTVError(reason: "no_tuner")
        rig.controller.selectQuality(.p480); await rig.settle()
        #expect(rig.controller.state.status == .error)
        #expect(rig.media.listener == nil)
        rig.gateway.failure = nil; rig.gateway.wants = false; rig.gateway.events = []
        await rig.start(); await rig.advance(10_000)
        #expect(!rig.gateway.events.isEmpty)
        #expect(rig.gateway.events.allSatisfy { $0.told == nil })
        await rig.finish()
    }

    @Test func theNextChannelIsAskedStillAndTheLastOnesEventsGoToIt() async {
        let rig = await watching(oneCall: false)
        await wait(rig, 1_200)
        await rig.start(1)
        // Told of the channel left, with nothing waiting for it.
        #expect(rig.gateway.calls.contains("events:one"))
        #expect(told(rig).map(\.kind) == [.waited])
        rig.media.firstFrameRendered = true
        await rig.advance(500); await rig.advance(10_000)
        #expect(rig.gateway.events.first { $0.channel == "two" }.map { $0.told != nil } == true)
        #expect(told(rig, "two").map(\.kind) == [.started])
        await rig.finish()
    }

    @Test func aChangeWithNothingToTellSendsNoHeartbeatOfItsOwn() async {
        let rig = await watching(oneCall: false)
        await rig.start(1)
        #expect(!rig.gateway.events.contains { $0.channel == "one" })
        await rig.finish()
    }

    @Test func aChangeListensToTheNewPlayerAndStayToTheOldAgain() async {
        let rig = await watching(changes: true)
        rig.gateway.nextState = .starting
        await rig.start(1)
        #expect(rig.media.listener == nil, "nobody asks how the channel left plays")
        rig.gateway.nextState = .playing
        await rig.advance(1_000)
        let next = rig.made.players.first
        #expect(next?.listener != nil)
        rig.controller.stay(); await rig.settle()
        #expect(next?.listener == nil)
        #expect(rig.media.listener != nil)
        await wait(rig, 700)
        await rig.advance(10_000)
        // The ask went with it, and its picture was on all along.
        #expect(told(rig).map(\.kind) == [.waited])
        await rig.finish()
        #expect(rig.media.listener == nil)
    }

    @Test func theNewChannelsFirstPictureIsTimedFromThePick() async {
        let rig = await watching(changes: true)
        rig.gateway.nextState = .starting
        await rig.start(1)
        rig.gateway.nextState = .playing
        await rig.advance(1_000)
        rig.made.players.first?.firstFrameRendered = true
        await rig.advance(500); await rig.advance(10_000)
        #expect(told(rig, "two").map(\.tookMs) == [1_500])
        #expect(rig.made.players.first?.listener != nil)
        await rig.finish()
    }

    @Test func leavingLiveTVDropsTheAskAndGivesTheTunerBackAtOnce() async {
        let rig = await watching()
        await wait(rig, 1_200)
        rig.controller.stop(); await rig.settle()
        #expect(rig.gateway.calls == ["stop:one"], "nothing more is told")
        #expect(rig.media.listener == nil)
        rig.gateway.wants = false
        await rig.start(1); await rig.advance(10_000)
        #expect(rig.gateway.events.allSatisfy { $0.told == nil })
        await rig.finish()
    }

    // MARK: Errors

    private func fail(_ rig: LiveRig) async {
        rig.media.failed = true
        rig.media.failure = PlayerFailure(kind: .http, detail: "HTTP 404", httpStatus: 404, fault: fault)
        await rig.advance(500)
    }

    @Test func aFailedChannelTellsItsErrorBeforeItsTunerGoesBack() async {
        let rig = await watching()
        rig.media.stalled = true
        rig.clock.elapsedMs += 5_500
        await fail(rig)
        await rig.settle { rig.gateway.calls.contains("stop:one") }
        #expect(rig.gateway.calls == ["events:one", "stop:one"])
        #expect(told(rig) == [PlayerLogEvent(.waited, tookMs: 6_000), PlayerLogEvent(.error, code: fault.code, message: fault.message, recovered: false)])
        #expect(rig.controller.state.status == .error)
        // The ask ended with it.
        rig.gateway.wants = false; rig.gateway.events = []
        await rig.start(1); await rig.advance(10_000)
        #expect(rig.gateway.events.allSatisfy { $0.told == nil })
        await rig.finish()
    }

    @Test func aFailedChannelsTunerWaitsOneSecondAtMost() async {
        let rig = await watching()
        rig.gateway.holdHeartbeat = true
        await fail(rig)
        #expect(rig.gateway.calls == ["events:one"])
        await rig.advance(999)
        #expect(rig.gateway.calls == ["events:one"])
        await rig.advance(1)
        await rig.settle { rig.gateway.calls.contains("stop:one") }
        #expect(rig.gateway.calls == ["events:one", "stop:one"])
        rig.gateway.answerHeartbeats()
        await rig.finish()
    }

    /// The new channel of a change, and one the server ends, as the one on screen that fails.
    @Test func everyChannelAnErrorOrTheServerEndsTellsItBeforeItsTunerGoesBack() async {
        let changed = await watching(changes: true)
        await changed.start(1); await changed.advance(1_000)
        changed.gateway.calls = []
        changed.gateway.holdTold = true
        changed.made.players.first?.failure = PlayerFailure(kind: .http, detail: "HTTP 404", httpStatus: 404, fault: fault)
        changed.made.players.first?.failed = true
        await changed.advance(500)
        #expect(changed.controller.state.failedChange != nil)
        await toldFirst(changed, "two")

        let ended = await watching()
        ended.gateway.holdTold = true
        ended.media.stalled = true
        ended.gateway.terminalReason = "recording"
        await ended.advance(10_000)
        await toldFirst(ended, "one")
    }

    /// The tuner waits for what `channel` tells, for one second at most.
    private func toldFirst(_ rig: LiveRig, _ channel: String) async {
        #expect(rig.gateway.calls == ["events:\(channel)"])
        await rig.clock.advance(by: 1_000) { await rig.settle { rig.gateway.calls.contains("stop:\(channel)") } }
        #expect(rig.gateway.calls.prefix(2) == ["events:\(channel)", "stop:\(channel)"])
        rig.gateway.answerHeartbeats()
        await rig.finish()
    }

    /// Nobody was watching: nothing failed, so nothing is waited for or told.
    @Test func aChannelThatEndsByItselfGivesItsTunerBackAtOnce() async {
        let rig = await watching()
        await wait(rig, 1_200)
        rig.gateway.holdTold = true
        rig.controller.answerStillWatching(keepWatching: false); await rig.settle()
        #expect(rig.gateway.calls == ["stop:one"])
        await rig.finish()
    }

    /// The lease goes by what somebody does and whether they paused, and the last heartbeat is nobody's doing.
    @Test func theLastHeartbeatIsNoTouchAndSaysWhetherItIsPaused() async {
        for paused in [false, true] {
            let rig = await watching()
            if paused { rig.controller.pause(); await rig.settle() }
            rig.controller.noteUserInput()
            await fail(rig)
            #expect(told(rig).map(\.recovered) == [false])
            #expect(rig.gateway.beats.last?.interacted == false)
            #expect(rig.gateway.beats.last?.paused == paused)
            await rig.finish()
        }
    }

    @Test func aRefusedTokenThatCantBeRenewedStopsPlaybackOnThatError() async {
        let rig = await watching()
        rig.gateway.tokenFailure = APIError(status: 500, message: "Try again.")
        rig.media.failed = true
        rig.media.failure = PlayerFailure(kind: .http, detail: "HTTP 403", httpStatus: 403, fault: fault)
        await rig.advance(500)
        await rig.settle { rig.gateway.calls.contains("stop:one") }
        #expect(rig.controller.state.status == .error)
        #expect(told(rig).map(\.recovered) == [false])
        await rig.finish()
    }

    /// The player says it stands still as it fails: that is its error, and no wait.
    @Test func noWaitBeginsAsAChannelFails() async {
        let rig = await watching()
        rig.media.failed = true
        rig.media.failure = PlayerFailure(kind: .http, detail: "HTTP 404", httpStatus: 404, fault: fault)
        rig.media.stalled = true
        await rig.advance(500)
        #expect(told(rig).map(\.kind) == [.error])
        await rig.finish()
    }

    @Test func leavingMeanwhileGivesTheTunerBackAtOnce() async {
        let rig = await watching()
        rig.gateway.holdHeartbeat = true
        await fail(rig)
        #expect(rig.gateway.calls == ["events:one"])
        rig.controller.stop()
        await rig.settle { rig.gateway.calls.contains("stop:one") }
        #expect(rig.gateway.calls == ["events:one", "stop:one"])
        rig.gateway.answerHeartbeats()
        await rig.finish()
    }

    @Test func aFailureWithNothingAskedWaitsForNothing() async {
        let rig = await watching(asks: false)
        await fail(rig)
        #expect(rig.gateway.calls == ["stop:one"])
        await rig.finish()
    }

    @Test func aSessionTheServerEndsTellsWhatWasLeft() async {
        let rig = await watching()
        rig.media.stalled = true
        rig.gateway.terminalReason = "recording"
        await rig.advance(10_000)
        await rig.settle { rig.gateway.calls.contains("stop:one") }
        #expect(told(rig).map(\.kind) == [.waited])
        #expect(rig.gateway.calls == ["events:one", "stop:one"])
        await rig.finish()
    }

    @Test func anErrorThePlayerTriesAgainAfterIsToldOnce() async {
        let rig = await watching()
        for _ in 0..<5 { rig.media.listener?.retried(fault) }
        await rig.advance(10_000)
        rig.media.listener?.retried(fault)
        await rig.advance(10_000)
        #expect(told(rig).map(\.code) == [fault.code])
        #expect(told(rig).first.map { $0.recovered == nil } == true)
        await rig.finish()
    }

    @Test func aRefusedTokensErrorIsGotPastOnceTheNewOnePlays() async {
        let rig = await watching()
        rig.media.failed = true
        rig.media.failure = PlayerFailure(kind: .http, detail: "HTTP 403", httpStatus: 403, fault: PlayerFault(code: "CoreMediaErrorDomain -12660", message: "HTTP 403: Forbidden"))
        await rig.advance(500)
        #expect(rig.media.loads.count == 2)
        await rig.advance(2_000)
        await rig.advance(10_000)
        #expect(told(rig).first?.recovered == true)
        #expect(told(rig).map(\.kind) == [.error, .waited])
        await rig.finish()
    }

    @Test func aChannelThatFailsBehindTheOldPictureTellsItsOwnServerAndTheOldOneIsAskedAfresh() async {
        let rig = await watching(changes: true)
        rig.gateway.nextState = .starting
        await rig.start(1)
        rig.gateway.nextState = .playing
        await rig.advance(1_000)
        let next = rig.made.players.first
        next?.failure = PlayerFailure(kind: .http, detail: "HTTP 404", httpStatus: 404, fault: fault)
        next?.failed = true
        await rig.advance(500)
        await rig.settle { rig.gateway.calls.contains("stop:two") }
        #expect(told(rig, "two").map(\.recovered) == [false])
        let calls = rig.gateway.calls
        #expect(calls.firstIndex(of: "events:two").flatMap { events in calls.firstIndex(of: "stop:two").map { events < $0 } } == true)
        // The channel picked next follows a failure: its first heartbeat asks, as any play's does.
        rig.gateway.events = []
        await rig.start(2); await rig.advance(1_000); await rig.advance(10_000)
        #expect(rig.gateway.events.first { $0.channel == "three" }.map { $0.told == nil } == true)
        await rig.finish()
    }

    // MARK: Quality and subtitles

    @Test func anotherQualityIsTheFirstEventOfItsSessionAndSaysWhoChoseIt() async {
        let rig = await watching()
        rig.controller.selectQuality(.p480); await rig.settle()
        await rig.advance(10_000)
        #expect(told(rig).first { $0.kind == .quality } == PlayerLogEvent(.quality, agoMs: 10_000, from: "1080p", to: "480p", why: "picked in the player"))
        await rig.finish()

        // Mobile data chose this one.
        let path = MutableLivePath()
        let away = LiveRig(cellular: { path.cellular }); away.gateway.wants = true
        await away.start(); await away.advance(10_000)
        path.cellular = true
        await away.advance(500); await away.advance(10_000)
        #expect(told(away).first { $0.kind == .quality }.map { [$0.from, $0.to, $0.why] } == ["1080p", "720p", nil])
        await away.finish()
    }

    @Test func automaticsStepIsToldInTheMenusNames() async throws {
        let rig = LiveRig(); rig.repository.capabilities?.automatic = true
        rig.gateway.wants = true
        rig.controller.start(.init(channel: rig.repository.channels[0], quality: .auto)); await rig.settle()
        rig.media.firstFrameRendered = true
        await rig.advance(500); await rig.advance(10_000)
        rig.gateway.events = []
        var lower = try #require(rig.gateway.sessions[rig.gateway.requestIDs[0]])
        for output in ["480", "original", "original", "something newer"] {
            lower.actualOutput = output; lower.actualQuality = LiveQuality(rawValue: output)
            rig.gateway.nextReply = lower
            await rig.advance(10_000)
        }
        await rig.advance(10_000)
        #expect(told(rig).filter { $0.kind == .quality }.map { [$0.from, $0.to] } == [["1080p", "480p"], ["480p", "Original"]])
        #expect(rig.gateway.measurements.last.map { $0 != nil } == true, "beside the measurement, which goes as ever")
        await rig.finish()
    }

    /// A new output that doesn't play: the one before is loaded again.
    @Test func automaticsOutputThatFailsIsAnErrorTheAppLoadsAgainAfter() async throws {
        let rig = LiveRig(); rig.repository.capabilities?.automatic = true
        rig.gateway.wants = true
        rig.controller.start(.init(channel: rig.repository.channels[0], quality: .auto)); await rig.settle()
        rig.media.firstFrameRendered = true
        await rig.advance(500); await rig.advance(10_000)
        rig.gateway.events = []
        var proposal = try #require(rig.gateway.sessions[rig.gateway.requestIDs[0]])
        proposal.directive = .init(generation: 1, url: URL(string: "http://localhost:28281/hls/g1.m3u8"), reason: "bandwidth")
        rig.gateway.nextReply = proposal
        await rig.advance(10_000)
        #expect(rig.media.loads.count == 2)
        rig.media.failed = true
        rig.media.failure = PlayerFailure(kind: .http, detail: "HTTP 404", httpStatus: 404, fault: fault)
        await rig.advance(500)
        #expect(rig.media.loads.count == 3)
        await rig.advance(2_000); await rig.advance(10_000)
        let errors = told(rig).filter { $0.kind == .error }
        #expect(errors.map(\.code) == [fault.code])
        #expect(errors.allSatisfy { $0.recovered != false })
        await rig.finish()
    }

    /// The subtitles take a moment to be known, and another to show: neither is "off", nor a change.
    @Test func subtitlesArentToldBeforeThePlayerShowsWhatItWasAsked() async {
        let rig = LiveRig(); rig.gateway.wants = true
        rig.controller.showSubtitles(.best)
        await rig.start()
        rig.media.firstFrameRendered = true
        await rig.advance(10_000)
        #expect(rig.media.listener != nil)
        let captions = [LiveCaptionTrack(id: "cc1")]
        rig.media.offer(LiveSubtitleTracks(known: true, captions: captions), lines: [])
        rig.media.offer(LiveSubtitleTracks(known: true, captions: captions, shown: .captions("cc1")), lines: [])
        await rig.advance(10_000); await rig.advance(10_000)
        #expect(told(rig).filter { $0.kind == .track }.isEmpty)
        await rig.finish()
    }

    @Test func subtitlesPickedAreToldInTheListsWords() async {
        let rig = LiveRig(); rig.gateway.wants = true
        rig.controller.showSubtitles(.off)
        await rig.start()
        rig.media.firstFrameRendered = true
        rig.media.offer(LiveSubtitleTracks(known: true, captions: [LiveCaptionTrack(id: "cc1")]), lines: [])
        await rig.advance(10_000); await rig.advance(10_000)
        rig.controller.showSubtitles(.best)
        rig.media.offer(LiveSubtitleTracks(known: true, captions: [LiveCaptionTrack(id: "cc1")], shown: .captions("cc1")), lines: [])
        rig.media.offer(rig.media.subtitles, lines: ["[KETTLE WHISTLES]"])
        await rig.advance(10_000)
        #expect(told(rig).filter { $0.kind == .track } == [PlayerLogEvent(.track, agoMs: 10_000, to: "Captions", track: .subtitles)])
        await rig.finish()
    }
}
