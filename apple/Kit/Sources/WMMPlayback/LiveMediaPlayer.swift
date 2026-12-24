import AVFoundation
#if os(tvOS)
import AVKit
#endif
import Foundation
import WMMModel

/// Only the transport live playback needs; no file position or event-HLS start offset.
@MainActor
public protocol LiveMediaPlayer: AnyObject {
    var player: AVPlayer? { get }
    var playing: Bool { get }
    var ready: Bool { get }
    var buffering: Bool { get }
    var failed: Bool { get }
    /// What the failure was, when ``failed``; nil when the player can't say.
    var failure: PlayerFailure? { get }
    /// A decoded frame from the current item, reset by every load.
    var firstFrameRendered: Bool { get }
    var bufferedMs: Int? { get }
    var transfer: MediaTransfer? { get }
    var stalls: Int { get }
    var position: Double { get }
    var seekable: ClosedRange<Double>? { get }
    func load(url: URL, title: String, play: Bool)
    func play()
    func pause()
    /// Goes to the live edge; false when it was there already.
    @discardableResult
    func goLive() -> Bool
    func stop()
    /// Tells `listener` how it plays from now on, until told nil. Only while
    /// the server's log asks: the controller reads the player as it needs to otherwise.
    func listen(_ listener: LivePlayerListener?)
    /// Silences it, as a channel being tuned behind the one on screen is until it shows.
    func setMuted(_ muted: Bool)
    /// It plays on another screen (AirPlay), where a second player can't take over.
    var externalPlayback: Bool { get }
    /// The item's captions and generated subtitles, and which shows.
    var subtitles: LiveSubtitleTracks { get }
    /// The lines on screen now, while one shows.
    var subtitleLines: [String] { get }
    /// What to show, on this item and those loaded after (``LiveSubtitleChoice/best``
    /// picks again on each), once their tracks are read.
    func showSubtitles(_ choice: LiveSubtitleChoice)
    /// Called when ``subtitles`` or ``subtitleLines`` change.
    func onSubtitles(_ changed: @escaping @MainActor () -> Void)
}

/// What a live player tells while the server's log asks (``PlayerLog``).
public struct LivePlayerListener {
    /// It started to play, to wait for more, or paused.
    public var changed: @MainActor () -> Void
    /// An error it tries again after by itself.
    public var retried: @MainActor (PlayerFault) -> Void

    public init(changed: @escaping @MainActor () -> Void, retried: @escaping @MainActor (PlayerFault) -> Void) {
        self.changed = changed
        self.retried = retried
    }
}

extension LiveMediaPlayer {
    public func listen(_ listener: LivePlayerListener?) {}
    public func setMuted(_ muted: Bool) {}
    public var externalPlayback: Bool { false }
    public var failure: PlayerFailure? { nil }
    public var buffering: Bool { !ready }
    public var firstFrameRendered: Bool { ready && playing }
    public var bufferedMs: Int? { nil }
    public var transfer: MediaTransfer? { nil }
    public var stalls: Int { 0 }
    public var subtitles: LiveSubtitleTracks { LiveSubtitleTracks() }
    public var subtitleLines: [String] { [] }
    public func showSubtitles(_ choice: LiveSubtitleChoice) {}
    public func onSubtitles(_ changed: @escaping @MainActor () -> Void) {}
}

/// A live stream's stalls, counted as they happen
/// rather than when a heartbeat reads the player: from the item's
/// stall notification and the player starting to wait while it played. One
/// stall until it plays again; the wait after a pause or a seek isn't one.
struct LiveStallCounter: Equatable {
    private(set) var count = 0
    private var played = false
    private var stalled = false

    /// The player plays.
    mutating func playing() {
        played = true
        stalled = false
    }

    /// The player waits for data: a stall when it was playing.
    mutating func waiting() {
        guard played, !stalled else { return }
        stalled = true
        count += 1
    }

    /// The viewer paused or moved: the wait that follows is theirs.
    mutating func excuse() {
        played = false
        stalled = false
    }
}

@MainActor
public final class AVLiveMediaPlayer: LiveMediaPlayer {
    public let player: AVPlayer?
    /// The item, its first frame and its transfers, as the file player has them.
    private let core: PlayerCore
    private var stallCounter = LiveStallCounter()
    private var statusObservation: NSKeyValueObservation?
    private var listener: LivePlayerListener?
    /// The status the listener heard of, or began with.
    private var heardStatus: AVPlayer.TimeControlStatus?
    private var stallNotice: NSObjectProtocol?
    private var externalProgressStart: Double?
    public private(set) var subtitles = LiveSubtitleTracks()
    public private(set) var subtitleLines: [String] = []
    /// Kept across loads: a new item (a quality switch, a new token) shows
    /// it again. Nil until asked: the item's subtitles are then the system's
    /// (Apple TV's player, which has no list of the app's yet).
    private var subtitleChoice: LiveSubtitleChoice?
    private var subtitlesChanged: (@MainActor () -> Void)?
    /// Counts loads, so what an older item answers late is dropped.
    private var loads = 0
    private var itemStatus: NSKeyValueObservation?
    private var selectionTask: Task<Void, Never>?
    private var legibleGroup: AVMediaSelectionGroup?
    private var audibleGroup: AVMediaSelectionGroup?
    /// The item's selection groups have loaded (each nil when it has none).
    private var tracksLoaded = false
    private var captionOptions: [AVMediaSelectionOption] = []
    private var generatedOption: AVMediaSelectionOption?
    private var legibleOutput: AVPlayerItemLegibleOutput?
    private let legibleReader = LegibleReader()
    /// - Parameter userAgent: the app's, for the media requests; nil leaves AVFoundation's.
    public init(userAgent: String? = nil) {
        core = PlayerCore(userAgent: userAgent)
        let player = core.player
        self.player = player
        statusObservation = player.observe(\.timeControlStatus) { [weak self] _, _ in
            Task { @MainActor in self?.statusChanged() }
        }
    }

    public var playing: Bool { player?.timeControlStatus != .paused }
    public var ready: Bool { player?.currentItem?.status == .readyToPlay }
    public var buffering: Bool { player?.timeControlStatus == .waitingToPlayAtSpecifiedRate || !ready }
    public var failed: Bool { player?.currentItem?.status == .failed }
    public var failure: PlayerFailure? {
        guard let item = player?.currentItem, item.status == .failed else { return nil }
        return PlayerFailure.classify(item.error as NSError?, log: item.errorLog())
    }
    /// Once seen, the video output comes off the item, as the file player's
    /// does: it decoded every frame twice for the whole session before.
    public var firstFrameRendered: Bool {
        if core.frameShown { return true }
        guard let player, ready, player.timeControlStatus == .playing else { return false }
        if core.decodedFrame() { return true }
        // AirPlay renders on the external screen, where no local pixel buffer
        // is exposed. Require playback to advance on the new item instead.
        if player.isExternalPlaybackActive {
            let current = player.currentTime().seconds
            guard current.isFinite else { return false }
            if let externalProgressStart, current - externalProgressStart > 0.5 { core.noteFrame(); return true }
            if externalProgressStart == nil { externalProgressStart = current }
        }
        return false
    }
    public var bufferedMs: Int? {
        guard let item = player?.currentItem, let current = player?.currentTime().seconds, current.isFinite else { return nil }
        let end = item.loadedTimeRanges.map(\.timeRangeValue).map { $0.end.seconds }
            .filter { $0.isFinite && $0 >= current }.max() ?? current
        return Int(max(0, min((end - current) * 1_000, Double(Int.max))))
    }
    public var transfer: MediaTransfer? {
        guard core.readAccessLog() != nil, let measured = core.measuredTransfer else { return nil }
        return measured.ageMs <= 20_000 ? measured : nil
    }
    public var stalls: Int { stallCounter.count }
    public func listen(_ listener: LivePlayerListener?) {
        self.listener = listener
        heardStatus = player?.timeControlStatus
        core.retried = listener?.retried
    }
    private func statusChanged() {
        guard let player else { return }
        if let listener, heardStatus != player.timeControlStatus {
            heardStatus = player.timeControlStatus
            listener.changed()
        }
        switch player.timeControlStatus {
        case .playing:
            stallCounter.playing()
            // iOS and tvOS 27 offer the generated option once the sound plays.
            findSubtitles()
        case .waitingToPlayAtSpecifiedRate where ready: stallCounter.waiting()
        case .paused: stallCounter.excuse()
        default: break
        }
    }
    public var position: Double { player?.currentTime().seconds ?? 0 }
    public var seekable: ClosedRange<Double>? {
        guard let range = player?.currentItem?.seekableTimeRanges.last?.timeRangeValue,
              range.start.seconds.isFinite, range.end.seconds.isFinite,
              range.start.seconds <= range.end.seconds else { return nil }
        return range.start.seconds...range.end.seconds
    }
    public func load(url: URL, title: String, play: Bool) {
        PlaybackAudioSession.activate()
        let item = core.makeItem(url: url, metadata: PlayerMetadata.items(title: title, subtitle: nil))
        externalProgressStart = nil
        stallCounter = LiveStallCounter()
        forgetStalls()
        stallNotice = NotificationCenter.default.addObserver(forName: AVPlayerItem.playbackStalledNotification, object: item, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.stallCounter.waiting() }
        }
        // Let AVPlayer choose the live edge. The file player's event-HLS seek to zero
        // must never be used here, even on the first playlist load.
        player?.replaceCurrentItem(with: item)
        if play { player?.play() }
        readTracks(of: item)
    }
    public func play() { player?.play() }
    public func pause() { player?.pause() }
    public func setMuted(_ muted: Bool) { player?.isMuted = muted }
    public var externalPlayback: Bool { player?.isExternalPlaybackActive == true }
    @discardableResult
    public func goLive() -> Bool {
        guard let range = seekable,
              let target = Self.forwardLiveEdgeTarget(position: position, seekable: range) else { return false }
        stallCounter.excuse()
        player?.seek(to: CMTime(seconds: target, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero)
        return true
    }
    static func forwardLiveEdgeTarget(position: Double, seekable: ClosedRange<Double>) -> Double? {
        // A little safety behind the newest available boundary avoids requesting
        // an incomplete next segment while still staying within the rolling window.
        let target = max(seekable.lowerBound, seekable.upperBound - 2)
        // AVPlayer can already be ahead of a stale seekable end. Go live then
        // only needs to resume; seeking would rewind the picture.
        return position.isFinite && position >= target ? nil : target
    }
    public func stop() { player?.pause(); player?.replaceCurrentItem(with: nil); core.clear(); forgetStalls(); forgetTracks() }
    private func forgetStalls() {
        if let stallNotice { NotificationCenter.default.removeObserver(stallNotice) }
        stallNotice = nil
    }

    public func showSubtitles(_ choice: LiveSubtitleChoice) {
        subtitleChoice = choice
        applySubtitles()
    }

    public func onSubtitles(_ changed: @escaping @MainActor () -> Void) { subtitlesChanged = changed }

    /// Reads the new item's captions, generated option and sound. Once the
    /// app has asked for any (``showSubtitles(_:)``), the system draws none:
    /// what shows is drawn by the app, through a legible output that keeps
    /// the system from drawing it.
    private func readTracks(of item: AVPlayerItem) {
        forgetTracks()
        let load = loads
        let asset = item.asset
        legibleReader.heard = { [weak self] strings, _ in
            guard let self, self.loads == load else { return }
            self.heard(strings)
        }
        itemStatus = item.observe(\.status) { [weak self] _, _ in
            Task { @MainActor in if self?.loads == load { self?.findSubtitles() } }
        }
        selectionTask = Task { [weak self] in
            let legible = try? await asset.loadMediaSelectionGroup(for: .legible)
            let audible = try? await asset.loadMediaSelectionGroup(for: .audible)
            guard let self, self.loads == load, self.player?.currentItem != nil else { return }
            self.legibleGroup = legible
            self.audibleGroup = audible
            self.tracksLoaded = true
            self.findSubtitles()
        }
    }

    /// Drops the last item's tracks, output and lines.
    private func forgetTracks() {
        loads += 1
        selectionTask?.cancel(); selectionTask = nil
        itemStatus = nil
        legibleReader.heard = nil
        if let output = legibleOutput { output.setDelegate(nil, queue: nil); legibleOutput = nil }
        legibleGroup = nil; audibleGroup = nil; tracksLoaded = false
        captionOptions = []; generatedOption = nil
        let changed = subtitles != LiveSubtitleTracks() || !subtitleLines.isEmpty
        subtitles = LiveSubtitleTracks(); subtitleLines = []
        if changed { subtitlesChanged?() }
    }

    /// What the item offers now: its closed-caption options, the system's
    /// generated one (``AVMediaPlayer/generatedOption(in:of:)``) and the
    /// sound's declared language. Known once the item is ready.
    private func findSubtitles() {
        guard tracksLoaded, let item = player?.currentItem else { return }
        let generated = legibleGroup.flatMap { AVMediaPlayer.generatedOption(in: $0, of: item) }
        generatedOption = generated
        captionOptions = legibleGroup?.options.filter { $0.mediaType == .closedCaption && $0 != generated } ?? []
        let sound = audibleGroup.flatMap { item.currentMediaSelection.selectedMediaOption(in: $0) }
        var found = LiveSubtitleTracks(
            known: item.status == .readyToPlay,
            captions: captionOptions.enumerated().map { LiveCaptionTrack(id: "cc\($0.offset + 1)", language: $0.element.extendedLanguageTag ?? $0.element.locale?.identifier) },
            generated: generated != nil,
            audioLanguage: sound?.extendedLanguageTag ?? sound?.locale?.identifier)
        found.shown = subtitles.shown
        if found != subtitles {
            subtitles = found
            subtitlesChanged?()
        }
        applySubtitles()
    }

    /// Selects what ``subtitleChoice`` shows on the item, with the output
    /// that hands its lines to the app, or nothing and no output.
    private func applySubtitles() {
        guard let choice = subtitleChoice, tracksLoaded, let item = player?.currentItem, let group = legibleGroup else { return }
        let shown = subtitles.resolve(choice)
        let option: AVMediaSelectionOption? = switch shown {
        case .captions(let id)?: captionOptions.indices.first { "cc\($0 + 1)" == id }.map { captionOptions[$0] }
        case .generated?: generatedOption
        case nil: nil
        }
        if let option {
            if legibleOutput == nil {
                let output = AVPlayerItemLegibleOutput(mediaSubtypesForNativeRepresentation: [])
                output.suppressesPlayerRendering = true
                output.setDelegate(legibleReader, queue: .main)
                item.add(output)
                legibleOutput = output
            }
            if item.currentMediaSelection.selectedMediaOption(in: group) != option {
                item.select(option, in: group)
                setLines([])
            }
        } else {
            if item.currentMediaSelection.selectedMediaOption(in: group) != nil { item.select(nil, in: group) }
            if let output = legibleOutput {
                item.remove(output)
                legibleOutput = nil
            }
            setLines([])
        }
        if subtitles.shown != shown {
            subtitles.shown = shown
            subtitlesChanged?()
        }
    }

    private func heard(_ strings: [String]) {
        guard legibleOutput != nil, let shown = subtitles.shown else { return }
        setLines(LiveSubtitles.lines(strings, shown: shown))
    }

    private func setLines(_ lines: [String]) {
        guard lines != subtitleLines else { return }
        subtitleLines = lines
        subtitlesChanged?()
    }
}
