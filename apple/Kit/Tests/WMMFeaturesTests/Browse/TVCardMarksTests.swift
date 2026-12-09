import Foundation
import Testing
@testable import WMMFeatures
import WMMModel

/// A show's card on Apple TV counts the episodes left, from two up, at its
/// top right, and a started show has a bar along its bottom; all watched has
/// the tick. A movie has no count, and no card says New.
@Suite struct TVCardMarksTests {
    private func show(left: Int?, of episodes: Int?, watched: Bool = false) -> TVCardMarks {
        TVCardMarks(BrowseItem(kind: .show, id: 1, libraryID: 2, title: "Orbital Decay", isNew: true, watched: watched,
                               episodeCount: episodes, unwatchedCount: left))
    }

    @Test func eightOfEightLeftHasTheCountAndNoBar() {
        let marks = show(left: 8, of: 8)
        #expect(marks.count == 8)
        #expect(marks.progress == nil, "not started")
        #expect(!marks.watched)
        #expect(marks.spoken == "8 episodes left")
    }

    @Test func fourOfTenLeftHasBoth() throws {
        let marks = show(left: 4, of: 10)
        #expect(marks.count == 4)
        #expect(try #require(marks.progress) == 0.6, "six of ten watched")
        #expect(marks.spoken == "4 episodes left")
    }

    @Test func oneOfSixteenLeftHasTheBarOnly() throws {
        let marks = show(left: 1, of: 16)
        #expect(marks.count == nil, "no count for one left")
        #expect(try #require(marks.progress) == 15.0 / 16.0)
        #expect(marks.spoken == "1 episode left", "said, though not drawn")
    }

    @Test func oneOfOneHasNeither() {
        let marks = show(left: 1, of: 1)
        #expect(marks == TVCardMarks(episodesLeft: "1 episode left"), "a show of one episode: no count, no bar, no tick")
    }

    @Test func noneOfTwentyFourLeftHasTheTickOnly() {
        #expect(show(left: 0, of: 24) == TVCardMarks(watched: true), "the tick, from the count alone")
        #expect(show(left: 0, of: 24, watched: true) == TVCardMarks(watched: true))
        #expect(show(left: 0, of: 24).spoken == "Watched")
    }

    @Test func aHundredAndFortyTwoOfTwoHundredAndTenShowsTheNumberAsItIs() throws {
        let marks = show(left: 142, of: 210)
        #expect(marks.count == 142, "142, not 99+: the badge grows into a pill")
        #expect(try #require(marks.progress) == 68.0 / 210.0)
    }

    @Test func aMovieHasNoCountAndKeepsItsTickOrPlace() {
        let movie = BrowseItem(kind: .movie, id: 5, libraryID: 1, title: "Tin Sky", isNew: true)
        #expect(TVCardMarks(movie) == TVCardMarks(), "no count, no bar, and New isn't a mark")
        var partway = movie
        partway.progress = 0.4
        #expect(TVCardMarks(partway) == TVCardMarks(progress: 0.4), "a film partway keeps its bar")
        var watched = movie
        watched.watched = true
        watched.progress = 0.4
        #expect(TVCardMarks(watched) == TVCardMarks(watched: true), "the tick, no bar")
    }

    @Test func aShowFromAServerBelowLevel34HasNeither() {
        #expect(show(left: nil, of: 12) == TVCardMarks(), "no count sent: no badge, no bar")
        var started = BrowseItem(kind: .show, id: 1, libraryID: 2, title: "Orbital Decay", episodeCount: 12)
        started.progress = 0.5
        #expect(TVCardMarks(started) == TVCardMarks(), "no bar from a show's own progress either")
        #expect(show(left: nil, of: 12, watched: true) == TVCardMarks(watched: true), "the tick, as before")
    }
}
