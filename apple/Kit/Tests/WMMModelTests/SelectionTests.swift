import Foundation
import Testing
import WMMModel

/// How a selection of several titles behaves, as steps on a page's list.
/// The cases are the web app's and Android's, step for step, so the three
/// tick, extend and fill the same way. A title is a letter; the most a
/// selection holds is 500.
@Suite struct SelectionTests {
    enum Step {
        case tick(String)
        /// Shift and a press.
        case range(String)
        case all
        /// The page lists these now.
        case list([String])
    }

    private func run(_ listed: [String], _ steps: [Step]) -> Selection<String> {
        var selection = Selection<String>()
        var shown = listed
        for step in steps {
            switch step {
            case .tick(let key): selection.tick(key)
            case .range(let key): selection.extend(to: key, in: shown)
            case .all: selection.selectAll(shown)
            case .list(let keys):
                shown = keys
                selection.keep(keys)
            }
        }
        return selection
    }

    private static let many = (0..<600).map { "t\($0)" }

    @Test func aTickAndATickAgainUnticks() {
        let s = run(["a", "b", "c"], [.tick("b"), .tick("b")])
        #expect(s.keys.isEmpty && s.anchor == "b")
    }

    @Test func aRangeRunsFromTheLastTitleTickedByItselfBothEndsIncluded() {
        let s = run(["a", "b", "c", "d", "e", "f"], [.tick("b"), .range("e")])
        #expect(s.keys == ["b", "c", "d", "e"] && s.anchor == "b")
    }

    @Test func aRangeRunsBackwardsTooFromTheAnchorsSide() {
        let s = run(["a", "b", "c", "d", "e", "f"], [.tick("e"), .range("b")])
        #expect(s.keys == ["e", "d", "c", "b"] && s.anchor == "e")
    }

    @Test func aRangeAddsAndNeverUnticks() {
        let s = run(["a", "b", "c", "d", "e"], [.tick("a"), .tick("c"), .tick("c"), .range("e")])
        #expect(s.keys == ["a", "c", "d", "e"] && s.anchor == "c")
    }

    @Test func untickingLeavesTheAnchorWhereItWas() {
        let s = run(["a", "b", "c", "d", "e"], [.tick("b"), .tick("d"), .tick("b"), .range("e")])
        #expect(s.keys == ["d", "e"] && s.anchor == "d")
    }

    @Test func aSecondRangeStartsAtTheSameAnchor() {
        let s = run(["a", "b", "c", "d", "e", "f"], [.tick("c"), .range("f"), .range("a")])
        #expect(s.keys == ["c", "d", "e", "f", "b", "a"] && s.anchor == "c")
    }

    @Test func aRangeWithNothingTickedYetTicksTheOneAndMakesItTheAnchor() {
        let s = run(["a", "b", "c"], [.range("b")])
        #expect(s.keys == ["b"] && s.anchor == "b")
    }

    @Test func selectAllTakesWhatIsListedAfterWhatWasTicked() {
        let s = run(["a", "b", "c", "d"], [.tick("c"), .all])
        #expect(s.keys == ["c", "a", "b", "d"] && s.anchor == "c")
    }

    @Test func whatIsntListedAnyMoreLeavesTheSelectionTheAnchorToo() {
        let s = run(["a", "b", "c", "d"], [.tick("b"), .tick("d"), .list(["a", "b", "c"]), .range("c")])
        #expect(s.keys == ["b", "c"] && s.anchor == "c")
    }

    @Test func aNewOrderKeepsItAndARangeThenFollowsTheOrderDrawn() {
        let s = run(["a", "b", "c", "d"], [.tick("a"), .list(["d", "c", "b", "a"]), .range("c")])
        #expect(s.keys == ["a", "b", "c"] && s.anchor == "a")
    }

    @Test func theMostIs500SelectAllStopsThereAndSaysSo() {
        let s = run(Self.many, [.all])
        #expect(s.count == 500 && s.full)
    }

    @Test func theMostIs500ARangeStopsThereKeepingTheTitlesNearestTheAnchor() {
        let s = run(Self.many, [.tick("t599"), .range("t0")])
        #expect(s.count == 500 && s.full)
        #expect(s.keys.first == "t599" && s.keys.last == "t100")
    }

    @Test func atTheMostATickIsRefusedAndAnUntickMakesRoomAgain() {
        let s = run(Self.many, [.all, .tick("t550"), .tick("t0"), .tick("t550")])
        #expect(s.count == 500 && s.keys.last == "t550" && !s.full)
    }

    @Test func deselectingASeasonUnticksItsTitlesOnly() {
        var s = run(["a", "b", "c", "d"], [.all])
        s.remove(["b", "c"])
        #expect(s.keys == ["a", "d"] && s.allSelected(["a", "d"]) && !s.allSelected(["a", "b"]))
    }

    @Test func keepingWhatIsStillListedChangesNothingElse() {
        var s = run(["a", "b", "c"], [.tick("a"), .tick("b")])
        let before = s
        s.keep(["a", "b", "c", "z"])
        #expect(s == before)
    }
}

/// What several titles at once say, the same on every app.
@Suite struct BulkWordsTests {
    @Test func runLines() {
        let movie = { (state: BulkDeleteRun.Item.State) in BulkDeleteRun.Item(type: .movie, title: "Movie", state: state) }
        var movies = BulkDeleteRun(id: "a", state: .running, titles: 9, done: 6, movies: 9, items: Array(repeating: movie(.deleted), count: 6) + Array(repeating: movie(.waiting), count: 3))
        #expect(BulkWords.run(movies) == "Deleting 6 of 9…")
        #expect(!BulkWords.oneShow(movies))
        movies.state = .finished
        movies.done = 9
        movies.sizeBytes = 61_200_000_000
        movies.items = Array(repeating: movie(.deleted), count: 7) + [movie(.kept), movie(.kept)]
        #expect(BulkWords.run(movies).hasPrefix("Deleted 7 movies, "), "titles no app manages were named before Delete")
        #expect(!BulkWords.troubled(movies))
        #expect(BulkWords.runLeft(movies) == ["2 aren’t managed by Radarr or Sonarr, so they stay."])
        movies.items[6] = movie(.failed)
        #expect(BulkWords.run(movies) == "Deleted 6 of 7 movies.", "the titles kept from the start weren't counted before Delete either")
        #expect(BulkWords.troubled(movies))

        var show = BulkDeleteRun(id: "b", state: .running, titles: 1, episodes: 14, items: [.init(type: .episodes, title: "Harbor Lights", id: 100, episodes: 14, state: .deleting)])
        #expect(BulkWords.oneShow(show))
        #expect(BulkWords.run(show) == "Deleting 14 episodes…", "a show is one title to the server: no 0 of 1")
        #expect(BulkWords.runProgress(show) == "Deleting 14 episodes…")
        show.state = .finished
        show.done = 1
        show.sizeBytes = 31_400_000_000
        show.items[0].state = .deleted
        #expect(BulkWords.run(show).hasPrefix("Deleted 14 episodes, "))

        // A movie no app manages is among the items, kept from the start, and not among the titles.
        let withKept = BulkDeleteRun(id: "c", state: .running, titles: 1, episodes: 14, kept: 1, items: [
            .init(type: .movie, title: "Borrowed Light", id: 504, state: .kept),
            .init(type: .episodes, title: "Harbor Lights", id: 100, episodes: 14, state: .deleting),
        ])
        #expect(BulkWords.oneShow(withKept))
        #expect(BulkWords.run(withKept) == "Deleting 14 episodes…")
    }

    @Test func countsAndSeasons() {
        #expect(BulkWords.selected(3) == "3 selected")
        #expect(BulkWords.selected(14, seasons: 2) == "14 selected in 2 seasons")
        #expect(BulkWords.selected(6, seasons: 1) == "6 selected")
        #expect(BulkWords.selectAll(season: 2) == "Select all of Season 2")
        #expect(BulkWords.of(6, 10) == "6 of 10")
        #expect(BulkWords.full == "500 is the most at once")
    }

    @Test func markWatchedUpToHere() {
        #expect(BulkWords.throughLine(16) == "This episode and the 15 before it")
        #expect(BulkWords.throughLine(2) == "This episode and the one before it")
        #expect(BulkWords.through(16, season: 2, episode: 6) == "16 episodes marked watched, up to S2 E6")
        #expect(BulkWords.throughQuestion(16) == "Mark 16 episodes watched?")
        #expect(BulkWords.throughBody(season: 2, episode: 6, earlierSeasons: [1], specials: true)
            == "All of Season 1, and Season 2 up to Episode 6. Specials aren’t marked.")
        #expect(BulkWords.throughBody(season: 1, episode: 4, earlierSeasons: [], specials: false) == "Season 1 up to Episode 4.")
        #expect(BulkWords.throughBody(season: 4, episode: 2, earlierSeasons: [1, 2, 3], specials: false)
            == "All of Seasons 1 to 3, and Season 4 up to Episode 2.")
    }

    @Test func aMarkSaysHowManyItAppliedTo() {
        let movies = (1...3).map { SelectedTitle(kind: .movie, id: $0, title: "M\($0)") }
        #expect(BulkWords.marked(.watched, BulkWatchResult(movies: 3, changed: 3), titles: movies) == "3 movies marked watched")
        #expect(BulkWords.marked(.watched, BulkWatchResult(movies: 2, changed: 2, skipped: 1), titles: movies) == "2 of 3 movies marked watched")
        #expect(BulkWords.marked(.hide, BulkWatchResult(changed: 1), titles: movies) == "1 of 3 taken off Continue watching")
        #expect(BulkWords.marked(.hide, BulkWatchResult(changed: 0), titles: movies) == "None of these were on Continue watching.")
    }

    @Test func theDeleteSheetsLines() {
        let episodes = (1...14).map { SelectedTitle(kind: .episode, id: $0, title: "E\($0)", showID: 100, showTitle: "Harbor Lights", season: $0 <= 8 ? 1 : 2, number: $0 <= 8 ? $0 : $0 - 8) }
        let preview = BulkDeletePreview(episodes: 14, files: 14, sizeBytes: 33_715_493_273)
        let going = BulkWords.going(preview, titles: episodes)
        #expect(BulkWords.deleteTitle(going, show: "Harbor Lights") == "Delete 14 episodes of Harbor Lights?")
        #expect(BulkWords.files(preview, selected: 14, going: 14) == "14 files · \(formatBytes(33_715_493_273))")
        #expect(BulkWords.listed(episodes) == ["Season 1 · Episodes 1 to 8", "Season 2 · Episodes 1 to 6"])
        #expect(BulkWords.deleteTitle((9, 0, 0), show: nil) == "Delete 9 movies?")
        #expect(BulkWords.deleteButton((9, 0, 0)) == "Delete 9 movies")
        #expect(BulkWords.disclosure((9, 0, 0)) == "The 9 movies")
        let radarr = BulkDeleteApp(connection: "Radarr", kind: .radarr, titles: 7, files: 7, sizeBytes: 48_962_627_174, recycleBin: "/data/recycle", recycleDays: 7)
        #expect(BulkWords.bin(radarr).text == "They go to Radarr’s recycling bin (/data/recycle), which is emptied after 7 days.")
        let fourK = BulkDeleteApp(connection: "Radarr 4K", kind: .radarr, titles: 2, files: 2, sizeBytes: 1)
        #expect(BulkWords.bin(fourK) == ("Radarr 4K deletes them for good: it has no recycling bin set.", true))
        // One movie, or one file of episodes, is "it", as the web says it.
        let one = BulkDeleteApp(connection: "Radarr", kind: .radarr, titles: 1, files: 1, sizeBytes: 1, recycleBin: "/data/recycle", recycleDays: 7)
        #expect(BulkWords.appOne(one, episodes: false))
        #expect(BulkWords.appDoes(one, episodes: false, keep: false) == "Radarr deletes the movie’s folder.")
        #expect(BulkWords.bin(one, one: true).text == "It goes to Radarr’s recycling bin (/data/recycle), which is emptied after 7 days.")
        #expect(BulkWords.bin(fourK, one: true).text == "Radarr 4K deletes it for good: it has no recycling bin set.")
        #expect(BulkWords.appDoes(radarr, episodes: false, keep: false) == "Radarr deletes the 7 movies’ folders.")
        #expect(BulkWords.stays(3, of: 12) == "3 of the 12 aren’t managed by Radarr or Sonarr, so they stay. Delete them where they were downloaded, or on disk.")
        #expect(BulkWords.episodeRuns([1, 3, 5, 6, 7]) == "Episodes 1, 3 and 5 to 7")
        #expect(BulkWords.episodeRuns([4]) == "Episode 4")
    }

    @Test func theRunsLine() {
        var run = BulkDeleteRun(id: "r", state: .running, titles: 9, done: 6)
        #expect(BulkWords.run(run) == "Deleting 6 of 9…")
        run.state = .finished
        run.sizeBytes = 65_712_999_219
        run.items = (1...9).map { BulkDeleteRun.Item(type: .movie, title: "M\($0)", state: .deleted) }
        #expect(BulkWords.run(run) == "Deleted 9 movies, \(formatBytes(65_712_999_219)).")
        run.items[0].state = .kept
        run.items[1].state = .failed
        run.items[1].errors = [("Radarr 4K", "It didn’t answer")]
        #expect(BulkWords.run(run) == "Deleted 7 of 8 movies.")
        #expect(BulkWords.runLeft(run) == ["Radarr 4K couldn’t delete 1: it didn’t answer.", "1 isn’t managed by Radarr or Sonarr, so it stays."])
    }

    private static func movies(_ ids: ClosedRange<Int>) -> [SelectedTitle] { ids.map { SelectedTitle(kind: .movie, id: $0, title: "M\($0)") } }

    @Test func whatGoesLeavesOutWhatStaysAndWhatIsLeftOut() {
        let ticked = Self.movies(1...5)
        let preview = BulkDeletePreview(movies: 5, files: 2, apps: [], kept: [BulkKeptTitle(type: .movie, title: "M5", id: 5)],
                                        leftOut: [BulkLeftOutTitle(type: .movie, title: "M1", id: 1), BulkLeftOutTitle(type: .movie, title: "M2", id: 2)])
        let going = BulkWords.going(preview, titles: ticked)
        #expect(going.movies == 2 && going.shows == 0 && going.episodes == 0)
        #expect(BulkWords.deleteTitle(going, show: nil) == "Delete 2 movies?")
        #expect(BulkWords.deleteButton(going) == "Delete 2 movies")
        #expect(BulkWords.goingTitles(preview, titles: ticked).map(\.id) == [3, 4])
        #expect(BulkWords.disclosure(going) == "The 2 movies")
        #expect(BulkWords.disclosure((1, 0, 0)) == "The movie")

        let episodes = (1...6).map { SelectedTitle(kind: .episode, id: 1000 + $0, title: "E\($0)", showID: $0 <= 4 ? 100 : 101, showTitle: $0 <= 4 ? "Harbor Lights" : "Copperline") }
        let leftShow = BulkDeletePreview(episodes: 6, leftOut: [BulkLeftOutTitle(type: .episodes, title: "Harbor Lights", id: 100)])
        #expect(BulkWords.going(leftShow, titles: episodes).episodes == 2, "a show's episodes left out count as each episode ticked")
    }

    @Test func whenNothingGoesTheTitleSaysSoAndAsksNothing() {
        #expect(BulkWords.nothingTitle((2, 0, 0), show: nil) == "Can’t delete these 2 movies")
        #expect(BulkWords.nothingTitle((1, 0, 0), show: nil) == "Can’t delete this movie")
        #expect(BulkWords.nothingTitle((0, 0, 3), show: "Harbor Lights") == "Can’t delete these 3 episodes of Harbor Lights")
        #expect(BulkWords.nothingTitle((0, 0, 1), show: "Harbor Lights") == "Can’t delete this episode of Harbor Lights")
        #expect(BulkWords.nothingTitle((1, 0, 2), show: nil) == "Can’t delete these 3 titles")
        #expect(BulkWords.nothingStarted == "None of these can be deleted now, so nothing was started.")
        #expect(BulkWords.checkedAgain == "These were checked again, as the server had no record of the last check. Look it over, then delete.")
    }

    @Test func eachAppThatDidntAnswerSaysWhatItLeavesOut() {
        let radarr4K = BulkDeleteApp(connection: "Radarr 4K", kind: .radarr, titles: 0, files: 0, sizeBytes: 0, unreachable: 2, error: "it didn’t answer")
        let radarr = BulkDeleteApp(connection: "Radarr", kind: .radarr, titles: 0, files: 0, sizeBytes: 0, unreachable: 1, error: "it refused the API key")
        let whole = BulkDeletePreview(movies: 3, apps: [radarr4K, radarr], leftOut: [
            BulkLeftOutTitle(type: .movie, title: "Ninety Fathoms", id: 1), BulkLeftOutTitle(type: .movie, title: "Low Orbit", id: 2),
            BulkLeftOutTitle(type: .movie, title: "Quiet Field", id: 3),
        ])
        #expect(BulkWords.leftOutLines(whole) == [
            "Radarr 4K can’t delete its 2 movies now: it didn’t answer. They’re left out, so they stay.",
            "Radarr can’t delete its movie now: it refused the API key. It’s left out, so it stays.",
        ])
        #expect(BulkWords.goesAlong(whole, keep: false).isEmpty, "an app that didn't answer is said once, with what it leaves out")

        // Titles whose own call failed: one line a reason, by app.
        let gone = { (id: Int, title: String) in BulkLeftOutTitle(type: .movie, title: title, id: id, connectionID: 1, connection: "Radarr", error: "it no longer has it") }
        let some = BulkDeletePreview(movies: 4, apps: [BulkDeleteApp(connection: "Radarr", kind: .radarr, titles: 1, files: 1, sizeBytes: 1)],
                                     leftOut: [gone(1, "Quiet Field"), gone(2, "Low Orbit"),
                                               BulkLeftOutTitle(type: .episodes, title: "Harbor Lights", id: 100, connectionID: 3, connection: "Sonarr", error: "it had an error")])
        #expect(BulkWords.leftOutLines(some) == [
            "Radarr can’t delete 2 of these now: for each, it no longer has it. They’re left out, so they stay.",
            "Sonarr can’t delete the episodes of Harbor Lights now: it had an error. They’re left out, so they stay.",
        ])
        #expect(BulkWords.leftOutLines(BulkDeletePreview(movies: 1, leftOut: [gone(1, "Quiet Field")]))
            == ["Radarr can’t delete Quiet Field now: it no longer has it. It’s left out, so it stays."])

        // Sonarr that didn't answer, for episodes alone.
        let sonarr = BulkDeleteApp(connection: "Sonarr", kind: .sonarr, titles: 0, files: 0, sizeBytes: 0, unreachable: 1, error: "it didn’t answer")
        let episodes = BulkDeletePreview(episodes: 8, apps: [sonarr], leftOut: [BulkLeftOutTitle(type: .episodes, title: "Harbor Lights", id: 100)])
        #expect(BulkWords.leftOutLines(episodes) == ["Sonarr can’t delete the episodes it holds now: it didn’t answer. They’re left out, so they stay."])
        #expect(BulkWords.leftOutDisclosure(1) == "The one left out" && BulkWords.leftOutDisclosure(3) == "The 3 left out")
        #expect(BulkWords.keptDisclosure(1) == "The one that stays" && BulkWords.keptDisclosure(3) == "The 3 that stay")
    }

    @Test func seerrsLineFollowsHowManyItIsToldAbout() {
        #expect(BulkWords.seerr("Seerr", episodes: false, titles: 1) == "Seerr is told too, so it stops showing it as available and it can be requested again.")
        #expect(BulkWords.seerr("Seerr", episodes: false, titles: 3) == "Seerr is told too, so it stops showing them as available and they can be requested again.")
        #expect(BulkWords.seerr("Seerr", episodes: true, shows: 1)?.hasPrefix("Seerr is told once for the show:") == true)
        #expect(BulkWords.seerr("Seerr", episodes: true, shows: 2)?.hasPrefix("Seerr is told once for each show:") == true)
        #expect(BulkWords.seerr(nil, episodes: false, titles: 1) == nil)
    }

    @Test func offersFollowWhatIsTicked() {
        let watched = SelectedTitle(kind: .movie, id: 1, title: "A", tmdbID: 1, watched: true, fileID: 9)
        let partway = SelectedTitle(kind: .episode, id: 2, title: "B", partway: true, fileID: 10)
        let show = SelectedTitle(kind: .show, id: 3, title: "C", tmdbID: 3)
        #expect(!BulkOffers([watched], admin: false, downloads: true).markWatched, "all watched: Mark unwatched")
        let mixed = BulkOffers([watched, partway, show], admin: true, downloads: true)
        #expect(mixed.markWatched && mixed.watchlist && mixed.removeFromContinue && mixed.download && mixed.delete)
        let shows = BulkOffers([show], admin: true, downloads: true)
        #expect(!shows.removeFromContinue && !shows.download && !shows.delete, "a show is deleted a season at a time on its page")
        #expect(!BulkOffers([partway], admin: false, downloads: false).delete)
    }
}
