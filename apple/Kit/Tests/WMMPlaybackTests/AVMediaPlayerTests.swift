#if os(macOS) || os(iOS)
import AVFoundation
import CoreVideo
import Foundation
import Network
import Testing
import UniformTypeIdentifiers
@testable import WMMPlayback

/// The real AVPlayer path, on the Mac and on the iPhone simulator (where CI
/// runs the Kit's tests), with a 3 second movie made for the test.
@MainActor
@Suite(.serialized) struct AVMediaPlayerTests {
    @Test func theItemsMetadataNamesWhatPlaysForTheTransportBar() {
        let items = PlayerMetadata.items(title: "Night Shift Diner", subtitle: "S02 E01 · Open Late")
        #expect(items.map(\.identifier) == [.commonIdentifierTitle, .iTunesMetadataTrackSubTitle])
        #expect(items.map { $0.value as? String } == ["Night Shift Diner", "S02 E01 · Open Late"])
        // A bare play link has no title until the library names it.
        #expect(PlayerMetadata.items(title: "", subtitle: nil).isEmpty)
    }

    @Test func theInfoPanelHasTheDescriptionPictureRatingGenreAndYear() {
        let jpeg = Data([0xFF, 0xD8, 0xFF, 0xE0, 0x00])
        let details = ItemDetails(overview: "A lighthouse keeper's last winter.", year: 2023, contentRating: "PG-13", genres: ["Drama", "Mystery"],
                                  artwork: NowPlayingArtwork(id: "w1280/a.jpg", data: jpeg))
        let items = PlayerMetadata.items(title: "Copper Valley", subtitle: "2023", details: details)
        #expect(items.map(\.identifier) == [.commonIdentifierTitle, .iTunesMetadataTrackSubTitle, .commonIdentifierDescription, .commonIdentifierArtwork,
                                             .iTunesMetadataContentRating, .quickTimeMetadataGenre, .quickTimeMetadataCreationDate])
        #expect(items[2].value as? String == "A lighthouse keeper's last winter.")
        #expect(items[3].value as? Data == jpeg)
        #expect(items[3].dataType == kCMMetadataBaseDataType_JPEG as String)
        #expect(items[4].value as? String == "PG-13")
        #expect(items[5].value as? String == "Drama, Mystery")
        #expect(items[6].value as? String == "2023")
        // A picture AVKit can't read is left out rather than shown broken.
        var gif = details
        gif.artwork = NowPlayingArtwork(id: "x", data: Data("GIF89a".utf8))
        #expect(!PlayerMetadata.items(title: "Copper Valley", subtitle: nil, details: gif).contains { $0.identifier == .commonIdentifierArtwork })
    }

    @Test func theLinkIsMeasuredOverTheTransfersSinceTheLastRead() {
        let start = TransferCount(bytes: 10_000_000, seconds: 2)
        // 2.5 MB in 10 s of transfer: 2 Mbps, whatever came before.
        #expect(TransferCount(bytes: 12_500_000, seconds: 12).rate(since: start) == 2_000_000)
        // Under a second of transfer, or nothing new, says too little.
        #expect(TransferCount(bytes: 10_500_000, seconds: 2.5).rate(since: start) == nil)
        #expect(start.rate(since: start) == nil)
        #expect(TransferCount(bytes: 1_000, seconds: 5).rate(since: TransferCount()) == 1_600)
    }

    @Test func startsWhereAskedPlaysSeeksAndEnds() async throws {
        let movie = try await Self.movie()
        let p = AVMediaPlayer()
        var failures: [PlayerFailure] = []
        var times = 0
        var frames = 0
        p.setListener(MediaPlayerListener(changed: {}, failed: { failures.append($0) }, time: { times += 1 }, firstFrame: { frames += 1 }))
        #expect(p.avPlayer?.allowsExternalPlayback == true)

        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 1_000, playWhenReady: false, title: "Test"))
        // Until the start seek is done the player reports where it will start.
        #expect(p.phase == .buffering)
        #expect(p.positionMs == 1_000)
        try await until { p.phase == .ready }
        #expect(abs(p.positionMs - 1_000) <= 100)
        #expect(!p.playWhenReady)
        #expect(p.bufferedPositionMs >= p.positionMs)

        p.play()
        try await until { p.positionMs >= 1_400 }
        try await until { frames > 0 }
        #expect(p.playWhenReady)
        #expect(times > 0)
        #expect(frames == 1)
        p.pause()
        p.seek(toMs: 500)
        try await until { abs(p.positionMs - 500) <= 50 }
        #expect(p.phase == .ready)

        p.seek(toMs: 2_700)
        p.play()
        try await until { p.phase == .ended }
        p.stop()
        #expect(p.phase == .idle)
        #expect(failures.isEmpty)
        p.release()
    }

    @Test func aSeekMadeElsewhereWhileTheStartSeekIsOutStillStartsThePlay() async throws {
        let movie = try await Self.movie()
        let p = AVMediaPlayer()
        var cut = false
        p.setListener(MediaPlayerListener(changed: {
            // As the start seek goes out, the Apple TV's transport bar seeks the AVPlayer itself.
            guard !cut, p.startSeeks == 1 else { return }
            cut = true
            p.player.seek(to: CMTime(value: 2_000, timescale: 1_000), toleranceBefore: .zero, toleranceAfter: .zero)
        }, failed: { _ in }, time: {}))
        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 1_000, playWhenReady: true, title: "Test"))
        try await until { p.phase == .ready }
        #expect(cut)
        // Where the viewer took it, not the start, and playing from there.
        #expect(p.positionMs >= 1_900)
        try await until { p.positionMs >= 2_300 }
        #expect(p.playWhenReady)
        #expect(p.startSeeks == 1)
        p.release()
    }

    @Test func aSeekOfOursWhileTheStartSeekIsOutStartsThereInstead() async throws {
        let movie = try await Self.movie()
        let p = AVMediaPlayer()
        var moved = false
        p.setListener(MediaPlayerListener(changed: {
            guard !moved, p.startSeeks == 1 else { return }
            moved = true
            p.seek(toMs: 2_000)
        }, failed: { _ in }, time: {}))
        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 1_000, playWhenReady: false, title: "Test"))
        try await until { p.phase == .ready }
        #expect(moved)
        #expect(p.startSeeks == 2)
        #expect(abs(p.positionMs - 2_000) <= 100)
        #expect(!p.playWhenReady)
        p.release()
    }

    @Test func aFileThatIsNotThereFails() async throws {
        let p = AVMediaPlayer()
        var failures: [PlayerFailure] = []
        p.setListener(MediaPlayerListener(changed: {}, failed: { failures.append($0) }, time: {}))
        p.load(PlayerSource(url: FileManager.default.temporaryDirectory.appending(path: "missing-\(UUID().uuidString).mp4"), hls: false, live: false, startPositionMs: 0, playWhenReady: true, title: "Missing"))
        try await until { !failures.isEmpty }
        #expect(p.phase == .idle)
        p.release()
    }

    /// AVPlayer stops by itself as it fails in the middle: that is nobody's pause, so the stream loaded after it plays.
    @Test func aPlayThatFailsInTheMiddleIsStillWanted() async throws {
        let movie = try await Self.movie()
        let p = AVMediaPlayer()
        var failures: [PlayerFailure] = []
        p.setListener(MediaPlayerListener(changed: {}, failed: { failures.append($0) }, time: {}))
        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 0, playWhenReady: true, title: "Test"))
        try await until { p.positionMs >= 200 }
        NotificationCenter.default.post(name: AVPlayerItem.failedToPlayToEndTimeNotification, object: p.core.item,
                                        userInfo: [AVPlayerItemFailedToPlayToEndTimeErrorKey: NSError(domain: NSURLErrorDomain, code: NSURLErrorNetworkConnectionLost)])
        try await until { !failures.isEmpty }
        p.avPlayer?.pause()
        try await until { p.avPlayer?.timeControlStatus == .paused }
        try await Task.sleep(for: .milliseconds(50))
        #expect(p.phase == .idle)
        #expect(p.playWhenReady)
        // The system's own pause of one that plays is one.
        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 0, playWhenReady: true, title: "Test"))
        try await until { p.positionMs >= 200 }
        p.avPlayer?.pause()
        try await until { !p.playWhenReady }
        p.release()
    }

    #if os(macOS) // The iOS test runner has no app, and so no say in loading over plain HTTP.
    /// The Apple TV's transport bar plays a paused film when the viewer skips, on the AVPlayer
    /// itself. The skip has a wait first, and a stream that ends in it is still wanted.
    @Test func aPlayStartedElsewhereIsWantedWhileItWaits() async throws {
        let (server, film) = try await Self.film(segments: 100, served: 3)
        defer { server.stop() }
        let p = AVMediaPlayer()
        p.load(PlayerSource(url: film, mimeType: "application/vnd.apple.mpegurl", hls: true, live: false, startPositionMs: 0, playWhenReady: false, title: "Test"))
        try await until { p.phase == .ready }
        #expect(!p.playWhenReady)
        // Nothing there to play: it waits.
        skip(p, toSeconds: 200)
        p.player.play()
        try await until { p.playWhenReady }
        #expect(p.player.timeControlStatus == .waitingToPlayAtSpecifiedRate)
        // The viewer's own pause holds.
        p.pause()
        try await Task.sleep(for: .milliseconds(100))
        #expect(!p.playWhenReady)
        p.release()
    }

    /// AVPlayer forgets a skip it never got to as it fails: it says where it was before.
    /// The stream loaded after it starts where the viewer went.
    @Test(arguments: [false, true]) func aPlayThatFailsOnASkipIsWhereTheViewerWent(ours: Bool) async throws {
        let (server, film) = try await Self.film(segments: 100, served: 3)
        defer { server.stop() }
        let p = AVMediaPlayer()
        var failures: [PlayerFailure] = []
        p.setListener(MediaPlayerListener(changed: {}, failed: { failures.append($0) }, time: {}))
        p.load(PlayerSource(url: film, mimeType: "application/vnd.apple.mpegurl", hls: true, live: false, startPositionMs: 0, playWhenReady: true, title: "Test"))
        try await until { p.positionMs >= 500 }
        if ours { p.seek(toMs: 200_000) } else { skip(p, toSeconds: 200) }
        try await until { p.player.timeControlStatus == .waitingToPlayAtSpecifiedRate && p.positionMs == 200_000 }
        fail(p, fallingBackTo: 1)
        try await until { !failures.isEmpty }
        #expect(p.positionMs == 200_000)
        // The next stream is somewhere else.
        p.load(PlayerSource(url: film, mimeType: "application/vnd.apple.mpegurl", hls: true, live: false, startPositionMs: 4_000, playWhenReady: false, title: "Test"))
        #expect(p.positionMs == 4_000)
        p.release()
    }

    /// Once it plays from where the viewer went, a failure is where it had got to.
    @Test func aPlayThatFailsAfterASkipIsWhereItGotTo() async throws {
        let movie = try await Self.movie()
        let p = AVMediaPlayer()
        var failures: [PlayerFailure] = []
        p.setListener(MediaPlayerListener(changed: {}, failed: { failures.append($0) }, time: {}))
        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 0, playWhenReady: true, title: "Test"))
        try await until { p.positionMs >= 200 }
        skip(p, toSeconds: 1)
        try await until { p.positionMs >= 1_500 }
        fail(p, fallingBackTo: 2)
        try await until { !failures.isEmpty }
        #expect(p.positionMs == 2_000)
        p.release()
    }

    /// The error log keeps what the player got past: what it stops on is the last of it.
    @Test func aFailureIsTheLastThingThatWentWrong() async throws {
        let server = try await TinyServer(files: ["/film.m3u8": Data(Self.playlist(segments: 1).utf8)], refusals: ["/segment0.ts": [500, 0]])
        defer { server.stop() }
        let p = AVMediaPlayer()
        p.load(PlayerSource(url: server.url("film.m3u8"), mimeType: "application/vnd.apple.mpegurl", hls: true, live: false, startPositionMs: 0, playWhenReady: true, title: "Test"))
        let item = try #require(p.core.item)
        try await until { item.errorLog()?.events.isEmpty == false }
        let refused = item.errorLog()
        #expect(refused?.events.count == 1)
        let unavailable = PlayerFailure.classify(NSError(domain: NSURLErrorDomain, code: NSURLErrorResourceUnavailable), log: refused)
        #expect(unavailable.kind == .http)
        #expect(unavailable.httpStatus == 500)
        // In the log's words, as the errors it tries again after are told.
        #expect(unavailable.fault.code == "CoreMediaErrorDomain -16847")
        #expect(unavailable.fault.message?.contains("HTTP 500") == true)
        // An error of its own says what it is, whatever the log has from before.
        let decoder = NSError(domain: AVFoundationErrorDomain, code: AVError.Code.decodeFailed.rawValue)
        #expect(PlayerFailure.classify(decoder, log: refused).kind == .decoder)
        #expect(PlayerFailure.classify(decoder, log: refused).fault == PlayerFault(decoder))

        // From here nobody answers.
        try await until { (item.errorLog()?.events.count ?? 0) > 1 }
        let log = item.errorLog()
        let lost = PlayerFailure.classify(NSError(domain: NSURLErrorDomain, code: NSURLErrorNetworkConnectionLost), log: log)
        #expect(lost.kind == .network)
        #expect(lost.httpStatus == nil)
        #expect(lost.recoverable)
        #expect(lost.fault.code == "NSURLErrorDomain -1005")
        #expect(lost.fault.message == log?.events.last?.errorComment)
        #expect(errorMessage(lost) == errorMessage(PlayerFailure(kind: .network, detail: "")))
        p.release()
    }

    @Test func aLivePlayerPassesOnTheErrorsItTriesAgainAfter() async throws {
        let server = try await TinyServer(files: ["/live.m3u8": Data(Self.playlist(segments: 2).utf8)])
        defer { server.stop() }
        let p = AVLiveMediaPlayer()
        var heard: [PlayerFault] = []
        p.listen(LivePlayerListener(changed: {}, retried: { heard.append($0) }))
        p.load(url: server.url("live.m3u8"), title: "Test", play: true)
        try await until { !heard.isEmpty }
        #expect(heard.first?.code == "CoreMediaErrorDomain -12938")
        p.stop()
    }

    @Test func theErrorsItTriesAgainAfterAreHeardOnlyWhileSomebodyAsks() async throws {
        // A playlist whose segments aren't there: AVPlayer asks for them again before it gives up.
        let server = try await TinyServer(files: ["/live.m3u8": Data(Self.playlist(segments: 2).utf8)])
        defer { server.stop() }
        let p = AVMediaPlayer()
        var failures: [PlayerFailure] = []
        var heard: [PlayerFault] = []
        p.setListener(MediaPlayerListener(changed: {}, failed: { failures.append($0) }, time: {}))
        func fail(_ times: Int) async throws {
            p.load(PlayerSource(url: server.url("live.m3u8"), mimeType: "application/vnd.apple.mpegurl", hls: true, live: false, startPositionMs: 0, playWhenReady: true, title: "Test"))
            try await until { failures.count == times }
        }
        try await fail(1)
        #expect(p.core.errorNotice == nil)
        // What went wrong before anybody asked isn't told.
        p.onRetries { heard.append($0) }
        #expect(p.core.errorNotice != nil)
        let item = try #require(p.core.item)
        #expect(item.errorLog()?.events.isEmpty == false)
        NotificationCenter.default.post(name: AVPlayerItem.newErrorLogEntryNotification, object: item)
        try await Task.sleep(for: .milliseconds(50))
        #expect(heard.isEmpty)
        // An item loaded after is listened to as well.
        try await fail(2)
        try await until { !heard.isEmpty }
        #expect(heard.count <= 2, "and not what went wrong with the one before")
        #expect(heard.first?.code == "CoreMediaErrorDomain -12938")
        #expect(heard.first?.message?.contains("HTTP 404") == true)
        // Its words, and nothing of the address.
        #expect(!heard.contains { "\($0)".contains("127.0.0.1") || "\($0)".contains("segment") })
        // The failure is the same error, so it is told as one with it.
        #expect(failures.last?.fault == heard.first)

        p.onRetries(nil)
        #expect(p.core.errorNotice == nil)
        heard = []
        try await fail(3)
        #expect(p.core.errorNotice == nil)
        try await Task.sleep(for: .milliseconds(100))
        #expect(heard.isEmpty)
        p.release()
    }

    /// A skip on the AVPlayer itself, as the Apple TV's transport bar makes it.
    private func skip(_ p: AVMediaPlayer, toSeconds seconds: Int) {
        p.player.seek(to: CMTime(value: CMTimeValue(seconds), timescale: 1), toleranceBefore: .zero, toleranceAfter: .zero)
    }

    /// Its AVPlayer fails, and says it is at `seconds`.
    private func fail(_ p: AVMediaPlayer, fallingBackTo seconds: Int) {
        p.playerTime = { CMTime(value: CMTimeValue(seconds), timescale: 1) }
        NotificationCenter.default.post(name: AVPlayerItem.failedToPlayToEndTimeNotification, object: p.core.item,
                                        userInfo: [AVPlayerItemFailedToPlayToEndTimeErrorKey: NSError(domain: NSURLErrorDomain, code: NSURLErrorFileDoesNotExist)])
    }

    /// A film of 2 s pieces on a server that has the first `served` of them and says the rest are gone.
    private static func film(segments: Int, served: Int) async throws -> (TinyServer, URL) {
        let pieces = try await movie(piecesOf: 2, seconds: served * 2)
        try #require(pieces.count == served + 1)
        let list = (0..<segments).map { "#EXTINF:2,\npiece\($0 + 1).m4s\n" }.joined()
        let playlist = "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:2\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MAP:URI=\"piece0.m4s\"\n\(list)#EXT-X-ENDLIST\n"
        var files = ["/film.m3u8": Data(playlist.utf8)]
        for (i, piece) in pieces.enumerated() { files["/piece\(i).m4s"] = piece }
        let gone = (served..<segments).map { ("/piece\($0 + 1).m4s", [410]) }
        let server = try await TinyServer(files: files, refusals: Dictionary(uniqueKeysWithValues: gone))
        return (server, server.url("film.m3u8"))
    }

    /// The test movie as HLS pieces, the first of them its header.
    private static func movie(piecesOf seconds: Int, seconds length: Int) async throws -> [Data] {
        let writer = AVAssetWriter(contentType: .mpeg4Movie)
        writer.outputFileTypeProfile = .mpeg4AppleHLS
        writer.preferredOutputSegmentInterval = CMTime(value: CMTimeValue(seconds), timescale: 1)
        writer.initialSegmentStartTime = .zero
        let pieces = Pieces()
        writer.delegate = pieces
        let input = AVAssetWriterInput(mediaType: .video, outputSettings: [
            AVVideoCodecKey: AVVideoCodecType.h264, AVVideoWidthKey: 64, AVVideoHeightKey: 64,
            AVVideoCompressionPropertiesKey: [AVVideoMaxKeyFrameIntervalDurationKey: seconds],
        ])
        input.expectsMediaDataInRealTime = false
        let adaptor = AVAssetWriterInputPixelBufferAdaptor(assetWriterInput: input, sourcePixelBufferAttributes: nil)
        writer.add(input)
        #expect(writer.startWriting())
        writer.startSession(atSourceTime: .zero)
        for frame in 0..<(length * 10) {
            while !input.isReadyForMoreMediaData { try await Task.sleep(for: .milliseconds(5)) }
            adaptor.append(try picture(frame), withPresentationTime: CMTime(value: CMTimeValue(frame), timescale: 10))
        }
        input.markAsFinished()
        writer.endSession(atSourceTime: CMTime(value: CMTimeValue(length), timescale: 1))
        await withCheckedContinuation { (done: CheckedContinuation<Void, Never>) in
            writer.finishWriting { done.resume() }
        }
        #expect(writer.status == .completed)
        return pieces.all
    }

    private static func playlist(segments: Int) -> String {
        let list = (0..<segments).map { "#EXTINF:4,\nsegment\($0).ts\n" }.joined()
        return "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:4\n#EXT-X-PLAYLIST-TYPE:VOD\n\(list)#EXT-X-ENDLIST\n"
    }
    #endif

    /// Back to live goes nowhere from there: only a move is told as one.
    @Test func goingLiveSaysWhetherItMoved() async throws {
        let movie = try await Self.movie()
        let p = AVLiveMediaPlayer()
        #expect(!p.goLive(), "nothing to go to yet")
        p.load(url: movie, title: "Test", play: false)
        try await until { p.ready && p.seekable != nil }
        #expect(p.goLive())
        try await until { p.position >= 1 }
        #expect(!p.goLive())
        p.stop()
    }

    @Test func aLivePlayerTellsHowItPlaysOnlyWhileListenedTo() async throws {
        let movie = try await Self.movie()
        let p = AVLiveMediaPlayer()
        p.load(url: movie, title: "Test", play: false)
        try await until { p.ready }
        var changes = 0
        p.listen(LivePlayerListener(changed: { changes += 1 }, retried: { _ in }))
        #expect(changes == 0, "how it was already is no change")
        p.play()
        try await until { changes > 0 && p.playing }
        p.listen(nil)
        changes = 0
        p.pause()
        try await until { !p.playing }
        try await Task.sleep(for: .milliseconds(100))
        #expect(changes == 0)
        p.stop()
    }

    @Test func aDirectPlayStartsOnTheDecidedAudioTrack() async throws {
        let movie = try await Self.movie(audio: ["eng", "spa"])
        let p = AVMediaPlayer()
        var unmatched = 0
        p.setListener(MediaPlayerListener(changed: {}, failed: { _ in }, time: {}, audioUnmatched: { unmatched += 1 }))
        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 0, playWhenReady: true, title: "Copper Valley",
                            audio: AudioStart(ordinal: 1, count: 2)))
        // Nothing plays until the track is selected.
        #expect(p.phase == .buffering)
        try await until { p.phase == .ready }
        #expect(p.selectedAudioOrdinal == 1)
        try await until { p.positionMs >= 300 }
        #expect(p.playWhenReady)
        #expect(unmatched == 0)
        p.release()
    }

    @Test func optionsThatDontLineUpPlayTheDefaultAndSaySo() async throws {
        let movie = try await Self.movie(audio: ["eng", "spa"])
        let p = AVMediaPlayer()
        var unmatched = 0
        p.setListener(MediaPlayerListener(changed: {}, failed: { _ in }, time: {}, audioUnmatched: { unmatched += 1 }))
        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 1_000, playWhenReady: true, title: "Copper Valley",
                            audio: AudioStart(ordinal: 2, count: 3)))
        try await until { unmatched == 1 }
        try await until { p.positionMs >= 1_300 }
        #expect(p.selectedAudioOrdinal == 0)
        p.release()
    }

    /// Whether the system writes subtitles for an item is unknown until its
    /// tracks load; a movie with no sound gets none on any system, and
    /// asking for them then selects nothing and draws nothing.
    @Test func generatedSubtitlesAreUnknownUntilTheTracksLoadAndNoneWithoutSound() async throws {
        let movie = try await Self.movie()
        let p = AVMediaPlayer()
        var changes = 0
        p.setListener(MediaPlayerListener(changed: { changes += 1 }, failed: { _ in }, time: {}))
        p.load(PlayerSource(url: movie, mimeType: "video/mp4", hls: false, live: false, startPositionMs: 0, playWhenReady: true, title: "Test", generatedSubtitles: true))
        #expect(p.generatedSubtitles == .unknown)
        try await until { p.generatedSubtitles == .none }
        try await until { p.phase == .ready }
        p.showGeneratedSubtitles(true)
        #expect(p.generatedCue == nil)
        #expect(changes > 0)
        p.stop()
        #expect(p.generatedSubtitles == .unknown, "the next item's are not known yet")
        p.release()
    }

    private func until(_ condition: () -> Bool, timeout: Duration = .seconds(10)) async throws {
        let deadline = ContinuousClock.now + timeout
        while !condition() {
            guard ContinuousClock.now < deadline else {
                Issue.record("Timed out")
                return
            }
            try await Task.sleep(for: .milliseconds(20))
        }
    }

    /// A 3 s, 10 fps, 64×64 H.264 movie in the temporary folder, with a
    /// silent AAC track in each of `audio`'s languages, in one alternate
    /// group with the first as the default.
    private static func movie(audio: [String] = []) async throws -> URL {
        let url = FileManager.default.temporaryDirectory.appending(path: "wmm-player-test-\(UUID().uuidString).mp4")
        let writer = try AVAssetWriter(outputURL: url, fileType: .mp4)
        let input = AVAssetWriterInput(mediaType: .video, outputSettings: [AVVideoCodecKey: AVVideoCodecType.h264, AVVideoWidthKey: 64, AVVideoHeightKey: 64])
        input.expectsMediaDataInRealTime = false
        let adaptor = AVAssetWriterInputPixelBufferAdaptor(assetWriterInput: input, sourcePixelBufferAttributes: [
            kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA, kCVPixelBufferWidthKey as String: 64, kCVPixelBufferHeightKey as String: 64,
        ])
        writer.add(input)
        let rate = 44_100
        let tracks = audio.map { language in
            let track = AVAssetWriterInput(mediaType: .audio, outputSettings: [
                AVFormatIDKey: kAudioFormatMPEG4AAC, AVSampleRateKey: rate, AVNumberOfChannelsKey: 1, AVEncoderBitRateKey: 64_000,
            ])
            track.expectsMediaDataInRealTime = false
            track.languageCode = language
            writer.add(track)
            return track
        }
        if let first = tracks.first, tracks.count > 1 {
            writer.add(AVAssetWriterInputGroup(inputs: tracks, defaultInput: first))
        }
        #expect(writer.startWriting())
        writer.startSession(atSourceTime: .zero)
        for track in tracks {
            for second in 0..<3 {
                while !track.isReadyForMoreMediaData { try await Task.sleep(for: .milliseconds(5)) }
                track.append(try silence(frames: rate, at: second * rate, rate: rate))
            }
            track.markAsFinished()
        }
        for frame in 0..<30 {
            while !input.isReadyForMoreMediaData { try await Task.sleep(for: .milliseconds(5)) }
            adaptor.append(try picture(frame), withPresentationTime: CMTime(value: CMTimeValue(frame), timescale: 10))
        }
        input.markAsFinished()
        writer.endSession(atSourceTime: CMTime(value: 30, timescale: 10))
        await withCheckedContinuation { (done: CheckedContinuation<Void, Never>) in
            writer.finishWriting { done.resume() }
        }
        #expect(writer.status == .completed)
        return url
    }

    /// The movie's picture number `frame`: one gray, a little lighter each time.
    private static func picture(_ frame: Int) throws -> CVPixelBuffer {
        var buffer: CVPixelBuffer?
        CVPixelBufferCreate(nil, 64, 64, kCVPixelFormatType_32BGRA, nil, &buffer)
        guard let buffer else { throw CocoaError(.fileWriteUnknown) }
        CVPixelBufferLockBaseAddress(buffer, [])
        memset(CVPixelBufferGetBaseAddress(buffer), Int32(frame * 8 % 256), CVPixelBufferGetDataSize(buffer))
        CVPixelBufferUnlockBaseAddress(buffer, [])
        return buffer
    }

    /// `frames` of 16-bit mono silence starting at frame `start`.
    private static func silence(frames: Int, at start: Int, rate: Int) throws -> CMSampleBuffer {
        var asbd = AudioStreamBasicDescription(
            mSampleRate: Float64(rate), mFormatID: kAudioFormatLinearPCM,
            mFormatFlags: kLinearPCMFormatFlagIsSignedInteger | kLinearPCMFormatFlagIsPacked,
            mBytesPerPacket: 2, mFramesPerPacket: 1, mBytesPerFrame: 2, mChannelsPerFrame: 1, mBitsPerChannel: 16, mReserved: 0
        )
        var format: CMAudioFormatDescription?
        CMAudioFormatDescriptionCreate(allocator: nil, asbd: &asbd, layoutSize: 0, layout: nil, magicCookieSize: 0, magicCookie: nil, extensions: nil, formatDescriptionOut: &format)
        var block: CMBlockBuffer?
        CMBlockBufferCreateWithMemoryBlock(allocator: nil, memoryBlock: nil, blockLength: frames * 2, blockAllocator: nil, customBlockSource: nil,
                                           offsetToData: 0, dataLength: frames * 2, flags: kCMBlockBufferAssureMemoryNowFlag, blockBufferOut: &block)
        guard let format, let block else { throw CocoaError(.fileWriteUnknown) }
        CMBlockBufferFillDataBytes(with: 0, blockBuffer: block, offsetIntoDestination: 0, dataLength: frames * 2)
        var sample: CMSampleBuffer?
        CMAudioSampleBufferCreateReadyWithPacketDescriptions(allocator: nil, dataBuffer: block, formatDescription: format, sampleCount: frames,
                                                             presentationTimeStamp: CMTime(value: CMTimeValue(start), timescale: CMTimeScale(rate)),
                                                             packetDescriptions: nil, sampleBufferOut: &sample)
        guard let sample else { throw CocoaError(.fileWriteUnknown) }
        return sample
    }
}

/// The pieces an asset writer makes, in order.
private final class Pieces: NSObject, AVAssetWriterDelegate, @unchecked Sendable {
    private let lock = NSLock()
    private var made: [Data] = []
    var all: [Data] { lock.withLock { made } }

    func assetWriter(_ writer: AVAssetWriter, didOutputSegmentData segmentData: Data, segmentType: AVAssetSegmentType) {
        lock.withLock { made.append(segmentData) }
    }
}

#if os(macOS)
/// A web server on this Mac's own address, for a player that loads over HTTP: the files given, and 404 for the rest.
@MainActor
private final class TinyServer {
    private let listener: NWListener
    private let files: [String: Data]
    /// The statuses a path is refused with, in turn, and the last from then on; 0 hangs up without one.
    private var refusals: [String: [Int]]

    init(files: [String: Data], refusals: [String: [Int]] = [:]) async throws {
        self.files = files
        self.refusals = refusals
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
        listener = try NWListener(using: parameters)
        listener.newConnectionHandler = { [weak self] connection in
            connection.start(queue: .main)
            MainActor.assumeIsolated { self?.answer(connection) }
        }
        await withCheckedContinuation { (ready: CheckedContinuation<Void, Never>) in
            listener.stateUpdateHandler = { [listener] in
                guard case .ready = $0 else { return }
                listener.stateUpdateHandler = nil
                ready.resume()
            }
            listener.start(queue: .main)
        }
    }

    func url(_ file: String) -> URL { URL(string: "http://127.0.0.1:\(listener.port?.rawValue ?? 0)/\(file)")! }

    func stop() { listener.cancel() }

    private func answer(_ connection: NWConnection) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: 16_384) { [weak self] data, _, _, _ in
            MainActor.assumeIsolated {
                guard let self, let data else { connection.cancel(); return }
                let path = String(decoding: data, as: UTF8.self).split(separator: " ").dropFirst().first.map(String.init) ?? ""
                let body = self.files[path]
                var status = body == nil ? 404 : 200
                if let refused = self.refusals[path], let next = refused.first {
                    if refused.count > 1 { self.refusals[path] = Array(refused.dropFirst()) }
                    guard next != 0 else { connection.cancel(); return }
                    status = next
                }
                let reply = "HTTP/1.1 \(status) \(HTTPURLResponse.localizedString(forStatusCode: status))\r\nContent-Type: application/vnd.apple.mpegurl\r\nContent-Length: \(body?.count ?? 0)\r\nConnection: close\r\n\r\n"
                connection.send(content: Data(reply.utf8) + (status == 200 ? body ?? Data() : Data()), completion: .contentProcessed { _ in connection.cancel() })
            }
        }
    }
}
#endif
#endif
