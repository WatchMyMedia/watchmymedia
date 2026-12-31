import AVFoundation
import Foundation
import WMMModel
#if os(tvOS)
import AVKit
#endif

/// ``MediaPlayer`` on AVPlayer, the one the app plays with. AirPlay is on
/// (`allowsExternalPlayback`), and the item's subtitle renditions stay off,
/// since the app draws its own cues. The one it selects is the system's
/// generated option (iOS and tvOS 27), read through a legible output that
/// keeps the system from drawing it, so its cues are drawn as the app's. An event playlist, which AVPlayer would
/// start at its live edge, and a resumed play start with a seek to their
/// position before playing. A pause the system makes (a call, a lost route,
/// the app in the background) shows as ``playWhenReady`` turning false, and a
/// play it starts as it turning true, from when it waits for the stream.
/// The access log gives the link estimate for Automatic quality, for HLS.
/// A direct-play file starts on the source's audio option: playing waits
/// until it is selected, so the first frame has the right track.
@MainActor
public final class AVMediaPlayer: MediaPlayer {
    public let player: AVPlayer
    public var avPlayer: AVPlayer? { player }
    public private(set) var playWhenReady = false

    /// The item, its first frame and its transfers, as the Live TV player has them.
    let core: PlayerCore
    private var listener: MediaPlayerListener?
    private var item: AVPlayerItem? { core.item }
    /// Counts loads, so a callback for an item since replaced is ignored.
    private var loads = 0
    private var itemObservations: [NSKeyValueObservation] = []
    private var itemNotifications: [NSObjectProtocol] = []
    private var playerObservations: [NSKeyValueObservation] = []
    private var timeObserver: Any?
    private var selectionTask: Task<Void, Never>?
    private var audioGroup: AVMediaSelectionGroup?
    /// Player time to seek to once the item is ready, before playing.
    private var pendingStartMs: Int?
    /// Counts start seeks, so one that a newer start seek of ours replaced is
    /// told apart from one a seek made elsewhere cut short (tests read it).
    private(set) var startSeeks = 0
    /// The source's audio option isn't selected yet: nothing plays until it is.
    private var awaitingAudio = false
    private var ended = false
    private var failed = false
    /// The item has an access log entry (AVPlayerItemNewAccessLogEntry).
    private var logged = false
    private var hls = false
    private var loadedAtPositionMs = 0
    /// Where the player last jumped to or stopped to wait, until it plays from there.
    /// AVPlayer forgets a skip it never got to as it fails, and says where it was before.
    private var headedMs: Int?
    /// The AVPlayer's own time (tests say what it falls back to).
    var playerTime: @MainActor () -> CMTime
    /// What the system shows about the item, kept so a new name or picture replaces only its part.
    private var named: (title: String, subtitle: String?, details: ItemDetails) = ("", nil, ItemDetails())
    public private(set) var generatedSubtitles = GeneratedSubtitleOffer.none
    public private(set) var generatedCue: SubtitleCue?
    /// The generated subtitles are wanted for this item: shown once offered.
    private var showsGenerated = false
    private var legibleGroup: AVMediaSelectionGroup?
    /// The item's selection groups have loaded (``legibleGroup`` is nil when it has none).
    private var tracksKnown = false
    private var generatedOption: AVMediaSelectionOption?
    private var legibleOutput: AVPlayerItemLegibleOutput?
    private let legibleReader = LegibleReader()

    /// - Parameter userAgent: the app's, for the media requests; nil leaves AVFoundation's.
    public init(userAgent: String? = nil) {
        core = PlayerCore(userAgent: userAgent)
        let player = core.player
        self.player = player
        playerTime = { player.currentTime() }
        player.allowsExternalPlayback = true
        #if os(iOS)
        // With the screen mirrored to an Apple TV, send it the video rather than a picture of the phone.
        player.usesExternalPlaybackWhileExternalScreenIsActive = true
        #endif
        // Only the app's own cues show: no rendition picked from the system's caption settings.
        player.appliesMediaSelectionCriteriaAutomatically = false
        playerObservations.append(player.observe(\.timeControlStatus) { [weak self] _, _ in
            onMain { self?.timeControlChanged() }
        })
        playerObservations.append(player.observe(\.isExternalPlaybackActive) { [weak self] _, _ in
            onMain { self?.listener?.changed() }
        })
        timeObserver = player.addPeriodicTimeObserver(forInterval: CMTime(value: 1, timescale: 10), queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.checkArrival()
                self?.checkFirstFrame()
                self?.listener?.time()
            }
        }
    }

    public var phase: PlayerPhase {
        guard let item, !failed else { return .idle }
        if ended { return .ended }
        if item.status != .readyToPlay || pendingStartMs != nil || awaitingAudio { return .buffering }
        return player.timeControlStatus == .waitingToPlayAtSpecifiedRate ? .buffering : .ready
    }

    public var externalPlaybackActive: Bool { player.isExternalPlaybackActive }

    /// HLS: the rate of the segment downloads since the last read, from the
    /// access log's bytes and seconds of transfer. Its observed bitrate
    /// averages over the whole item, so it lags a link that just slowed; it
    /// is the answer only until there is a second of transfer to measure.
    /// A file: nil. The log counts a slowed progressive download at a
    /// fraction of the time it takes (a direct play capped at 2 Mbps read
    /// 22–43 Mbps either way), so the server works the link out from the
    /// buffer instead.
    public var throughputBps: Int? {
        guard hls, logged, let last = core.readAccessLog()?.last else { return nil }
        return core.measuredBps ?? Self.bitsPerSecond(last.observedBitrate)
    }

    public var transfer: MediaTransfer? {
        _ = throughputBps // Poll the current item's completed access-log transfers.
        return core.measuredTransfer
    }

    public var positionMs: Int {
        if let pendingStartMs { return pendingStartMs }
        if failed, let headedMs { return headedMs }
        return Self.ms(playerTime()) ?? 0
    }

    public var bufferedPositionMs: Int {
        let now = positionMs
        guard let item, pendingStartMs == nil else { return now }
        let ends = item.loadedTimeRanges.map(\.timeRangeValue).compactMap { range -> Int? in
            guard let start = Self.ms(range.start), let end = Self.ms(range.end), start <= now + 500, end >= now else { return nil }
            return end
        }
        return ends.max() ?? now
    }

    public func setListener(_ listener: MediaPlayerListener?) {
        self.listener = listener
    }

    public func onRetries(_ heard: (@MainActor (PlayerFault) -> Void)?) { core.retried = heard }

    public func load(_ source: PlayerSource) {
        clearItem()
        named = (source.title, source.subtitle, source.details)
        generatedSubtitles = .unknown
        showsGenerated = source.generatedSubtitles
        let item = core.makeItem(url: source.url, mimeType: source.mimeType, metadata: PlayerMetadata.items(title: source.title, subtitle: source.subtitle, details: source.details),
                                 chapters: source.chapters)
        let asset = item.asset
        loadedAtPositionMs = source.startPositionMs
        hls = source.hls
        let load = loads
        playWhenReady = source.playWhenReady
        pendingStartMs = source.startPositionMs > 0 || source.live ? source.startPositionMs : nil
        awaitingAudio = source.audio != nil
        legibleReader.heard = { [weak self] strings, time in
            guard let self, self.loads == load else { return }
            self.heard(strings, at: time)
        }
        itemObservations.append(item.observe(\.status) { [weak self] _, _ in
            onMain { if self?.loads == load { self?.statusChanged() } }
        })
        itemNotifications.append(NotificationCenter.default.addObserver(forName: AVPlayerItem.didPlayToEndTimeNotification, object: item, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, self.loads == load else { return }
                self.ended = true
                self.listener?.changed()
            }
        })
        itemNotifications.append(NotificationCenter.default.addObserver(forName: AVPlayerItem.timeJumpedNotification, object: item, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, self.loads == load else { return }
                self.noteHeading()
            }
        })
        itemNotifications.append(NotificationCenter.default.addObserver(forName: AVPlayerItem.newAccessLogEntryNotification, object: item, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, self.loads == load else { return }
                self.logged = true
            }
        })
        itemNotifications.append(NotificationCenter.default.addObserver(forName: AVPlayerItem.failedToPlayToEndTimeNotification, object: item, queue: .main) { [weak self] note in
            let error = note.userInfo?[AVPlayerItemFailedToPlayToEndTimeErrorKey] as? NSError
            MainActor.assumeIsolated {
                guard let self, self.loads == load else { return }
                self.fail(error)
            }
        })
        player.replaceCurrentItem(with: item)
        if pendingStartMs == nil && playWhenReady && !awaitingAudio { player.play() }
        selectionTask = Task { [weak self] in
            let legible = try? await asset.loadMediaSelectionGroup(for: .legible)
            let audible = try? await asset.loadMediaSelectionGroup(for: .audible)
            guard let self, loads == load, let item = self.item else { return }
            // The playlist's subtitle renditions stay off: the app draws the selected track itself.
            if let legible { item.select(nil, in: legible) }
            legibleGroup = legible
            tracksKnown = true
            audioGroup = audible
            if let start = source.audio { startAudio(start, in: audible, of: item) }
            findGenerated()
        }
        listener?.changed()
    }

    public func play() {
        playWhenReady = true
        if item != nil, pendingStartMs == nil, !awaitingAudio, !ended { player.play() }
        listener?.changed()
    }

    public func pause() {
        playWhenReady = false
        player.pause()
        listener?.changed()
    }

    public func seek(toMs positionMs: Int) {
        ended = false
        if pendingStartMs != nil {
            // Not started yet: start there instead (a seek replaces the one in flight).
            pendingStartMs = positionMs
            if item?.status == .readyToPlay { startAtPending() }
            return
        }
        headedMs = positionMs
        player.seek(to: Self.time(positionMs), toleranceBefore: .zero, toleranceAfter: .zero)
    }

    public func selectAudio(ordinal: Int, of count: Int) -> Bool {
        guard let item, let group = audioGroup, group.options.count == count, group.options.indices.contains(ordinal) else { return false }
        item.select(group.options[ordinal], in: group)
        // What the system can write subtitles from may have changed with it.
        findGenerated()
        return true
    }

    public func showGeneratedSubtitles(_ on: Bool) {
        showsGenerated = on
        applyGenerated()
    }

    /// Looks for the system's generated option among those the item can
    /// select now (iOS and tvOS 27 ask for its audio to be playing first),
    /// says when the answer changes and selects it if wanted. Asked once the
    /// item has its tracks, again when it is ready and after an audio change.
    private func findGenerated() {
        guard let item, tracksKnown else { return }
        let option = legibleGroup.flatMap { Self.generatedOption(in: $0, of: item) }
        generatedOption = option
        let offer = option.map { GeneratedSubtitleOffer.offered(language: $0.extendedLanguageTag ?? $0.locale?.identifier) } ?? .none
        applyGenerated()
        if offer != generatedSubtitles {
            generatedSubtitles = offer
            listener?.changed()
        }
    }

    /// Selects the generated option, with an output that hands its cues to
    /// the app and keeps the system from drawing them, or neither.
    private func applyGenerated() {
        guard let item, let group = legibleGroup else { return }
        if showsGenerated, let option = generatedOption {
            if legibleOutput == nil {
                let output = AVPlayerItemLegibleOutput(mediaSubtypesForNativeRepresentation: [])
                output.suppressesPlayerRendering = true
                output.setDelegate(legibleReader, queue: .main)
                item.add(output)
                legibleOutput = output
            }
            if item.currentMediaSelection.selectedMediaOption(in: group) != option { item.select(option, in: group) }
        } else {
            if item.currentMediaSelection.selectedMediaOption(in: group) != nil { item.select(nil, in: group) }
            if let output = legibleOutput {
                item.remove(output)
                legibleOutput = nil
            }
            showCue(nil)
        }
    }

    private func heard(_ strings: [String], at time: CMTime) {
        guard showsGenerated, legibleOutput != nil else { return }
        let lines = GeneratedSubtitles.lines(strings)
        let ms = time.isNumeric ? Int((time.seconds * 1000).rounded()) : positionMs
        showCue(lines.isEmpty ? nil : SubtitleCue(startMs: ms, endMs: ms, text: lines.joined(separator: "\n")))
    }

    private func showCue(_ cue: SubtitleCue?) {
        guard cue != generatedCue else { return }
        generatedCue = cue
        listener?.time()
    }

    /// The legible option the system writes from the speech: its media
    /// characteristic `public.machine-generated` (`.machineGenerated` from
    /// iOS and tvOS 26), among the options the item can select now.
    static func generatedOption(in group: AVMediaSelectionGroup, of item: AVPlayerItem) -> AVMediaSelectionOption? {
        var options = group.options
        #if compiler(>=6.4)
        if #available(iOS 27, tvOS 27, macOS 27, *) { options = item.selectableMediaSelectionOptions(in: group) }
        #endif
        return options.first { $0.hasMediaCharacteristic(AVMediaCharacteristic(rawValue: "public.machine-generated")) }
    }

    public func retitle(_ title: String, subtitle: String?) {
        named.title = title
        named.subtitle = subtitle
        core.describe(PlayerMetadata.items(title: title, subtitle: subtitle, details: named.details))
    }

    public func describe(_ details: ItemDetails) {
        guard details != named.details else { return }
        named.details = details
        core.describe(PlayerMetadata.items(title: named.title, subtitle: named.subtitle, details: details))
    }

    public func stop() {
        clearItem()
        listener?.changed()
    }

    public func release() {
        clearItem()
        for o in playerObservations { o.invalidate() }
        playerObservations = []
        if let timeObserver { player.removeTimeObserver(timeObserver) }
        timeObserver = nil
        listener = nil
    }

    private func clearItem() {
        loads += 1
        selectionTask?.cancel()
        selectionTask = nil
        for o in itemObservations { o.invalidate() }
        itemObservations = []
        for n in itemNotifications { NotificationCenter.default.removeObserver(n) }
        itemNotifications = []
        core.clear()
        audioGroup = nil
        legibleGroup = nil
        tracksKnown = false
        generatedOption = nil
        legibleOutput = nil
        generatedCue = nil
        // Known again once the next item has loaded its tracks.
        generatedSubtitles = .unknown
        legibleReader.heard = nil
        pendingStartMs = nil
        awaitingAudio = false
        ended = false
        failed = false
        logged = false
        headedMs = nil
        player.pause()
        player.replaceCurrentItem(with: nil)
    }

    private func statusChanged() {
        guard let item else { return }
        switch item.status {
        case .readyToPlay:
            startAtPending()
            findGenerated()
            listener?.changed()
        case .failed:
            fail(item.error as NSError?)
        default:
            break
        }
    }

    private func noteHeading() {
        guard item != nil, !failed, pendingStartMs == nil else { return }
        headedMs = positionMs
    }

    /// Playing where it was headed: from here its own time is the one to go by.
    private func checkArrival() {
        guard let headedMs, !failed, pendingStartMs == nil, player.timeControlStatus == .playing,
              abs(positionMs - headedMs) < 2_000 else { return }
        self.headedMs = nil
    }

    private func checkFirstFrame() {
        guard !core.frameShown, let item, player.currentItem === item,
              item.status == .readyToPlay, pendingStartMs == nil,
              player.timeControlStatus == .playing, playWhenReady else { return }
        if player.isExternalPlaybackActive {
            // The remote screen owns decoding; advancing playback is the observable proof.
            guard positionMs > loadedAtPositionMs else { return }
            core.noteFrame()
        } else {
            guard core.decodedFrame() else { return }
        }
        listener?.firstFrame()
    }

    /// Seeks to the start the load asked for, then plays if the viewer wants to.
    ///
    /// A seek made elsewhere cuts this one short (`finished` false): the
    /// Apple TV's transport bar seeks the AVPlayer itself when the viewer
    /// skips or scrubs. That seek goes where the viewer chose, so the start
    /// is over all the same. Waiting on the start instead left the player
    /// buffering for good, its position fixed at the start and Play doing
    /// nothing, until the viewer left.
    private func startAtPending() {
        guard let start = pendingStartMs else { return }
        let load = loads
        startSeeks += 1
        let seek = startSeeks
        player.seek(to: Self.time(start), toleranceBefore: .zero, toleranceAfter: .zero) { [weak self] _ in
            onMain {
                // A newer start seek of ours replaced this one, and finishes the start itself.
                guard let self, self.loads == load, self.startSeeks == seek, self.pendingStartMs != nil else { return }
                self.pendingStartMs = nil
                if self.playWhenReady && !self.awaitingAudio && !self.ended { self.player.play() }
                self.listener?.changed()
            }
        }
    }

    /// Selects the decision's audio option, matched by position, then lets
    /// the play start. Options that don't number the decision's tracks don't
    /// line up: the file's default plays, and the listener hears so.
    private func startAudio(_ start: AudioStart, in group: AVMediaSelectionGroup?, of item: AVPlayerItem) {
        awaitingAudio = false
        if let group, group.options.count == start.count, group.options.indices.contains(start.ordinal) {
            item.select(group.options[start.ordinal], in: group)
        } else {
            listener?.audioUnmatched()
        }
        if pendingStartMs == nil && playWhenReady && !ended { player.play() }
        listener?.changed()
    }

    /// The selected audio option's position in the file's audible group; nil without one.
    var selectedAudioOrdinal: Int? {
        guard let item, let group = audioGroup, let option = item.currentMediaSelection.selectedMediaOption(in: group) else { return nil }
        return group.options.firstIndex(of: option)
    }

    private func timeControlChanged() {
        switch player.timeControlStatus {
        case .paused:
            // The system paused a play under way (a call, a lost route, the app
            // in the background). One that failed stops as well, and is still wanted.
            if playWhenReady, !failed, item?.status == .readyToPlay, pendingStartMs == nil, !awaitingAudio, !ended { playWhenReady = false }
        case .waitingToPlayAtSpecifiedRate:
            // Asked to play and waiting for the stream, which the Apple TV's transport bar does by
            // itself when the viewer skips in a paused film: wanted before the picture moves.
            if item != nil, !failed { playWhenReady = true }
            noteHeading()
        case .playing:
            playWhenReady = true
        default:
            break
        }
        listener?.changed()
    }

    private func fail(_ error: NSError?) {
        guard !failed else { return }
        failed = true
        let failure = PlayerFailure.classify(error, log: item?.errorLog())
        listener?.failed(failure)
        listener?.changed()
    }

    /// A positive, finite bitrate as whole bits per second; nil otherwise (the log says -1 or 0 when it has none).
    nonisolated static func bitsPerSecond(_ value: Double) -> Int? {
        value.isFinite && value >= 1 ? Int(value) : nil
    }

    nonisolated static func ms(_ time: CMTime) -> Int? {
        guard time.isNumeric else { return nil }
        let seconds = time.seconds
        return seconds.isFinite ? Int((seconds * 1000).rounded()) : nil
    }

    nonisolated static func time(_ ms: Int) -> CMTime { CMTime(value: CMTimeValue(ms), timescale: 1000) }
}

/// Hands the generated subtitles' cues to the player, on the main queue
/// the output was given. Live TV's player reads its captions with it too.
final class LegibleReader: NSObject, AVPlayerItemLegibleOutputPushDelegate {
    nonisolated(unsafe) var heard: (@MainActor ([String], CMTime) -> Void)?

    func legibleOutput(_ output: AVPlayerItemLegibleOutput, didOutputAttributedStrings strings: [NSAttributedString],
                       nativeSampleBuffers nativeSamples: [Any], forItemTime itemTime: CMTime) {
        let texts = strings.map(\.string)
        MainActor.assumeIsolated { heard?(texts, itemTime) }
    }
}
