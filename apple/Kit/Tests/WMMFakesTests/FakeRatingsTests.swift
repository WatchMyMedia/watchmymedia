import Foundation
import Testing
import WMMFakes
import WMMModel

/// `-fakesRatings`: each state of the scores on the fakes, as a server with
/// ratings on sends them, and nothing changed without it.
@MainActor
@Suite struct FakeRatingsTests {
    init() { FakeLatency.duration = .zero }

    @Test func pagesCarryEachStatesLine() async throws {
        let library = AppServices.fake(ratings: true).library
        #expect(try await library.movie(id: 500).scoresLineText == "RT 92% · RT Audience 88% · IMDb 7.8 · Metacritic 73")
        #expect(try await library.movie(id: 502).ratings.count == 5, "Ninety Fathoms has Letterboxd too, so the phone's line wraps")
        #expect(try await library.movie(id: 504).scoresLineText == "IMDb 7.8")
        #expect(try await library.movie(id: 503).ratings.isEmpty, "no scores: TMDB's star, as today")
        #expect(try await library.show(id: 100).scoresLineText == "RT 96% · RT Audience 91% · IMDb 8.4 · Metacritic 81")
        #expect(try await library.show(id: 101).scoresLineText == "IMDb 8.4")
    }

    @Test func homesCardsLeadWithTheirFirstScore() async throws {
        let home = try await AppServices.fake(ratings: true).library.home()
        #expect(home.recentlyAddedShows.first?.leadRating?.label == "RT")
        #expect(home.recentlyAddedMovies.first?.leadRating?.display == "92%")
        #expect(home.recentlyReleased.first?.title == "Signal to Noise")
        #expect(home.recentlyReleased.first?.leadRating?.label == "IMDb", "a title with no RT score leads with the next it has")
        let arranged = try await AppServices.fake(rows: true, ratings: true).library.home()
        #expect(arranged.rows?.flatMap(\.items).contains { $0.leadRating != nil } == true)
    }

    @Test func withoutTheArgumentNothingChanges() async throws {
        let library = AppServices.fake().library
        #expect(try await library.movie(id: 500).ratings.isEmpty)
        #expect(try await library.show(id: 100).ratings.isEmpty)
        #expect(try await library.home().recentlyAddedMovies.allSatisfy { $0.leadRating == nil })
    }
}

private extension MovieDetail {
    var scoresLineText: String? { ScoresLine(ratings)?.text }
}

private extension ShowDetail {
    var scoresLineText: String? { ScoresLine(ratings)?.text }
}
