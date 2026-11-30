import Testing
import WMMModel

/// Which of a title's versions Play plays.
@Suite struct VersionChoiceTests {
    let versions = [
        MediaVersion(fileID: 1, label: "4K.mkv", sizeBytes: 9_000_000_000),
        MediaVersion(fileID: 2, label: "1080p.mkv", sizeBytes: 3_000_000_000),
    ]

    private func place(in fileID: Int?, completed: Bool = false, at positionMs: Int = 20 * 60_000) -> WatchProgress {
        WatchProgress(positionMs: positionMs, durationMs: 50 * 60_000, completed: completed, fileID: fileID)
    }

    @Test func theOneChosenPlays() {
        #expect(MediaVersion.playing(versions, chosen: 2) == versions[1])
        #expect(MediaVersion.playing(versions, chosen: 2, place: place(in: 1)) == versions[1], "before the place")
    }

    @Test func withNoneChosenTheOneTheSavedPlaceIsInPlays() {
        #expect(MediaVersion.playing(versions, place: place(in: 2)) == versions[1])
        #expect(MediaVersion.playing(versions, chosen: 9, place: place(in: 2)) == versions[1], "a choice no longer there counts for nothing")
    }

    @Test func elseTheFirst() {
        #expect(MediaVersion.playing(versions) == versions[0])
        #expect(MediaVersion.playing(versions, place: place(in: nil)) == versions[0], "a server that doesn't say")
        #expect(MediaVersion.playing(versions, place: place(in: 9)) == versions[0], "a file gone")
        #expect(MediaVersion.playing(versions, place: place(in: 2, completed: true)) == versions[0], "watched: no place to resume")
        #expect(MediaVersion.playing(versions, place: place(in: 2, at: 2_000)) == versions[0], "not started")
        #expect(MediaVersion.playing([]) == nil)
    }

    @Test func anEpisodeUsesItsOwnPlace() {
        let episode = EpisodeDetail(id: 7, season: 1, number: 7, title: "", hasFile: true, aired: true, versions: versions, watch: place(in: 2))
        #expect(episode.playingVersion(chosen: nil) == versions[1])
        #expect(episode.playingVersion(chosen: 1) == versions[0])
        #expect(episode.fileID == 1, "a download still takes the first")
    }
}
