import Testing
@testable import WMMModel

/// Review scores as every Apple app joins them: the server words each score,
/// and the line only puts them in order, with dots that never start a line.
@Suite struct ReviewScoresTests {
    let rt = ReviewScore(source: "tomatoes", label: "RT", display: "92%", spoken: "Rotten Tomatoes, 92 percent")
    let audience = ReviewScore(source: "popcorn", label: "RT Audience", display: "88%", spoken: "Rotten Tomatoes audience, 88 percent")
    let imdb = ReviewScore(source: "imdb", label: "IMDb", display: "7.8", spoken: "IMDb, 7.8 out of 10")
    let metacritic = ReviewScore(source: "metacritic", label: "Metacritic", display: "73", spoken: "Metacritic, 73 out of 100")

    @Test func theLineJoinsTheScoresInTheServersOrder() throws {
        let line = try #require(ScoresLine([rt, audience, imdb, metacritic]))
        #expect(line.text == "RT 92% · RT Audience 88% · IMDb 7.8 · Metacritic 73")
        #expect(line.spoken == "Rotten Tomatoes, 92 percent; Rotten Tomatoes audience, 88 percent; IMDb, 7.8 out of 10; Metacritic, 73 out of 100",
                "VoiceOver hears each source's name, never \"R T\"")
        #expect(try #require(ScoresLine([metacritic, rt])).text == "Metacritic 73 · RT 92%", "the admin's order, not one of the app's")
    }

    /// A line wraps only between pieces: each is a whole score with the dot
    /// after it, so a wrapped line ends on a dot and the next starts on a label.
    @Test func aScoreKeepsItsDotAndNeverSplits() throws {
        let line = try #require(ScoresLine([rt, audience, imdb, metacritic]))
        #expect(line.pieces.map(\.text) == ["RT 92% ·", "RT Audience 88% ·", "IMDb 7.8 ·", "Metacritic 73"])
        #expect(line.pieces.map(\.dot) == [true, true, true, false])
        #expect(line.pieces.allSatisfy { !$0.text.hasPrefix("·") })

        let one = try #require(ScoresLine([imdb]))
        #expect(one.pieces.map(\.text) == ["IMDb 7.8"], "a single score has no dot")
    }

    @Test func noScoresIsNoLineAndTMDBsStarStays() {
        #expect(ScoresLine([]) == nil)
        #expect(Score(7.8, reviews: [])?.text == "7.8")
        #expect(Score(7.8, reviews: [imdb]) == nil, "the star leaves the facts while there is a line")
        #expect(Score(nil, reviews: []) == nil)
        #expect(Score(0, reviews: []) == nil)
    }

    @Test func aSourceTheAppHasNeverHeardOfIsDrawnAsSent() throws {
        let ebert = ReviewScore(source: "rogerebert", label: "Roger Ebert", display: "3.5/4", spoken: "Roger Ebert, 3.5 out of 4")
        let line = try #require(ScoresLine([ebert, imdb]))
        #expect(line.text == "Roger Ebert 3.5/4 · IMDb 7.8")
        #expect(line.spoken == "Roger Ebert, 3.5 out of 4; IMDb, 7.8 out of 10")
    }
}
