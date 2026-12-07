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

    /// Every page carries TMDB's score in the server's words, matching its
    /// rating, with or without the argument.
    @Test func pagesCarryTMDBsScoreInTheServersWords() async throws {
        for ratings in [false, true] {
            let library = AppServices.fake(ratings: ratings).library
            let movie = try await library.movie(id: 503)
            #expect(movie.tmdbRating != nil)
            #expect(movie.tmdbRating?.display == movie.rating.map { String(format: "%.1f", $0) })
            #expect(movie.tmdbRating?.spoken == "The Movie Database, \(movie.tmdbRating?.display ?? "") out of 10")
            #expect(Score(tmdb: movie.tmdbRating, rating: movie.rating, reviews: movie.ratings)?.spoken == movie.tmdbRating?.spoken,
                    "no scores: the star reads the server's words")
            let show = try await library.show(id: 100)
            #expect(show.tmdbRating?.display == show.rating.map { String(format: "%.1f", $0) })
        }
        #expect(FakeRatings.tmdb(nil) == nil)
        #expect(FakeRatings.tmdb(0) == nil)
    }
}

private extension MovieDetail {
    var scoresLineText: String? { ScoresLine(ratings)?.text }
}

private extension ShowDetail {
    var scoresLineText: String? { ScoresLine(ratings)?.text }
}
